package spreadsheets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"edzet/internal/spreadsheets/geomaps"
)

func TestGeoMapIslandsOfflineMultiZoom(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	wb := NewWorkbook("Islands", true)
	s := wb.Sheets[0]
	// Exercise exact keys with leading zeros, mixed Thaana/English labels,
	// true zero (003), explicit missing value (004), duplicate row key (005),
	// unmatched row key (999), and blank/missing key row (row 9).
	s.Cells = map[string]string{
		"A1": "RegionID", "B1": "Score", "C1": "Note",
		"A2": "'001", "B2": "42", "C2": "ރަށް A Main",
		"A3": "'002", "B3": "18", "C3": "Dateline Island",
		"A4": "'003", "B4": "0", "C4": "Harbour މާލެ",
		"A5": "'004", "B5": "", "C5": "އައްޑޫ South",
		"A6": "'005", "B6": "10", "C6": "Dup 1",
		"A7": "'005", "B7": "20", "C7": "Dup 2",
		"A8": "'006", "B8": "7", "C8": "Tiny Reef ކުޑަ",
		"A9": "", "B9": "5", "C9": "Missing Key",
		"A10": "'999", "B10": "99", "C10": "Unknown Atoll",
	}

	// Cold offline preview at zoom=0 (world view): tiny islands (<1px) detected with locator.
	chartZ0 := Chart{
		Schema: ChartSchema,
		ID:     "islands-z0",
		Type:   "geomap",
		Range:  "A1:C10",
		Title:  "Atoll Survey & <Test>",
		Map: &MapOptions{
			Preset:    DefaultMapPreset,
			Key:       "A",
			Value:     "B",
			Label:     "C",
			Zoom:      0,
			CenterLon: 73.2,
			CenterLat: 3.0,
		},
	}
	p0, err := PreviewChartContext(ctx, wb, s, chartZ0)
	if err != nil {
		t.Fatalf("zoom 0 preview failed: %v", err)
	}
	if p0.Map == nil {
		t.Fatal("missing MapSummary")
	}
	// Preset has 8 features: 001, 002, 003, 004, 006 matched (5); 005 duplicated on row side;
	// 007 & 008 unmatched on feature side.
	if p0.Map.FeatureCount != 8 || p0.Map.MatchedCount != 5 {
		t.Fatalf("expected 5/8 matched from join, got %d/%d (summary=%+v)", p0.Map.MatchedCount, p0.Map.FeatureCount, p0.Map)
	}
	// True zero (003) vs missing value (004) must stay distinct!
	if p0.Map.ZeroValueCount != 1 || p0.Map.MissingValueCount != 1 {
		t.Fatalf("expected zero=1 missingValue=1, got zero=%d missingValue=%d", p0.Map.ZeroValueCount, p0.Map.MissingValueCount)
	}
	// Duplicate row key (005 x2), unmatched feature (007, 008), unmatched row (999), missing row (row 9).
	if p0.Map.DuplicateCount != 2 || p0.Map.UnmatchedFeatureCount != 2 || p0.Map.UnmatchedRowCount != 1 || p0.Map.MissingRowCount != 1 {
		t.Fatalf("unexpected join diagnostic counts: %+v", p0.Map)
	}
	// At zoom=0, tiny islets in 001 (part 1), 004 (part 1), and 006 (part 0) are < 1px.
	if p0.Map.TinyPolygonCount < 3 {
		t.Fatalf("expected >= 3 tiny polygons at zoom 0, got %d", p0.Map.TinyPolygonCount)
	}
	// Verify every Tiny mark carries an explicit visible locator vertex and preserves its outline.
	foundZero, foundMissing, foundTiny := false, false, false
	for _, mk := range p0.geoMap.marks {
		if mk.ID == "003" {
			foundZero = true
			if !mk.HasValue || mk.Value == nil || *mk.Value != 0 {
				t.Fatalf("003 should preserve true zero, got hasValue=%v val=%v", mk.HasValue, mk.Value)
			}
		}
		if mk.ID == "004" && mk.Part == 0 {
			foundMissing = true
			if mk.HasValue || mk.Value != nil {
				t.Fatalf("004 should remain missing (nil), got hasValue=%v val=%v", mk.HasValue, mk.Value)
			}
		}
		if mk.ID == "006" {
			foundTiny = true
			if !mk.Tiny || mk.Locator == nil || len(mk.Paths) == 0 || len(mk.Paths[0]) < 4 {
				t.Fatalf("006 tiny polygon missing locator or outline: %+v", mk)
			}
		}
	}
	if !foundZero || !foundMissing || !foundTiny {
		t.Fatalf("missing expected marks: zero=%v missing=%v tiny=%v", foundZero, foundMissing, foundTiny)
	}

	// Verify SVG at zoom 0: valid XML, escaped title, bidi-isolated mixed Thaana/English labels,
	// even-odd fill, tiny locator ring, attribution + dataset version footer.
	svg0, err := ChartSVG(chartZ0, p0)
	if err != nil {
		t.Fatalf("ChartSVG zoom 0 failed: %v", err)
	}
	if err := xml.Unmarshal(svg0, new(struct{})); err != nil {
		t.Fatalf("malformed SVG XML: %v", err)
	}
	svgStr := string(svg0)
	for _, want := range []string{
		`fill-rule="evenodd"`,
		`unicode-bidi="plaintext"`,
		`<tspan unicode-bidi="isolate">`,
		`Harbour މާލެ`,
		`ރަށް A`,
		`Attribution:`,
		`Dataset v1`,
		`tiny polygon`,
		`stroke-dasharray="2 2"`,
	} {
		if !strings.Contains(svgStr, want) {
			t.Fatalf("zoom 0 SVG missing %q", want)
		}
	}
	if strings.Contains(svgStr, "<Test>") {
		t.Fatal("unescaped XML in SVG title")
	}

	// Medium zoom (zoom = 5) centered on archipelago: 006 (0.001 deg) is still <1px (0.001 * 720*32/360 = 0.064px),
	// and join counts remain 5/8 even though dateline islands 002/007/008 are clipped offscreen!
	chartZ5 := chartZ0
	chartZ5.Map = chartZ0.Map.Clone()
	chartZ5.Map.Zoom = 5
	p5, err := PreviewChartContext(ctx, wb, s, chartZ5)
	if err != nil {
		t.Fatalf("zoom 5 preview failed: %v", err)
	}
	if p5.Map.FeatureCount != 8 || p5.Map.MatchedCount != 5 {
		t.Fatalf("zoom 5 must count records from join, not visible marks: %d/%d", p5.Map.MatchedCount, p5.Map.FeatureCount)
	}
	if p5.Map.TinyPolygonCount < 1 {
		t.Fatalf("expected tiny polygons still flagged at zoom 5, got %d", p5.Map.TinyPolygonCount)
	}
	if p5.Fingerprint == p0.Fingerprint {
		t.Fatal("camera zoom change must update preview fingerprint")
	}

	// High zoom (zoom = 10) centered directly on 006 (73.3005, 2.0005): 0.001 deg = 2.048px > 1px -> full outline, NOT tiny!
	chartZ10 := chartZ0
	chartZ10.Map = chartZ0.Map.Clone()
	chartZ10.Map.Zoom = 10
	chartZ10.Map.CenterLon = 73.3005
	chartZ10.Map.CenterLat = 2.0005
	p10, err := PreviewChartContext(ctx, wb, s, chartZ10)
	if err != nil {
		t.Fatalf("zoom 10 preview failed: %v", err)
	}
	if p10.Map.FeatureCount != 8 || p10.Map.MatchedCount != 5 {
		t.Fatalf("zoom 10 join counts drifted: %d/%d", p10.Map.MatchedCount, p10.Map.FeatureCount)
	}
	saw006Full := false
	for _, mk := range p10.geoMap.marks {
		if mk.ID == "006" {
			saw006Full = true
			if mk.Tiny {
				t.Fatalf("006 should have full outline (Tiny=false) at zoom 10, got %+v", mk)
			}
			if len(mk.Paths) == 0 || len(mk.Paths[0]) < 4 {
				t.Fatalf("006 missing polygon outline at zoom 10")
			}
		}
	}
	if !saw006Full {
		t.Fatal("expected 006 visible at zoom 10")
	}
	if _, err := ChartSVG(chartZ10, p10); err != nil {
		t.Fatalf("ChartSVG zoom 10 failed: %v", err)
	}
}

func TestMarkerMapClusteringAndInvalidCoords(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	wb := NewWorkbook("Markers", false)
	s := wb.Sheets[0]
	// Three overlapping/nearby points in Male' + one distant point in Addu.
	s.Cells = map[string]string{
		"A1": "Lat", "B1": "Lon", "C1": "Val", "D1": "Label", "E1": "Size",
		"A2": "4.1755", "B2": "73.5093", "C2": "10", "D2": "މާލެ North", "E2": "5",
		"A3": "4.1756", "B3": "73.5094", "C3": "15", "D3": "މާލެ Port", "E3": "8",
		"A4": "4.1755", "B4": "73.5093", "C4": "0", "D4": "މާލެ Jetty", "E4": "2",
		"A5": "-0.6300", "B5": "73.1580", "C5": "25", "D5": "Addu", "E5": "6",
	}
	chart := Chart{
		Schema: ChartSchema,
		ID:     "mk-1",
		Type:   "markermap",
		Range:  "A1:E5",
		Map: &MapOptions{
			Preset:        DefaultMapPreset,
			Lat:           "A",
			Lon:           "B",
			Value:         "C",
			Label:         "D",
			Size:          "E",
			CenterLon:     73.3,
			CenterLat:     2.0,
			Zoom:          5,
			ClusterRadius: 12,
		},
	}
	p, err := PreviewChartContext(ctx, wb, s, chart)
	if err != nil {
		t.Fatalf("markermap preview failed: %v", err)
	}
	if p.Map.MarkerCount != 4 || p.Map.MarkerClusterCount != 2 {
		t.Fatalf("expected 4 markers in 2 clusters, got %d in %d (%+v)", p.Map.MarkerCount, p.Map.MarkerClusterCount, p.geoMap.clusters)
	}
	if p.Map.ZeroValueCount != 1 {
		t.Fatalf("expected 1 zero value preserved, got %d", p.Map.ZeroValueCount)
	}
	c0 := p.geoMap.clusters[0]
	if c0.Count != 3 || !slices.Equal(c0.Refs, []string{"A2", "A3", "A4"}) {
		t.Fatalf("unexpected primary cluster: %+v", c0)
	}
	svg, err := ChartSVG(chart, p)
	if err != nil {
		t.Fatalf("markermap SVG failed: %v", err)
	}
	if err := xml.Unmarshal(svg, new(struct{})); err != nil {
		t.Fatalf("malformed markermap SVG: %v", err)
	}
	if !strings.Contains(string(svg), ">3</text>") || !strings.Contains(string(svg), "Attribution:") {
		t.Fatalf("markermap SVG missing cluster badge or attribution")
	}

	// Joined GeoJSON region centroid mode.
	s2 := NewSheet("CentroidMarkers", false)
	wb.Sheets = append(wb.Sheets, s2)
	s2.Cells = map[string]string{
		"A1": "Key", "B1": "Value",
		"A2": "'001", "B2": "12",
		"A3": "'003", "B3": "0",
		"A4": "'999", "B4": "5",
	}
	keyChart := Chart{
		Schema: ChartSchema,
		ID:     "mk-key",
		Type:   "markermap",
		Range:  "A1:B4",
		Map: &MapOptions{
			Preset: DefaultMapPreset,
			Key:    "A",
			Value:  "B",
		},
	}
	kp, err := PreviewChartContext(ctx, wb, s2, keyChart)
	if err != nil {
		t.Fatalf("centroid markermap failed: %v", err)
	}
	if kp.Map.MarkerCount != 2 || kp.Map.UnmatchedRowCount != 1 || kp.Map.ZeroValueCount != 1 {
		t.Fatalf("unexpected centroid markermap summary: %+v", kp.Map)
	}

	// Invalid coordinates must be rejected with exact cell reference.
	for _, tc := range []struct {
		name, lat, lon, wantCell string
	}{
		{"lat>90", "91.5", "73.5", "A3"},
		{"lat<-90", "-90.1", "73.5", "A3"},
		{"lon>180", "4.0", "181.0", "B3"},
		{"lon<-180", "4.0", "-180.5", "B3"},
		{"nonnumeric", "north", "73.5", "A3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := wb.Clone()
			bad.Sheets[0].Cells["A3"] = tc.lat
			bad.Sheets[0].Cells["B3"] = tc.lon
			_, err := PreviewChartContext(ctx, bad, bad.Sheets[0], chart)
			if err == nil || !strings.Contains(err.Error(), tc.wantCell) {
				t.Fatalf("expected error referencing %s, got %v", tc.wantCell, err)
			}
		})
	}
}

func TestArcMapAntimeridianSplitAndSelfLink(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	wb := NewWorkbook("Arcs", false)
	s := wb.Sheets[0]
	// Row 2: Tokyo (35.7, 139.7) -> Honolulu (21.3, -157.8) crosses ±180° eastward!
	// Row 3: Honolulu (21.3, -157.8) -> Tokyo (35.7, 139.7) crosses ±180° westward!
	// Row 4: Self-link at Male' (4.1755, 73.5093) -> (4.1755, 73.5093).
	// Row 5: Normal non-dateline route London (51.5, -0.1) -> Male' (4.2, 73.5).
	s.Cells = map[string]string{
		"A1": "FromLat", "B1": "FromLon", "C1": "ToLat", "D1": "ToLon", "E1": "Weight", "F1": "Route",
		"A2": "35.7", "B2": "139.7", "C2": "21.3", "D2": "-157.8", "E2": "120", "F2": "Tokyo to Honolulu",
		"A3": "21.3", "B3": "-157.8", "C3": "35.7", "D3": "139.7", "E3": "80", "F3": "Honolulu to Tokyo",
		"A4": "4.1755", "B4": "73.5093", "C4": "4.1755", "D4": "73.5093", "E4": "45", "F4": "Local Hub މާލެ",
		"A5": "51.5", "B5": "-0.1", "C5": "4.2", "D5": "73.5", "E5": "60", "F5": "London to Male",
	}
	chart := Chart{
		Schema: ChartSchema,
		ID:     "arcs-1",
		Type:   "arcmap",
		Range:  "A1:F5",
		Title:  "Pacific & Regional Flows",
		Map: &MapOptions{
			Preset:     "edzet-regions-v1",
			FromLat:    "A",
			FromLon:    "B",
			ToLat:      "C",
			ToLon:      "D",
			Weight:     "E",
			Label:      "F",
			Directed:   true,
			Projection: geomaps.Equirectangular,
			CenterLon:  0,
			CenterLat:  0,
			Zoom:       0,
			Width:      720,
			Height:     420,
		},
	}
	p, err := PreviewChartContext(ctx, wb, s, chart)
	if err != nil {
		t.Fatalf("arcmap preview failed: %v", err)
	}
	if p.Map.ArcCount != 4 || p.Map.DatelineSplitCount != 2 || p.Map.SelfLinkCount != 1 {
		t.Fatalf("unexpected arc summary: %+v", p.Map)
	}

	// Verify Tokyo -> Honolulu splits into 2 edge segments and NEVER crosses x in [100, 600] (prime meridian)!
	tokyoHonolulu := p.geoMap.arcs[0]
	if !tokyoHonolulu.DatelineSplit || len(tokyoHonolulu.Segments) != 2 {
		t.Fatalf("expected 2 dateline-split segments for Tokyo->Honolulu, got %+v", tokyoHonolulu)
	}
	// Segment 0 must stay on the eastern edge (x > 600); Segment 1 on the western edge (x < 100).
	for _, pt := range tokyoHonolulu.Segments[0] {
		if pt.X < 600 || pt.X > 720.01 {
			t.Fatalf("Tokyo->Honolulu segment 0 crossed interior of map: x=%.2f", pt.X)
		}
	}
	for _, pt := range tokyoHonolulu.Segments[1] {
		if pt.X < -0.01 || pt.X > 100 {
			t.Fatalf("Tokyo->Honolulu segment 1 crossed interior of map: x=%.2f", pt.X)
		}
	}
	// Verify reverse Honolulu -> Tokyo splits cleanly westward (seg 0 on west edge, seg 1 on east edge).
	honoluluTokyo := p.geoMap.arcs[1]
	if !honoluluTokyo.DatelineSplit || len(honoluluTokyo.Segments) != 2 {
		t.Fatalf("expected 2 dateline-split segments for Honolulu->Tokyo, got %+v", honoluluTokyo)
	}
	for _, pt := range honoluluTokyo.Segments[0] {
		if pt.X > 100 {
			t.Fatalf("Honolulu->Tokyo segment 0 crossed interior: x=%.2f", pt.X)
		}
	}
	for _, pt := range honoluluTokyo.Segments[1] {
		if pt.X < 600 {
			t.Fatalf("Honolulu->Tokyo segment 1 crossed interior: x=%.2f", pt.X)
		}
	}
	// Verify self-link tagged explicitly with projected anchor.
	selfArc := p.geoMap.arcs[2]
	if !selfArc.SelfLink || selfArc.Anchor == nil {
		t.Fatalf("expected explicit self-link with anchor, got %+v", selfArc)
	}

	// Verify SVG contains directional arrowhead marker, dateline split annotation, self-link loop, and attribution.
	svg, err := ChartSVG(chart, p)
	if err != nil {
		t.Fatalf("arcmap SVG failed: %v", err)
	}
	if err := xml.Unmarshal(svg, new(struct{})); err != nil {
		t.Fatalf("malformed arcmap SVG: %v", err)
	}
	svgStr := string(svg)
	for _, want := range []string{`id="map-arc-arrow"`, `marker-end="url(#map-arc-arrow)"`, `dateline split`, `self-link`, `Attribution:`} {
		if !strings.Contains(svgStr, want) {
			t.Fatalf("arcmap SVG missing %q", want)
		}
	}

	// Verify region-key mode (fromKey / toKey) with self-link and unmatched diagnostic.
	s2 := NewSheet("KeyArcs", false)
	wb.Sheets = append(wb.Sheets, s2)
	s2.Cells = map[string]string{
		"A1": "From", "B1": "To", "C1": "Trips",
		"A2": "'007", "B2": "'008", "C2": "14", // East Outpost (177.25) -> West Outpost (-177.25) crosses dateline!
		"A3": "'003", "B3": "'003", "C3": "9", // Self-link
		"A4": "'003", "B4": "'missing", "C4": "2",
	}
	keyArcChart := Chart{
		Schema: ChartSchema,
		ID:     "arcs-key",
		Type:   "arcmap",
		Range:  "A1:C4",
		Map: &MapOptions{
			Preset:   DefaultMapPreset,
			FromKey:  "A",
			ToKey:    "B",
			Weight:   "C",
			Directed: true,
		},
	}
	kp, err := PreviewChartContext(ctx, wb, s2, keyArcChart)
	if err != nil {
		t.Fatalf("key arcmap failed: %v", err)
	}
	if kp.Map.ArcCount != 2 || kp.Map.DatelineSplitCount != 1 || kp.Map.SelfLinkCount != 1 || kp.Map.UnmatchedRowCount != 1 {
		t.Fatalf("unexpected key arcmap summary: %+v", kp.Map)
	}
}

func makeSyntheticLargeGeoJSON(ringPositions, extraFeatures int) []byte {
	var buf bytes.Buffer
	buf.WriteString(`{"type":"FeatureCollection","features":[`)
	// Feature 0: large high-resolution circular polygon with ringPositions positions.
	buf.WriteString(`{"type":"Feature","id":"mega-0","properties":{"name":"Mega Atoll"},"geometry":{"type":"Polygon","coordinates":[[`)
	n := ringPositions - 1
	for i := 0; i <= n; i++ {
		if i > 0 {
			buf.WriteByte(',')
		}
		theta := 2 * math.Pi * float64(i%n) / float64(n)
		lon := 10.0 + 18.0*math.Cos(theta)
		lat := 5.0 + 14.0*math.Sin(theta)
		fmt.Fprintf(&buf, `[%.6f,%.6f]`, lon, lat)
	}
	buf.WriteString(`]]}}`)
	// Extra features: grid of small non-overlapping polygons.
	for i := 0; i < extraFeatures; i++ {
		col := i % 100
		row := i / 100
		lon := -170.0 + float64(col)*3.2
		lat := -70.0 + float64(row)*2.5
		fmt.Fprintf(&buf, `,{"type":"Feature","id":"f%04d","properties":{"name":"Zone %04d"},"geometry":{"type":"Polygon","coordinates":[[[%.3f,%.3f],[%.3f,%.3f],[%.3f,%.3f],[%.3f,%.3f],[%.3f,%.3f]]]}}`,
			i+1, i+1, lon, lat, lon+1.2, lat, lon+1.2, lat+1.2, lon, lat+1.2, lon, lat)
	}
	buf.WriteString(`]}`)
	return buf.Bytes()
}

func TestMapBytePagedSceneAndExactReassembly(t *testing.T) {
	t.Parallel()
	// 10,000-position ring + 1,500 features -> guaranteed multi-page stream with chunked mega polygon!
	geo := makeSyntheticLargeGeoJSON(10000, 1500)
	sum := sha256.Sum256(geo)
	hashHex := hex.EncodeToString(sum[:])

	ctx := WithMapAssetLoader(context.Background(), func(_ context.Context, assetPath string) ([]byte, error) {
		if assetPath != "maps/large.geojson" {
			return nil, fmt.Errorf("unexpected asset %q", assetPath)
		}
		return geo, nil
	})
	wb := NewWorkbook("Large", false)
	s := wb.Sheets[0]
	s.Cells["A1"] = "ID"
	s.Cells["B1"] = "Value"
	s.Cells["A2"] = "mega-0"
	s.Cells["B2"] = "100"
	for i := 1; i <= 200; i++ {
		r := strconv.Itoa(i + 2)
		s.Cells["A"+r] = fmt.Sprintf("f%04d", i)
		s.Cells["B"+r] = strconv.Itoa(i * 3)
	}

	chart := Chart{
		Schema: ChartSchema,
		ID:     "large-map",
		Type:   "geomap",
		Range:  "A1:B202",
		Map: &MapOptions{
			AssetPath:      "maps/large.geojson",
			AssetHash:      hashHex,
			Source:         "Synthetic large benchmark dataset",
			License:        "AGPL-3.0-only",
			DatasetVersion: "1",
			Key:            "A",
			Value:          "B",
			Tolerance:      0, // Keep all 10,000 positions intact!
		},
	}
	p, err := PreviewChartContext(ctx, wb, s, chart)
	if err != nil {
		t.Fatalf("large map preview failed: %v", err)
	}
	if p.Map.FeatureCount != 1501 || p.Map.MatchedCount != 201 || p.Map.AssetHash != hashHex {
		t.Fatalf("unexpected large map summary: %+v", p.Map)
	}
	if p.CacheBytes() < 200_000 {
		t.Fatalf("CacheBytes should account for projected scene geometry, got %d", p.CacheBytes())
	}

	// Stream EVERY page and verify strict JSON byte limit (<= MaxMapPageBytes < 224 KiB)
	// and exact ring/point reassembly!
	const bridgeCap = 224 << 10
	type markKey struct{ feature, part, pathIdx int }
	reassembled := map[markKey][]geomaps.Point{}
	var allDiags []MapDiagnostic
	offset, seq, pages, maxBytes := 0, 0, 0, 0
	for {
		page, err := p.MapPage(ctx, seq, offset)
		if err != nil {
			t.Fatalf("MapPage seq=%d offset=%d failed: %v", seq, offset, err)
		}
		raw, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) > MaxMapPageBytes || len(raw) > bridgeCap {
			t.Fatalf("page %d exceeded limit: %d > %d", seq, len(raw), MaxMapPageBytes)
		}
		if len(raw) > maxBytes {
			maxBytes = len(raw)
		}
		for _, mk := range page.Marks {
			if mk.PointTotal > 0 {
				key := markKey{mk.Feature, mk.Part, mk.PathOffset}
				if len(reassembled[key]) != mk.PointOffset {
					t.Fatalf("chunk out of order for %+v: have %d, got offset %d", key, len(reassembled[key]), mk.PointOffset)
				}
				reassembled[key] = append(reassembled[key], mk.Paths[0]...)
			} else {
				for pIdx, ring := range mk.Paths {
					key := markKey{mk.Feature, mk.Part, pIdx}
					reassembled[key] = append(reassembled[key], ring...)
				}
			}
		}
		allDiags = append(allDiags, page.Diagnostics...)
		pages++
		seq++
		if page.NextOffset == nil {
			break
		}
		offset = *page.NextOffset
	}
	if pages < 3 {
		t.Fatalf("expected multi-page stream for 10k-pos + 1.5k features, got %d pages", pages)
	}
	// Verify every single original mark ring matches reassembled points bit-for-bit!
	for _, orig := range p.geoMap.marks {
		for pIdx, ring := range orig.Paths {
			got := reassembled[markKey{orig.Feature, orig.Part, pIdx}]
			if !slices.Equal(got, ring) {
				t.Fatalf("reassembled ring mismatch for feature=%d part=%d path=%d: got %d pts, want %d pts", orig.Feature, orig.Part, pIdx, len(got), len(ring))
			}
		}
	}
	if len(allDiags) != len(p.geoMap.diagnostics) {
		t.Fatalf("diagnostic reassembly mismatch: got %d, want %d", len(allDiags), len(p.geoMap.diagnostics))
	}
	t.Logf("streamed %d pages, max page JSON = %d bytes (limit %d)", pages, maxBytes, MaxMapPageBytes)
}

func TestMapCameraRoundTripAndXLSXOmission(t *testing.T) {
	t.Parallel()
	wb := NewWorkbook("Cam", false)
	s := wb.Sheets[0]
	s.Cells = map[string]string{
		"A1": "ID", "B1": "Val", "C1": "Lat", "D1": "Lon",
		"A2": "'001", "B2": "15", "C2": "4.2", "D2": "73.5",
		"A3": "'003", "B3": "0", "C3": "21.3", "D3": "-157.8",
	}
	origMap := &MapOptions{
		Preset:         DefaultMapPreset,
		Key:            "A",
		Value:          "B",
		Projection:     geomaps.Mercator,
		CenterLon:      73.51,
		CenterLat:      4.18,
		Zoom:           7.5,
		Width:          960,
		Height:         540,
		Tolerance:      0.5,
		ScaleMode:      "diverging",
		DatasetVersion: "1",
	}
	s.Charts = []Chart{
		{Schema: ChartSchema, ID: "m-geo", Type: "geomap", Range: "A1:B3", Title: "Mercator Camera", Map: origMap},
		{Schema: ChartSchema, ID: "m-mk", Type: "markermap", Range: "C1:D3", Map: &MapOptions{Preset: DefaultMapPreset, Lat: "C", Lon: "D", ClusterRadius: 16}},
		{Schema: ChartSchema, ID: "m-arc", Type: "arcmap", Range: "A1:B3", Map: &MapOptions{Preset: DefaultMapPreset, FromKey: "A", ToKey: "A"}},
	}
	// Fix arcmap to use distinct columns A and C or valid range.
	s.Charts[2] = Chart{
		Schema: ChartSchema,
		ID:     "m-arc",
		Type:   "arcmap",
		Range:  "A1:D3",
		Map:    &MapOptions{Preset: DefaultMapPreset, FromLat: "C", FromLon: "D", ToLat: "A", ToLon: "B"},
	}
	// Make row 2/3 valid coords for m-arc too by using columns E..H.
	s.Cells["E1"], s.Cells["F1"], s.Cells["G1"], s.Cells["H1"] = "FLat", "FLon", "TLat", "TLon"
	s.Cells["E2"], s.Cells["F2"], s.Cells["G2"], s.Cells["H2"] = "35.7", "139.7", "21.3", "-157.8"
	s.Charts[2] = Chart{
		Schema: ChartSchema,
		ID:     "m-arc",
		Type:   "arcmap",
		Range:  "E1:H2",
		Map:    &MapOptions{Preset: DefaultMapPreset, FromLat: "E", FromLon: "F", ToLat: "G", ToLon: "H", Directed: true},
	}

	// Stored YAML/JSON round-trip preserves exact camera settings.
	stored, err := Stored(wb)
	if err != nil {
		t.Fatalf("Stored failed: %v", err)
	}
	reopened := FromStored(stored)
	got := reopened.Sheets[0].Charts[0].Map
	if got == nil || *got != *origMap {
		t.Fatalf("camera round-trip mismatch:\n got: %+v\nwant: %+v", got, origMap)
	}
	// Clone produces an independent MapOptions copy.
	cloned := reopened.Clone()
	cloned.Sheets[0].Charts[0].Map.Zoom = 12
	if reopened.Sheets[0].Charts[0].Map.Zoom != 7.5 {
		t.Fatal("Workbook.Clone aliased Chart.Map")
	}

	// XLSX export emits map_chart omission losses while preserving source cells!
	var xlsxBuf bytes.Buffer
	report, err := WriteXLSXWithReport(&xlsxBuf, reopened)
	if err != nil {
		t.Fatalf("WriteXLSXWithReport failed: %v", err)
	}
	mapLosses := 0
	for _, loss := range report.Losses {
		if loss.Code == "map_chart" {
			mapLosses++
		}
	}
	if mapLosses != 3 {
		t.Fatalf("expected 3 map_chart XLSX omission losses, got %d (%+v)", mapLosses, report.Losses)
	}
	imported, err := ReadXLSX(xlsxBuf.Bytes())
	if err != nil {
		t.Fatalf("ReadXLSX failed: %v", err)
	}
	if imported.Sheets[0].Cells["B2"] != "15" || imported.Sheets[0].Cells["F2"] != "139.7" {
		t.Fatalf("XLSX export dropped source cells: %+v", imported.Sheets[0].Cells)
	}
}

func TestMapValidationErrors(t *testing.T) {
	t.Parallel()
	base := Chart{
		Schema: ChartSchema,
		ID:     "m",
		Type:   "geomap",
		Range:  "A1:D5",
		Map:    &MapOptions{Preset: DefaultMapPreset, Key: "A", Value: "B"},
	}
	if err := ValidateChart(base); err != nil {
		t.Fatalf("valid geomap rejected: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*Chart)
	}{
		{"nil map", func(c *Chart) { c.Map = nil }},
		{"rows orientation", func(c *Chart) { c.Orientation = "rows" }},
		{"preset and assetPath", func(c *Chart) { c.Map.AssetPath = "a.geojson" }},
		{"unknown preset", func(c *Chart) { c.Map.Preset = "nonexistent-v9" }},
		{"traversal path", func(c *Chart) { c.Map.Preset = ""; c.Map.AssetPath = "../secret.geojson" }},
		{"abs path", func(c *Chart) { c.Map.Preset = ""; c.Map.AssetPath = "/etc/hosts.geojson" }},
		{"url path", func(c *Chart) { c.Map.Preset = ""; c.Map.AssetPath = "https://example.com/a.geojson" }},
		{"non-geojson ext", func(c *Chart) { c.Map.Preset = ""; c.Map.AssetPath = "maps/data.txt" }},
		{"bad hash", func(c *Chart) { c.Map.AssetHash = "not-a-sha256" }},
		{"bad projection", func(c *Chart) { c.Map.Projection = "robinson" }},
		{"zoom>22", func(c *Chart) { c.Map.Zoom = 23 }},
		{"tolerance>8", func(c *Chart) { c.Map.Tolerance = 9 }},
		{"overlapping role", func(c *Chart) { c.Map.Value = "A" }},
		{"extra map conflict", func(c *Chart) { c.Extra = map[string]any{"map": "x"} }},
		{"map on column", func(c *Chart) { c.Type = "column" }},
		{"markermap mixed key+lat", func(c *Chart) {
			c.Type = "markermap"
			c.Map = &MapOptions{Preset: DefaultMapPreset, Key: "A", Lat: "B", Lon: "C"}
		}},
		{"arcmap missing toLon", func(c *Chart) {
			c.Type = "arcmap"
			c.Map = &MapOptions{FromLat: "A", FromLon: "B", ToLat: "C"}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := base
			c.Map = base.Map.Clone()
			tc.mutate(&c)
			if err := ValidateChart(c); err == nil {
				t.Fatalf("expected validation failure for %s", tc.name)
			}
		})
	}
}

func BenchmarkMapPreviewAndPage(b *testing.B) {
	// 10k-position polygon + 2k features benchmark.
	geo := makeSyntheticLargeGeoJSON(10000, 2000)
	ctx := WithMapAssetLoader(context.Background(), func(_ context.Context, _ string) ([]byte, error) {
		return geo, nil
	})
	wb := NewWorkbook("Bench", false)
	s := wb.Sheets[0]
	s.Cells["A1"] = "ID"
	s.Cells["B1"] = "Value"
	s.Cells["A2"] = "mega-0"
	s.Cells["B2"] = "100"
	for i := 1; i <= 500; i++ {
		r := strconv.Itoa(i + 2)
		s.Cells["A"+r] = fmt.Sprintf("f%04d", i)
		s.Cells["B"+r] = strconv.Itoa(i)
	}
	chart := Chart{
		Schema: ChartSchema,
		ID:     "bench-map",
		Type:   "geomap",
		Range:  "A1:B502",
		Map: &MapOptions{
			AssetPath:      "bench/world.geojson",
			Source:         "Synthetic benchmark fixture",
			License:        "AGPL-3.0-only",
			DatasetVersion: "1",
			Key:            "A",
			Value:          "B",
			Tolerance:      0.25,
		},
	}

	// Warm dataset cache once so the benchmark measures projection + join + byte-paging
	// cleanly (matching interactive camera/data updates).
	if _, err := PreviewChartContext(ctx, wb, s, chart); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	var lastPages, lastMaxPageBytes int
	for i := 0; i < b.N; i++ {
		p, err := PreviewChartContext(ctx, wb, s, chart)
		if err != nil {
			b.Fatal(err)
		}
		offset, seq, pages, maxBytes := 0, 0, 0, 0
		for {
			page, err := p.MapPage(ctx, seq, offset)
			if err != nil {
				b.Fatal(err)
			}
			raw, err := json.Marshal(page)
			if err != nil {
				b.Fatal(err)
			}
			if len(raw) > MaxMapPageBytes {
				b.Fatalf("page %d exceeded %d: %d", seq, MaxMapPageBytes, len(raw))
			}
			if len(raw) > maxBytes {
				maxBytes = len(raw)
			}
			pages++
			seq++
			if page.NextOffset == nil {
				break
			}
			offset = *page.NextOffset
		}
		lastPages = pages
		lastMaxPageBytes = maxBytes
	}
	b.ReportMetric(float64(lastPages), "pages/op")
	b.ReportMetric(float64(lastMaxPageBytes), "max-page-bytes")
}
