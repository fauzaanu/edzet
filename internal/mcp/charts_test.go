package mcp

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
)

func TestChartToolsFullStdio(t *testing.T) {
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())
	dir := t.TempDir()
	session := stdioFull(t, dir)
	doc := decode[sheetList](t, successful(t, session, "create_spreadsheet", `{"title":"Chart","sheetName":"Data"}`))
	written := decode[app.WriteRangeResult](t, successful(t, session, "write_range", `{`+versioned(doc.ID, doc.Version)+`,"range":"A1","values":[["Name","Value"],["މާލެ","2"],["West","=1/0"],["North","0"]]}`))
	target := `"id":"` + doc.ID + `","sheet":"Data"`
	profile := decode[app.ChartProfile](t, successful(t, session, "profile_range", `{`+target+`,"range":"A1:B4"}`))
	if profile.Profile.Included != 2 || profile.Profile.Excluded["error"] != 1 {
		t.Fatal(profile)
	}
	request := versioned(doc.ID, written.Version) + `,"sheet":"Data","changes":[{"op":"create","chartId":"one","type":"column","range":"A1:B4","title":"Data & <sample>"}]`
	plan := decode[app.ChartPlan](t, successful(t, session, "preview_chart", `{`+request+`}`))
	if len(plan.PreviewHash) != 64 || plan.Changes[0].Profile.Fingerprint != profile.Profile.Fingerprint {
		t.Fatal(plan)
	}
	apply := `{` + request + `,"previewHash":"` + plan.PreviewHash + `","idempotencyKey":"retry"}`
	applied := decode[app.ChartApplied](t, successful(t, session, "apply_chart_changes", apply))
	if applied.Version != written.Version+1 || applied.RevisionID == "" {
		t.Fatal(applied)
	}
	if decode[app.ChartApplied](t, successful(t, session, "apply_chart_changes", apply)).Version != applied.Version {
		t.Fatal("duplicate write")
	}
	listed := decode[app.ChartList](t, successful(t, session, "list_charts", `{`+target+`,"capabilities":true}`))
	if listed.RegistryVersion != spreadsheets.ChartRegistryVersion || len(listed.Capabilities) != len(spreadsheets.ChartCapabilities()) || len(listed.Charts) != 1 || listed.Charts[0].ID != "one" {
		t.Fatal(listed)
	}
	ref := target + `,"chartId":"one"`
	detail := decode[app.ChartDetail](t, successful(t, session, "get_chart", `{`+ref+`}`))
	if detail.Version != applied.Version || detail.Chart.Title != "Data & <sample>" {
		t.Fatal(detail)
	}
	export := decode[model.ExportResult](t, successful(t, session, "export_chart", `{`+ref+`}`))
	if export.MediaType != "image/svg+xml" || !strings.Contains(export.Content, "<svg") || strings.Contains(export.Content, "<sample>") {
		t.Fatal("invalid SVG export")
	}
	wantError(t, call(t, session, "export_chart", `{`+ref+`,"format":"html"}`), model.ErrValidation)
	if os.Getenv("EDZET_TEST_CHART_RENDER") == "1" {
		for _, tc := range []struct{ format, media, signature string }{{"png", "image/png", "\x89PNG"}, {"pdf", "application/pdf", "%PDF-"}} {
			out := decode[model.ExportResult](t, successful(t, session, "export_chart", `{`+ref+`,"format":"`+tc.format+`"}`))
			b, err := base64.StdEncoding.DecodeString(out.Content)
			if err != nil || out.Encoding != "base64" || out.MediaType != tc.media || !bytes.HasPrefix(b, []byte(tc.signature)) {
				t.Fatalf("invalid %s inline result", tc.format)
			}
			dest := "chart." + tc.format
			successful(t, session, "export_chart", `{`+ref+`,"format":"`+tc.format+`","destination":"`+dest+`"}`)
			b, err = os.ReadFile(filepath.Join(dir, "exports", dest))
			if err != nil || !bytes.HasPrefix(b, []byte(tc.signature)) {
				t.Fatalf("invalid %s file", tc.format)
			}
		}
	}
	for _, dest := range []string{"../escape.svg", "bad.html", "/escape.svg"} {
		wantError(t, call(t, session, "export_chart", `{`+ref+`,"destination":"`+dest+`"}`), model.ErrValidation)
	}
	successful(t, session, "export_chart", `{`+ref+`,"destination":"chart.svg"}`)
	data, err := os.ReadFile(filepath.Join(dir, "exports", "chart.svg"))
	if err != nil || string(data) != export.Content {
		t.Fatalf("disk export mismatch, %v", err)
	}
	if !call(t, session, "export_chart", `{`+ref+`,"destination":"chart.svg"}`).IsError {
		t.Fatal("overwrote an existing file")
	}
}

func TestChartToolsHybridAccessAndFollow(t *testing.T) {
	t.Parallel()
	loop, w, _, _, _ := hybridLoopback(t)
	ctx := t.Context()
	doc, err := w.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{Title: "Chart follow", SheetName: "Data"})
	if err != nil {
		t.Fatal(err)
	}
	written, err := w.WriteRange(ctx, app.WriteRangeRequest{ID: doc.ID, Version: doc.Version, Range: "A1", Values: [][]string{{"X", "Y"}, {"A", "3"}}})
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan ai.Event, 32)
	loop.SetFollow(func(event ai.Event) {
		if event.ToolName != searchToolName {
			events <- event
		}
	})
	grant := func(project string, readOnly bool) ai.Access {
		access, revoke := loop.Grant(ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: project, RunID: "chart-run"}), readOnly, nil, nil)
		t.Cleanup(revoke)
		return access
	}
	access := grant(doc.ProjectID, true)
	reader := overHTTP(t, access.URL, access.Token)
	for _, name := range []string{"list_charts", "get_chart", "profile_range", "preview_chart", "run_analysis", "get_analysis"} {
		if !slices.Contains(found(t, reader, `{"names":["edzet_`+name+`"]}`), "edzet_"+name) {
			t.Fatalf("missing read tool %s", name)
		}
	}
	for _, name := range []string{"apply_chart_changes", "export_chart"} {
		if !dispatch(t, reader, name, `{"id":"`+doc.ID+`"}`).IsError {
			t.Fatalf("read-only invoked %s", name)
		}
	}
	request := versioned(doc.ID, written.Version) + `,"sheet":"Data","changes":[{"op":"create","chartId":"one","type":"line","range":"A1:B2","description":"` + strings.Repeat("private", 1700) + `"}]`
	plan := dispatched[app.ChartPlan](t, reader, "preview_chart", `{`+request+`}`)
	if plan.PreviewHash == "" {
		t.Fatal("missing preview hash")
	}
	check := func(tool string) {
		t.Helper()
		var first, last ai.Event
		select {
		case first = <-events:
		default:
			t.Fatal("missing running event")
		}
		select {
		case last = <-events:
		default:
			t.Fatal("missing completion event")
		}
		args := decode[map[string]string](t, []byte(first.Arguments))
		if first.Status != "Running" || last.Status != "Done" || first.ToolName != "edzet_"+tool || first.CallID != last.CallID || first.Scope.ProjectID != doc.ProjectID || len(args) != 4 || args["id"] != doc.ID || args["sheet"] != "Data" || args["range"] != "A1:B2" || args["chartId"] != "one" {
			t.Fatal("bad or unbounded follow payload")
		}
	}
	check("preview_chart")
	analysis := dispatched[app.AnalysisResult](t, reader, "run_analysis", `{`+versioned(doc.ID, written.Version)+`,"spec":{"id":"private","schema":1,"method":"summary","values":["B"],"range":"A1:B2"}}`)
	if analysis.Total < 1 || len(events) != 2 {
		t.Fatal("missing analysis or live events")
	}
	{
		ev, done := <-events, <-events
		if ev.Status != "Running" || done.Status != "Done" || ev.CallID != done.CallID || done.Arguments != "" {
			t.Fatal("unexpected analysis lifecycle")
		}
		args := decode[map[string]string](t, []byte(ev.Arguments))
		if len(args) != 3 || args["id"] != doc.ID || args["sheet"] != "Data" || args["range"] != "A1:B2" {
			t.Fatal("analysis sent more than owner and range")
		}
	}
	denied := grant("different-project", false)
	other := overHTTP(t, denied.URL, denied.Token)
	wantError(t, dispatch(t, other, "list_charts", `{"id":"`+doc.ID+`"}`), model.ErrValidation)
	dispatched[app.ChartList](t, reader, "list_charts", `{"id":"`+doc.ID+`","background":true}`)
	if len(events) != 0 {
		t.Fatal("background or unauthorized call moved the main view")
	}
	access = grant(doc.ProjectID, false)
	writer := overHTTP(t, access.URL, access.Token)
	apply := `{` + request + `,"previewHash":"` + plan.PreviewHash + `","idempotencyKey":"private-retry"}`
	result := dispatched[app.ChartApplied](t, writer, "apply_chart_changes", apply)
	if result.Version != written.Version+1 {
		t.Fatal(result)
	}
	check("apply_chart_changes")
	if !dispatch(t, reader, "apply_chart_changes", apply).IsError {
		t.Fatal("read-only grant replayed mutation")
	}
	if !dispatch(t, reader, "export_chart", `{"id":"`+doc.ID+`","chartId":"one"}`).IsError {
		t.Fatal("read-only grant exported data")
	}
	added, err := w.AddSheet(ctx, app.SheetChange{ID: doc.ID, Version: result.Version, Name: "Report"})
	if err != nil {
		t.Fatal(err)
	}
	cross := versioned(doc.ID, added.Version) + `,"sheet":"Report","changes":[{"op":"create","chartId":"external","type":"column","sourceSheet":"Data","range":"A1:B2"}]`
	preview := dispatched[app.ChartPlan](t, reader, "preview_chart", `{`+cross+`}`)
	if p := preview.Changes[0].Profile; p.SourceSheet != "Data" || p.Included != 1 {
		t.Fatal(p)
	}
	select {
	case event := <-events:
		args := decode[map[string]string](t, []byte(event.Arguments))
		if args["range"] != "" || args["sheet"] != "Report" || args["chartId"] != "external" {
			t.Fatal("follow highlighted source range in owner sheet")
		}
	default:
		t.Fatal("missing chart follow")
	}
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), "private") {
		t.Fatal("result disclosed chart text or retry key")
	}
}

func TestChartCatalogMatchesRegistry(t *testing.T) {
	t.Parallel()
	loop, _, _, _, _ := hybridLoopback(t)
	full := catalog(t, overHTTP(t, loop.URL+"?mode=full", loop.Token))
	hybrid := overHTTP(t, loop.URL, loop.Token)
	var marks []string
	for _, capability := range spreadsheets.ChartCapabilities() {
		marks = append(marks, capability.Value)
	}
	for _, name := range []string{"edzet_preview_chart", "edzet_apply_chart_changes"} {
		found := decode[searchToolsResult](t, successful(t, hybrid, "search_tools", `{"names":["`+name+`"]}`))
		if len(found.Tools) != 1 {
			t.Fatalf("%s was not discoverable", name)
		}
		raw, err := json.Marshal(found.Tools[0])
		if err != nil {
			t.Fatal(err)
		}
		for _, schema := range [][]byte{raw, []byte(full[name])} {
			var tool struct {
				InputSchema struct {
					Properties struct {
						Changes struct {
							Items struct {
								Properties struct {
									Type struct{ Enum []string }
								}
							}
						}
					}
				}
			}
			if err := json.Unmarshal(schema, &tool); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(tool.InputSchema.Properties.Changes.Items.Properties.Type.Enum, marks) {
				t.Fatalf("%s chart marks differ from registry", name)
			}
		}
	}
}

func TestSavedAnalysisStdio(t *testing.T) {
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())
	session := stdioFull(t, t.TempDir())
	doc := decode[sheetList](t, successful(t, session, "create_spreadsheet", `{"title":"Pivot","sheetName":"Data"}`))
	written := decode[app.WriteRangeResult](t, successful(t, session, "write_range", `{`+versioned(doc.ID, doc.Version)+`,"range":"A1","values":[["Name","Count"],["A","2"],["A","3"],["B","=1/0"]]}`))
	target := versioned(doc.ID, written.Version)
	spec := `{"id":"one","method":"pivot","schema":1,"range":"A1:B4","groups":["A"],"values":["B"]}`
	result := decode[app.AnalysisResult](t, successful(t, session, "run_analysis", `{`+target+`,"spec":`+spec+`,"limit":1,"resultIndex":0}`))
	if result.Total != 2 || !slices.Equal(result.SourceRows, []int{2, 3}) || *result.Results[0].Estimate != 5 {
		t.Fatal(result)
	}
	batch := target + `,"analyses":[{"analysisId":"one","op":"create","spec":` + spec + `,"previewHash":"` + result.PreviewHash + `"}]`
	plan := decode[app.ChartPlan](t, successful(t, session, "preview_chart", `{`+batch+`}`))
	saved := decode[app.ChartApplied](t, successful(t, session, "apply_chart_changes", `{`+batch+`,"previewHash":"`+plan.PreviewHash+`","idempotencyKey":"save"}`))
	got := decode[app.AnalysisResult](t, successful(t, session, "get_analysis", `{"id":"`+doc.ID+`","analysisId":"one","offset":1}`))
	if got.Version != saved.Version || got.SourceChanged || len(got.Results) != 1 || got.Results[0].Missing != 1 {
		t.Fatal(got)
	}
	ids := decode[app.ChartList](t, successful(t, session, "list_charts", `{"id":"`+doc.ID+`"}`)).AnalysisIDs
	if !slices.Equal(ids, []string{"one"}) {
		t.Fatal(ids)
	}
}

func TestGraphChartToolsStdioAndHybridFollow(t *testing.T) {
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())
	dir := t.TempDir()
	session := stdioFull(t, dir)
	doc := decode[sheetList](t, successful(t, session, "create_spreadsheet", `{"title":"Graphs","sheetName":"Data"}`))
	written := decode[app.WriteRangeResult](t, successful(t, session, "write_range", `{`+versioned(doc.ID, doc.Version)+`,"range":"A1","values":[["ID","Label","Src","Dst","W"],["port","ބަނދަރު","port","hub","12"],["hub","Depot","hub","east","6"],["east","East","hub","east","3"]]}`))
	target := `"id":"` + doc.ID + `","sheet":"Data"`

	// ProfileRange for sankey graph.
	prof := decode[app.ChartProfile](t, successful(t, session, "profile_range", `{`+target+`,"type":"sankey","range":"C1:E4","graph":{"source":"C","target":"D","weight":"E","nodeRange":"A1:B4","nodeId":"A","nodeLabel":"B"}}`))
	if prof.Profile.Graph == nil || prof.Profile.Graph.NodeCount != 3 || prof.Profile.Graph.EdgeCount != 3 || prof.Profile.Graph.ImbalancedCount != 1 {
		t.Fatalf("unexpected graph profile: %+v", prof.Profile.Graph)
	}

	// Preview + apply graph charts via MCP stdio.
	req := versioned(doc.ID, written.Version) + `,"sheet":"Data","changes":[{"op":"create","chartId":"g-flow","type":"sankey","range":"C1:E4","title":"Transfer & <flow>","graph":{"source":"C","target":"D","weight":"E","nodeRange":"A1:B4","nodeId":"A","nodeLabel":"B"}}]`
	plan := decode[app.ChartPlan](t, successful(t, session, "preview_chart", `{`+req+`}`))
	if len(plan.PreviewHash) != 64 || plan.Changes[0].Profile.Graph.ImbalancedCount != 1 {
		t.Fatalf("unexpected graph plan: %+v", plan)
	}
	applied := decode[app.ChartApplied](t, successful(t, session, "apply_chart_changes", `{`+req+`,"previewHash":"`+plan.PreviewHash+`","idempotencyKey":"graph-mcp-1"}`))
	if applied.Version != written.Version+1 {
		t.Fatalf("unexpected apply: %+v", applied)
	}
	listed := decode[app.ChartList](t, successful(t, session, "list_charts", `{`+target+`,"capabilities":true}`))
	capNames := make([]string, 0, len(listed.Capabilities))
	for _, cap := range listed.Capabilities {
		capNames = append(capNames, cap.Value)
	}
	for _, kind := range []string{"network", "sankey", "alluvial", "chord"} {
		if !slices.Contains(capNames, kind) {
			t.Fatalf("missing graph capability %q", kind)
		}
	}
	export := decode[model.ExportResult](t, successful(t, session, "export_chart", `{`+target+`,"chartId":"g-flow"}`))
	if export.MediaType != "image/svg+xml" || !strings.Contains(export.Content, "ބަނދަރު") || strings.Contains(export.Content, "<flow>") || !strings.Contains(export.Content, "Δ +3") {
		t.Fatal("invalid graph SVG export")
	}

	// Hybrid live-follow, read-only & project-scope enforcement for graph charts.
	loop, w, _, _, _ := hybridLoopback(t)
	ctx := t.Context()
	hdoc, err := w.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{Title: "HybridGraph", SheetName: "Net"})
	if err != nil {
		t.Fatal(err)
	}
	hwritten, err := w.WriteRange(ctx, app.WriteRangeRequest{
		ID: hdoc.ID, Version: hdoc.Version, Range: "A1",
		Values: [][]string{{"S", "T", "W"}, {"a", "b", "5"}, {"b", "c", "3"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan ai.Event, 32)
	loop.SetFollow(func(event ai.Event) {
		if event.ToolName != searchToolName {
			events <- event
		}
	})
	grant := func(project string, readOnly bool) ai.Access {
		access, revoke := loop.Grant(ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: project, RunID: "graph-run"}), readOnly, nil, nil)
		t.Cleanup(revoke)
		return access
	}
	roAccess := grant(hdoc.ProjectID, true)
	reader := overHTTP(t, roAccess.URL, roAccess.Token)
	hReq := versioned(hdoc.ID, hwritten.Version) + `,"sheet":"Net","changes":[{"op":"create","chartId":"net1","type":"network","range":"A1:C3","graph":{"source":"A","target":"B","weight":"C","layout":"packed","seed":7}}]`
	hPlan := dispatched[app.ChartPlan](t, reader, "preview_chart", `{`+hReq+`}`)
	if hPlan.PreviewHash == "" || hPlan.Changes[0].Profile.Graph.Layout != "packed" {
		t.Fatalf("unexpected hybrid graph plan: %+v", hPlan)
	}
	first, last := <-events, <-events
	args := decode[map[string]string](t, []byte(first.Arguments))
	if first.Status != "Running" || last.Status != "Done" || first.ToolName != "edzet_preview_chart" || args["id"] != hdoc.ID || args["sheet"] != "Net" || args["range"] != "A1:C3" || args["chartId"] != "net1" || len(args) != 4 {
		t.Fatalf("unexpected follow payload: %+v %+v", first, args)
	}
	if !dispatch(t, reader, "apply_chart_changes", `{`+hReq+`,"previewHash":"`+hPlan.PreviewHash+`","idempotencyKey":"ro-fail"}`).IsError {
		t.Fatal("read-only grant applied graph chart")
	}
	rwAccess := grant(hdoc.ProjectID, false)
	writer := overHTTP(t, rwAccess.URL, rwAccess.Token)
	hApplied := dispatched[app.ChartApplied](t, writer, "apply_chart_changes", `{`+hReq+`,"previewHash":"`+hPlan.PreviewHash+`","idempotencyKey":"rw-ok"}`)
	if hApplied.Version != hwritten.Version+1 {
		t.Fatalf("unexpected hybrid apply: %+v", hApplied)
	}
	ev1, ev2 := <-events, <-events
	if ev1.ToolName != "edzet_apply_chart_changes" || ev1.Status != "Running" || ev2.Status != "Done" {
		t.Fatalf("missing apply follow events: %+v %+v", ev1, ev2)
	}
	otherAccess := grant("wrong-project", false)
	other := overHTTP(t, otherAccess.URL, otherAccess.Token)
	wantError(t, dispatch(t, other, "profile_range", `{"id":"`+hdoc.ID+`","type":"network","range":"A1:C3","graph":{"source":"A","target":"B","weight":"C"}}`), model.ErrValidation)
}

func TestMapChartToolsStdioAndHybridFollow(t *testing.T) {
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())
	dir := t.TempDir()
	session := stdioFull(t, dir)
	doc := decode[sheetList](t, successful(t, session, "create_spreadsheet", `{"title":"OfflineMaps","sheetName":"Atolls"}`))
	written := decode[app.WriteRangeResult](t, successful(t, session, "write_range", `{`+versioned(doc.ID, doc.Version)+`,"range":"A1","values":[["Key","Val","FLat","FLon","TLat","TLon","W"],["'001","42","35.7","139.7","21.3","-157.8","100"],["'003","0","4.17","73.51","4.17","73.51","20"],["'006","11","","","","",""]]}`))
	target := `"id":"` + doc.ID + `","sheet":"Atolls"`

	// ProfileRange for offline geomap.
	prof := decode[app.ChartProfile](t, successful(t, session, "profile_range", `{`+target+`,"type":"geomap","range":"A1:B4","map":{"preset":"edzet-islands-v1","key":"A","value":"B"}}`))
	if prof.Profile.Map == nil || prof.Profile.Map.FeatureCount != 8 || prof.Profile.Map.MatchedCount != 3 || prof.Profile.Map.ZeroValueCount != 1 {
		t.Fatalf("unexpected map profile: %+v", prof.Profile.Map)
	}

	// Preview + apply geomap and arcmap via MCP stdio.
	req := versioned(doc.ID, written.Version) + `,"sheet":"Atolls","changes":[{"op":"create","chartId":"m-geo","type":"geomap","range":"A1:B4","title":"Islands & <Map>","map":{"preset":"edzet-islands-v1","key":"A","value":"B","zoom":2,"centerLon":73.2,"centerLat":3.0}},{"op":"create","chartId":"m-arc","type":"arcmap","range":"C1:G3","title":"Pacific Routes","map":{"preset":"edzet-regions-v1","fromLat":"C","fromLon":"D","toLat":"E","toLon":"F","weight":"G","directed":true}}]`
	plan := decode[app.ChartPlan](t, successful(t, session, "preview_chart", `{`+req+`}`))
	if len(plan.PreviewHash) != 64 || plan.Changes[0].Profile.Map.TinyPolygonCount < 1 || plan.Changes[1].Profile.Map.DatelineSplitCount != 1 || plan.Changes[1].Profile.Map.SelfLinkCount != 1 {
		t.Fatalf("unexpected map plan: %+v", plan)
	}
	applied := decode[app.ChartApplied](t, successful(t, session, "apply_chart_changes", `{`+req+`,"previewHash":"`+plan.PreviewHash+`","idempotencyKey":"map-mcp-1"}`))
	if applied.Version != written.Version+1 {
		t.Fatalf("unexpected map apply: %+v", applied)
	}

	// Verify capabilities include all 3 map types.
	listed := decode[app.ChartList](t, successful(t, session, "list_charts", `{`+target+`,"capabilities":true}`))
	capNames := make([]string, 0, len(listed.Capabilities))
	for _, cap := range listed.Capabilities {
		capNames = append(capNames, cap.Value)
	}
	for _, kind := range []string{"geomap", "markermap", "arcmap"} {
		if !slices.Contains(capNames, kind) {
			t.Fatalf("missing map capability %q", kind)
		}
	}

	// Verify SVG exports contain Thaana/English labels, escaped XML, and attribution.
	geoExport := decode[model.ExportResult](t, successful(t, session, "export_chart", `{`+target+`,"chartId":"m-geo"}`))
	if geoExport.MediaType != "image/svg+xml" || !strings.Contains(geoExport.Content, "Harbour މާލެ") || strings.Contains(geoExport.Content, "<Map>") || !strings.Contains(geoExport.Content, "Attribution:") {
		t.Fatal("invalid geomap SVG export")
	}
	arcExport := decode[model.ExportResult](t, successful(t, session, "export_chart", `{`+target+`,"chartId":"m-arc"}`))
	if arcExport.MediaType != "image/svg+xml" || !strings.Contains(arcExport.Content, "dateline split") || !strings.Contains(arcExport.Content, "self-link") {
		t.Fatal("invalid arcmap SVG export")
	}

	// Hybrid live-follow, read-only & project-scope enforcement for map charts.
	loop, w, _, _, _ := hybridLoopback(t)
	ctx := t.Context()
	hdoc, err := w.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{Title: "HybridMap", SheetName: "Geo"})
	if err != nil {
		t.Fatal(err)
	}
	hwritten, err := w.WriteRange(ctx, app.WriteRangeRequest{
		ID: hdoc.ID, Version: hdoc.Version, Range: "A1",
		Values: [][]string{{"ID", "V"}, {"'001", "5"}, {"'003", "0"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan ai.Event, 32)
	loop.SetFollow(func(event ai.Event) {
		if event.ToolName != searchToolName {
			events <- event
		}
	})
	grant := func(project string, readOnly bool) ai.Access {
		access, revoke := loop.Grant(ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: project, RunID: "map-run"}), readOnly, nil, nil)
		t.Cleanup(revoke)
		return access
	}
	roAccess := grant(hdoc.ProjectID, true)
	reader := overHTTP(t, roAccess.URL, roAccess.Token)
	hReq := versioned(hdoc.ID, hwritten.Version) + `,"sheet":"Geo","changes":[{"op":"create","chartId":"map1","type":"geomap","range":"A1:B3","map":{"preset":"edzet-islands-v1","key":"A","value":"B","projection":"mercator","zoom":4,"centerLon":73.3,"centerLat":4.0}}]`
	hPlan := dispatched[app.ChartPlan](t, reader, "preview_chart", `{`+hReq+`}`)
	if hPlan.PreviewHash == "" || hPlan.Changes[0].Profile.Map.Projection != "mercator" {
		t.Fatalf("unexpected hybrid map plan: %+v", hPlan)
	}
	first, last := <-events, <-events
	args := decode[map[string]string](t, []byte(first.Arguments))
	if first.Status != "Running" || last.Status != "Done" || first.ToolName != "edzet_preview_chart" || args["id"] != hdoc.ID || args["sheet"] != "Geo" || args["range"] != "A1:B3" || args["chartId"] != "map1" || len(args) != 4 {
		t.Fatalf("unexpected map follow payload: %+v %+v", first, args)
	}
	if !dispatch(t, reader, "apply_chart_changes", `{`+hReq+`,"previewHash":"`+hPlan.PreviewHash+`","idempotencyKey":"ro-map-fail"}`).IsError {
		t.Fatal("read-only grant applied map chart")
	}
	rwAccess := grant(hdoc.ProjectID, false)
	writer := overHTTP(t, rwAccess.URL, rwAccess.Token)
	hApplied := dispatched[app.ChartApplied](t, writer, "apply_chart_changes", `{`+hReq+`,"previewHash":"`+hPlan.PreviewHash+`","idempotencyKey":"rw-map-ok"}`)
	if hApplied.Version != hwritten.Version+1 {
		t.Fatalf("unexpected hybrid map apply: %+v", hApplied)
	}
	ev1, ev2 := <-events, <-events
	if ev1.ToolName != "edzet_apply_chart_changes" || ev1.Status != "Running" || ev2.Status != "Done" {
		t.Fatalf("missing map apply follow events: %+v %+v", ev1, ev2)
	}
	otherAccess := grant("wrong-project", false)
	other := overHTTP(t, otherAccess.URL, otherAccess.Token)
	wantError(t, dispatch(t, other, "profile_range", `{"id":"`+hdoc.ID+`","type":"geomap","range":"A1:B3","map":{"preset":"edzet-islands-v1","key":"A","value":"B"}}`), model.ErrValidation)
}
