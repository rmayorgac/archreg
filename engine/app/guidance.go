package app

import (
	"fmt"
	"strings"

	"github.com/martin/archreg/engine/i18n"
	"github.com/martin/archreg/engine/rules"
)

// curatedGuide builds a pre-verified, zero-hallucination structured explanation
// for "More" clicks, site-guide chips, and curated follow-up questions.
// Caller holds a.mu.
func (a *App) curatedGuide(q string) (ChatMsg, bool) {
	ql := strings.ToLower(strings.TrimSpace(q))
	sv := a.Lang == i18n.SV

	// 1. Curated follow-up Q&As (accurate Swedish BFS 2024–2026 & PBL answers).
	if msg, ok := a.curatedFollowUp(ql, sv); ok {
		return msg, true
	}

	// 2. Site summary & zone explainer chips.
	if strings.Contains(ql, "summarize the key site constraints") || strings.Contains(ql, "sammanfatta platsens") ||
		strings.Contains(ql, "explain the prickmark, korsmark") || strings.Contains(ql, "förklara prickmark, korsmark") {
		return a.siteSummaryGuide(sv), true
	}

	// 3. Prioritize fixes chip.
	if strings.Contains(ql, "prioritize the most important fixes") || strings.Contains(ql, "prioritera de viktigaste") {
		return a.prioritizeFixesGuide(sv), true
	}

	// 4. Explain 3D site conflicts chip.
	if strings.Contains(ql, "explain any 3d site conflicts") || strings.Contains(ql, "förklara eventuella 3d-konflikter") {
		return a.site3DConflictsGuide(sv), true
	}

	// 5. Plan regulation "More" prompt ("What does this regulation in detaljplan ... mean").
	if strings.Contains(ql, "detaljplan") && (strings.Contains(ql, "plain language") || strings.Contains(ql, "enkel svenska")) {
		if msg, ok := a.planRegGuide(q, sv); ok {
			return msg, true
		}
	}

	// 6. Specific check / rule "More" prompt (matches RuleID or key topic).
	if a.Output != nil {
		if msg, ok := a.issueGuideForQuery(q, ql, sv); ok {
			return msg, true
		}
	}

	return ChatMsg{}, false
}

func (a *App) curatedFollowUp(ql string, sv bool) (ChatMsg, bool) {
	switch {
	case strings.Contains(ql, "every bathroom") || strings.Contains(ql, "alla badrum"):
		if sv {
			return ChatMsg{
				From: "app", Verified: true,
				Source:    "BFS 2024:12 2 kap. 9 §",
				SourceURL: "https://rinfo.boverket.se/BFS2024-12/pdf/BFS2024-12.pdf",
				Text: "#### Behöver alla badrum klara 1,30 m vändzon?\n\n" +
					"**Nej.** Enligt **BFS 2024:12 2 kap. 9 §** räcker det att **minst ett** hygienrum per bostad är tillgängligt och användbart med en fri vändcirkel på **1,30 m** i diameter.\n\n" +
					"- Övriga gäst-WC eller sekundära badrum i samma lägenhet behöver inte ha 1,30 m vändzon.\n" +
					"- Tänk på att tvättställ, toalett och dörrslag inte får inkräkta på vändcirkeln i det tillgängliga badrummet (viss överlappning under tvättställ kan godtas om fri benhöjd finns).",
				FollowUps: []string{"Prioritera de viktigaste åtgärderna för min byggnad."},
			}, true
		}
		return ChatMsg{
			From: "app", Verified: true,
			Source:    "BFS 2024:12 2 kap. 9 §",
			SourceURL: "https://rinfo.boverket.se/BFS2024-12/pdf/BFS2024-12.pdf",
			Text: "#### Does every bathroom need the 1.30 m turning circle?\n\n" +
				"**No.** Under **BFS 2024:12 2 kap. 9 §**, at least **one** bathroom per dwelling must be accessible with a **1.30 m** diameter turning circle.\n\n" +
				"- Secondary guest WCs or extra bathrooms in the same apartment do not need the 1.30 m turning zone.\n" +
				"- Remember that toilets, showers, and door swings cannot intrude on the 1.30 m circle (limited overlap under a wall-hung sink is permitted only if knee clearance is preserved).",
			FollowUps: []string{"Prioritize the most important fixes for my building."},
		}, true

	case strings.Contains(ql, "2.40") || strings.Contains(ql, "2,40") || (strings.Contains(ql, "ceiling") && strings.Contains(ql, "mandatory")) || (strings.Contains(ql, "takhöjd") && strings.Contains(ql, "krav")):
		if sv {
			return ChatMsg{
				From: "app", Verified: true,
				Source:    "BFS 2024:8 5 kap. 1 §",
				SourceURL: "https://rinfo.boverket.se/BFS2024-8/pdf/BFS2024-8.pdf",
				Text: "#### Är 2,40 m rumshöjd ett bindande lagkrav?\n\n" +
					"**Nej — inte som ett fast mått i de nya reglerna.** Boverkets nya byggregler (**BFS 2024:8 5 kap. 1 §**) ersatte BBR:s gamla 2,40 m-regel med ett funktionskrav: rumshöjden ska vara *tillräcklig* för att undvika olägenheter för människors hälsa.\n\n" +
					"- Archreg jämför med **2,40 m** som referensvärde och markerar lägre rum (som 2,30 m på översta våningen) så att du kan dokumentera varför höjden ändå fungerar — eller höja bjälklaget med 10 cm för en helt invändningsfri lösning.\n" +
					"- I praktiken kräver många kommuner tydlig verifiering (dagsljus, luftvolym, rumskänsla) om rumshöjden understiger 2,40 m i bostadsrum.",
				FollowUps: []string{"Prioritera de viktigaste åtgärderna för min byggnad."},
			}, true
		}
		return ChatMsg{
			From: "app", Verified: true,
			Source:    "BFS 2024:8 5 kap. 1 §",
			SourceURL: "https://rinfo.boverket.se/BFS2024-8/pdf/BFS2024-8.pdf",
			Text: "#### Is 2.40 m ceiling height strictly mandatory?\n\n" +
				"**No — not as a hard statutory number under the current rules.** Boverket's **BFS 2024:8 5 kap. 1 §** replaced the old BBR 2.40 m rule with a functional requirement: room height must be *sufficient* to prevent health discomfort.\n\n" +
				"- Archreg flags rooms below **2.40 m** (such as 2.30 m on the top storey) using the historical reference value so you either raise the floor-to-floor height by 10 cm or explicitly verify daylight, air volume, and usability.\n" +
				"- Raising the slab-to-ceiling clearance to ≥ 2.40 m is the safest route during *bygglov* review, provided you stay under the detaljplan's ridge height limit.",
			FollowUps: []string{"Prioritize the most important fixes for my building."},
		}, true

	case strings.Contains(ql, "ei 60") || strings.Contains(ql, "fire-rated facade") || strings.Contains(ql, "brandklassad fasad"):
		if sv {
			return ChatMsg{
				From: "app", Verified: true,
				Source:    "BFS 2024:7 5 kap. 14 §",
				SourceURL: "https://rinfo.boverket.se/BFS2024-7/pdf/BFS2024-7.pdf",
				Text: "#### Kan jag bygga närmare än 8 m med en EI 60-fasad?\n\n" +
					"**Ja, men det kräver aktivt brandskydd.** Enligt **BFS 2024:7 5 kap. 14 §** behövs normalt inget särskilt skydd mot brandspridning mellan byggnader om avståndet är minst **8,0 m**.\n\n" +
					"- Vid **4,0–8,0 m** avstånd krävs normalt att minst en av fasaderna utförs i brandklass **EI 60** (eller EI 30 på båda byggnaderna) och att oskyddade fönsterytor begränsas.\n" +
					"- Under **4,0 m** ställs mycket hårda krav (brandvägg / få eller inga öppningar) — dessutom försämras dagsljusfaktorn kraftigt i både din byggnad och grannhuset.",
				FollowUps: []string{"Förklara eventuella 3D-konflikter med grannar eller höjdgränser."},
			}, true
		}
		return ChatMsg{
			From: "app", Verified: true,
			Source:    "BFS 2024:7 5 kap. 14 §",
			SourceURL: "https://rinfo.boverket.se/BFS2024-7/pdf/BFS2024-7.pdf",
			Text: "#### Can I build closer than 8 m using an EI 60 fire-rated facade?\n\n" +
				"**Yes, with engineered fire-spread protection.** Under **BFS 2024:7 5 kap. 14 §**, an **8.0 m** separation between buildings avoids special external wall fire ratings.\n\n" +
				"- Between **4.0 m and 8.0 m**, you can typically comply by designing the facing exterior wall to **EI 60** (or EI 30 on both buildings) and limiting unprotected window area (or using EI/EW fire-rated glazing).\n" +
				"- Below **4.0 m**, strict firewall rules apply and adjacent daylight access (BFS 2024:8) becomes very difficult — shifting or rotating the massing clear of the neighbor is strongly recommended.",
			FollowUps: []string{"Explain any 3D site conflicts with neighbors or height limits."},
		}, true

	case strings.Contains(ql, "second staircase") || strings.Contains(ql, "second escape route") || strings.Contains(ql, "fire escape alternative") || strings.Contains(ql, "två trapphus") || strings.Contains(ql, "annan utrymningsväg"):
		if sv {
			return ChatMsg{
				From: "app", Verified: true,
				Source:    "BFS 2024:7 2 kap. 26 §",
				SourceURL: "https://rinfo.boverket.se/BFS2024-7/pdf/BFS2024-7.pdf",
				Text: "#### Behövs utrymningsfönster om det finns en annan utrymningsväg?\n\n" +
					"**Bara för rum som använder fönstret som sin andra utrymningsväg.** I flerbostadshus där lägenheter bara når ett trapphus fungerar räddningstjänstens stegutrymning via fönster (upp till 23 m / ca 8 våningar) ofta som andra utrymningsväg.\n\n" +
					"- Om fönstret fungerar som utrymningsfönster ska den **fria öppningen** vara minst **0,50 m bred**, **0,60 m hög**, och **bredd + höjd ≥ 1,50 m**, med underkant högst **1,20 m** över golv.\n" +
					"- Ett sidohängt fönster med karmmått 0,80 × 0,90 m ger normalt tillräckligt fri öppning.",
				FollowUps: []string{"Prioritera de viktigaste åtgärderna för min byggnad."},
			}, true
		}
		return ChatMsg{
			From: "app", Verified: true,
			Source:    "BFS 2024:7 2 kap. 26 §",
			SourceURL: "https://rinfo.boverket.se/BFS2024-7/pdf/BFS2024-7.pdf",
			Text: "#### Do I need escape windows if there is a second escape route?\n\n" +
				"**Only when the window serves as the dwelling's secondary escape route.** In Swedish apartment buildings with a single stairwell, rescue-ladder access through an operable window is commonly used as the second escape path.\n\n" +
				"- Where a window is marked as an escape window, its **clear free opening** (not outer frame) must be **≥ 0.50 m wide**, **≥ 0.60 m high**, with **width + height ≥ 1.50 m**, and sill height **≤ 1.20 m**.\n" +
				"- Specifying a side-hung window around **0.80 × 0.90 m** overall usually clears the 1.50 m free-opening requirement after subtracting frame and sash thickness.",
			FollowUps: []string{"Prioritize the most important fixes for my building."},
		}, true
	}
	return ChatMsg{}, false
}

func (a *App) siteSummaryGuide(sv bool) ChatMsg {
	p := a.plan()
	if p == nil {
		return ChatMsg{From: "app", Verified: true, Text: a.Lang.T("Pick a site first so I know which plan applies.")}
	}
	var b strings.Builder
	if sv {
		fmt.Fprintf(&b, "#### Platsöversikt — %s\n\n", p.Name)
		if p.Summary != "" {
			fmt.Fprintf(&b, "%s\n\n", p.Summary)
		}
		b.WriteString("**Viktigaste planbestämmelserna:**\n")
		for _, r := range p.Regulations {
			_, plain := rules.Describe(r, a.Lang)
			line := plain
			if r.Label != "" {
				line = "**" + r.Label + "** — " + line
			}
			if r.Reason != "" {
				line += " *" + r.Reason + "*"
			}
			fmt.Fprintf(&b, "- %s\n", line)
		}
		if len(p.ContextBuildings) > 0 {
			b.WriteString("\n**Bevarade 3D-grannbyggnader på platsen:**\n")
			for _, cb := range p.ContextBuildings {
				fmt.Fprintf(&b, "- **%s** (%.0f m) — %s\n", cb.Name, cb.Height, cb.Role)
			}
		}
		return ChatMsg{
			From: "app", Verified: true, Source: "Detaljplan " + p.ID, SourceURL: p.URL,
			Text:      b.String(),
			FollowUps: []string{"Förklara eventuella 3D-konflikter med grannar eller höjdgränser.", "Prioritera de viktigaste åtgärderna för min byggnad."},
		}
	}

	fmt.Fprintf(&b, "#### Site Brief — %s\n\n", p.Name)
	if p.Summary != "" {
		fmt.Fprintf(&b, "%s\n\n", p.Summary)
	}
	b.WriteString("**Key legally binding plan rules:**\n")
	for _, r := range p.Regulations {
		_, plain := rules.Describe(r, a.Lang)
		line := plain
		if r.Label != "" {
			line = "**" + r.Label + "** — " + line
		}
		if r.Reason != "" {
			line += " *" + r.Reason + "*"
		}
		fmt.Fprintf(&b, "- %s\n", line)
	}
	if len(p.ContextBuildings) > 0 {
		b.WriteString("\n**Preserved 3D neighboring structures:**\n")
		for _, cb := range p.ContextBuildings {
			fmt.Fprintf(&b, "- **%s** (%.0f m tall) — %s\n", cb.Name, cb.Height, cb.Role)
		}
	}
	return ChatMsg{
		From: "app", Verified: true, Source: "Detaljplan " + p.ID, SourceURL: p.URL,
		Text:      b.String(),
		FollowUps: []string{"Explain any 3D site conflicts with neighbors or height limits.", "Prioritize the most important fixes for my building."},
	}
}

func (a *App) prioritizeFixesGuide(sv bool) ChatMsg {
	if a.Output == nil {
		return ChatMsg{From: "app", Verified: true, Text: a.Lang.T("Import a model first, then I can tell you how it does.")}
	}
	sections := a.issues()
	var siteFails, intFails []issue
	for _, sec := range sections {
		if sec.Status != rules.Fail {
			continue
		}
		for _, is := range sec.Issues {
			if is.R.Group == rules.GroupPlan {
				siteFails = append(siteFails, is)
			} else {
				intFails = append(intFails, is)
			}
		}
	}
	var b strings.Builder
	if len(siteFails) == 0 && len(intFails) == 0 {
		if sv {
			b.WriteString("#### Inga röda underkännanden just nu\n\nDin modell klarar alla automatiskt kontrollerade gränsvärden. Granska punkterna under **Kontrollera för hand** och **Saknade uppgifter** innan inlämning.")
		} else {
			b.WriteString("#### No failing checks right now\n\nYour model clears all automatically measurable limits. Review the **Missing info** and **Check by hand** sections before finalizing your design.")
		}
		return ChatMsg{From: "app", Verified: true, Text: b.String()}
	}

	if sv {
		b.WriteString("#### Rekommenderad åtgärdsordning\n\nBörja alltid med **volym och placering på tomten** (det påverkar hela byggnaden), och justera därefter **planlösning och byggnadsdelar**.\n\n")
		if len(siteFails) > 0 {
			b.WriteString("**1. Plats & 3D-volym först:**\n")
			for _, is := range siteFails {
				fmt.Fprintf(&b, "- **%s** (`%s`) — %s\n", is.Title, is.Metric, is.Members[0].Message)
			}
			b.WriteString("\n")
		}
		if len(intFails) > 0 {
			b.WriteString("**2. Invändig planlösning & tillgänglighet:**\n")
			for _, is := range intFails {
				fmt.Fprintf(&b, "- **%s** (`%s`) — %s\n", is.Title, is.Metric, is.Members[0].Message)
			}
		}
		return ChatMsg{
			From: "app", Verified: true, Source: "Regelkontroll · BFS 2024–2026 & Detaljplan",
			Text:      b.String(),
			FollowUps: []string{"Behöver alla badrum klara 1,30 m vändzon?", "Är 2,40 m rumshöjd ett bindande lagkrav?", "Förklara eventuella 3D-konflikter med grannar eller höjdgränser."},
		}
	}

	b.WriteString("#### Recommended Fix Priority\n\nResolve **site & 3D massing conflicts** first (they reshape the whole envelope), then fix **interior layout & component dimensions**.\n\n")
	if len(siteFails) > 0 {
		b.WriteString("**1. Site & 3D Envelope First:**\n")
		for _, is := range siteFails {
			fmt.Fprintf(&b, "- **%s** (`%s`) — %s\n", is.Title, is.Metric, is.Members[0].Message)
		}
		b.WriteString("\n")
	}
	if len(intFails) > 0 {
		b.WriteString("**2. Interior Layout, Fire & Accessibility:**\n")
		for _, is := range intFails {
			fmt.Fprintf(&b, "- **%s** (`%s`) — %s\n", is.Title, is.Metric, is.Members[0].Message)
		}
	}
	return ChatMsg{
		From: "app", Verified: true, Source: "Regulation engine · BFS 2024–2026 & Detaljplan",
		Text:      b.String(),
		FollowUps: []string{"Does every bathroom need the 1.30 m turning circle?", "Is 2.40 m ceiling height strictly mandatory?", "Explain any 3D site conflicts with neighbors or height limits."},
	}
}

func (a *App) site3DConflictsGuide(sv bool) ChatMsg {
	if a.Output == nil {
		return ChatMsg{From: "app", Verified: true, Text: a.Lang.T("Import a model first, then I can tell you how it does.")}
	}
	var hits []rules.Result
	for _, r := range a.Output.Results {
		if r.Group == rules.GroupPlan && (r.RuleID == "dp.neighborCollision" || r.RuleID == "dp.fireSeparation" || r.RuleID == "dp.nockhojd" || r.RuleID == "dp.totalhojd" || r.RuleID == "dp.prickmark" || r.RuleID == "dp.korsmark" || r.RuleID == "dp.withinPlan") {
			hits = append(hits, r)
		}
	}
	var b strings.Builder
	if sv {
		b.WriteString("#### 3D-platsanalys & grannkonflikter\n\n")
		for _, r := range hits {
			badge := "Godkänt"
			if r.Status == rules.Fail {
				badge = "Underkänt"
			} else if r.Status == rules.Manual {
				badge = "Kontrollera"
			}
			fmt.Fprintf(&b, "- **%s** (*%s*): %s\n", r.Title, badge, r.Message)
		}
		b.WriteString("\n**Tips:** Klicka på en platskontroll i listan för att se berörda väggar/tak rödmarkerade direkt i **3D-kartan**, eller dra/vrid byggnaden tills fotavtrycket blir grönt.")
		return ChatMsg{
			From: "app", Verified: true, Source: "3D-platskontroll & BFS 2024:7",
			Text:      b.String(),
			FollowUps: []string{"Kan jag bygga närmare än 8 m med en EI 60-fasad?", "Prioritera de viktigaste åtgärderna för min byggnad."},
		}
	}

	b.WriteString("#### 3D Site & Neighbor Conflict Analysis\n\n")
	for _, r := range hits {
		badge := "Pass"
		if r.Status == rules.Fail {
			badge = "Fail"
		} else if r.Status == rules.Manual {
			badge = "Review"
		}
		fmt.Fprintf(&b, "- **%s** (*%s*): %s\n", r.Title, badge, r.Message)
	}
	b.WriteString("\n**Tip:** Click any site check row to automatically highlight the offending roof or facade elements in red inside the **3D map**, or drag/rotate the footprint until placement turns green.")
	return ChatMsg{
		From: "app", Verified: true, Source: "3D site checks & BFS 2024:7",
		Text:      b.String(),
		FollowUps: []string{"Can I build closer than 8 m using an EI 60 fire-rated facade?", "Prioritize the most important fixes for my building."},
	}
}

func (a *App) planRegGuide(q string, sv bool) (ChatMsg, bool) {
	p := a.plan()
	if p == nil {
		return ChatMsg{}, false
	}
	ql := strings.ToLower(q)
	for _, r := range p.Regulations {
		if r.Text != "" && strings.Contains(ql, strings.ToLower(r.Text[:min(len(r.Text), 24)])) {
			_, plain := rules.Describe(r, a.Lang)
			var b strings.Builder
			title := regHeading(r, a.Lang)
			fmt.Fprintf(&b, "#### %s\n\n", title)
			if r.Reason != "" {
				fmt.Fprintf(&b, "**%s:** %s\n\n", a.Lang.T("Site rationale"), r.Reason)
			}
			fmt.Fprintf(&b, "**%s:** %s\n\n", a.Lang.T("Rule meaning"), plain)
			fmt.Fprintf(&b, "> %s\n", r.Text)
			return ChatMsg{
				From: "app", Verified: true, Source: "Detaljplan " + p.ID, SourceURL: p.URL,
				Text: b.String(),
				FollowUps: func() []string {
					if sv {
						return []string{"Sammanfatta platsens viktigaste krav och 3D-gränser.", "Förklara eventuella 3D-konflikter med grannar eller höjdgränser."}
					}
					return []string{"Summarize the key site constraints and 3D limits here.", "Explain any 3D site conflicts with neighbors or height limits."}
				}(),
			}, true
		}
	}
	return ChatMsg{}, false
}

func (a *App) issueGuideForQuery(q, ql string, sv bool) (ChatMsg, bool) {
	// Find matching issue by exact RuleID or RegulationID embedded in the "More" prompt.
	sections := a.issues()
	var matched *issue
	for i := range sections {
		for j := range sections[i].Issues {
			is := &sections[i].Issues[j]
			if is.R.RuleID != "" && strings.Contains(ql, strings.ToLower(is.R.RuleID)) {
				if is.R.RegulationID == "" || strings.Contains(ql, strings.ToLower(is.R.RegulationID)) {
					matched = is
					break
				}
			}
		}
		if matched != nil {
			break
		}
	}
	if matched == nil {
		return ChatMsg{}, false
	}

	r := matched.R
	src := strings.TrimSpace(r.Source.Title + sect(r.Source.Section))
	var b strings.Builder
	fmt.Fprintf(&b, "#### %s\n\n", matched.Title)
	if matched.Metric != "" {
		fmt.Fprintf(&b, "**%s:** `%s`\n\n", a.Lang.T("Measured result"), matched.Metric)
	}
	fmt.Fprintf(&b, "%s\n\n", matched.Members[0].Message)

	why, fixes, followUps := guidanceForRule(r.RuleID, sv)
	if why != "" {
		fmt.Fprintf(&b, "**%s**\n%s\n\n", a.Lang.T("Why this rule applies"), why)
	}
	if len(fixes) > 0 {
		fmt.Fprintf(&b, "**%s**\n", a.Lang.T("Design options to fix"))
		for _, fx := range fixes {
			fmt.Fprintf(&b, "- %s\n", fx)
		}
		b.WriteString("\n")
	}
	if r.Text != "" {
		fmt.Fprintf(&b, "> %s\n", r.Text)
	}

	return ChatMsg{
		From:      "app",
		Verified:  true,
		Source:    src,
		SourceURL: r.Source.URL,
		Text:      b.String(),
		FollowUps: followUps,
	}, true
}

func guidanceForRule(ruleID string, sv bool) (why string, fixes []string, followUps []string) {
	switch ruleID {
	case "dp.neighborCollision":
		if sv {
			return "Den placerade byggnadsvolymen överlappar en befintlig bevarad 3D-byggnad på platsen. Inom kvartersmark måste nya tillägg respektera bevarad bebyggelse.",
				[]string{"Dra byggnaden i 2D- eller 3D-kartan bort från den gråmarkerade grannbyggnaden.", "Vrid fotavtrycket med rotationshandtaget så att byggnaden ryms på den fria ytan.", "Minska byggnadens längd/djup i ditt CAD-program om tomten är trång."},
				[]string{"Kan jag bygga närmare än 8 m med en EI 60-fasad?", "Förklara eventuella 3D-konflikter med grannar eller höjdgränser."}
		}
		return "Your placed building volume intersects an existing preserved 3D structure on the site. New infill development must clear existing preserved buildings.",
			[]string{"Drag the footprint on the 2D/3D map into the open infill area clear of the preserved neighbor.", "Rotate the building with the rotation handle so its footprint aligns with the parcel.", "Reduce the building length or step the massing back in Revit/Rhino if the plot is tight."},
			[]string{"Can I build closer than 8 m using an EI 60 fire-rated facade?", "Explain any 3D site conflicts with neighbors or height limits."}

	case "dp.fireSeparation":
		if sv {
			return "Minst 8,0 m mellan byggnader förhindrar brandspridning via värmestrålning utan särskilda brandklassade fasader (BFS 2024:7 5 kap. 14 §) och säkrar samtidigt bättre dagsljus.",
				[]string{"Flytta eller vrid byggnaden tills avståndet till närmaste grannbyggnad är ≥ 8,0 m.", "Vid 4–8 m avstånd: utforma motstående yttervägg i brandklass EI 60 och minimera oskyddade fönster."},
				[]string{"Kan jag bygga närmare än 8 m med en EI 60-fasad?", "Prioritera de viktigaste åtgärderna för min byggnad."}
		}
		return "Maintaining ≥ 8.0 m between buildings prevents fire spread via thermal radiation without requiring fire-rated exterior walls (BFS 2024:7 5 kap. 14 §) and protects interior daylight.",
			[]string{"Shift or rotate the model on the map until clearance to preserved neighbors reaches ≥ 8.0 m.", "Between 4 m and 8 m: specify an EI 60 fire-rated facade and limit unprotected openings on the facing wall."},
			[]string{"Can I build closer than 8 m using an EI 60 fire-rated facade?", "Prioritize the most important fixes for my building."}

	case "dp.nockhojd", "dp.totalhojd":
		if sv {
			return "Detaljplanens höjdgräns styr byggnadens takhöjd för att harmonisera med gatubilden och säkra dagsljus på innergårdar och hos grannar.",
				[]string{"Flytta byggnaden till en delzon med högre tillåten nockhöjd (t.ex. 16 m mot gatan istället för 8,5 m mot gården).", "Sänk bjälklagshöjder, taklutning eller trappa ner översta våningen så att rödmarkerade tak-/väggdelar ryms under den blå 3D-volymen."},
				[]string{"Förklara eventuella 3D-konflikter med grannar eller höjdgränser.", "Prioritera de viktigaste åtgärderna för min byggnad."}
		}
		return "The detaljplan height envelope caps roof height to preserve neighborhood streetscape scale and protect sunlight reaching inner courtyards and neighboring facades.",
			[]string{"Move your model into a higher-limit sub-zone (e.g., the 16 m street-side zone instead of the 8.5 m courtyard zone).", "Lower floor-to-floor heights, flatten the roof profile, or step back the top storey so the red-highlighted roof fits inside the translucent blue 3D envelope."},
			[]string{"Explain any 3D site conflicts with neighbors or height limits.", "Prioritize the most important fixes for my building."}

	case "dp.prickmark":
		if sv {
			return "Prickmark (prickad mark) får inte förses med byggnad — oftast för att skydda gaturum, trädalléer, kajpromenader eller ledningar i mark.",
				[]string{"Dra byggnaden helt utanför det röda streckade området tills statusen blir grön.", "Vrid fotavtrycket så att hörnen inte sticker ut över förgårdsmarken."},
				[]string{"Sammanfatta platsens viktigaste krav och 3D-gränser.", "Prioritera de viktigaste åtgärderna för min byggnad."}
		}
		return "Prickmark (red dashed zone) prohibits any building footprint — typically protecting boulevard setbacks, public waterfront walkways, or underground utilities.",
			[]string{"Drag the building completely clear of the red dashed zone until the placement badge turns green.", "Rotate the footprint so corners do not encroach on the setback strip."},
			[]string{"Summarize the key site constraints and 3D limits here.", "Prioritize the most important fixes for my building."}

	case "bfs2024-12.bathroom.turning":
		if sv {
			return "En vändzon med 1,30 m diameter gör att en person med rullstol kan vända och använda minst ett hygienrum i bostaden självständigt.",
				[]string{"Bredda badrummets smalaste mått till minst 1,30 m (helst 1,70–1,90 m med inredning) genom att flytta en lätt innervägg mot hall eller intilliggande rum.", "Säkerställ att WC, dusch och dörrslag inte blockerar vändcirkeln."},
				[]string{"Behöver alla badrum klara 1,30 m vändzon?", "Prioritera de viktigaste åtgärderna för min byggnad."}
		}
		return "A 1.30 m turning circle allows a wheelchair user to enter, turn, and use at least one bathroom in the dwelling independently.",
			[]string{"Widen the bathroom's narrowest dimension from 1.20 m to at least 1.30 m (typically 1.70–1.90 m including fixtures) by shifting a non-structural partition wall by 10–50 cm.", "Verify that the door swing, WC, and shower zone stay clear of the 1.30 m turning circle."},
			[]string{"Does every bathroom need the 1.30 m turning circle?", "Prioritize the most important fixes for my building."}

	case "bfs2024-7.escapeWindow":
		if sv {
			return "Utrymningsfönster ger räddningstjänsten möjlighet att nå lägenheten med stege om trapphuset rökfylls.",
				[]string{"Öka fönstrets mått så att fri öppningsbredd ≥ 0,50 m, fri höjd ≥ 0,60 m och bredd + höjd ≥ 1,50 m (t.ex. karmyttermått minst 0,80 × 0,90 m).", "Kontrollera att fönstrets underkant ligger högst 1,20 m över färdigt golv."},
				[]string{"Behövs utrymningsfönster om det finns en annan utrymningsväg?", "Prioritera de viktigaste åtgärderna för min byggnad."}
		}
		return "Escape windows provide a secondary rescue path via fire-service ladders if the main staircase becomes smoke-logged.",
			[]string{"Increase the escape window dimensions so the clear free opening meets width ≥ 0.50 m, height ≥ 0.60 m, and width + height ≥ 1.50 m (e.g., an overall unit of ~0.80 × 0.90 m).", "Confirm the sill height stays ≤ 1.20 m above finished floor level."},
			[]string{"Do I need escape windows if there is a second escape route?", "Prioritize the most important fixes for my building."}

	case "bfs2024-12.door.entrance":
		if sv {
			return "En fri passagemått på minst 0,80 m vid entrédörren krävs för rullstol, barnvagn och snabb utrymning.",
				[]string{"Byt entrédörren till minst modulmått 10M (1,0 m karmyttermått), vilket normalt ger ca 0,84–0,88 m fri passage.", "Undvik hög tröskel (högst 15 mm fasad) och planera tillräckligt fritt utrymme vid öppningssidan."},
				[]string{"Prioritera de viktigaste åtgärderna för min byggnad."}
		}
		return "A minimum 0.80 m clear passage at the main entrance guarantees wheelchair and stroller access as well as safe emergency egress.",
			[]string{"Upgrade the entrance door from 0.78 m to a standard Swedish 10M door (~1.00 m overall frame width), yielding ~0.85 m clear opening.", "Keep threshold height ≤ 15 mm (beveled) with clear maneuvering space on both sides."},
			[]string{"Prioritize the most important fixes for my building."}

	case "bfs2024-12.elevator":
		if sv {
			return "I flerbostadshus med fler än ett plan (nivåskillnad > 1 m i kommunikationsutrymme) krävs hiss för att alla bostäder ska kunna nås tillgängligt.",
				[]string{"Lägg in ett hisschakt (minst 1,10 × 1,40 m korgmått) intill trapphuset på samtliga plan och exportera det som IfcTransportElement (ELEVATOR).", "Om modellen redan har hiss i ett annat lager: ange antalet hissar under Granska underlag."},
				[]string{"Prioritera de viktigaste åtgärderna för min byggnad."}
		}
		return "Multi-storey apartment buildings with level differences exceeding 1 m in circulation spaces require a lift so every dwelling is step-free.",
			[]string{"Add a lift shaft (min 1.10 × 1.40 m cabin) adjacent to the stair core across all storeys and export it as IfcTransportElement (ELEVATOR).", "If your model already includes a lift on an untagged layer, enter the lift count under Review inputs."},
			[]string{"Prioritize the most important fixes for my building."}

	case "bfs2024-8.ceilingHeight":
		if sv {
			return "De nya byggreglerna (BFS 2024:8) ställer ett funktionskrav på tillräcklig rumshöjd. 2,40 m används som beprövat referensvärde.",
				[]string{"Höj översta våningens rumshöjd med 0,10 m (från 2,30 m till 2,40 m) om det ryms under detaljplanens nockhöjd.", "Om höjden måste hållas nere: dokumentera dagsljus och luftkvalitet särskilt för vinds-/toppvåningen."},
				[]string{"Är 2,40 m rumshöjd ett bindande lagkrav?", "Prioritera de viktigaste åtgärderna för min byggnad."}
		}
		return "Under BFS 2024:8, room height is functional ('sufficient'), with the historic 2.40 m standard used as a practical reference benchmark.",
			[]string{"Increase the top-floor ceiling height by 0.10 m (from 2.30 m to 2.40 m) if you have vertical headroom under the detaljplan ridge limit.", "If constrained by roof height, explicitly document daylight and ventilation performance for the lower-ceiling rooms."},
			[]string{"Is 2.40 m ceiling height strictly mandatory?", "Prioritize the most important fixes for my building."}

	case "bfs2024-9.window.childSafety", "bfs2024-9.window.safetyGlass":
		if sv {
			return "Fönster med låg bröstning (under 0,60 m över golv) utgör fallrisk för barn och risk för skärskador vid kollision mot glaset.",
				[]string{"Höj bröstningshöjden till minst 0,60 m, eller montera ett skyddsräcke och godkänd barnsäkerhetsbeslagning/vädringsspärr.", "Föreskriv personsäkert glas (laminerat eller härdat säkerhetsglas) i låga glaspartier under 0,60 m."},
				[]string{"Prioritera de viktigaste åtgärderna för min byggnad."}
		}
		return "Low-sill windows (< 0.60 m above floor) pose fall hazards for children and impact-injury risks if someone walks or falls into the glass.",
			[]string{"Raise the window sill to ≥ 0.60 m, or add a child-safe restrictor latch and protective guardrail.", "Specify laminated or tempered safety glazing for any glass area extending below 0.60 m."},
			[]string{"Prioritize the most important fixes for my building."}

	case "bfs2026-4.bikeParking":
		if sv {
			return "Från 1 juli 2026 (BFS 2026:4) krävs minst två väderskyddade/ändamålsenliga cykelparkeringsplatser per lägenhet i flerbostadshus.",
				[]string{"Öppna Granska underlag och ange antal lägenheter och antal cykelplatser.", "Placera gärna ett fristående cykelförråd på innergårdens korsmark om det saknas plats i huvudbyggnaden."},
				[]string{"Sammanfatta platsens viktigaste krav och 3D-gränser."}
		}
		return "As of 1 July 2026 (BFS 2026:4), apartment buildings require at least two bicycle parking spaces per dwelling.",
			[]string{"Open Review inputs on this check to enter your apartment count and planned bike spaces.", "Consider placing a dedicated bicycle shed in the site's courtyard korsmark zone to preserve ground-floor area."},
			[]string{"Summarize the key site constraints and 3D limits here."}
	}

	if sv {
		return "Kontrollera måttet mot den citerade föreskriftstexten nedan och anpassa berörda delar i din 3D-modell.",
			[]string{"Granska markerade delar i 3D-vyn och justera geometri eller indata under Granska underlag."},
			[]string{"Prioritera de viktigaste åtgärderna för min byggnad."}
	}
	return "Verify this requirement against the quoted official regulation below and adjust the highlighted parts in your 3D model.",
		[]string{"Inspect the highlighted parts in 3D and update your geometry or check inputs under Review inputs."},
		[]string{"Prioritize the most important fixes for my building."}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// regHeading formats a plan regulation heading concisely.
func regHeading(reg rules.PlanRegulation, l i18n.Lang) string {
	s := rules.Short(reg, l)
	if reg.Label != "" && reg.Label != "prickmark" && reg.Label != "korsmark" {
		return reg.Label + " · " + s
	}
	return s
}
