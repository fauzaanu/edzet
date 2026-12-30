package mcp

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/model"
)

func TestDashboardToolsFullStdio(t *testing.T) {
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())
	dir := t.TempDir()
	session := stdioFull(t, dir)

	doc := decode[sheetList](t, successful(t, session, "create_spreadsheet", `{"title":"DashMCP","sheetName":"Data"}`))
	written := decode[app.WriteRangeResult](t, successful(t, session, "write_range", `{`+versioned(doc.ID, doc.Version)+`,"range":"A1","values":[["Region","Revenue","Baseline","Secret"],["North","120","100","SECRET_1"],["South","80","0","SECRET_2"]]}`))
	target := `"id":"` + doc.ID + `","sheet":"Data"`

	previewReq := versioned(doc.ID, written.Version) + `,"sheet":"Data","dashboards":[{"op":"create","dashboardId":"d1","spec":{"schema":1,"id":"d1","title":"Sales","panels":[{"id":"kpi","kind":"scorecard","range":"A1:D3","valueField":"B","baselineField":"C","col":0,"row":0,"colSpan":4,"rowSpan":2},{"id":"tbl","kind":"table","range":"A1:D3","columns":["A","B"],"col":4,"row":0,"colSpan":8,"rowSpan":3}],"controls":[{"id":"c1","kind":"slicer","range":"A1:D3","field":"A","private":true}]}}],"stories":[{"op":"create","storyId":"s1","spec":{"schema":1,"id":"s1","title":"Q1 Story","steps":[{"id":"st1","title":"Step 1","caption":"North vs South","dashboardId":"d1","reducedMotion":true}]}}]`
	plan := decode[app.DashboardPlan](t, successful(t, session, "preview_dashboard", `{`+previewReq+`}`))
	if len(plan.PreviewHash) != 64 {
		t.Fatalf("missing previewHash: %+v", plan)
	}

	applyReq := `{` + previewReq + `,"previewHash":"` + plan.PreviewHash + `","idempotencyKey":"mcp-dash-1"}`
	applied := decode[app.DashboardApplied](t, successful(t, session, "apply_dashboard_changes", applyReq))
	if applied.Version != written.Version+1 || applied.RevisionID == "" {
		t.Fatalf("unexpected applied: %+v", applied)
	}
	// Replay idempotency check.
	if replay := decode[app.DashboardApplied](t, successful(t, session, "apply_dashboard_changes", applyReq)); replay.Version != applied.Version {
		t.Fatalf("idempotency replay bumped version")
	}

	listed := decode[app.DashboardList](t, successful(t, session, "list_dashboards", `{`+target+`}`))
	if len(listed.Dashboards) != 1 || len(listed.Stories) != 1 {
		t.Fatalf("unexpected list_dashboards: %+v", listed)
	}

	evalResp := decode[app.DashboardEvalResponse](t, successful(t, session, "evaluate_dashboard", `{`+target+`,"dashboardId":"d1","selection":{"slicers":{"c1":[{"kind":"text","text":"South"}]}}}`))
	if !evalResp.Evaluation.Panels[0].Scorecard.ZeroBaseline {
		t.Fatalf("expected zero-baseline warning for South: %+v", evalResp)
	}

	exported := decode[app.StoryExportResult](t, successful(t, session, "export_story", `{`+target+`,"storyId":"s1","format":"html"}`))
	if exported.Export.MediaType != "text/html; charset=utf-8" || strings.Contains(exported.Export.Content, "SECRET_") || !exported.DataAudit.ZeroScripts {
		t.Fatalf("unsafe or leaking story export: %+v", exported)
	}

	// Export to workspace exports folder and verify traversal rejection.
	for _, bad := range []string{"../escape.html", "bad.svg", "/escape.html"} {
		wantError(t, call(t, session, "export_story", `{`+target+`,"storyId":"s1","format":"html","destination":"`+bad+`"}`), model.ErrValidation)
	}
	successful(t, session, "export_story", `{`+target+`,"storyId":"s1","format":"html","destination":"story.html"}`)
	diskBytes, err := os.ReadFile(filepath.Join(dir, "exports", "story.html"))
	if err != nil || string(diskBytes) != exported.Export.Content {
		t.Fatalf("exported story file mismatch: %v", err)
	}
}

func TestDashboardToolsHybridReadOnlyScopeAndFollow(t *testing.T) {
	t.Parallel()
	loop, w, _, _, _ := hybridLoopback(t)
	ctx := t.Context()

	doc, err := w.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{Title: "DashFollow", SheetName: "Data"})
	if err != nil {
		t.Fatal(err)
	}
	written, err := w.WriteRange(ctx, app.WriteRangeRequest{
		ID:      doc.ID,
		Version: doc.Version,
		Range:   "A1",
		Values:  [][]string{{"Region", "Revenue"}, {"North", "100"}},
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
		access, revoke := loop.Grant(ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: project, RunID: "dash-run"}), readOnly, nil, nil)
		t.Cleanup(revoke)
		return access
	}

	// Read-only grant sees read tools only and is denied write/export tools.
	roAccess := grant(doc.ProjectID, true)
	reader := overHTTP(t, roAccess.URL, roAccess.Token)
	for _, name := range []string{"list_dashboards", "evaluate_dashboard", "preview_dashboard"} {
		if !slices.Contains(found(t, reader, `{"names":["edzet_`+name+`"]}`), "edzet_"+name) {
			t.Fatalf("missing read dashboard tool %s", name)
		}
	}
	for _, name := range []string{"apply_dashboard_changes", "export_story"} {
		if !dispatch(t, reader, name, `{"id":"`+doc.ID+`"}`).IsError {
			t.Fatalf("read-only grant invoked %s", name)
		}
	}

	// Preview emits live follow Running + Done with safe coordinates only (no sensitive description).
	previewReq := versioned(doc.ID, written.Version) + `,"sheet":"Data","dashboards":[{"op":"create","dashboardId":"d1","spec":{"schema":1,"id":"d1","description":"` + strings.Repeat("secret", 500) + `","panels":[{"id":"kpi","kind":"scorecard","range":"A1:B2","valueField":"B","col":0,"row":0,"colSpan":4,"rowSpan":2}]}}]`
	plan := dispatched[app.DashboardPlan](t, reader, "preview_dashboard", `{`+previewReq+`}`)
	if len(plan.PreviewHash) != 64 {
		t.Fatal("missing previewHash")
	}

	checkFollow := func(tool string) {
		t.Helper()
		ev1, ev2 := <-events, <-events
		if ev1.Status != "Running" || ev2.Status != "Done" || ev1.ToolName != "edzet_"+tool || ev1.CallID != ev2.CallID {
			t.Fatalf("unexpected follow events: %+v / %+v", ev1, ev2)
		}
		if strings.Contains(ev1.Arguments, "secret") {
			t.Fatalf("follow leaked sensitive description: %s", ev1.Arguments)
		}
		args := decode[map[string]string](t, []byte(ev1.Arguments))
		if args["id"] != doc.ID || args["sheet"] != "Data" || args["dashboardId"] != "d1" {
			t.Fatalf("unexpected follow coordinates: %+v", args)
		}
	}
	checkFollow("preview_dashboard")

	// Cross-project denial + background suppression.
	otherAccess := grant("other-project", false)
	other := overHTTP(t, otherAccess.URL, otherAccess.Token)
	wantError(t, dispatch(t, other, "list_dashboards", `{"id":"`+doc.ID+`"}`), model.ErrValidation)
	dispatched[app.DashboardList](t, reader, "list_dashboards", `{"id":"`+doc.ID+`","background":true}`)
	if len(events) != 0 {
		t.Fatalf("background or denied call emitted follow events")
	}

	// Read-write grant applies dashboard change and emits live follow.
	rwAccess := grant(doc.ProjectID, false)
	writer := overHTTP(t, rwAccess.URL, rwAccess.Token)
	applyReq := `{` + previewReq + `,"previewHash":"` + plan.PreviewHash + `","idempotencyKey":"hyb-1"}`
	applied := dispatched[app.DashboardApplied](t, writer, "apply_dashboard_changes", applyReq)
	if applied.Version != written.Version+1 {
		t.Fatalf("unexpected version: %+v", applied)
	}
	checkFollow("apply_dashboard_changes")
}
