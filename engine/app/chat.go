package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strings"

	"github.com/martin/archreg/engine/geo"
	"github.com/martin/archreg/engine/rules"
)

// Replaceable in tests.
var (
	aiStatusFn = fetchAIStatus
	askAIFn    = postAskAI
)

type aiTurn struct {
	From string `json:"from"`
	Text string `json:"text"`
}

type aiAskPayload struct {
	Question string     `json:"question"`
	Lang     string     `json:"lang"`
	History  []aiTurn   `json:"history,omitempty"`
	Context  *aiContext `json:"context,omitempty"`
}

type aiContext struct {
	Lang     string      `json:"lang"`
	Site     *aiSite     `json:"site,omitempty"`
	Plan     *aiPlan     `json:"plan,omitempty"`
	Building *aiBuilding `json:"building,omitempty"`
	Results  *aiResults  `json:"results,omitempty"`
}

type aiSite struct {
	Address string  `json:"address"`
	SwerefE float64 `json:"swerefE"`
	SwerefN float64 `json:"swerefN"`
}

type aiPlan struct {
	ID               string   `json:"id"`
	Summary          string   `json:"summary,omitempty"`
	LegallyBinding   string   `json:"legallyBinding,omitempty"`
	PDFOnly          bool     `json:"pdfOnly,omitempty"`
	Regulations      []aiReg  `json:"regulations,omitempty"`
	ContextBuildings []string `json:"contextBuildings,omitempty"`
}

type aiReg struct {
	Label  string `json:"label,omitempty"`
	Text   string `json:"text,omitempty"`
	Plain  string `json:"plain,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type aiBuilding struct {
	FileName      string          `json:"fileName,omitempty"`
	Storeys       int             `json:"storeys"`
	RidgeHeight   float64         `json:"ridgeHeight"`
	FootprintArea float64         `json:"footprintAreaM2"`
	Placed        bool            `json:"placed"`
	RotationDeg   float64         `json:"rotationDeg,omitempty"`
	Project       Project         `json:"project"`
	RoomCount     int             `json:"roomCount"`
	WindowCount   int             `json:"windowCount"`
	DoorCount     int             `json:"doorCount"`
	Rooms         []rules.Element `json:"rooms,omitempty"`
	Windows       []rules.Element `json:"windows,omitempty"`
	Doors         []rules.Element `json:"doors,omitempty"`
}

type aiResults struct {
	Summary       map[rules.Status]int `json:"summary"`
	SelectedIssue string               `json:"selectedIssue,omitempty"`
	Issues        []aiIssue            `json:"issues,omitempty"`
}

type aiIssue struct {
	RuleID    string   `json:"ruleId"`
	Group     string   `json:"group"`
	Status    string   `json:"status"`
	Title     string   `json:"title"`
	Count     int      `json:"count,omitempty"`
	Metric    string   `json:"metric,omitempty"`
	Message   string   `json:"message"`
	Elements  []string `json:"elements,omitempty"`
	Source    string   `json:"source,omitempty"`
	SourceURL string   `json:"sourceUrl,omitempty"`
	LawText   string   `json:"lawText,omitempty"`
}

func fetchAIStatus(u string) bool {
	b, err := httpGet(u)
	if err != nil {
		return false
	}
	var s struct {
		Enabled bool `json:"enabled"`
	}
	return json.Unmarshal(b, &s) == nil && s.Enabled
}

func postAskAI(u string, payload aiAskPayload) (string, error) {
	reqBody, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	b, err := httpPost(u, "application/json", reqBody)
	if err != nil {
		return "", err
	}
	var resp struct {
		Answer string `json:"answer"`
	}
	if err := json.Unmarshal(b, &resp); err != nil {
		return "", err
	}
	ans := strings.TrimSpace(resp.Answer)
	if ans == "" {
		return "", errors.New("empty AI response")
	}
	return ans, nil
}

type AskPrep struct {
	Fallback bool          `json:"fallback"`
	Payload  *aiAskPayload `json:"payload,omitempty"`
	View     *View         `json:"view"`
}

// PrepareAsk records the user's question and either returns an immediate
// verified curated guide / rule-based View or a payload for live AI streaming.
func (a *App) PrepareAsk(q string) *AskPrep {
	q = strings.TrimSpace(q)
	a.mu.Lock()
	defer a.mu.Unlock()
	if q == "" {
		return &AskPrep{Fallback: true, View: a.view()}
	}
	// Pre-verified curated guidance handles "More" buttons, guide chips, and
	// curated follow-ups deterministically with zero hallucination.
	if msg, ok := a.curatedGuide(q); ok {
		a.Chat = append(a.Chat, ChatMsg{From: "user", Text: q})
		a.Chat = append(a.Chat, msg)
		return &AskPrep{Fallback: true, View: a.view()}
	}
	if !a.aiEnabled {
		a.Chat = append(a.Chat, ChatMsg{From: "user", Text: q})
		a.Chat = append(a.Chat, ChatMsg{From: "app", Text: a.answer(q)})
		return &AskPrep{Fallback: true, View: a.view()}
	}
	history := a.recentChatHistory()
	payload := &aiAskPayload{
		Question: q,
		Lang:     string(a.Lang),
		History:  history,
		Context:  a.buildAIContext(),
	}
	a.Chat = append(a.Chat, ChatMsg{From: "user", Text: q})
	return &AskPrep{Fallback: false, Payload: payload, View: a.view()}
}

// FinishAsk records the completed AI answer (or falls back to the offline
// responder if ans is empty) and returns the updated View.
func (a *App) FinishAsk(q, ans string, isAI, rateLimited bool) *View {
	q = strings.TrimSpace(q)
	ans = strings.TrimSpace(ans)
	a.mu.Lock()
	defer a.mu.Unlock()
	if ans == "" {
		isAI = false
		if rateLimited {
			ans = a.Lang.T("Too many AI requests right now; wait a moment and try again.")
		} else {
			ans = a.answer(q)
		}
	}
	a.Chat = append(a.Chat, ChatMsg{From: "app", Text: ans, AI: isAI})
	return a.view()
}

func (a *App) recentChatHistory() []aiTurn {
	history := make([]aiTurn, 0, len(a.Chat))
	start := 0
	if len(a.Chat) > 8 {
		start = len(a.Chat) - 8
	}
	for _, m := range a.Chat[start:] {
		history = append(history, aiTurn{From: m.From, Text: m.Text})
	}
	return history
}

// Ask answers a user question via the server-side Gemini endpoint when enabled,
// falling back cleanly to the offline rule-based responder when disabled or unreachable.
func (a *App) Ask(q string) *View {
	q = strings.TrimSpace(q)
	if q == "" {
		a.mu.Lock()
		v := a.view()
		a.mu.Unlock()
		return v
	}

	a.mu.Lock()
	var payload *aiAskPayload
	if a.aiEnabled {
		payload = &aiAskPayload{
			Question: q,
			Lang:     string(a.Lang),
			History:  a.recentChatHistory(),
			Context:  a.buildAIContext(),
		}
	}
	a.Chat = append(a.Chat, ChatMsg{From: "user", Text: q})
	askURL := a.apiURL("api/ask")
	lang := a.Lang
	a.mu.Unlock()

	var (
		reply string
		isAI  bool
	)
	if payload != nil {
		ans, err := askAIFn(askURL, *payload)
		if err == nil && ans != "" {
			reply = ans
			isAI = true
		} else {
			var se httpStatusError
			if errors.As(err, &se) && se.Status == http.StatusTooManyRequests {
				reply = lang.T("Too many AI requests right now; wait a moment and try again.")
			}
		}
	}

	a.mu.Lock()
	if reply == "" {
		reply = a.answer(q)
	}
	a.Chat = append(a.Chat, ChatMsg{From: "app", Text: reply, AI: isAI})
	v := a.view()
	a.mu.Unlock()
	return v
}

// buildAIContext gathers a bounded snapshot of the current site, plan, building,
// and check output for the AI prompt. Caller holds a.mu.
func (a *App) buildAIContext() *aiContext {
	ctx := &aiContext{Lang: string(a.Lang)}
	if a.Pin != nil {
		ctx.Site = &aiSite{
			Address: a.Pin.Address,
			SwerefE: math.Round(a.Pin.E*10) / 10,
			SwerefN: math.Round(a.Pin.N*10) / 10,
		}
	}
	if p := a.plan(); p != nil {
		ap := &aiPlan{
			ID:             p.ID,
			Summary:        p.Summary,
			LegallyBinding: p.LegallyBinding,
			PDFOnly:        p.PDFOnly,
		}
		for i, r := range p.Regulations {
			if i >= 40 {
				break
			}
			_, plain := rules.Describe(r, a.Lang)
			ap.Regulations = append(ap.Regulations, aiReg{
				Label:  r.Label,
				Text:   r.Text,
				Plain:  plain,
				Reason: r.Reason,
			})
		}
		for _, cb := range p.ContextBuildings {
			ap.ContextBuildings = append(ap.ContextBuildings, fmt.Sprintf("%s (%.0f m, %s)", cb.Name, cb.Height, cb.Role))
		}
		ctx.Plan = ap
	}
	if a.Building != nil {
		ab := &aiBuilding{
			FileName:      a.Building.FileName,
			Storeys:       a.Building.Storeys,
			RidgeHeight:   math.Round(a.Building.RidgeHeight*100) / 100,
			FootprintArea: math.Round(geo.Area(a.Building.Footprint)*10) / 10,
			Placed:        a.Placement != nil,
			Project:       a.effectiveProject(),
			RoomCount:     len(a.Building.Rooms),
			WindowCount:   len(a.Building.Windows),
			DoorCount:     len(a.Building.Doors),
			Rooms:         capElements(a.effectiveParts(a.Building.Rooms), 25),
			Windows:       capElements(a.effectiveParts(a.Building.Windows), 25),
			Doors:         capElements(a.effectiveParts(a.Building.Doors), 25),
		}
		if a.Placement != nil {
			ab.RotationDeg = a.Placement.RotationDeg
		}
		ctx.Building = ab
	}
	if a.Output != nil {
		sections := a.issues()
		summary := map[rules.Status]int{
			rules.Pass:    0,
			rules.Fail:    0,
			rules.Manual:  0,
			rules.Missing: 0,
		}
		ar := &aiResults{Summary: summary}
		if sel := a.selectedResult(); sel != nil {
			ar.SelectedIssue = sel.RuleID
		}
		for _, sec := range sections {
			summary[sec.Status] = len(sec.Issues)
			for _, is := range sec.Issues {
				if len(ar.Issues) >= 60 {
					break
				}
				msg := ""
				if len(is.Members) > 0 {
					msg = is.Members[0].Message
				}
				ar.Issues = append(ar.Issues, aiIssue{
					RuleID:    is.R.RuleID,
					Group:     string(is.R.Group),
					Status:    string(is.Status),
					Title:     is.Title,
					Count:     is.Count,
					Metric:    is.Metric,
					Message:   msg,
					Elements:  issueElements(is.results),
					Source:    strings.TrimSpace(is.R.Source.Title + sect(is.R.Source.Section)),
					SourceURL: is.R.Source.URL,
					LawText:   is.R.Text,
				})
			}
		}
		ctx.Results = ar
	}
	return ctx
}

func capElements(els []rules.Element, max int) []rules.Element {
	if len(els) <= max {
		return els
	}
	return els[:max]
}

// Rule-based answers (README option 1): explain checks and plan regulations
// from the data the app already has. No language model, works offline.

var glossary = []struct {
	re  *regexp.Regexp
	ans string
}{
	{regexp.MustCompile(`(?i)prick`), "Prickmark (dotted land on the plan map) is land that may not be built on. Small things like fences may still be allowed, but no buildings."},
	{regexp.MustCompile(`(?i)kors`), "Korsmark (cross-hatched land) may only have komplementbyggnader: sheds, garages, carports and similar — not the main building."},
	{regexp.MustCompile(`(?i)nock`), "Nockhöjd (ridge height) is the height from the average ground level around the building to the top of the roof ridge. Chimneys and similar don't count."},
	{regexp.MustCompile(`(?i)totalh`), "Totalhöjd (total height) is the height to the building's highest point, including everything on the roof."},
	{regexp.MustCompile(`(?i)byggnadsh`), "Byggnadshöjd is measured to where the facade meets the roof plane. Its exact definition depends on when the plan was adopted: plans from before 2 May 2011 use the older ÄPBL definition."},
	{regexp.MustCompile(`(?i)\bbya\b|byggnadsarea`), "Byggnadsarea (BYA) is the area the building covers on the ground, including overhanging parts more than a certain size. The app uses the footprint of the model."},
	{regexp.MustCompile(`(?i)\bbta\b|bruttoarea`), "Bruttoarea (BTA) is the total floor area of all storeys measured to the outside of the walls."},
	{regexp.MustCompile(`(?i)laga kraft`), "Laga kraft means the plan is legally binding: it can no longer be appealed."},
	{regexp.MustCompile(`(?i)detaljplan`), "A detaljplan is the municipality's legally binding plan for an area: what may be built, where, how high and for what use."},
	{regexp.MustCompile(`(?i)utrymning|escape`), "An escape window (fönster för utrymning, BFS 2024:7 2 kap. 26 §) must have a free opening at least 0.50 m wide and 0.60 m high, width + height at least 1.50 m, and its lower edge at most 1.20 m above the floor. Review the window classification in the escape-window check."},
	{regexp.MustCompile(`(?i)dagsljus|daylight`), "Dwellings need a daylight factor of at least 1.0 % for at least half the area of rooms where people stay more than briefly (BFS 2024:8 4 kap. 1 §). That needs a daylight calculation."},
	{regexp.MustCompile(`(?i)rumshöjd|ceiling|takhöjd`), "The new rules (BFS 2024:8 5 kap. 1 §) don't give a number for room height: it must be 'sufficient'. The app compares with the old BBR value of 2.40 m as a reference only."},
	{regexp.MustCompile(`(?i)hiss|elevator|lift`), "BFS 2024:12 2 kap. 2 §: if a communication space has a level difference of more than 1 m there must be a lift. Buildings with more than ten storeys need more than one."},
	{regexp.MustCompile(`(?i)cykel|bike|bicycle`), "Since 1 July 2026 (BFS 2026:4), an apartment building needs at least two bicycle parking spaces per apartment. Open the bicycle parking result and choose Review inputs to enter the counts."},
	{regexp.MustCompile(`(?i)ladd|charg`), "BFS 2026:4: apartment buildings with more than 3 car parking spaces need at least one charging point plus cabling for half the spaces; non-residential buildings with more than 5 need one charging point per five spaces."},
	{regexp.MustCompile(`(?i)energi|energy`), "Energy rules are in BFS 2026:9 (from 1 October 2026, replacing BBR chapter 9). They need an energy calculation, so the app marks them as 'check manually'."},
}

func (a *App) answer(q string) string {
	ql := strings.ToLower(q)

	// "What does e1 mean?" — look for a plan regulation label.
	if p := a.plan(); p != nil {
		for _, r := range p.Regulations {
			if r.Label != "" && regexp.MustCompile(`(?i)(^|\W)`+regexp.QuoteMeta(r.Label)+`($|\W)`).MatchString(q) {
				_, plain := rules.Describe(r, a.Lang)
				return a.Lang.F("%s in plan %s: “%s”. %s", r.Label, p.ID, r.Text, plain)
			}
		}
	}

	why := strings.Contains(ql, "why") || strings.Contains(ql, "varför") || strings.Contains(ql, "fail") || strings.Contains(ql, "wrong") || strings.Contains(ql, "fel") || strings.Contains(ql, "underkän") || strings.Contains(ql, "missing") || strings.Contains(ql, "saknas") || strings.Contains(ql, "check by hand") || strings.Contains(ql, "kontrollera") || strings.Contains(ql, "fix") || strings.Contains(ql, "åtgärda")
	if why && a.Output != nil {
		sections := a.issues()
		// Look for a result matching a rule ID, element ID, or word from the question.
		var hits []rules.Result
		seen := map[string]bool{} // one answer per Issues row, not per window
		for _, r := range a.Output.Results {
			if seen[issueKey(r)] {
				continue
			}
			if r.RuleID != "" && strings.Contains(ql, strings.ToLower(r.RuleID)) {
				hits = append(hits, r)
				seen[issueKey(r)] = true
				continue
			}
			elemHit := false
			for _, id := range r.Elements {
				if id != "" && id != "building" && id != "footprint" && regexp.MustCompile(`(?i)(^|\W)`+regexp.QuoteMeta(id)+`($|\W)`).MatchString(q) {
					elemHit = true
					break
				}
			}
			if elemHit {
				hits = append(hits, r)
				seen[issueKey(r)] = true
				continue
			}
			if r.Status != rules.Fail && r.Status != rules.Missing {
				continue
			}
			text := strings.ToLower(r.Title + " " + r.Short + " " + r.Message)
			for _, w := range strings.Fields(ql) {
				w = strings.Trim(w, "?.,!\"()")
				if len(w) >= 4 && !stopWords[w] && strings.Contains(text, strings.TrimSuffix(w, "s")) {
					hits = append(hits, r)
					seen[issueKey(r)] = true
					break
				}
			}
		}
		if len(hits) == 0 {
			if r := a.selectedResult(); r != nil {
				hits = []rules.Result{*r}
			}
		}
		if len(hits) > 0 {
			var b strings.Builder
			for i, r := range hits {
				if i == 3 {
					b.WriteString(" " + a.Lang.F("…and %d more.", len(hits)-3))
					break
				}
				if i > 0 {
					b.WriteString(" ")
				}
				name := r.Short
				if name == "" {
					name = r.Title
				}
				fmt.Fprintf(&b, "%s: %s", name, r.Message)
				fmt.Fprintf(&b, " [%s%s]", r.Source.Title, sect(r.Source.Section))
			}
			return b.String()
		}
		fails := 0
		for _, sec := range sections {
			if sec.Status == rules.Fail {
				fails = len(sec.Issues)
				break
			}
		}
		if fails == 0 {
			return a.Lang.T("Nothing fails. Some things still need checking by hand: see Issues.")
		}
		return a.Lang.F("%d things fail: see Issues, or ask about one, e.g. “why does the window fail?”.", fails)
	}

	for _, g := range glossary {
		if g.re.MatchString(q) {
			return a.Lang.T(g.ans)
		}
	}

	if strings.Contains(ql, "height") || strings.Contains(ql, "höjd") || strings.Contains(ql, "how high") || strings.Contains(ql, "hur hög") {
		if p := a.plan(); p != nil {
			var hs []string
			for _, r := range p.Regulations {
				if k, plain := rules.Describe(r, a.Lang); strings.HasSuffix(k, "hojd") {
					hs = append(hs, plain)
				}
			}
			if len(hs) > 0 {
				return a.Lang.F("In plan %s: %s", p.ID, strings.Join(hs, " "))
			}
			return a.Lang.F("Plan %s has no height limit I can read. Check the plan document.", p.ID)
		}
		return a.Lang.T("Pick a site first so I know which plan applies.")
	}

	if strings.Contains(ql, "pass") || strings.Contains(ql, "klarar") || strings.Contains(ql, "ok") || strings.Contains(ql, "summary") || strings.Contains(ql, "sammanfatt") {
		if a.Output == nil {
			return a.Lang.T("Import a model first, then I can tell you how it does.")
		}
		counts := map[rules.Status]int{}
		for _, sec := range a.issues() {
			counts[sec.Status] = len(sec.Issues)
		}
		return a.Lang.F("%d fail, %d need checking by hand, %d lack data, %d pass. The app never shows a pass it can't back up.", counts[rules.Fail], counts[rules.Manual], counts[rules.Missing], counts[rules.Pass])
	}

	return a.Lang.T("I can explain plan regulations (“what does e1 mean?”, “what is prickmark?”), why something fails (“why does the bathroom fail?”), height limits, and the main building rules (escape windows, daylight, lifts, bike parking). I'm rule-based, not an AI, so I only know what's in the app.")
}

// stopWords are question words that say nothing about which check is meant.
var stopWords = map[string]bool{"does": true, "fail": true, "fails": true, "failing": true, "varför": true, "inte": true, "klarar": true, "underkänd": true, "mitt": true, "min": true, "mina": true, "the": true, "my": true}

func sect(s string) string {
	if s == "" {
		return ""
	}
	return " " + s
}
