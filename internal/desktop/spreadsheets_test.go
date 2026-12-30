package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"
)

func TestChartBindingsShareWorkspace(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	workspace := app.NewWorkspace(db, nil)
	if _, err := workspace.OpenFolder(ctx, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	service := NewSpreadsheetService(NewTestCoreGate(), workspace)
	doc, err := service.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{Title: "Chart"})
	if err != nil {
		t.Fatal(err)
	}
	doc.Workbook.Sheets[0].Cells = map[string]string{"A1": "Label", "B1": "Value", "A2": "East", "B2": "18"}
	saved, err := service.SaveWorkbook(ctx, doc.ID, doc.Version, doc.Workbook)
	if err != nil {
		t.Fatal(err)
	}
	kind, rng := "pie", "A1:B2"
	target := app.ChartTarget{ID: doc.ID}
	profile, err := service.ProfileRange(ctx, app.ChartProfileRequest{ChartTarget: target, Range: rng})
	if err != nil || profile.Profile.Included != 1 {
		t.Fatalf("profile %v %v", profile, err)
	}
	req := app.ChartPreviewRequest{ChartTarget: target, Version: saved.Version, Changes: []app.ChartChange{{Op: "create", ChartID: "a", Range: &rng, Type: &kind}}}
	plan, err := service.PreviewChart(ctx, req)
	if err != nil || *plan.Changes[0].Profile.Denominator != 18 {
		t.Fatalf("preview %v %v", plan, err)
	}
	applied, err := service.ApplyChartChanges(ctx, app.ChartApplyRequest{ChartPreviewRequest: req, PreviewHash: plan.PreviewHash, IdempotencyKey: "one"})
	if err != nil {
		t.Fatal(err)
	}
	ref := app.ChartRef{ChartTarget: target, ChartID: "a"}
	list, err := service.ListCharts(ctx, app.ChartListRequest{ChartTarget: target})
	if err != nil || list.Version != applied.Version || len(list.Charts) != 1 {
		t.Fatal("chart list", err)
	}
	detail, err := service.GetChart(ctx, ref)
	if err != nil || detail.Chart.Type != "pie" {
		t.Fatal("chart detail", err)
	}
	file, err := service.ExportChart(ctx, app.ChartExportRequest{ChartRef: ref})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(file.DataBase64)
	if err != nil || file.MediaType != "image/svg+xml" || !bytes.Contains(raw, []byte("<svg")) {
		t.Fatal("chart desktop export", err)
	}
	actual, err := workspace.RenderChart(ctx, ref)
	if err != nil || !bytes.Equal(raw, actual.Data) {
		t.Fatal("desktop and saved SVG differ", err)
	}
	// Graph chart job + ReadChartGraphPage bridge path.
	wbDoc, err := service.GetWorkbook(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	wbDoc.Workbook.Sheets[0].Cells = map[string]string{
		"A1": "Src", "B1": "Dst", "C1": "W",
		"A2": "port", "B2": "hub", "C2": "12",
		"A3": "hub", "B3": "east", "C3": "9",
	}
	wbSaved, err := service.SaveWorkbook(ctx, doc.ID, wbDoc.Version, wbDoc.Workbook)
	if err != nil {
		t.Fatal(err)
	}
	jobInfo, err := service.OpenChartJob(ctx, app.ChartJobRequest{
		ID:      doc.ID,
		Version: wbSaved.Version,
		Spec: &spreadsheets.Chart{
			Schema: spreadsheets.ChartSchema,
			ID:     "g",
			Type:   "sankey",
			Range:  "A1:C3",
			Graph:  &spreadsheets.GraphOptions{Source: "A", Target: "B", Weight: "C"},
		},
	})
	if err != nil || jobInfo.Profile.Graph == nil || jobInfo.Profile.Graph.ImbalancedCount != 1 {
		t.Fatalf("graph job open: %+v %v", jobInfo, err)
	}
	gpage, err := service.ReadChartGraphPage(ctx, app.ChartGraphPageRequest{
		ChartJobRef: jobInfo.ChartJobRef,
		Sequence:    1,
		Offset:      0,
	})
	if err != nil || len(gpage.FlowNodes) != 3 || len(gpage.FlowLinks) != 2 || gpage.NextOffset != nil {
		t.Fatalf("graph job page: %+v %v", gpage, err)
	}
	if err := service.ReleaseChartJob(ctx, jobInfo.ChartJobRef); err != nil {
		t.Fatal(err)
	}
	// Map chart job + ReadChartMapPage bridge path.
	wbDoc2, err := service.GetWorkbook(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	wbDoc2.Workbook.Sheets[0].Cells = map[string]string{
		"A1": "ID", "B1": "Score",
		"A2": "'001", "B2": "42",
		"A3": "'003", "B3": "0",
	}
	wbSaved2, err := service.SaveWorkbook(ctx, doc.ID, wbDoc2.Version, wbDoc2.Workbook)
	if err != nil {
		t.Fatal(err)
	}
	mapJob, err := service.OpenChartJob(ctx, app.ChartJobRequest{
		ID:      doc.ID,
		Version: wbSaved2.Version,
		Spec: &spreadsheets.Chart{
			Schema: spreadsheets.ChartSchema,
			ID:     "m",
			Type:   "geomap",
			Range:  "A1:B3",
			Map:    &spreadsheets.MapOptions{Preset: spreadsheets.DefaultMapPreset, Key: "A", Value: "B"},
		},
	})
	if err != nil || mapJob.Profile.Map == nil || mapJob.Profile.Map.MatchedCount != 2 || mapJob.Profile.Map.ZeroValueCount != 1 {
		t.Fatalf("map job open: %+v %v", mapJob, err)
	}
	mpage, err := service.ReadChartMapPage(ctx, app.ChartMapPageRequest{
		ChartJobRef: mapJob.ChartJobRef,
		Sequence:    1,
		Offset:      0,
	})
	if err != nil || len(mpage.Marks) == 0 || mpage.Summary.FeatureCount != 8 {
		t.Fatalf("map job page: %+v %v", mpage, err)
	}
	if err := service.ReleaseChartJob(ctx, mapJob.ChartJobRef); err != nil {
		t.Fatal(err)
	}
}

func TestScriptTrustAndEvaluateWorkbookScriptsFlow(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	workspace := app.NewWorkspace(db, nil)
	if _, err := workspace.OpenFolder(ctx, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	service := NewSpreadsheetService(NewTestCoreGate(), workspace)

	// Runtime status reports built-in Go ready and Python/R uninstalled initially.
	status, err := service.GetScriptRuntimeStatus(ctx)
	if err != nil {
		t.Fatalf("GetScriptRuntimeStatus: %v", err)
	}
	if len(status.Runtimes) != 3 {
		t.Fatalf("expected 3 runtimes (go, python, r), got %d", len(status.Runtimes))
	}
	if status.Runtimes[0].ID != spreadsheets.RuntimeGo || !status.Runtimes[0].Builtin || !status.Runtimes[0].Ready {
		t.Fatalf("expected go built-in ready: %+v", status.Runtimes[0])
	}

	// Non-allowlisted library must be rejected with validation error.
	if _, err := service.InstallScriptLibrary(ctx, spreadsheets.RuntimePython, "requests"); err == nil {
		t.Fatalf("expected InstallScriptLibrary(python, requests) to be rejected")
	}

	// Create a spreadsheet containing =GO formulas (including a 2D spill).
	doc, err := service.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{Title: "Scripts"})
	if err != nil {
		t.Fatal(err)
	}
	doc.Workbook.Sheets[0].Cells = map[string]string{
		"A1": "16",
		"B1": `=GO("math.Sqrt(arg1) + 1", A1)`,
		"C1": `=GO("[][]any{{1, 2}, {3, 4}}")`,
		"E1": `=SUM(C1#)`,
	}
	saved, err := service.SaveWorkbook(ctx, doc.ID, doc.Version, doc.Workbook)
	if err != nil {
		t.Fatal(err)
	}

	// Default trust must be false, and EvaluateWorkbookScripts must NOT run anything.
	trust, err := service.GetWorkbookScriptTrust(ctx, doc.ID)
	if err != nil || trust.Trusted {
		t.Fatalf("expected untrusted by default, got %+v err=%v", trust, err)
	}
	untrustedRes, err := service.EvaluateWorkbookScripts(ctx, doc.ID, doc.Workbook)
	if err != nil {
		t.Fatalf("EvaluateWorkbookScripts(untrusted): %v", err)
	}
	if untrustedRes.Trusted || untrustedRes.Evaluated != 0 || len(untrustedRes.ScriptCache) != 0 {
		t.Fatalf("untrusted workbook should not evaluate scripts: %+v", untrustedRes)
	}

	// Explicitly trust docID locally and evaluate scripts.
	trust, err = service.SetWorkbookScriptTrust(ctx, doc.ID, true)
	if err != nil || !trust.Trusted {
		t.Fatalf("SetWorkbookScriptTrust(true): %+v err=%v", trust, err)
	}
	trustedRes, err := service.EvaluateWorkbookScripts(ctx, doc.ID, doc.Workbook)
	if err != nil {
		t.Fatalf("EvaluateWorkbookScripts(trusted): %v", err)
	}
	if !trustedRes.Trusted || trustedRes.Evaluated != 2 || len(trustedRes.ScriptCache) != 2 {
		t.Fatalf("expected 2 evaluated script entries, got %+v", trustedRes)
	}

	// Persist ScriptCache in workbook, revoke trust, reload, and verify cached
	// values render read-only without running scripts.
	doc.Workbook.ScriptCache = trustedRes.ScriptCache
	if _, err := service.SaveWorkbook(ctx, doc.ID, saved.Version, doc.Workbook); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetWorkbookScriptTrust(ctx, doc.ID, false); err != nil {
		t.Fatal(err)
	}
	reloaded, err := service.GetWorkbook(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	ev := spreadsheets.NewEvaluator(reloaded.Workbook)
	if got := ev.Value(0, spreadsheets.Cell{Row: 0, Col: 1}); got != spreadsheets.Number(5) {
		t.Fatalf("cached B1 = %+v, want 5", got)
	}
	if got := ev.Value(0, spreadsheets.Cell{Row: 0, Col: 4}); got != spreadsheets.Number(10) {
		t.Fatalf("cached E1 (SUM(C1#)) = %+v, want 10", got)
	}
}

func TestInstallCustomScriptLibrary(t *testing.T) {
	t.Parallel()
	f := newHost(t)
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	service := NewSpreadsheetService(gate, f.workspace)
	ctx := gate.WithCore(t.Context())
	root := t.TempDir()
	dir := filepath.Join(root, "python")
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "python3"), nil, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"runtimeId":"python"}`), 0600); err != nil {
		t.Fatal(err)
	}
	var installs, removes int
	f.workspace.SetScriptRuntimeManager(spreadsheets.NewRuntimeManager(spreadsheets.RuntimeManagerOptions{
		RootDir: root,
		LibraryInstaller: func(_ context.Context, _ string, spec spreadsheets.LibrarySpec) error {
			installs++
			return nil
		},
		LibraryRemover: func(_ context.Context, _ string, spec spreadsheets.LibrarySpec) error {
			removes++
			return nil
		},
	}))
	const spec = "Requests==2.32.3"
	if _, err := service.InstallCustomScriptLibrary(t.Context(), "python", spec, true); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal("missing core gate", err)
	}
	if _, err := service.InstallCustomScriptLibrary(ctx, "python", spec, false); !errors.Is(err, model.ErrValidation) {
		t.Fatal("missing approval", err)
	}
	if _, err := service.InstallScriptLibrary(ctx, "python", "requests"); !errors.Is(err, model.ErrValidation) || installs != 0 {
		t.Fatal("bypassed approval", err, installs)
	}
	st, err := service.InstallCustomScriptLibrary(ctx, "python", spec, true)
	if err != nil || installs != 1 {
		t.Fatal(err, installs)
	}
	libs := st.Runtimes[1].Libraries
	if lib := libs[len(libs)-1]; lib.ID != "requests" || !lib.Custom || lib.PackageSpec != spec || !lib.Installed {
		t.Fatal(lib)
	}
	// Plugins share the inventory, but see only installed IDs.
	if _, err := f.manager.Create(plugins.CreateInput{ID: "scripts", Name: "Scripts", EntryCode: "export function activate() {}", Permissions: []string{"runtime:python"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.manager.SetEnabled("scripts", true); err != nil {
		t.Fatal(err)
	}
	token := f.token(t, "scripts")
	if st, err := f.host.RuntimeStatus(ctx, token); err != nil || !slices.Equal(st.Python.Libraries, []string{"requests"}) {
		t.Fatal(st, err)
	}
	if _, err := service.RemoveScriptLibrary(ctx, "python", "requests"); err != nil || removes != 1 {
		t.Fatal(err, removes)
	}
	if st, err := f.host.RuntimeStatus(ctx, token); err != nil || len(st.Python.Libraries) != 0 {
		t.Fatal(st, err)
	}
}
