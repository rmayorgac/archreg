package app

import (
	"bytes"
	"embed"
	"fmt"
	"github.com/martin/archreg/engine/i18n"
	"html/template"
	"math"
	"sort"
	"strings"

	"github.com/martin/archreg/engine/geo"
	"github.com/martin/archreg/engine/ingest"
	"github.com/martin/archreg/engine/plans"
	"github.com/martin/archreg/engine/rules"
)

// View is everything the JS side needs to update the page.
type View struct {
	Panel          string          `json:"panel"`
	Navigation     string          `json:"navigation"`
	Chat           string          `json:"chat"`
	Tab            string          `json:"tab"`
	Map            MapView         `json:"map"`
	Model          *Model3D        `json:"model,omitempty"`
	Focus          string          `json:"focus,omitempty"` // "map" or "3d"
	Error          string          `json:"error,omitempty"`
	Lang           string          `json:"lang"` // "en" or "sv"
	Report         *RevisionReport `json:"report,omitempty"`
	ReportSequence uint64          `json:"reportSequence,omitempty"`
}

// MapView holds GeoJSON for the map layers.
type MapView struct {
	Pin             []float64        `json:"pin,omitempty"`
	SiteSelected    bool             `json:"siteSelected,omitempty"`
	Plans            map[string]any   `json:"plans"`
	Regs             map[string]any   `json:"regs"`
	ContextBuildings map[string]any   `json:"contextBuildings"`
	Footprint        map[string]any   `json:"footprint"`
	PlacementStatus *PlacementStatus `json:"placementStatus,omitempty"`
	FlyTo           []float64        `json:"flyTo,omitempty"`
	// Envelope: the selected plan's height limits as volumes (GeoJSON with
	// a "height" property, metres above ground) for the 3D map.
	Envelope     map[string]any `json:"envelope"`
	EnvelopeNote string         `json:"envelopeNote,omitempty"`
	// Place puts the 3D model on the map; nil when it isn't placed.
	Place *ModelPlace `json:"place,omitempty"`
}

type PlacementStatus struct {
	State string `json:"state"`
	Label string `json:"label"`
}

// ModelPlace maps raw loader positions to the map:
//
//	local = scale·raw (y and z swapped first if yUp) − (cx, cy, groundZ)
//	world = origin + local.x·(east − origin) + local.y·(north − origin) + up
//
// origin/east/north are WGS84; the map converts them to its own projection.
type ModelPlace struct {
	Origin  [2]float64 `json:"origin"`
	East    [2]float64 `json:"east"`
	North   [2]float64 `json:"north"`
	Scale   float64    `json:"scale"`
	YUp     bool       `json:"yUp"`
	CX      float64    `json:"cx"`
	CY      float64    `json:"cy"`
	GroundZ float64    `json:"groundZ"`
	// Rotation in degrees and Radius (metres, centre to farthest corner)
	// place the rotate handle.
	Rotation float64 `json:"rotation"`
	Radius   float64 `json:"radius"`
}

// Model3D tells the viewer what to show.
type Model3D struct {
	Rebuild   bool     `json:"rebuild"` // (re)build meshes from the last loaded geometry
	Clear     bool     `json:"clear"`
	Highlight []string `json:"highlight"`
	Fit       bool     `json:"fit"`
}

func fc(features []map[string]any) map[string]any {
	if features == nil {
		features = []map[string]any{}
	}
	return map[string]any{"type": "FeatureCollection", "features": features}
}

// view renders the current state. Caller holds the lock.
func (a *App) view() *View {
	v := &View{Tab: a.Tab, Error: a.lastError, Lang: string(a.Lang)}
	if a.reportDirty {
		a.reportDirty = false
		a.reportSeq++
		v.ReportSequence = a.reportSeq
		if a.Output != nil {
			v.Report = a.revisionReport()
		}
	}

	// Map.
	if a.Pin != nil {
		v.Map.Pin = []float64{a.Pin.Lon, a.Pin.Lat}
	}
	v.Map.FlyTo, a.flyTo = a.flyTo, nil
	if a.toast != "" && v.Error == "" {
		v.Error = a.toast
	}
	a.toast = ""
	sel := a.plan()
	var pf []map[string]any
	seen := map[string]bool{}
	for _, p := range append(append([]*rules.Plan{}, a.Outlines...), a.Plans...) {
		if seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		pf = append(pf, map[string]any{"type": "Feature", "geometry": plans.ToWGS84(p.Boundary),
			"properties": map[string]any{"id": p.ID, "name": p.Name, "selected": sel != nil && p.ID == sel.ID, "pdfOnly": p.PDFOnly}})
	}
	v.Map.Plans = fc(pf)
	var rf []map[string]any
	if sel != nil {
		for _, r := range sel.Regulations {
			if r.Geometry == nil {
				continue
			}
			kind, plain := rules.Describe(r, a.Lang)
			rf = append(rf, map[string]any{"type": "Feature", "geometry": plans.ToWGS84(r.Geometry),
				"properties": map[string]any{
					"id": r.ID, "kind": kind, "label": r.Label,
					"zoneLabel": r.ZoneLabel, "reason": r.Reason, "plain": plain, "text": r.Text,
				}})
		}
	}
	v.Map.Regs = fc(rf)
	var cbf []map[string]any
	if sel != nil {
		for _, cb := range sel.ContextBuildings {
			if cb.Geometry == nil {
				continue
			}
			cbf = append(cbf, map[string]any{"type": "Feature", "geometry": plans.ToWGS84(cb.Geometry),
				"properties": map[string]any{
					"id": cb.ID, "name": cb.Name, "role": cb.Role,
					"height": cb.Height, "preserved": cb.Preserved,
				}})
		}
	}
	v.Map.ContextBuildings = fc(cbf)
	var ff []map[string]any
	if a.Building != nil && a.Placement != nil {
		v.Map.PlacementStatus = a.placementStatus()
		ring := a.Building.PlacedFootprint(*a.Placement)
		var coords [][2]float64
		for _, p := range append(ring, ring[0]) {
			lon, lat := geo.ToWGS84(p[0], p[1])
			coords = append(coords, [2]float64{lon, lat})
		}
		highlight := false
		if r := a.selectedResult(); r != nil {
			highlight = r.Group == rules.GroupPlan && r.Status != rules.Pass
		}
		ff = append(ff, map[string]any{"type": "Feature",
			"geometry":   map[string]any{"type": "Polygon", "coordinates": [][][2]float64{coords}},
			"properties": map[string]any{"highlight": highlight, "state": v.Map.PlacementStatus.State}})
	}
	v.Map.Footprint = fc(ff)

	// Height limits as volumes, and where the model sits.
	var ef []map[string]any
	if sel != nil {
		parts, notes := rules.Envelope(sel, a.Project.BaseElevation, a.Lang)
		for _, p := range parts {
			var mp [][][][2]float64
			for _, poly := range p.Polygons {
				var rings [][][2]float64
				for _, ring := range poly {
					var r [][2]float64
					for _, q := range ring {
						lon, lat := geo.ToWGS84(q[0], q[1])
						r = append(r, [2]float64{lon, lat})
					}
					rings = append(rings, r)
				}
				mp = append(mp, rings)
			}
			ef = append(ef, map[string]any{"type": "Feature",
				"geometry":   map[string]any{"type": "MultiPolygon", "coordinates": mp},
				"properties": map[string]any{"height": p.Height, "kind": p.Kind, "label": p.Label}})
		}
		v.Map.EnvelopeNote = strings.Join(notes, " ")
	}
	v.Map.Envelope = fc(ef)
	if a.Building != nil && a.Placement != nil && a.raw != nil {
		o, e, n := a.Building.MapFrame(*a.Placement)
		v.Map.Place = &ModelPlace{Origin: o, East: e, North: n, Scale: a.raw.EffectiveGeomScale(), YUp: a.raw.YUp,
			CX: a.Building.Center[0], CY: a.Building.Center[1], GroundZ: a.Building.GroundZ,
			Rotation: a.Placement.RotationDeg}
		for _, q := range a.Building.Footprint {
			v.Map.Place.Radius = math.Max(v.Map.Place.Radius, math.Hypot(q[0]-a.Building.Center[0], q[1]-a.Building.Center[1]))
		}
	}

	// 3D.
	if a.Building != nil || a.newMesh {
		m := &Model3D{Rebuild: a.newMesh && a.Building != nil, Clear: a.Building == nil, Fit: a.fitModel, Highlight: []string{}}
		// Highlight offending 3D elements ONLY on the Regulation checks tab
		// so Site and Model views always render the original solid model.
		if a.Tab == "results" {
			for _, r := range a.selectedIssue() {
				for _, id := range r.Elements {
					if id != "building" && id != "footprint" {
						m.Highlight = append(m.Highlight, id)
					}
				}
			}
		}
		v.Model = m
		a.newMesh, a.fitModel = false, false
	}
	v.Focus, a.focus = a.focus, ""

	var buf bytes.Buffer
	tmpl, ok := tmpls[a.Lang]
	if !ok {
		a.Lang, tmpl = i18n.EN, tmpls[i18n.EN]
	}
	data := a.panelData()
	if err := tmpl.ExecuteTemplate(&buf, "panel", data); err != nil {
		v.Panel = "<p class=error>Template error: " + template.HTMLEscapeString(err.Error()) + "</p>"
	} else {
		v.Panel = buf.String()
	}
	buf.Reset()
	if err := tmpl.ExecuteTemplate(&buf, "navigation", data); err == nil {
		v.Navigation = buf.String()
	}
	buf.Reset()
	tmpl.ExecuteTemplate(&buf, "chat", a.Chat)
	v.Chat = buf.String()
	return v
}

// placementState sums up the checks that depend on where the building
// stands (inside the plan, prickmark, korsmark, distance to boundary), so
// the footprint can be coloured while it is dragged: "conflict" if any
// fails (or the building measurably stands on prickmark), "unsure" if any
// can't be decided, else "ok".
func (a *App) placementState() string {
	if a.Output == nil {
		return "unsure"
	}
	state := "ok"
	hasBoundary := false
	for _, r := range a.Output.Results {
		switch r.RuleID {
		case "dp.withinPlan":
			hasBoundary = true
			// A manual boundary result means the model footprint crosses the
			// selected plan. Flag the placement without changing the report.
			if r.Status == rules.Manual {
				return "conflict"
			}
		case "dp.noRegulations":
			state = "unsure"
		case "dp.prickmark", "dp.korsmark", "dp.avstand", "dp.neighborCollision", "dp.fireSeparation", "dp.nockhojd", "dp.totalhojd":
		default:
			continue
		}
		// A measured prickmark overlap is shown red even when the result
		// says "check manually" only because the outline is approximate;
		// the Results tab explains the uncertainty.
		if r.RuleID == "dp.prickmark" && r.Measured != nil && *r.Measured > 0 {
			return "conflict"
		}
		switch r.Status {
		case rules.Fail:
			return "conflict"
		case rules.Manual, rules.Missing:
			state = "unsure"
		}
	}
	if !hasBoundary {
		return "unsure"
	}
	return state
}

func (a *App) placementStatus() *PlacementStatus {
	state := a.placementState()
	label := a.Lang.T("Placement needs review")
	switch state {
	case "ok":
		label = a.Lang.T("Placement checks clear")
	case "conflict":
		label = a.Lang.T("Placement conflict")
	}
	return &PlacementStatus{State: state, Label: label}
}

func (a *App) selectedResult() *rules.Result {
	if a.Output != nil && a.Selected >= 0 && a.Selected < len(a.Output.Results) {
		return &a.Output.Results[a.Selected]
	}
	return nil
}

// --- template data --------------------------------------------------------

type regRow struct {
	ID, Code, Plain, Short, Text, Kind, Reason string
	Ask                                        string // pre-filled prompt for its "More" button
	Count                                      int    // identical regulations merged into this row
	AtModel                                    bool   // its area overlaps the placed model
}

type quickSite struct {
	ID, Title, Subtitle, Coords string
}

type regGroup struct {
	Topic   rules.Topic
	Label   string
	Rows    []regRow
	AtModel int
	// Head is shown when the group opens, Rest behind "Show N more": the rows
	// at the building if there are any, otherwise the first few.
	Head, Rest []regRow
}

// regHead is how many rows a group without rows at the building shows first.
const regHead = 4

// regGroups sorts a plan's regulations by topic, merges identical ones and
// puts those that touch the placed model first.
func (a *App) regGroups(p *rules.Plan) []regGroup {
	var fp [][2]float64
	if a.Building != nil && a.Placement != nil {
		fp = a.Building.PlacedFootprint(*a.Placement)
	}
	byTopic := map[rules.Topic]*regGroup{}
	index := map[string]int{}
	for _, r := range p.Regulations {
		t := rules.TopicOf(r)
		g := byTopic[t]
		if g == nil {
			g = &regGroup{Topic: t, Label: t.Label(a.Lang)}
			byTopic[t] = g
		}
		kind, plain := rules.Describe(r, a.Lang)
		code := ""
		if n := len([]rune(r.Label)); n > 0 && n <= 6 && r.Label != r.Text {
			code = r.Label
		}
		short := rules.Short(r, a.Lang)
		if t == rules.TopicUse {
			short = rules.TranslateUse(r.Text, a.Lang)
			plain = "" // "Allowed use: …" would only repeat the row
		}
		at := rules.Touches(r, fp)
		key := string(t) + "|" + code + "|" + r.Text + "|" + short
		if i, ok := index[key]; ok {
			row := &g.Rows[i]
			row.Count++
			if at && !row.AtModel {
				row.AtModel = true
				g.AtModel++
			}
			continue
		}
		index[key] = len(g.Rows)
		g.Rows = append(g.Rows, regRow{ID: r.ID, Code: code, Plain: plain, Short: short, Text: r.Text, Kind: kind, Reason: r.Reason, Count: 1, AtModel: at, Ask: regAskPrompt(p.ID, code, r.Text, a.Lang)})
		if at {
			g.AtModel++
		}
	}
	var out []regGroup
	for _, t := range rules.Topics {
		g := byTopic[t]
		if g == nil {
			continue
		}
		sort.SliceStable(g.Rows, func(i, j int) bool { return g.Rows[i].AtModel && !g.Rows[j].AtModel })
		n := regHead
		if g.AtModel > 0 {
			n = g.AtModel
		}
		if len(g.Rows)-n <= 2 { // "Show 1 more" isn't worth a click
			n = len(g.Rows)
		}
		g.Head, g.Rest = g.Rows[:n], g.Rows[n:]
		out = append(out, *g)
	}
	return out
}

type panelData struct {
	Tab        string
	Index      *plans.Index
	IdxErr     error
	Pin        *Pin
	Plans      []*rules.Plan
	PlanIdx    int
	Plan       *rules.Plan
	QuickSites []quickSite
	RegGroups  []regGroup
	Placed     bool // a model is placed, so rows can be marked as touching it
	ByDate     string
	B          *ingest.Building
	Place      *ingest.Placement
	FootArea   float64
	Inventory  *modelInventory
	Out        *rules.Output
	Sections   []issueSection
	FailCount  int // rows (not results) that must be fixed
	Busy       string
}

func (a *App) panelData() panelData {
	d := panelData{Tab: a.Tab, Index: a.index, IdxErr: a.idxErr, Pin: a.Pin, Plans: a.Plans, PlanIdx: a.PlanIdx,
		B: a.Building, Place: a.Placement, Out: a.Output}
	if a.index != nil && a.index.Sample {
		d.QuickSites = []quickSite{
			{ID: "valhalla", Title: a.Lang.T("Valhallavägen Infill Block"), Subtitle: a.Lang.T("Östermalm · stepped 16 m / 8.5 m height limits & 3D neighbors"), Coords: "18.08188,59.34208,Valhallavägen 201, Östermalm"},
			{ID: "hammarby", Title: a.Lang.T("Hammarby Sjöstad Waterfront"), Subtitle: a.Lang.T("Lugnets Allé · waterfront promenade & 26–49 m neighbors"), Coords: "18.10328,59.30162,Lugnets Allé, Hammarby Sjöstad"},
			{ID: "ulvsunda", Title: a.Lang.T("Ulvsunda Garden Block"), Subtitle: a.Lang.T("Bromma · tight 6.5 m height limit & 4.5 m boundary setback"), Coords: "17.95812,59.33684,Lillsjöbacken, Ulvsunda"},
		}
	}
	if p := a.plan(); p != nil {
		d.Plan = p
		d.RegGroups = a.regGroups(p)
		d.Placed = a.Building != nil && a.Placement != nil
		if p.LegallyBinding != "" && p.LegallyBinding < "2011-05-02" {
			d.ByDate = a.Lang.T("Pre-2011 plan: older height definitions (ÄPBL) apply.")
		}
	}
	if a.Building != nil {
		d.FootArea = math.Round(geo.Area(a.Building.Footprint)*10) / 10
	}
	if a.Tab == "model" {
		d.Inventory = a.modelInventory()
	}
	if a.Output != nil {
		d.Sections = a.issues()
		for _, sec := range d.Sections {
			if sec.Status == rules.Fail {
				d.FailCount = len(sec.Issues)
			}
		}
	}
	return d
}

func (a *App) elementNames() map[string]string {
	out := map[string]string{}
	if a.Building == nil {
		return out
	}
	for _, list := range [][]rules.Element{a.Building.Rooms, a.Building.Windows, a.Building.Doors} {
		for _, e := range list {
			id, _ := e["id"].(string)
			name, _ := e["name"].(string)
			out[id] = name
		}
	}
	return out
}

//go:embed templates/*.tmpl
var tmplFS embed.FS

// One template set per language; the "t" function translates a label.
var tmpls = map[i18n.Lang]*template.Template{i18n.EN: newTemplates(i18n.EN), i18n.SV: newTemplates(i18n.SV)}

func newTemplates(l i18n.Lang) *template.Template {
	return template.Must(template.New("").Funcs(template.FuncMap{
		"t":    l.T,
		"tf":   l.F,
		"lang": func() string { return string(l) },

		"num":    func(v any) string { return l.Dec(num(v)) },
		"str":    func(v any) string { s, _ := v.(string); return s },
		"isTrue": func(v any) bool { b, _ := v.(bool); return b },
		"eq2":    func(a, b string) bool { return a == b },
		"count":  func(m map[rules.Status]int, s string) int { return m[rules.Status(s)] },
		"add":    func(a, b int) int { return a + b },
		"md":     renderMarkdown,
	}).ParseFS(tmplFS, "templates/*.tmpl"))
}

// num formats a number briefly: 9.4, 12, – for missing.
func num(v any) string {
	switch x := v.(type) {
	case float64:
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", x), "0"), ".")
	case *float64:
		if x == nil {
			return ""
		}
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", *x), "0"), ".")
	case int:
		return fmt.Sprint(x)
	case nil:
		return "–"
	}
	return fmt.Sprint(v)
}

// regAskPrompt asks the AI to explain a plan regulation, quoting the
// (usually Swedish) text so the answer is about exactly that wording.
func regAskPrompt(planID, code, text string, l i18n.Lang) string {
	q := []rune(strings.Join(strings.Fields(text), " "))
	if len(q) > 1200 {
		q = append(q[:1200], '…')
	}
	quote := "“" + string(q) + "”"
	if code != "" {
		quote = code + ": " + quote
	}
	return l.F("What does this regulation in detaljplan %s mean in plain language, and how does it affect my building? %s", planID, quote)
}
