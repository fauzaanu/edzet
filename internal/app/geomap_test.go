package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
	"edzet/internal/spreadsheets/geomaps"
)

func TestGeoMapAuthorizedAssetConfinementAndSecurity(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, folder, _ := spreadsheetWorkspace(t)
	doc := must[WorkbookDocument](t)(w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{Title: "LocalMap", SheetName: "Data"}))
	doc.Workbook.Sheets[0].Cells = map[string]string{
		"A1": "ID", "B1": "Val",
		"A2": "'001", "B2": "42",
		"A3": "'002", "B3": "0",
	}
	saved := must[WorkbookSaved](t)(w.SaveWorkbook(ctx, doc.ID, doc.Version, doc.Workbook))
	target := ChartTarget{ID: doc.ID, Sheet: "Data"}

	// Create authorized local GeoJSON file strictly inside the project folder.
	localGeo := []byte(`{"type":"FeatureCollection","features":[
{"type":"Feature","id":"001","properties":{"name":"ރަށް Alpha"},"geometry":{"type":"Polygon","coordinates":[[[72.5,3.5],[73.5,3.5],[73.5,4.5],[72.5,4.5],[72.5,3.5]]]}},
{"type":"Feature","id":"002","properties":{"name":"Island Beta"},"geometry":{"type":"Polygon","coordinates":[[[73.6,3.5],[74.2,3.5],[74.2,4.5],[73.6,4.5],[73.6,3.5]]]}}
]}`)
	sum := sha256.Sum256(localGeo)
	localHash := hex.EncodeToString(sum[:])

	mapsDir := filepath.Join(folder.Path, "maps")
	if err := os.MkdirAll(mapsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mapsDir, "local.geojson"), localGeo, 0o644); err != nil {
		t.Fatal(err)
	}

	// Authorized load succeeds and populates SHA-256 AssetHash + attribution.
	prof := must[ChartProfile](t)(w.ProfileRange(ctx, ChartProfileRequest{
		ChartTarget: target,
		Type:        "geomap",
		Range:       "A1:B3",
		Map: &spreadsheets.MapOptions{
			AssetPath:      "maps/local.geojson",
			Source:         "Project local survey",
			License:        "CC-BY-4.0",
			DatasetVersion: "2",
			Key:            "A",
			Value:          "B",
		},
	}))
	if prof.Profile.Map == nil || prof.Profile.Map.AssetHash != localHash || prof.Profile.Map.MatchedCount != 2 || prof.Profile.Map.ZeroValueCount != 1 {
		t.Fatalf("unexpected local map profile: %+v", prof.Profile.Map)
	}

	// Matching AssetHash succeeds; mismatched AssetHash fails!
	if _, err := w.ProfileRange(ctx, ChartProfileRequest{
		ChartTarget: target,
		Type:        "geomap",
		Range:       "A1:B3",
		Map: &spreadsheets.MapOptions{
			AssetPath: "maps/local.geojson",
			AssetHash: strings.Repeat("0", 64),
			Key:       "A",
			Value:     "B",
		},
	}); err == nil {
		t.Fatal("accepted mismatched assetHash")
	}

	// Create outside file + escaping symlink + oversize (> 8 MiB) file!
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.geojson")
	if err := os.WriteFile(outsideFile, localGeo, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(mapsDir, "escape.geojson")); err != nil {
		t.Fatal(err)
	}
	oversize := bytes.Repeat([]byte(" "), MaxMapAssetBytes+64)
	if err := os.WriteFile(filepath.Join(mapsDir, "huge.geojson"), oversize, 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		path string
	}{
		{"traversal", "../secret.geojson"},
		{"nested traversal", "maps/../../secret.geojson"},
		{"absolute path", outsideFile},
		{"url scheme", "https://example.com/world.geojson"},
		{"escaping symlink", "maps/escape.geojson"},
		{"missing file", "maps/does-not-exist.geojson"},
		{"oversize >8MiB", "maps/huge.geojson"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := w.ProfileRange(ctx, ChartProfileRequest{
				ChartTarget: target,
				Type:        "geomap",
				Range:       "A1:B3",
				Map: &spreadsheets.MapOptions{
					AssetPath: tc.path,
					Key:       "A",
					Value:     "B",
				},
			})
			if err == nil {
				t.Fatalf("expected rejection for %s (%q)", tc.name, tc.path)
			}
		})
	}

	// Cross-project AI grant is denied on local map asset!
	otherProjectCtx := ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: "other-project"})
	if _, err := w.ProfileRange(otherProjectCtx, ChartProfileRequest{
		ChartTarget: target,
		Type:        "geomap",
		Range:       "A1:B3",
		Map: &spreadsheets.MapOptions{
			AssetPath: "maps/local.geojson",
			Key:       "A",
			Value:     "B",
		},
	}); err == nil {
		t.Fatal("cross-project grant accessed local map asset")
	}

	// Commit local-asset geomap, reopen, and verify SVG export works cleanly.
	req := ChartPreviewRequest{
		ChartTarget: target,
		Version:     saved.Version,
		Changes: []ChartChange{{
			Op:      "create",
			ChartID: "local-geo",
			Type:    strPtr("geomap"),
			Range:   strPtr("A1:B3"),
			Title:   strPtr("Local Survey"),
			Map: &MapPatch{
				AssetPath:      "maps/local.geojson",
				AssetHash:      localHash,
				Source:         "Project local survey",
				License:        "CC-BY-4.0",
				DatasetVersion: "2",
				Key:            "A",
				Value:          "B",
				CenterLon:      floatPtr(73.3),
				CenterLat:      floatPtr(4.0),
				Zoom:           floatPtr(6),
			},
		}},
	}
	plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
	must[ChartApplied](t)(w.ApplyChartChanges(ctx, ChartApplyRequest{
		ChartPreviewRequest: req,
		PreviewHash:         plan.PreviewHash,
		IdempotencyKey:      "local-map-1",
	}))
	svgFile := must[SpreadsheetFile](t)(w.RenderChart(ctx, ChartRef{ChartTarget: target, ChartID: "local-geo"}))
	if !strings.Contains(string(svgFile.Data), "Project local survey") || !strings.Contains(string(svgFile.Data), "Dataset v2") {
		t.Fatal("local map SVG missing attribution or version")
	}
}

func TestMapChartLifecycleCameraPatchAndExport(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, folder, _ := spreadsheetWorkspace(t)
	doc := must[WorkbookDocument](t)(w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{Title: "Maps", SheetName: "Data", RTL: true}))
	doc.Workbook.Sheets[0].Cells = map[string]string{
		"A1": "ID", "B1": "Score", "C1": "Lat", "D1": "Lon", "E1": "Label",
		"A2": "'001", "B2": "40", "C2": "4.1755", "D2": "73.5093", "E2": "މާލެ Hub",
		"A3": "'003", "B3": "0", "C3": "4.1756", "D3": "73.5094", "E3": "މާލެ Port",
		"A4": "'006", "B4": "12", "C4": "-0.6300", "D4": "73.1580", "E4": "Addu",
		"G1": "FLat", "H1": "FLon", "I1": "TLat", "J1": "TLon", "K1": "W",
		"G2": "35.7", "H2": "139.7", "I2": "21.3", "J2": "-157.8", "K2": "90",
		"G3": "4.17", "H3": "73.51", "I3": "4.17", "J3": "73.51", "K3": "15",
	}
	saved := must[WorkbookSaved](t)(w.SaveWorkbook(ctx, doc.ID, doc.Version, doc.Workbook))
	target := ChartTarget{ID: doc.ID, Sheet: "Data"}

	// Create geomap, markermap, and arcmap atomically.
	req := ChartPreviewRequest{
		ChartTarget: target,
		Version:     saved.Version,
		Changes: []ChartChange{
			{
				Op: "create", ChartID: "geo", Type: strPtr("geomap"), Range: strPtr("A1:B4"), Title: strPtr("Islands"),
				Map: &MapPatch{
					Preset: spreadsheets.DefaultMapPreset, Key: "A", Value: "B",
					Projection: geomaps.Equirectangular, CenterLon: floatPtr(73.2), CenterLat: floatPtr(3.0), Zoom: floatPtr(2),
				},
			},
			{
				Op: "create", ChartID: "mk", Type: strPtr("markermap"), Range: strPtr("C1:E4"), Title: strPtr("Ports"),
				Map: &MapPatch{
					Preset: spreadsheets.DefaultMapPreset, Lat: "C", Lon: "D", Label: "E", ClusterRadius: 12, Zoom: floatPtr(5), CenterLon: floatPtr(73.3), CenterLat: floatPtr(2.0),
				},
			},
			{
				Op: "create", ChartID: "arc", Type: strPtr("arcmap"), Range: strPtr("G1:K3"), Title: strPtr("Routes"),
				Map: &MapPatch{
					Preset: "edzet-regions-v1", FromLat: "G", FromLon: "H", ToLat: "I", ToLon: "J", Weight: "K", Directed: true,
				},
			},
		},
	}
	plan := must[ChartPlan](t)(w.PreviewChart(ctx, req))
	if len(plan.Changes) != 3 || plan.Changes[0].Profile.Map.MatchedCount != 3 || plan.Changes[1].Profile.Map.MarkerClusterCount != 2 || plan.Changes[2].Profile.Map.DatelineSplitCount != 1 || plan.Changes[2].Profile.Map.SelfLinkCount != 1 {
		t.Fatalf("unexpected map plan profiles: %+v", plan.Changes)
	}
	applied := must[ChartApplied](t)(w.ApplyChartChanges(ctx, ChartApplyRequest{
		ChartPreviewRequest: req,
		PreviewHash:         plan.PreviewHash,
		IdempotencyKey:      "map-create-1",
	}))
	if !slices.Contains(applied.Changes[0].Fields, "map") {
		t.Fatalf("missing map field in receipt: %+v", applied.Changes[0])
	}

	// Reopen from disk and patch camera settings (zoom, center, projection, tolerance) WITHOUT re-sending preset/key!
	reopened := NewWorkspace(w.store, nil)
	must[model.OpenFolder](t)(reopened.OpenFolder(ctx, folder.Path))
	camPatch := ChartPreviewRequest{
		ChartTarget: target,
		Version:     applied.Version,
		Changes: []ChartChange{
			{
				Op: "patch", ChartID: "geo",
				Map: &MapPatch{
					Projection: geomaps.Mercator,
					CenterLon:  floatPtr(73.3005),
					CenterLat:  floatPtr(2.0005),
					Zoom:       floatPtr(10),
					Tolerance:  floatPtr(0.25),
				},
			},
			{Op: "clone", ChartID: "geo-copy", SourceID: "geo"},
			{Op: "reorder", ChartID: "arc", Position: intPtr(0)},
			{Op: "delete", ChartID: "mk"},
		},
	}
	camPlan := must[ChartPlan](t)(reopened.PreviewChart(ctx, camPatch))
	camApplied := must[ChartApplied](t)(reopened.ApplyChartChanges(ctx, ChartApplyRequest{
		ChartPreviewRequest: camPatch,
		PreviewHash:         camPlan.PreviewHash,
		IdempotencyKey:      "map-cam-2",
	}))

	// Verify camera persisted cleanly across another reopen.
	reopened2 := NewWorkspace(w.store, nil)
	must[model.OpenFolder](t)(reopened2.OpenFolder(ctx, folder.Path))
	detail := must[ChartDetail](t)(reopened2.GetChart(ctx, ChartRef{ChartTarget: target, ChartID: "geo"}))
	if detail.Version != camApplied.Version || detail.Chart.Map.Preset != spreadsheets.DefaultMapPreset || detail.Chart.Map.Key != "A" || detail.Chart.Map.Projection != geomaps.Mercator || detail.Chart.Map.Zoom != 10 || detail.Chart.Map.Tolerance != 0.25 {
		t.Fatalf("camera patch did not persist cleanly: %+v", detail.Chart.Map)
	}

	// Verify partial map patch (only Projection) preserves saved CenterLon, CenterLat, Zoom, Tolerance.
	partialPatch := ChartPreviewRequest{
		ChartTarget: target,
		Version:     camApplied.Version,
		Changes: []ChartChange{{
			Op: "patch", ChartID: "geo",
			Map: &MapPatch{Projection: geomaps.Equirectangular},
		}},
	}
	partialPlan := must[ChartPlan](t)(reopened2.PreviewChart(ctx, partialPatch))
	if partialPlan.Changes[0].After.Map.CenterLon != 73.3005 || partialPlan.Changes[0].After.Map.CenterLat != 2.0005 || partialPlan.Changes[0].After.Map.Zoom != 10 || partialPlan.Changes[0].After.Map.Tolerance != 0.25 {
		t.Fatalf("partial map patch zeroed saved camera fields: %+v", partialPlan.Changes[0].After.Map)
	}

	// Verify bind rejects Map field.
	if _, err := reopened2.PreviewChart(ctx, ChartPreviewRequest{
		ChartTarget: target,
		Version:     camApplied.Version,
		Changes: []ChartChange{{
			Op: "bind", ChartID: "geo", Range: strPtr("A1:B4"),
			Map: &MapPatch{Zoom: floatPtr(4)},
		}},
	}); err == nil {
		t.Fatal("bind accepted map options")
	}

	// Verify disk SVG export for both geomap and arcmap.
	exports := NewExports(reopened2, folder.Path)
	for _, id := range []string{"geo", "arc"} {
		exp := must[model.ExportResult](t)(exports.ExportChart(ctx, ChartExportRequest{
			ChartRef: ChartRef{ChartTarget: target, ChartID: id},
			Format:   "svg",
		}, "map-"+id+".svg"))
		diskSVG := must[[]byte](t)(os.ReadFile(filepath.Join(folder.Path, "exports", exp.Path)))
		if err := xml.Unmarshal(diskSVG, new(struct{})); err != nil {
			t.Fatalf("%s malformed SVG: %v", id, err)
		}
		if !strings.Contains(string(diskSVG), "Attribution:") {
			t.Fatalf("%s exported SVG missing attribution", id)
		}
	}
}

func TestChartJobsMapPagingConflictAndCancellation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, folder, _ := spreadsheetWorkspace(t)
	doc := must[WorkbookDocument](t)(w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{Title: "JobMap", SheetName: "Data"}))
	doc.Workbook.Sheets[0].Cells = map[string]string{
		"A1": "ID", "B1": "Val",
		"A2": "'001", "B2": "10",
		"A3": "'002", "B3": "20",
		"A4": "'003", "B4": "0",
		"A5": "'999", "B5": "5",
	}
	saved := must[WorkbookSaved](t)(w.SaveWorkbook(ctx, doc.ID, doc.Version, doc.Workbook))

	// Also verify local project asset loads through ChartJobs.Open!
	localPath := filepath.Join(folder.Path, "atolls.geojson")
	localGeo := []byte(`{"type":"FeatureCollection","features":[
{"type":"Feature","id":"001","properties":{"name":"ރަށް A"},"geometry":{"type":"Polygon","coordinates":[[[72,3],[74,3],[74,5],[72,5],[72,3]]]}},
{"type":"Feature","id":"002","properties":{"name":"ރަށް B"},"geometry":{"type":"Polygon","coordinates":[[[179,-2],[-179,-2],[-179,2],[179,2],[179,-2]]]}},
{"type":"Feature","id":"003","properties":{"name":"Harbour މާލެ"},"geometry":{"type":"Polygon","coordinates":[[[73.4,4.1],[73.6,4.1],[73.6,4.3],[73.4,4.3],[73.4,4.1]]]}}
]}`)
	if err := os.WriteFile(localPath, localGeo, 0o644); err != nil {
		t.Fatal(err)
	}

	jobs := NewChartJobs(w)
	spec := &spreadsheets.Chart{
		Schema: spreadsheets.ChartSchema,
		ID:     "job-map",
		Type:   "geomap",
		Range:  "A1:B5",
		Map: &spreadsheets.MapOptions{
			AssetPath: "atolls.geojson",
			Key:       "A",
			Value:     "B",
		},
	}
	info := must[ChartJobInfo](t)(jobs.Open(ctx, ChartJobRequest{
		ID:      doc.ID,
		Version: saved.Version,
		Sheet:   "Data",
		Spec:    spec,
	}))
	if info.Profile.Map == nil || info.Profile.Map.MatchedCount != 3 || info.Profile.Map.UnmatchedRowCount != 1 {
		t.Fatalf("unexpected open info: %+v", info.Profile.Map)
	}

	// Stream all map pages and verify <= maxChartResponse (224 KiB).
	var marks []spreadsheets.MapRegionMark
	var diags []spreadsheets.MapDiagnostic
	offset, seq := 0, 0
	for {
		page := must[spreadsheets.MapScenePage](t)(jobs.MapPage(ctx, ChartMapPageRequest{
			ChartJobRef: info.ChartJobRef,
			Sequence:    seq,
			Offset:      offset,
		}))
		raw, err := json.Marshal(page)
		if err != nil || len(raw) > maxChartResponse {
			t.Fatalf("map page %d exceeded maxChartResponse (%d > %d): %v", seq, len(raw), maxChartResponse, err)
		}
		marks = append(marks, page.Marks...)
		diags = append(diags, page.Diagnostics...)
		seq++
		if page.NextOffset == nil {
			break
		}
		offset = *page.NextOffset
	}
	if len(marks) < 3 || len(diags) != 1 || diags[0].Code != "unmatched-row" {
		t.Fatalf("unexpected map page contents: marks=%d diags=%+v", len(marks), diags)
	}

	// Dirty delta updates map summary without saving.
	dirty := must[ChartJobInfo](t)(jobs.Open(ctx, ChartJobRequest{
		ID:      doc.ID,
		Version: saved.Version,
		Sheet:   "Data",
		Spec:    spec,
		Deltas:  []ChartCellDelta{{Ref: "B2", Raw: "0"}},
	}))
	if dirty.Profile.Map.ZeroValueCount != 2 || dirty.Profile.Fingerprint == info.Profile.Fingerprint {
		t.Fatalf("dirty delta did not update map preview: %+v", dirty.Profile.Map)
	}

	// Project scope check, cancellation, backpressure, and version conflict.
	denied := ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: "other-project"})
	if _, err := jobs.MapPage(denied, ChartMapPageRequest{ChartJobRef: info.ChartJobRef}); err == nil {
		t.Fatal("scope bypass on MapPage")
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := jobs.MapPage(cancelCtx, ChartMapPageRequest{ChartJobRef: info.ChartJobRef}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	jobs.workers <- struct{}{}
	jobs.workers <- struct{}{}
	if _, err := jobs.MapPage(ctx, ChartMapPageRequest{ChartJobRef: info.ChartJobRef}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable backpressure, got %v", err)
	}
	<-jobs.workers
	<-jobs.workers

	must[WriteRangeResult](t)(w.WriteRange(ctx, WriteRangeRequest{
		ID: doc.ID, Version: saved.Version, Range: "B2", Values: [][]string{{"55"}},
	}))
	if _, err := jobs.MapPage(ctx, ChartMapPageRequest{ChartJobRef: info.ChartJobRef}); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale map handle accepted: %v", err)
	}
	if err := jobs.Release(dirty.ChartJobRef); err != nil {
		t.Fatal(err)
	}
}

func floatPtr(v float64) *float64 { return &v }
