package app

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/martin/archreg/engine/ingest"
	"github.com/martin/archreg/engine/plans"
	ruleset "github.com/martin/archreg/rules"
)

func newTestApp(t *testing.T) *App {
	t.Helper()
	prevStatus := aiStatusFn
	aiStatusFn = func(string) bool { return false }
	t.Cleanup(func() { aiStatusFn = prevStatus })

	a, err := New("http://localhost/", ruleset.Boverket2026)
	if err != nil {
		t.Fatal(err)
	}
	a.store = plans.NewStore(func(name string) ([]byte, error) {
		return os.ReadFile(filepath.Join("testdata/plans", name))
	})
	reverseGeocodeFn = func(lon, lat float64) string { return "Valhallavägen 201, Stockholm" }
	return a
}

func TestFlow(t *testing.T) {
	a := newTestApp(t)
	v := a.Init()
	if !strings.Contains(v.Panel, "Pick a site") || !strings.Contains(v.Navigation, `class="rail"`) {
		t.Fatalf("start panel: %s", v.Panel)
	}

	v = a.DropPin(18.0818, 59.3420) // centre of sample plan 1
	if !strings.Contains(v.Panel, "EXEMPEL-2023/01") || !strings.Contains(v.Panel, "Valhallavägen 201") ||
		!strings.Contains(v.Panel, "Ridge height ≤ 16 m") || !strings.Contains(v.Panel, ">sample<") {
		t.Fatalf("pin panel: %s", v.Panel)
	}
	if len(v.Map.Regs["features"].([]map[string]any)) != 2 {
		t.Errorf("regulation areas: %v", v.Map.Regs)
	}

	raw, pos := ingest.Sample()
	rj, _ := json.Marshal(raw)
	v = a.LoadModel(rj, pos)
	if v.Error != "" {
		t.Fatal(v.Error)
	}
	if v.Model == nil || !v.Model.Rebuild || len(v.Map.Footprint["features"].([]map[string]any)) != 1 {
		t.Fatalf("model view %+v", v.Model)
	}
	if len(v.Map.FlyTo) != 3 {
		t.Errorf("expected LoadModel to flyTo pin, got %v", v.Map.FlyTo)
	}
	for _, tab := range []string{"model", "results", "site", "ask"} {
		v = a.Action("tab", tab, "")
		if strings.Contains(v.Panel, "Template error") {
			t.Fatalf("%s: %s", tab, v.Panel)
		}
	}
	// Issues: worst first, one row per rule. The three failing escape
	// windows are one row with a figure, not three sentences.
	v = a.Action("tab", "results", "")
	for _, want := range []string{"<strong>7</strong><span>Needs revision</span>", "Must fix", "Escape window <span class=\"muted\">×3</span>",
		"1.1 m · needs ≥ 1.5 m", "Entrance door width", "Room height <span class=\"muted\">×3</span>",
		"Child safety, low windows", "Safety glass, low windows", ">More<", "Check by hand", "Passed"} {
		if !strings.Contains(v.Panel, want) {
			t.Errorf("issues panel lacks %q", want)
		}
	}
	if n := strings.Count(v.Panel, ">Escape window"); n != 1 {
		t.Errorf("escape window rows: %d, want 1", n)
	}
	// The sample sits in the middle of plan 1.
	fails := map[string]bool{}
	for _, r := range a.Output.Results {
		if r.Status == "fail" {
			fails[r.RuleID] = true
		}
	}
	for _, id := range []string{"bfs2024-12.bathroom.turning", "bfs2024-7.escapeWindow", "bfs2024-12.elevator", "bfs2024-12.door.entrance",
		"bfs2024-9.window.childSafety", "bfs2024-9.window.safetyGlass", "bfs2024-8.ceilingHeight"} {
		if !fails[id] {
			t.Errorf("expected %s to fail; fails: %v", id, fails)
		}
	}

	// Moving onto the prickmark strip (north edge of plan 1 along Valhallavägen) fails dp.prickmark.
	v = a.MoveModel(18.0819, 59.34255)
	found := false
	for _, r := range a.Output.Results {
		if r.RuleID == "dp.prickmark" && r.Status != "pass" {
			found = true
		}
	}
	if !found {
		t.Error("prickmark not flagged after moving onto it")
	}

	// Select a result → focus 3D and highlight.
	for i, r := range a.Output.Results {
		if r.RuleID == "bfs2024-7.escapeWindow" {
			v = a.Action("select", itoa(i), "")
			if v.Focus != "3d" || len(v.Model.Highlight) != 3 { // all three windows
				t.Errorf("select: focus %q highlight %v", v.Focus, v.Model.Highlight)
			}
		}
	}

	// Chat.
	v = a.Action("ask", "what does e1 mean?", "")
	if !strings.Contains(v.Chat, "1200") {
		t.Errorf("chat e1: %s", v.Chat)
	}
	v = a.Action("ask", "why does the window fail?", "")
	if !strings.Contains(strings.ToLower(v.Chat), "escape window") {
		t.Errorf("chat why: %s", v.Chat)
	}

	// Project info changes results.
	a.Action("bikeParking", "40", "")
	a.Action("apartments", "12", "")
	for _, r := range a.Output.Results {
		if r.RuleID == "bfs2026-4.bikeParking" && r.Status != "pass" {
			t.Errorf("bike parking 40/12 should pass: %+v", r)
		}
	}
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func TestPlacementOnMap(t *testing.T) {
	a := newTestApp(t)
	a.Init()
	a.DropPin(18.0818, 59.3420) // centre of EXEMPEL-2023/01
	raw, pos := ingest.Sample()
	rj, _ := json.Marshal(raw)
	v := a.LoadModel(rj, pos)

	// The 3D map gets the plan's height limit and where the model stands.
	env := v.Map.Envelope["features"].([]map[string]any)
	if len(env) != 1 || env[0]["properties"].(map[string]any)["height"] != 16.0 {
		t.Fatalf("envelope: %v", env)
	}
	p := v.Map.Place
	if p == nil || p.Scale != 1 || p.Radius < 13 || p.Radius > 14 {
		t.Fatalf("place: %+v", p)
	}
	if d := math.Hypot(p.Origin[0]-18.0818, p.Origin[1]-59.3420); d > 1e-6 {
		t.Errorf("model not centred on the pin: %v", p.Origin)
	}
	state := func(v *View) string {
		footprint := v.Map.Footprint["features"].([]map[string]any)[0]
		s := footprint["properties"].(map[string]any)["state"].(string)
		if v.Map.PlacementStatus == nil || v.Map.PlacementStatus.State != s {
			t.Fatalf("placement status disagrees with footprint: %v, %q", v.Map.PlacementStatus, s)
		}
		return s
	}
	if s := state(v); s != "ok" {
		t.Errorf("clear site: state %q", s)
	}
	// Onto the prickmark strip along the Valhallavägen north edge.
	v = a.MoveModel(18.0819, 59.34255)
	if s := state(v); s != "conflict" {
		t.Errorf("on prickmark: state %q", s)
	}
	v = a.MoveModel(18.084, 59.3420)
	if s := state(v); s != "conflict" || a.plan().ID != "EXEMPEL-2023/01" {
		t.Errorf("outside selected plan: state %q, plan %v", s, a.plan())
	}
	if s := state(a.MoveModel(18.0818, 59.3420)); s != "ok" {
		t.Errorf("back inside the selected plan: state %q", s)
	}
}

func TestUploadBeforeChoosingSite(t *testing.T) {
	a := newTestApp(t)
	a.Init()
	raw, positions := ingest.Sample()
	rawJSON, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	v := a.LoadModel(rawJSON, positions)
	if v.Tab != "model" || v.Map.Place != nil || v.Report == nil || !strings.Contains(v.Panel, "Pick a site on the map to place it.") {
		t.Fatal("unplaced upload should keep the model controls available")
	}
	v = a.DropPin(18.0941, 59.3460)
	plan := a.plan()
	if v.Tab != "model" || v.Map.Place == nil || !v.Map.SiteSelected || len(v.Map.FlyTo) != 0 ||
		v.Map.PlacementStatus == nil || v.Map.PlacementStatus.State != "unsure" || plan == nil || !plan.PDFOnly {
		t.Fatalf("PDF-only site should stay on Model with inconclusive placement: %v", v.Map.PlacementStatus)
	}
}

func TestMoveToNewSite(t *testing.T) {
	a := newTestApp(t)
	a.Init()
	a.DropPin(18.0818, 59.3420)
	raw, pos := ingest.Sample()
	rj, _ := json.Marshal(raw)
	a.LoadModel(rj, pos)
	a.Action("rotate", "30", "")
	e0, n0 := a.Placement.E, a.Placement.N

	// A click on the same site (here 25 m east) leaves the building alone.
	a.DropPin(18.0818+25/60000.0, 59.3420)
	if a.Placement.E != e0 || a.Placement.N != n0 {
		t.Fatal("building moved on a nearby click")
	}
	// A pin on another site (Södermalm) takes the building along, rotation kept.
	a.DropPin(18.0587, 59.3180)
	if math.Hypot(a.Placement.E-a.Pin.E, a.Placement.N-a.Pin.N) > 0.01 || a.Placement.RotationDeg != 30 {
		t.Fatalf("building didn't follow: %+v vs pin %+v", a.Placement, a.Pin)
	}
	// Reset: back on the pin, unrotated, and re-centres the map on the pin.
	a.MoveModel(18.0590, 59.3175)
	v := a.Action("reset-placement", "", "")
	if math.Hypot(a.Placement.E-a.Pin.E, a.Placement.N-a.Pin.N) > 0.01 || a.Placement.RotationDeg != 0 {
		t.Fatalf("reset: %+v", a.Placement)
	}
	if len(v.Map.FlyTo) != 3 || math.Hypot(v.Map.FlyTo[0]-a.Pin.Lon, v.Map.FlyTo[1]-a.Pin.Lat) > 1e-6 {
		t.Fatalf("reset flyTo: %v vs pin %+v", v.Map.FlyTo, a.Pin)
	}
}

func TestSwedish(t *testing.T) {
	a := newTestApp(t)
	a.Init()
	a.Action("lang", "sv", "")
	a.DropPin(18.0818, 59.3420)
	raw, pos := ingest.Sample()
	rj, _ := json.Marshal(raw)
	a.LoadModel(rj, pos)

	v := a.Action("tab", "results", "")
	for _, want := range []string{"<strong>7</strong><span>Behöver åtgärdas</span>", "Måste åtgärdas", "Utrymningsfönster", "krav ≥ 1,5 m", "Vändzon i badrum", "Rumshöjd", "Kontrollera för hand", "Godkänt", "BFS 2024:12", ">Mer<"} {
		if !strings.Contains(v.Panel, want) {
			t.Errorf("issues lack %q", want)
		}
	}
	for _, en := range []string{"Must fix", "needs ≥", "Check by hand", "Escape window", "Passed", "to fix"} {
		if strings.Contains(v.Panel, en) {
			t.Errorf("issues still say %q", en)
		}
	}
	// Open a row: the explanation is Swedish too.
	for i, r := range a.Output.Results {
		if r.RuleID == "bfs2024-7.escapeWindow" {
			v = a.Action("select", itoa(i), "")
			break
		}
	}
	if !strings.Contains(v.Panel, "Fönster sovrum (utrymning): bredd plus höjd") || !strings.Contains(v.Panel, "säkert under 1,5 m") {
		t.Errorf("explanation not Swedish:\n%s", v.Panel)
	}
	v = a.Action("tab", "site", "")
	if !strings.Contains(v.Panel, "Nockhöjd ≤ 16 m") || !strings.Contains(v.Panel, "Ej byggnad (prickmark)") || !strings.Contains(v.Navigation, ">Plats<") {
		t.Errorf("site panel not Swedish:\n%s", v.Panel)
	}
	v = a.Action("tab", "model", "")
	if !strings.Contains(v.Panel, "Modellinnehåll") || !strings.Contains(v.Panel, "Uppskattad höjd") || !strings.Contains(v.Panel, "sovrum") {
		t.Errorf("model panel not Swedish")
	}
	v = a.Action("ask", "vad betyder e1?", "")
	if !strings.Contains(v.Chat, "e1 i plan") || !strings.Contains(v.Chat, "Största byggnadsarea") {
		t.Errorf("chat: %s", v.Chat)
	}
	// And back.
	v = a.Action("lang", "en", "")
	if !strings.Contains(v.Panel, "Model inventory") || v.Lang != "en" {
		t.Error("switching back to English")
	}
}

func TestAskGeminiAndFallback(t *testing.T) {
	var statusCode int
	var gotPayload aiAskPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ai/status":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"enabled":true}`))
		case "/api/ask":
			if statusCode != 0 && statusCode != http.StatusOK {
				w.WriteHeader(statusCode)
				return
			}
			if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
				t.Fatalf("decode payload: %v", err)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"answer":"Window W-04 fails BFS 2024:7 2 kap. 26 § because width + height is 1.1 m."}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prevStatus := aiStatusFn
	aiStatusFn = fetchAIStatus
	t.Cleanup(func() { aiStatusFn = prevStatus })

	a, err := New(srv.URL+"/", ruleset.Boverket2026)
	if err != nil {
		t.Fatal(err)
	}
	a.store = plans.NewStore(func(name string) ([]byte, error) {
		return os.ReadFile(filepath.Join("testdata/plans", name))
	})
	reverseGeocodeFn = func(lon, lat float64) string { return "Valhallavägen 201, Stockholm" }

	a.Init()
	if !a.aiEnabled {
		t.Fatal("expected Init to detect AI enabled")
	}
	a.DropPin(18.0818, 59.3420)
	raw, pos := ingest.Sample()
	rj, _ := json.Marshal(raw)
	a.LoadModel(rj, pos)

	statusCode = http.StatusOK
	v := a.Action("ask", "Why does my window fail?", "")
	if !strings.Contains(v.Chat, "BFS 2024:7 2 kap. 26 §") || !strings.Contains(v.Chat, "ai-tag") {
		t.Fatalf("expected Gemini AI answer and badge, got: %s", v.Chat)
	}
	if gotPayload.Context == nil || gotPayload.Context.Plan == nil || gotPayload.Context.Plan.ID != "EXEMPEL-2023/01" {
		t.Fatalf("expected plan context sent to AI, got %+v", gotPayload.Context)
	}
	if gotPayload.Context.Results == nil || len(gotPayload.Context.Results.Issues) == 0 {
		t.Fatalf("expected failing issues in AI context")
	}
	if gotPayload.Context.Results.Summary["fail"] != a.panelData().FailCount {
		t.Fatalf("AI summary fail count (%d) != panel FailCount (%d)", gotPayload.Context.Results.Summary["fail"], a.panelData().FailCount)
	}

	// Rate limit (429) surfaces friendly limit message.
	statusCode = http.StatusTooManyRequests
	v = a.Action("ask", "Another question", "")
	if !strings.Contains(v.Chat, "Too many AI requests") {
		t.Fatalf("expected rate limit message, got: %s", v.Chat)
	}

	// Server error (503) falls back to deterministic rule-based answer.
	statusCode = http.StatusServiceUnavailable
	v = a.Action("ask", "what does e1 mean?", "")
	if !strings.Contains(v.Chat, "1200") {
		t.Fatalf("expected rule-based fallback on 503, got: %s", v.Chat)
	}
}

func TestRenderMarkdownAndPrepareFinish(t *testing.T) {
	htmlOut := string(renderMarkdown("### Heading\n\n- **Bold** item with `W-04`\n- <script>alert(1)</script>\n\n1. First step\n\n> Quoted rule"))
	for _, want := range []string{"<h4>Heading</h4>", "<ul><li><strong>Bold</strong> item with <code>W-04</code></li>", "&lt;script&gt;alert(1)&lt;/script&gt;", "<ol><li>First step</li></ol>", "<blockquote>Quoted rule</blockquote>"} {
		if !strings.Contains(htmlOut, want) {
			t.Fatalf("markdown missing %q in:\n%s", want, htmlOut)
		}
	}
	if strings.Contains(htmlOut, "<script>") {
		t.Fatalf("raw script tag leaked: %s", htmlOut)
	}

	a := newTestApp(t)
	a.Init()
	a.aiEnabled = true
	prep := a.PrepareAsk("Why does W-04 fail?")
	if prep.Fallback || prep.Payload == nil || prep.Payload.Question != "Why does W-04 fail?" {
		t.Fatalf("unexpected prep: %+v", prep)
	}
	v := a.FinishAsk("Why does W-04 fail?", "**W-04** fails.", true, false)
	if !strings.Contains(v.Chat, "<strong>W-04</strong> fails.") || !strings.Contains(v.Chat, "ai-tag") {
		t.Fatalf("unexpected finished chat HTML: %s", v.Chat)
	}
}

func TestPropertyAreaReviewAndUseTranslation(t *testing.T) {
	a := newTestApp(t)
	a.Init()
	// Plan 2 (EXEMPEL-1985/07) has BK "Bostäder och kontor" and 40 % property area limit.
	v := a.DropPin(18.0806, 59.3378)
	if !strings.Contains(v.Panel, "Residential and offices") {
		t.Fatalf("expected translated land use in EN mode, got:\n%s", v.Panel)
	}

	raw, pos := ingest.Sample()
	rj, _ := json.Marshal(raw)
	a.LoadModel(rj, pos)
	v = a.Action("tab", "model", "")
	if strings.Contains(v.Panel, "Project details") || !strings.Contains(v.Panel, "Model inventory") {
		t.Fatal("model should show the inventory")
	}

	v = selectCheck(t, a, "dp.byggnadsarea")
	if !strings.Contains(v.Panel, `data-check-input="propertyArea:"`) || strings.Contains(v.Panel, `data-check-input="apartments:"`) {
		t.Fatal("property-area finding should only expose the applicable site input")
	}

	// Entering propertyArea 600 m² makes ~310 / 600 = 51.66% > 40% (approx manual check).
	v = a.Action("correct-input", "600", "propertyArea:")
	if !strings.Contains(v.Panel, "51.66 % · max 40 %") {
		t.Fatalf("expected 51.66%% vs 40%% result after entering propertyArea, got:\n%s", v.Panel)
	}
	// Entering propertyArea 1000 m² makes ~31% <= 40% pass.
	v = a.Action("correct-input", "1000", "propertyArea:")
	if !strings.Contains(v.Panel, "31 % · max 40 %") {
		t.Fatalf("expected 31%% vs 40%% result after entering propertyArea 1000, got:\n%s", v.Panel)
	}
	a.MoveModel(18.0807, 59.3378)
	if a.Project.PropertyArea == nil || *a.Project.PropertyArea != 1000 {
		t.Fatal("moving the model should keep the selected site's facts")
	}
	a.DropPin(18.0818, 59.3420)
	if a.Project.PropertyArea != nil {
		t.Fatal("a different selected site should clear its predecessor's property area")
	}
}

func selectCheck(t *testing.T, a *App, id string) *View {
	t.Helper()
	a.Action("tab", "results", "")
	for i, r := range a.Output.Results {
		if r.RuleID == id {
			return a.Action("select", itoa(i), "")
		}
	}
	t.Fatalf("check %s not found", id)
	return nil
}

func TestTabScopedHighlightsAndCuratedGuide(t *testing.T) {
	a := newTestApp(t)
	a.Init()
	a.DropPin(18.0818, 59.3420)
	raw, pos := ingest.Sample()
	rj, _ := json.Marshal(raw)
	a.LoadModel(rj, pos)

	// Selecting an issue on Regulation checks highlights its 3D elements.
	v := selectCheck(t, a, "bfs2024-7.escapeWindow")
	if v.Model == nil || len(v.Model.Highlight) != 3 {
		t.Fatalf("expected 3 highlighted escape windows on results tab, got %+v", v.Model)
	}
	// Switching back to Model or Site clears highlights so the original solid render shows.
	v = a.Action("tab", "model", "")
	if v.Model == nil || len(v.Model.Highlight) != 0 {
		t.Fatalf("expected highlights cleared on model tab, got %+v", v.Model)
	}
	v = a.Action("tab", "site", "")
	if v.Model == nil || len(v.Model.Highlight) != 0 {
		t.Fatalf("expected highlights cleared on site tab, got %+v", v.Model)
	}
	// Returning to Regulation checks restores the active check highlight cleanly.
	v = a.Action("tab", "results", "")
	if v.Model == nil || len(v.Model.Highlight) != 3 {
		t.Fatalf("expected highlights restored on results tab, got %+v", v.Model)
	}

	// Curated "More" guidance produces an instant verified response with follow-ups.
	prep := a.PrepareAsk(`Why does "Escape window" (W13, W23, W33 (bfs2024-7.escapeWindow)) fail and how can I fix it?`)
	if !prep.Fallback || !strings.Contains(prep.View.Chat, "guide-source") || !strings.Contains(prep.View.Chat, "followup-chip") {
		t.Fatalf("expected curated verified guide response, got fallback=%v chat=%s", prep.Fallback, prep.View.Chat)
	}

	// Grounded AI context includes verbatim lawText and Pass checks.
	a.mu.Lock()
	ctx := a.buildAIContext()
	a.mu.Unlock()
	hasPass, hasLawText := false, false
	for _, is := range ctx.Results.Issues {
		if is.Status == "pass" {
			hasPass = true
		}
		if is.LawText != "" {
			hasLawText = true
		}
	}
	if !hasPass || !hasLawText {
		t.Fatalf("expected AI context to include passed checks (%v) and verbatim lawText (%v)", hasPass, hasLawText)
	}
}
