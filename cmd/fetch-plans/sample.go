package main

import (
	"encoding/json"
	"math"

	"github.com/ctessum/polyclip-go"
	"github.com/martin/archreg/engine/geo"
	"github.com/martin/archreg/engine/plans"
	"github.com/martin/archreg/engine/rules"
)

// samplePlans returns 3 curated, real-grounded Stockholm test sites built from
// real OpenStreetMap block geometry and surrounding 3D building footprints.
// Together they cover urban infill with stepped height envelopes and preserved
// 3D neighbors, a waterfront promenade, and a tight low-rise residential plot.
func samplePlans() []rules.Plan {
	f := func(v float64) *float64 { return &v }

	// poly builds a closed WGS84 polygon from [lon, lat] vertices.
	poly := func(pts ...[2]float64) *rules.Geometry {
		ring := append(append([][2]float64{}, pts...), pts[0])
		return plans.FromWGS84Polygon([][][2]float64{ring})
	}

	// swerefRing decodes a SWEREF 99 TM Polygon into polyclip contour points.
	swerefRing := func(g *rules.Geometry) polyclip.Contour {
		var coords [][][2]float64
		_ = json.Unmarshal(g.Coordinates, &coords)
		if len(coords) == 0 {
			return nil
		}
		var c polyclip.Contour
		for _, p := range coords[0] {
			c = append(c, polyclip.Point{X: p[0], Y: p[1]})
		}
		return c
	}

	toGeom := func(p polyclip.Polygon) *rules.Geometry {
		if len(p) == 0 || len(p[0]) < 3 {
			return nil
		}
		var ring [][2]float64
		for _, pt := range p[0] {
			lo, la := geo.ToWGS84(pt.X, pt.Y)
			ring = append(ring, [2]float64{lo, la})
		}
		ring = append(ring, ring[0])
		return plans.FromWGS84Polygon([][][2]float64{ring})
	}

	// edgeStrip creates an inward setback strip of depthM along edge idx of a
	// CCW boundary polygon, clipped cleanly to stay inside the boundary.
	edgeStrip := func(boundary *rules.Geometry, idx int, depthM float64) *rules.Geometry {
		bc := swerefRing(boundary)
		if len(bc) < 4 {
			return nil
		}
		n := len(bc) - 1
		a, b := bc[idx%n], bc[(idx+1)%n]
		dx, dy := b.X-a.X, b.Y-a.Y
		L := math.Hypot(dx, dy)
		if L < 1 {
			return nil
		}
		nx, ny := -dy/L, dx/L
		ux, uy := dx/L, dy/L
		ext := 40.0
		strip := polyclip.Polygon{{
			{X: a.X - ux*ext - nx*2, Y: a.Y - uy*ext - ny*2},
			{X: b.X + ux*ext - nx*2, Y: b.Y + uy*ext - ny*2},
			{X: b.X + ux*ext + nx*depthM, Y: b.Y + uy*ext + ny*depthM},
			{X: a.X - ux*ext + nx*depthM, Y: a.Y - uy*ext + ny*depthM},
		}}
		return toGeom(polyclip.Polygon{bc[:n]}.Construct(polyclip.INTERSECTION, strip))
	}

	clipTo := func(boundary, sub *rules.Geometry) *rules.Geometry {
		bc := swerefRing(boundary)
		sc := swerefRing(sub)
		if len(bc) < 4 || len(sc) < 4 {
			return sub
		}
		return toGeom(polyclip.Polygon{bc[:len(bc)-1]}.Construct(polyclip.INTERSECTION, polyclip.Polygon{sc[:len(sc)-1]}))
	}

	// =========================================================================
	// Site 1: Valhallavägen Urban Infill Block (Östermalm, near KTH)
	// Demonstrates: preserved 3D perimeter block neighbors, boulevard setback
	// prickmark, shared inner courtyard korsmark, and stepped 3D height limits
	// (16 m street-side infill vs. 8.5 m courtyard wing).
	// =========================================================================
	b1 := poly(
		[2]float64{18.081296, 59.341203},
		[2]float64{18.081966, 59.341436},
		[2]float64{18.082512, 59.341809},
		[2]float64{18.082739, 59.342094},
		[2]float64{18.082735, 59.342425},
		[2]float64{18.081504, 59.342732},
		[2]float64{18.081265, 59.342694},
		[2]float64{18.080915, 59.341281},
	)
	// Stepped height sub-zones across the block: north infill (16 m) vs south courtyard side (8.5 m).
	b1NorthZone := clipTo(b1, poly(
		[2]float64{18.0808, 59.34195},
		[2]float64{18.0829, 59.34195},
		[2]float64{18.0829, 59.34285},
		[2]float64{18.0808, 59.34285},
	))
	b1SouthZone := clipTo(b1, poly(
		[2]float64{18.0808, 59.34115},
		[2]float64{18.0829, 59.34115},
		[2]float64{18.0829, 59.34195},
		[2]float64{18.0808, 59.34195},
	))
	b1Courtyard := clipTo(b1, poly(
		[2]float64{18.08156, 59.34162},
		[2]float64{18.08212, 59.34154},
		[2]float64{18.08224, 59.34180},
		[2]float64{18.08168, 59.34188},
	))

	p1 := rules.Plan{
		ID:             "DP-VALHALLA-2023",
		Name:           "Valhallavägen Infill Block, Östermalm",
		Summary:        "Urban perimeter block with preserved 5–6 storey neighbors, Valhallavägen boulevard setback, shared inner courtyard, and stepped 16 m / 8.5 m height zones.",
		Status:         "laga kraft",
		LegallyBinding: "2023-06-15",
		URL:            "https://etjanster.stockholm.se/Byggochplantjansten/gallande-planer",
		Boundary:       b1,
		ContextBuildings: []rules.ContextBuilding{
			{
				ID: "val-nb-n1", Name: "Valhallavägen 197–199", Role: "Preserved 6-storey boulevard perimeter wing",
				Height: 19.2, Preserved: true,
				Geometry: poly(
					[2]float64{18.081509, 59.342366}, [2]float64{18.081269, 59.342415},
					[2]float64{18.081317, 59.342477}, [2]float64{18.081412, 59.342598},
					[2]float64{18.081502, 59.342713}, [2]float64{18.081783, 59.342642},
					[2]float64{18.081972, 59.342595}, [2]float64{18.081884, 59.342483},
					[2]float64{18.081746, 59.342517}, [2]float64{18.081623, 59.342518},
					[2]float64{18.081542, 59.342413},
				),
			},
			{
				ID: "val-nb-n2", Name: "Valhallavägen 201–203", Role: "Preserved 5-storey boulevard perimeter wing",
				Height: 16.0, Preserved: true,
				Geometry: poly(
					[2]float64{18.081884, 59.342483}, [2]float64{18.081972, 59.342595},
					[2]float64{18.082336, 59.342505}, [2]float64{18.082700, 59.342414},
					[2]float64{18.082598, 59.342310}, [2]float64{18.082230, 59.342400},
				),
			},
			{
				ID: "val-nb-w", Name: "Sibyllegatan West Wing", Role: "Preserved 5-storey courtyard wing",
				Height: 16.0, Preserved: true,
				Geometry: poly(
					[2]float64{18.081024, 59.342101}, [2]float64{18.081160, 59.342276},
					[2]float64{18.081375, 59.342232}, [2]float64{18.081631, 59.342139},
					[2]float64{18.081552, 59.342039}, [2]float64{18.081231, 59.342059},
				),
			},
			{
				ID: "val-nb-e", Name: "Artillerigatan East Wing", Role: "Preserved 6-storey perimeter wing",
				Height: 19.2, Preserved: true,
				Geometry: poly(
					[2]float64{18.082154, 59.341406}, [2]float64{18.082283, 59.341569},
					[2]float64{18.082508, 59.341851}, [2]float64{18.082612, 59.341982},
					[2]float64{18.082834, 59.341937}, [2]float64{18.082636, 59.341683},
					[2]float64{18.082383, 59.341359},
				),
			},
			{
				ID: "val-nb-s", Name: "Frälsningsarméns tempel", Role: "Preserved historic landmark (5 storeys)",
				Height: 16.0, Preserved: true,
				Geometry: poly(
					[2]float64{18.081292, 59.341223}, [2]float64{18.081656, 59.341149},
					[2]float64{18.081808, 59.341346}, [2]float64{18.081444, 59.341419},
				),
			},
		},
		Regulations: []rules.PlanRegulation{
			{ID: "val-b1", Label: "B", Category: "Användning av kvartersmark", Text: "Bostäder", UseForm: "Kvartersmark"},
			{
				ID: "val-pm", Label: "prickmark", Category: "Utformning", Subcategory: "Begränsning av markens utnyttjande",
				ZoneLabel: "Boulevard setback",
				Reason:    "Protects Valhallavägen's tree-lined boulevard frontage (förgårdsmark) and street sightlines.",
				Text:      "Marken får inte förses med byggnad (förgårdsmark och trädallé mot Valhallavägen).",
				Geometry:  edgeStrip(b1, 4, 10),
			},
			{
				ID: "val-km", Label: "korsmark", Category: "Utformning", Subcategory: "Begränsning av markens utnyttjande",
				ZoneLabel: "Inner courtyard",
				Reason:    "Shared residential courtyard reserved for daylight, greenery, and small service sheds (bike storage / recycling).",
				Text:      "Marken får endast förses med komplementbyggnad (innergård för cykelförråd och miljörum).",
				Geometry:  b1Courtyard,
			},
			{
				ID: "val-h1", Label: "h1", Category: "Utformning", Subcategory: "Höjd på byggnadsverk",
				ZoneLabel: "Infill zone · max 16 m",
				Reason:    "Aligns main infill volume with the surrounding 5-storey Valhallavägen roofline.",
				Text:      "Högsta nockhöjd är 16 meter.", Value: f(16), ValueType: "max", Unit: "meter",
				Geometry: b1NorthZone,
			},
			{
				ID: "val-h2", Label: "h2", Category: "Utformning", Subcategory: "Höjd på byggnadsverk",
				ZoneLabel: "Courtyard wing · max 8.5 m",
				Reason:    "Steps down toward the inner courtyard so lower apartments in adjacent wings keep direct daylight.",
				Text:      "Högsta nockhöjd är 8,5 meter (gårdsflygel för att säkra dagsljus på innergård).", Value: f(8.5), ValueType: "max", Unit: "meter",
				Geometry: b1SouthZone,
			},
			{
				ID: "val-e1", Label: "e1", Category: "Utformning", Subcategory: "Utnyttjandegrad",
				Text: "Största byggnadsarea är 1200 m².", Value: f(1200), ValueType: "max", Unit: "m2",
			},
			{
				ID: "val-v1", Label: "v1", Category: "Utformning", Subcategory: "Höjd på byggnadsverk",
				Text: "Högsta antal våningar är 4.", Value: f(4), ValueType: "max",
			},
			{
				ID: "val-f1", Label: "f1", Category: "Utformning", Subcategory: "Utformning",
				Text: "Fasader ska utföras i tegel eller puts i varm ton och anpassas till omgivande stenstad.",
			},
		},
	}

	// =========================================================================
	// Site 2: Hammarby Sjöstad Waterfront Block (Lugnets Allé / Kajpromenad)
	// Demonstrates: waterfront public-access prickmark, tall 26–49 m OSM
	// neighbors, courtyard korsmark, and mixed-use urban density.
	// =========================================================================
	b2 := poly(
		[2]float64{18.102854, 59.301879},
		[2]float64{18.102193, 59.301385},
		[2]float64{18.104522, 59.301331},
	)
	b2Courtyard := clipTo(b2, poly(
		[2]float64{18.10296, 59.30143},
		[2]float64{18.10358, 59.30142},
		[2]float64{18.10356, 59.30157},
		[2]float64{18.10296, 59.30158},
	))

	p2 := rules.Plan{
		ID:             "DP-HAMMARBY-2021",
		Name:           "Hammarby Sjöstad Waterfront, Lugnets Allé",
		Summary:        "Waterfront block framed by 26–49 m residential buildings, with a 9 m public quay promenade (prickmark) along the north edge and a courtyard pavilion zone.",
		Status:         "laga kraft",
		LegallyBinding: "2021-11-04",
		URL:            "https://etjanster.stockholm.se/Byggochplantjansten/gallande-planer",
		Boundary:       b2,
		ContextBuildings: []rules.ContextBuilding{
			{
				ID: "ham-nb-w", Name: "Lugnets Allé West Wing", Role: "Existing 7-storey residential block (26 m)",
				Height: 26.0, Preserved: true,
				Geometry: poly(
					[2]float64{18.102819, 59.301860}, [2]float64{18.102998, 59.301786},
					[2]float64{18.102919, 59.301707}, [2]float64{18.102748, 59.301576},
					[2]float64{18.102532, 59.301495}, [2]float64{18.102382, 59.301522},
					[2]float64{18.102552, 59.301654}, [2]float64{18.102744, 59.301801},
				),
			},
			{
				ID: "ham-nb-s", Name: "Hammarby Allé South Block", Role: "Existing 7-storey perimeter block (30.5 m)",
				Height: 30.5, Preserved: true,
				Geometry: poly(
					[2]float64{18.104286, 59.301248}, [2]float64{18.103664, 59.301221},
					[2]float64{18.103050, 59.301237}, [2]float64{18.102153, 59.301347},
					[2]float64{18.102342, 59.301496}, [2]float64{18.102827, 59.301422},
					[2]float64{18.103467, 59.301385}, [2]float64{18.103961, 59.301388},
					[2]float64{18.104315, 59.301271},
				),
			},
			{
				ID: "ham-nb-e", Name: "Sickla Kaj Corner Tower", Role: "Existing 12-storey landmark tower (49 m)",
				Height: 49.0, Preserved: true,
				Geometry: poly(
					[2]float64{18.104315, 59.301271}, [2]float64{18.104364, 59.301255},
					[2]float64{18.104568, 59.301316}, [2]float64{18.104160, 59.301455},
					[2]float64{18.103961, 59.301388},
				),
			},
		},
		Regulations: []rules.PlanRegulation{
			{ID: "ham-b", Label: "B", Category: "Användning av kvartersmark", Text: "Bostäder", UseForm: "Kvartersmark"},
			{ID: "ham-c", Label: "C", Category: "Användning av kvartersmark", Text: "Centrum", UseForm: "Kvartersmark"},
			{
				ID: "ham-pm", Label: "prickmark", Category: "Utformning", Subcategory: "Begränsning av markens utnyttjande",
				ZoneLabel: "Waterfront promenade",
				Reason:    "Preserves the continuous 9 m public quay walkway (Kajpromenad) along Hammarby Sjö.",
				Text:      "Marken får inte förses med byggnad (allmän kajpromenad längs vattnet).",
				Geometry:  edgeStrip(b2, 2, 9),
			},
			{
				ID: "ham-km", Label: "korsmark", Category: "Utformning", Subcategory: "Begränsning av markens utnyttjande",
				ZoneLabel: "Courtyard pavilion",
				Reason:    "Inner courtyard zone allowing single-storey bicycle sheds or community pavilions only.",
				Text:      "Marken får endast förses med komplementbyggnad (gårdspaviljong och cykelförråd).",
				Geometry:  b2Courtyard,
			},
			{
				ID: "ham-h", Label: "h1", Category: "Utformning", Subcategory: "Höjd på byggnadsverk",
				ZoneLabel: "Max ridge height 28 m",
				Text:      "Högsta nockhöjd är 28 meter.", Value: f(28), ValueType: "max", Unit: "meter",
			},
			{
				ID: "ham-v", Label: "v1", Category: "Utformning", Subcategory: "Höjd på byggnadsverk",
				Text: "Högsta antal våningar är 8.", Value: f(8), ValueType: "max",
			},
			{
				ID: "ham-ba", Label: "e1", Category: "Utformning", Subcategory: "Utnyttjandegrad",
				Text: "Största bruttoarea är 9000 m².", Value: f(9000), ValueType: "max", Unit: "m2",
			},
		},
	}

	// =========================================================================
	// Site 3: Ulvsunda Low-Rise Residential Plot (Bromma)
	// Demonstrates: tight 6.5 m height limit (9.4 m sample visibly protrudes!),
	// explicit 4.5 m property-boundary setback, 180 m² BYA cap, and garden
	// street-setback prickmark surrounded by real low-rise neighbors.
	// =========================================================================
	b3 := poly(
		[2]float64{17.95735, 59.33658},
		[2]float64{17.95895, 59.33638},
		[2]float64{17.95915, 59.33705},
		[2]float64{17.95750, 59.33725},
	)
	b3Plot := poly(
		[2]float64{17.95782, 59.33673},
		[2]float64{17.95836, 59.33666},
		[2]float64{17.95843, 59.33696},
		[2]float64{17.95789, 59.33703},
	)
	p3 := rules.Plan{
		ID:             "DP-ULVSUNDA-1999",
		Name:           "Ulvsunda Garden Residential Block, Bromma",
		Summary:        "Low-rise garden residential plot with a strict 6.5 m height cap, 180 m² footprint limit, 4.5 m boundary setback, and surrounding 2–3 storey neighbors.",
		Status:         "laga kraft",
		LegallyBinding: "1999-06-17",
		URL:            "https://etjanster.stockholm.se/Byggochplantjansten/gallande-planer",
		Boundary:       b3,
		Property: &rules.Property{
			ID:       "ULVSUNDA 1:14",
			Area:     f(1150),
			Boundary: b3Plot,
		},
		ContextBuildings: []rules.ContextBuilding{
			{
				ID: "ulv-nb-n", Name: "Sunnanstigen 12 (North)", Role: "Existing 3-storey residential building",
				Height: 9.6, Preserved: true,
				Geometry: poly(
					[2]float64{17.957626, 59.337142}, [2]float64{17.958188, 59.337038},
					[2]float64{17.958130, 59.336956}, [2]float64{17.957568, 59.337060},
				),
			},
			{
				ID: "ulv-nb-e", Name: "Barrstigen 8 (East)", Role: "Existing 2-storey residential building",
				Height: 6.5, Preserved: true,
				Geometry: poly(
					[2]float64{17.958374, 59.336982}, [2]float64{17.958314, 59.336906},
					[2]float64{17.958867, 59.336794}, [2]float64{17.958926, 59.336870},
				),
			},
			{
				ID: "ulv-nb-w", Name: "Lillsjöbacken 14 (West)", Role: "Existing 2-storey residential building",
				Height: 6.5, Preserved: true,
				Geometry: poly(
					[2]float64{17.957606, 59.336838}, [2]float64{17.957780, 59.336806},
					[2]float64{17.957658, 59.336631}, [2]float64{17.957622, 59.336579},
					[2]float64{17.957448, 59.336610},
				),
			},
			{
				ID: "ulv-nb-s", Name: "Lillsjöbacken 10 (South)", Role: "Existing 2-storey residential building",
				Height: 6.5, Preserved: true,
				Geometry: poly(
					[2]float64{17.957993, 59.336744}, [2]float64{17.957933, 59.336659},
					[2]float64{17.958355, 59.336582}, [2]float64{17.958415, 59.336667},
				),
			},
		},
		Regulations: []rules.PlanRegulation{
			{ID: "ulv-b", Label: "BF", Category: "Användning av kvartersmark", Text: "Bostäder, friliggande hus", UseForm: "Kvartersmark"},
			{
				ID: "ulv-pm", Label: "prickmark", Category: "Utformning", Subcategory: "Begränsning av markens utnyttjande",
				ZoneLabel: "Front garden setback",
				Reason:    "Maintains a 7 m green front-garden setback along Lillsjöbacken for streetscape scale and sightlines.",
				Text:      "Marken får inte förses med byggnad (förgårdsmark mot Lillsjöbacken).",
				Geometry:  edgeStrip(b3, 0, 7),
			},
			{
				ID: "ulv-h", Label: "h1", Category: "Utformning", Subcategory: "Höjd på byggnadsverk",
				ZoneLabel: "Low-rise limit · max 6.5 m",
				Reason:    "Keeps new development in scale with Ulvsunda's 2-storey residential neighborhood.",
				Text:      "Högsta nockhöjd är 6,5 meter.", Value: f(6.5), ValueType: "max", Unit: "meter",
			},
			{
				ID: "ulv-e", Label: "e1", Category: "Utformning", Subcategory: "Utnyttjandegrad",
				Text: "Största byggnadsarea är 180 m² per fastighet.", Value: f(180), ValueType: "max", Unit: "m2",
			},
			{
				ID: "ulv-a", Label: "p1", Category: "Utformning", Subcategory: "Placering",
				Text: "Huvudbyggnad ska placeras minst 4,5 meter från fastighetsgräns.", Value: f(4.5), ValueType: "min", Unit: "meter",
			},
		},
	}

	return []rules.Plan{p1, p2, p3}
}
