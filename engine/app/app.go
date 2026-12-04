// Package app is the whole user-facing application logic: state, actions and
// the rendered side panel. It runs inside the WASM module; the JS glue only
// forwards events here and applies the View it gets back to the page, the
// map and the 3D viewer.
package app

import (
	"encoding/json"
	"fmt"
	"github.com/martin/archreg/engine/i18n"
	"math"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/martin/archreg/engine/geo"
	"github.com/martin/archreg/engine/ingest"
	"github.com/martin/archreg/engine/plans"
	"github.com/martin/archreg/engine/rules"
)

// Pin is the selected site.
type Pin struct {
	Lon, Lat float64
	E, N     float64
	Address  string
}

// ChatMsg is one line in the Regulation Guide log.
type ChatMsg struct {
	From      string   // "user" or "app"
	Text      string
	AI        bool
	Verified  bool     // deterministic pre-verified guidance (zero hallucination)
	Source    string   // official source title & section
	SourceURL string   // clickable official regulation URL
	FollowUps []string // suggested contextual follow-up questions
}

// App holds all state.
type App struct {
	Lang i18n.Lang // "en" or "sv"; set with the "lang" action
	mu   sync.Mutex

	base    *url.URL
	store   *plans.Store
	index   *plans.Index
	idxErr  error
	ruleset *rules.RuleSet

	Tab string

	Pin         *Pin
	Plans       []*rules.Plan
	PlanIdx     int
	Outlines    []*rules.Plan
	busy        string
	lastError   string
	siteRequest uint64

	// Model.
	raw           *ingest.Raw
	positions     []float32
	Building      *ingest.Building
	Placement     *ingest.Placement
	layerKinds    map[string]string
	roomType      map[string]string
	escape        map[string]bool
	external      map[string]bool
	partOverrides map[string]rules.Element
	reportSeq     uint64
	reportDirty   bool

	// User-supplied building overrides and site facts.
	Project Project

	Output   *rules.Output
	Selected int

	Chat      []ChatMsg
	aiEnabled bool

	// One-shot instructions for the JS side.
	flyTo    []float64
	toast    string
	focus    string
	newMesh  bool
	fitModel bool
}

// Project contains user-supplied values that take precedence over file or plan data.
type Project struct {
	Use            string   // house, apartments, nonResidential
	Apartments     *float64 // bostadslägenheter
	BikeParking    *float64
	CarParking     *float64
	ChargingPoints *float64
	Elevators      *float64 // overrides the model's count
	BaseElevation  *float64 // ground level, RH 2000
	PropertyArea   *float64 // fastighetsarea, m²
}

// New creates the app. base is the page URL; rulesJSON the rule set.
func New(base string, rulesJSON []byte) (*App, error) {
	u, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	var rs rules.RuleSet
	if err := json.Unmarshal(rulesJSON, &rs); err != nil {
		return nil, fmt.Errorf("rules: %w", err)
	}
	if err := rules.Validate(&rs); err != nil {
		return nil, fmt.Errorf("rules: %w", err)
	}
	a := &App{base: u, ruleset: &rs, Tab: "site", Selected: -1,
		layerKinds: map[string]string{}, roomType: map[string]string{}, escape: map[string]bool{}, external: map[string]bool{}}
	a.store = plans.NewStore(func(name string) ([]byte, error) { return a.get("data/plans/" + name) })
	a.Chat = nil
	return a, nil
}

// get fetches a URL relative to the page (works in the browser via fetch).
func (a *App) get(rel string) ([]byte, error) {
	u, err := a.base.Parse(rel)
	if err != nil {
		return nil, err
	}
	return httpGet(u.String())
}

// apiURL resolves a path relative to the page base URL.
func (a *App) apiURL(rel string) string {
	if a.base == nil {
		return rel
	}
	u, err := a.base.Parse(rel)
	if err != nil {
		return rel
	}
	return u.String()
}

// Init loads the plan index and checks whether server-side AI is enabled.
func (a *App) Init() *View {
	idx, err := a.store.Index()
	aiEnabled := aiStatusFn(a.apiURL("api/ai/status"))
	a.mu.Lock()
	defer a.mu.Unlock()
	a.index, a.idxErr = idx, err
	a.aiEnabled = aiEnabled
	return a.view()
}

// DropPin selects a site where the user clicked the map.
func (a *App) DropPin(lon, lat float64) *View {
	return a.dropPin(lon, lat, "", 0, a.beginSiteRequest())
}

func (a *App) beginSiteRequest() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.siteRequest++
	return a.siteRequest
}

// dropPin selects a site. An empty address is looked up, and a positive zoom
// is the suggested map zoom for a search result.
func (a *App) dropPin(lon, lat float64, addr string, zoom float64, request uint64) *View {
	e, n := geo.ToSweref(lon, lat)
	ps, err := a.store.At(e, n)
	if addr == "" {
		addr = reverseGeocodeFn(lon, lat)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if request != a.siteRequest {
		return a.view() // a newer pin replaced this one
	}
	oldPlan := a.plan()
	samePin := a.Pin != nil && a.Pin.Lon == lon && a.Pin.Lat == lat
	a.Pin = &Pin{Lon: lon, Lat: lat, E: e, N: n, Address: addr}
	if a.Tab != "model" {
		a.Tab = "site"
	}
	a.lastError = ""
	a.Plans, a.PlanIdx = ps, 0
	if !samePin || planID(oldPlan) != planID(a.plan()) {
		a.Project.BaseElevation, a.Project.PropertyArea = nil, nil
	}
	if err != nil {
		a.lastError = a.Lang.F("Couldn't load plan data: %s", err.Error())
	}
	// The building comes along to a new site: an unplaced model goes to
	// the pin, and so does a placed one when the pin is on another site
	// (clicks near it, e.g. to read the plan, leave it where it is).
	if a.Building != nil {
		switch {
		case a.Placement == nil:
			a.Placement = &ingest.Placement{E: e, N: n}
		case math.Hypot(a.Placement.E-e, a.Placement.N-n) > newSiteDistance:
			a.Placement = &ingest.Placement{E: e, N: n, RotationDeg: a.Placement.RotationDeg}
		}
	}
	a.recheck()
	v := a.view()
	v.Map.SiteSelected = true
	if zoom > 0 {
		v.Map.FlyTo = []float64{lon, lat, zoom}
	}
	return v
}

// Viewport loads plan outlines in view (only when zoomed in, or from zoom 10 in sample mode).
func (a *App) Viewport(minLon, minLat, maxLon, maxLat, zoom float64) *View {
	minZoom := 12.0
	a.mu.Lock()
	if a.index != nil && a.index.Sample {
		minZoom = 10.0
	}
	a.mu.Unlock()
	var ps []*rules.Plan
	if zoom >= minZoom {
		e0, n0 := geo.ToSweref(minLon, minLat)
		e1, n1 := geo.ToSweref(maxLon, maxLat)
		e2, n2 := geo.ToSweref(minLon, maxLat)
		e3, n3 := geo.ToSweref(maxLon, minLat)
		ps, _ = a.store.InBox(math.Min(math.Min(e0, e2), math.Min(e1, e3)), math.Min(math.Min(n0, n3), math.Min(n1, n2)),
			math.Max(math.Max(e0, e2), math.Max(e1, e3)), math.Max(math.Max(n0, n3), math.Max(n1, n2)), 100)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Outlines = ps
	return a.view()
}

// LoadModel ingests a model from a loader.
func (a *App) LoadModel(rawJSON []byte, positions []float32) *View {
	return a.loadModel(rawJSON, positions, nil)
}

func (a *App) loadModel(rawJSON []byte, positions []float32, saved *RevisionState) *View {
	a.mu.Lock()
	defer a.mu.Unlock()
	failure := func(err error) *View {
		v := a.view()
		v.Error = a.Lang.F("Couldn't read the model: %s", err.Error())
		return v
	}
	var raw ingest.Raw
	if err := json.Unmarshal(rawJSON, &raw); err != nil {
		return failure(err)
	}
	layers, rooms := map[string]string{}, map[string]string{}
	escape, external := map[string]bool{}, map[string]bool{}
	overrides := map[string]rules.Element{}
	if saved != nil {
		layers, rooms = writableMap(saved.LayerKinds), writableMap(saved.RoomTypes)
		escape, external = writableMap(saved.Escape), writableMap(saved.External)
		overrides = clonePartOverrides(saved.PartOverrides)
	}
	building, err := ingest.Build(raw, positions, layers)
	if err != nil {
		return failure(err)
	}
	previousPlacement := a.Placement
	a.raw, a.positions, a.Building = &raw, positions, building
	a.layerKinds, a.roomType, a.escape, a.external = layers, rooms, escape, external
	a.partOverrides = overrides
	a.Project = a.Project.siteOnly()
	a.Selected = -1
	if saved != nil {
		a.restoreSiteAndProject(*saved)
		a.Placement = saved.Placement
		if a.Placement != nil {
			lon, lat := geo.ToWGS84(a.Placement.E, a.Placement.N)
			a.flyTo = []float64{lon, lat, 18}
		}
	} else if p, ok := building.DefaultPlacement(); ok {
		a.Placement = &p
		lon, lat := geo.ToWGS84(p.E, p.N)
		a.flyTo = []float64{lon, lat, 18}
		a.Chat = append(a.Chat, ChatMsg{From: "app", Text: a.Lang.T("The model is georeferenced in SWEREF 99 TM, so I placed it automatically.")})
		if previousPlacement != nil && *previousPlacement != p {
			a.toast = a.Lang.T("The revised model uses its embedded coordinates. Its placement changed.")
		}
	} else if previousPlacement != nil {
		a.Placement = previousPlacement
	} else if a.Pin != nil {
		a.Placement = &ingest.Placement{E: a.Pin.E, N: a.Pin.N}
		a.flyTo = []float64{a.Pin.Lon, a.Pin.Lat, 18}
	}
	a.newMesh, a.fitModel = true, true
	a.Tab = "model"
	if saved != nil && a.Pin != nil {
		a.Tab = "results"
	}
	a.lastError = ""
	a.recheck()
	return a.view()
}

func (a *App) rebuild() error {
	b, err := ingest.Build(*a.raw, a.positions, a.layerKinds)
	if err != nil {
		return err
	}
	a.Building = b
	return nil
}

// MoveModel places the model's centre at lon/lat.
func (a *App) MoveModel(lon, lat float64) *View {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.Building == nil {
		return a.view()
	}
	e, n := geo.ToSweref(lon, lat)
	rot := 0.0
	if a.Placement != nil {
		rot = a.Placement.RotationDeg
	}
	a.Placement = &ingest.Placement{E: e, N: n, RotationDeg: rot}
	a.recheck()
	return a.view()
}

// recheck runs the engine. Caller holds the lock.
func (a *App) recheck() {
	a.reportDirty = true
	if a.Building == nil {
		a.Output = nil
		return
	}
	b := a.Building
	m := b.Model(a.Placement, a.buildingFacts(), a.Project.BaseElevation)
	m.Rooms, m.Windows, m.Doors = a.effectiveParts(b.Rooms), a.effectiveParts(b.Windows), a.effectiveParts(b.Doors)
	in := rules.Input{Model: m, Ruleset: a.ruleset.ID, Lang: string(a.Lang)}
	if p := a.plan(); p != nil {
		planCopy := *p
		if a.Project.PropertyArea != nil && *a.Project.PropertyArea > 0 {
			var propCopy rules.Property
			if p.Property != nil {
				propCopy = *p.Property
			}
			propCopy.Area = a.Project.PropertyArea
			planCopy.Property = &propCopy
		}
		in.Plan = &planCopy
	}
	selected := a.selectedResult()
	out := rules.Check(in, a.ruleset)
	a.Output = &out
	a.keepSelectedResult(selected)
}

func planID(p *rules.Plan) string {
	if p != nil {
		return p.ID
	}
	return ""
}

func (a *App) plan() *rules.Plan {
	if a.PlanIdx >= 0 && a.PlanIdx < len(a.Plans) {
		return a.Plans[a.PlanIdx]
	}
	return nil
}

// Action handles panel events: name is the data-action, value its value.
func (a *App) Action(name, value, id string) *View {
	if name == "ask" {
		return a.Ask(value)
	}
	if name == "quick-site" {
		parts := strings.SplitN(value, ",", 3)
		if len(parts) >= 2 {
			lon, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
			lat, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			if err1 == nil && err2 == nil {
				label := ""
				if len(parts) == 3 {
					label = strings.TrimSpace(parts[2])
				}
				return a.GoTo(lon, lat, 17.5, label)
			}
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	f := func() *float64 {
		v, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(value), ",", ".", 1), 64)
		if err != nil {
			return nil
		}
		return &v
	}
	switch name {
	case "lang":
		a.Lang = i18n.Parse(value)
	case "tab":
		switch value {
		case "site", "model", "results":
			a.Tab = value
		}
		return a.view()
	case "plan":
		if i, err := strconv.Atoi(value); err == nil {
			old := planID(a.plan())
			a.PlanIdx = i
			if old != planID(a.plan()) {
				a.Project.BaseElevation, a.Project.PropertyArea = nil, nil
			}
		}
	case "correct-input", "reset-input":
		if !a.editReviewInput(id, value, name == "reset-input") {
			a.toast = a.Lang.T("Enter a valid value for this check.")
			return a.view()
		}
	case "rotate":
		if a.Placement != nil && f() != nil {
			a.Placement.RotationDeg = *f()
		}
	case "reset-placement":
		// Back to the pin, unrotated, and re-centre the map on the pin.
		if a.Pin != nil {
			a.flyTo = []float64{a.Pin.Lon, a.Pin.Lat, 18}
			if a.Building != nil {
				a.Placement = &ingest.Placement{E: a.Pin.E, N: a.Pin.N}
			}
		}
	case "place-at-pin":
		if a.Pin != nil && a.Building != nil {
			rot := 0.0
			if a.Placement != nil {
				rot = a.Placement.RotationDeg
			}
			a.Placement = &ingest.Placement{E: a.Pin.E, N: a.Pin.N, RotationDeg: rot}
		}
	case "use":
		a.Project.Use = value
	case "apartments":
		a.Project.Apartments = f()
	case "bikeParking":
		a.Project.BikeParking = f()
	case "carParking":
		a.Project.CarParking = f()
	case "chargingPoints":
		a.Project.ChargingPoints = f()
	case "elevators":
		a.Project.Elevators = f()
	case "baseElevation":
		a.Project.BaseElevation = f()
	case "propertyArea":
		a.Project.PropertyArea = f()
	case "room-type":
		a.roomType[id] = value
	case "escape":
		a.escape[id] = value == "true"
	case "external":
		a.external[id] = value == "true"
	case "layer":
		a.layerKinds[id] = value
		if a.raw != nil {
			if err := a.rebuild(); err != nil {
				a.lastError = err.Error()
			}
		}
	case "select":
		if i, err := strconv.Atoi(value); err == nil {
			if a.Selected == i {
				a.Selected = -1
			} else {
				a.Selected = i
				if a.Output != nil && i >= 0 && i < len(a.Output.Results) {
					r := a.Output.Results[i]
					if r.Group == rules.GroupPlan {
						has3DElem := false
						for _, el := range r.Elements {
							if el != "" && el != "footprint" && el != "building" {
								has3DElem = true
								break
							}
						}
						if has3DElem || r.RuleID == "dp.neighborCollision" || r.RuleID == "dp.fireSeparation" || r.RuleID == "dp.nockhojd" || r.RuleID == "dp.totalhojd" {
							a.focus = "map3d"
						} else {
							a.focus = "map"
						}
					} else if len(r.Elements) > 0 && r.Elements[0] != "building" {
						a.focus = "3d"
					}
				}
			}
		}
		return a.view()
	case "clear-model":
		a.Building, a.raw, a.positions, a.Placement, a.Output = nil, nil, nil, nil, nil
		clear(a.layerKinds)
		clear(a.roomType)
		clear(a.escape)
		clear(a.external)
		clear(a.partOverrides)
		a.Project = a.Project.siteOnly()
		a.Selected = -1
		a.newMesh = true
		a.focus = "map"
	}
	a.recheck()
	return a.view()
}

// newSiteDistance: a pin farther than this (metres) from the building
// counts as a different site, and the building moves to it.
const newSiteDistance = 150

// Replaceable in tests.
var reverseGeocodeFn = reverseGeocode

// --- geocoding (OpenStreetMap Nominatim, usage policy: light, interactive use)

func reverseGeocode(lon, lat float64) string {
	u := fmt.Sprintf("https://nominatim.openstreetmap.org/reverse?format=jsonv2&lat=%.6f&lon=%.6f&accept-language=sv&zoom=18", lat, lon)
	b, err := httpGet(u)
	if err == nil {
		var r struct {
			Address map[string]string `json:"address"`
			Name    string            `json:"display_name"`
		}
		if json.Unmarshal(b, &r) == nil {
			road := r.Address["road"]
			if road == "" {
				road = r.Address["pedestrian"]
			}
			if road != "" {
				s := road
				if hn := r.Address["house_number"]; hn != "" {
					s += " " + hn
				}
				if c := firstOf(r.Address, "city", "town", "suburb"); c != "" {
					s += ", " + c
				}
				return s
			}
			if r.Name != "" {
				return strings.SplitN(r.Name, ",", 3)[0]
			}
		}
	}
	return fmt.Sprintf("%.5f° N, %.5f° E", lat, lon)
}

func geocode(q string) (float64, float64, error) {
	u := "https://nominatim.openstreetmap.org/search?format=jsonv2&limit=1&countrycodes=se&q=" + url.QueryEscape(q)
	b, err := httpGet(u)
	if err != nil {
		return 0, 0, err
	}
	var rs []struct {
		Lat string `json:"lat"`
		Lon string `json:"lon"`
	}
	if err := json.Unmarshal(b, &rs); err != nil || len(rs) == 0 {
		return 0, 0, fmt.Errorf("no match")
	}
	lat, _ := strconv.ParseFloat(rs[0].Lat, 64)
	lon, _ := strconv.ParseFloat(rs[0].Lon, 64)
	return lon, lat, nil
}

func firstOf(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if m[k] != "" {
			return m[k]
		}
	}
	return ""
}
