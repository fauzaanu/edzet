package app_test

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/mcp"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestM5VaultRecipePersistenceReopenAndSourceChanged(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, st, folder := openTestWorkspace(t)

	doc := mustVal[app.WorkbookDocument](t)(w.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{
		Title: "M5Specialist", SheetName: "Data",
	}))
	// Populate a multi-purpose dataset (48 rows) supporting PCA, K-Means, HClust, Classify, KM, Cox, and Mixed!
	// Columns: A=Group, B=X1, C=X2, D=Y(mixed outcome), E=Class(Pos/Neg), F=Time, G=Event(0/1)
	rng := rand.New(rand.NewPCG(77, 1))
	rows := [][]string{{"Group", "X1", "X2", "Y", "Class", "Time", "Event"}}
	groupShift := map[string]float64{"G1": -2.5, "G2": -1.2, "G3": 0.1, "G4": 1.3, "G5": 2.4, "G6": 3.5}
	groups := []string{"G1", "G2", "G3", "G4", "G5", "G6"}
	for i := range 48 {
		g := groups[i%len(groups)]
		x1 := float64((i%6)-2) + rng.NormFloat64()*0.5
		x2 := float64((i%3)-1)*1.4 + rng.NormFloat64()*0.6
		y := 10.0 + 2.0*x1 - 0.5*x2 + groupShift[g] + rng.NormFloat64()*0.5
		pPos := 1.0 / (1.0 + math.Exp(-(0.8*x1 - 0.4*x2)))
		cls := "Neg"
		if rng.Float64() < pPos {
			cls = "Pos"
		}
		tm := math.Max(1.0, math.Round((14.0-1.2*x1+rng.NormFloat64()*4.0)*10)/10)
		ev := "1"
		if i%5 == 4 {
			ev = "0"
		}
		rows = append(rows, []string{
			g,
			strconv.FormatFloat(x1, 'f', 4, 64),
			strconv.FormatFloat(x2, 'f', 4, 64),
			strconv.FormatFloat(y, 'f', 4, 64),
			cls,
			strconv.FormatFloat(tm, 'f', 2, 64),
			ev,
		})
	}
	written := mustVal[app.WriteRangeResult](t)(w.WriteRange(ctx, app.WriteRangeRequest{
		ID: doc.ID, Version: doc.Version, Sheet: "Data", Range: "A1", Values: rows,
	}))
	target := app.ChartTarget{ID: doc.ID, Sheet: "Data"}
	idx0 := 0

	specs := []spreadsheets.AnalysisSpec{
		{
			Schema: 1, ID: "m5-pca", Method: "multivariate", Range: "A1:G49", Headers: "first",
			Values:       []string{"B", "C", "D"},
			Multivariate: &spreadsheets.MultivariateOptions{Task: "pca", Scale: true},
		},
		{
			Schema: 1, ID: "m5-kmeans", Method: "multivariate", Range: "A1:G49", Headers: "first",
			Values:       []string{"B", "C"},
			Multivariate: &spreadsheets.MultivariateOptions{Task: "kmeans", Clusters: 3, Restarts: 5, Seed: 11},
		},
		{
			Schema: 1, ID: "m5-hclust", Method: "multivariate", Range: "A1:G49", Headers: "first",
			Values:       []string{"B", "C"},
			Multivariate: &spreadsheets.MultivariateOptions{Task: "hclust", Clusters: 3, Linkage: "ward", Distance: "euclidean"},
		},
		{
			Schema: 1, ID: "m5-classify", Method: "multivariate", Range: "A1:G49", Headers: "first",
			Values:       []string{"E", "B", "C"},
			Multivariate: &spreadsheets.MultivariateOptions{Task: "classify", Folds: 3, GroupFold: "A", PositiveLabel: "Pos", Scale: true, Seed: 19},
		},
		{
			Schema: 1, ID: "m5-km", Method: "survival", Range: "A1:G49", Headers: "first",
			Groups:   []string{"E"},
			Survival: &spreadsheets.SurvivalOptions{Task: "kaplan_meier", Time: "F", Event: "G", TimeOrigin: "baseline"},
		},
		{
			Schema: 1, ID: "m5-cox", Method: "survival", Range: "A1:G49", Headers: "first",
			Values:   []string{"B", "C"},
			Survival: &spreadsheets.SurvivalOptions{Task: "cox", Time: "F", Event: "G", TimeOrigin: "baseline", Ties: "efron"},
		},
		{
			Schema: 1, ID: "m5-mixed", Method: "mixed", Range: "A1:G49", Headers: "first",
			Groups: []string{"A"}, Values: []string{"D", "B", "C"},
			Mixed: &spreadsheets.MixedOptions{Estimator: "reml"},
		},
	}

	var changes []app.AnalysisChange
	previews := map[string]app.AnalysisResult{}
	for _, spec := range specs {
		res := mustVal[app.AnalysisResult](t)(w.RunAnalysis(ctx, app.RunAnalysisRequest{
			ChartTarget:         target,
			Version:             written.Version,
			Spec:                spec,
			AnalysisPageRequest: app.AnalysisPageRequest{ResultIndex: &idx0, Limit: 64},
		}))
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if len(raw) > 224<<10 {
			t.Fatalf("%s response exceeded 224 KiB: %d bytes", spec.ID, len(raw))
		}
		if res.Total == 0 || res.SourceCount == 0 {
			t.Fatalf("%s returned empty results or drill-through: %+v", spec.ID, res)
		}
		previews[spec.ID] = res
		specCopy := res.Spec
		changes = append(changes, app.AnalysisChange{
			Op: "create", AnalysisID: spec.ID, Spec: &specCopy, PreviewHash: res.PreviewHash,
		})
	}

	// Atomically persist all 7 specialist recipes.
	prevReq := app.ChartPreviewRequest{ChartTarget: target, Version: written.Version, Analyses: changes}
	plan := mustVal[app.ChartPlan](t)(w.PreviewChart(ctx, prevReq))
	if len(plan.Analyses) != len(specs) {
		t.Fatalf("expected %d planned analyses, got %d", len(specs), len(plan.Analyses))
	}
	applied := mustVal[app.ChartApplied](t)(w.ApplyChartChanges(ctx, app.ChartApplyRequest{
		ChartPreviewRequest: prevReq,
		PreviewHash:         plan.PreviewHash,
		IdempotencyKey:      "save-m5-recipes",
	}))
	if applied.Version != written.Version+1 {
		t.Fatalf("unexpected version after save: %+v", applied)
	}

	// Verify .edzet file persists recipes without materialized estimates/results.
	matches, err := filepath.Glob(filepath.Join(folder.Path, "*.edzet"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("expected .edzet file in vault: matches=%v err=%v", matches, err)
	}
	diskPath := matches[0]
	diskRaw := string(mustVal[[]byte](t)(os.ReadFile(diskPath)))
	if !strings.Contains(diskRaw, "m5-mixed") || !strings.Contains(diskRaw, "m5-cox") || !strings.Contains(diskRaw, "groupFold:") {
		t.Fatalf("saved workbook missing M5 recipes:\n%s", diskRaw)
	}
	if strings.Contains(diskRaw, "schoenfeld") || strings.Contains(diskRaw, "randomEffects") || strings.Contains(diskRaw, "dendrogram") {
		t.Fatal("materialized M5 output leaked into saved .edzet workbook")
	}

	// Reopen vault from scratch and verify exact recomputation with SourceChanged=false.
	w2 := app.NewWorkspace(st, nil)
	mustVal[model.OpenFolder](t)(w2.OpenFolder(ctx, folder.Path))
	for _, spec := range specs {
		got := mustVal[app.AnalysisResult](t)(w2.GetAnalysis(ctx, app.GetAnalysisRequest{
			ChartTarget: target, AnalysisID: spec.ID,
		}))
		if got.SourceChanged {
			t.Fatalf("%s unexpectedly marked sourceChanged after reopen", spec.ID)
		}
		if got.Spec.SourceHash != previews[spec.ID].Spec.SourceHash {
			t.Fatalf("%s sourceHash changed across reopen: %s != %s", spec.ID, got.Spec.SourceHash, previews[spec.ID].Spec.SourceHash)
		}
		if !reflect.DeepEqual(got.Results, previews[spec.ID].Results) {
			t.Fatalf("%s recomputed results diverged after reopen", spec.ID)
		}
	}

	// Mutate a source cell -> GetAnalysis MUST flag SourceChanged=true and recompute!
	mustVal[app.WriteRangeResult](t)(w2.WriteRange(ctx, app.WriteRangeRequest{
		ID: doc.ID, Version: applied.Version, Sheet: "Data", Range: "D2", Values: [][]string{{"28.5"}},
	}))
	refreshed := mustVal[app.AnalysisResult](t)(w2.GetAnalysis(ctx, app.GetAnalysisRequest{
		ChartTarget: target, AnalysisID: "m5-mixed",
	}))
	if !refreshed.SourceChanged || refreshed.Spec.SourceHash == previews["m5-mixed"].Spec.SourceHash {
		t.Fatalf("expected sourceChanged=true and updated sourceHash after edit: %+v", refreshed)
	}
}

func TestM5MCPLoopbackAndLiveFollow(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, _, folder := openTestWorkspace(t)
	exports := app.NewExports(w, folder.Path)
	loop, err := mcp.StartLoopback(w, exports, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = loop.Close() })

	doc := mustVal[app.WorkbookDocument](t)(w.CreateSpreadsheet(ctx, app.CreateSpreadsheetRequest{
		Title: "MCPM5", SheetName: "Study",
	}))
	written := mustVal[app.WriteRangeResult](t)(w.WriteRange(ctx, app.WriteRangeRequest{
		ID: doc.ID, Version: doc.Version, Sheet: "Study", Range: "A1",
		Values: [][]string{
			{"Site", "Outcome", "Dose", "Time", "Event"},
			{"S1", "11.5", "1", "4", "1"},
			{"S1", "14.2", "2", "3", "1"},
			{"S1", "16.8", "3", "11", "0"},
			{"S2", "8.4", "1", "8", "1"},
			{"S2", "10.9", "2", "6", "1"},
			{"S2", "13.6", "3", "10", "1"},
			{"S3", "15.1", "1", "5", "1"},
			{"S3", "17.9", "2", "9", "0"},
			{"S3", "20.3", "3", "14", "1"},
		},
	}))

	events := make(chan ai.Event, 64)
	loop.SetFollow(func(ev ai.Event) {
		if ev.ToolName != "edzet_search_tools" {
			events <- ev
		}
	})
	grant := func(readOnly bool) ai.Access {
		access, revoke := loop.Grant(ai.WithGrantOptions(ctx, ai.GrantOptions{ProjectID: doc.ProjectID, RunID: "m5-mcp"}), readOnly, nil, nil)
		t.Cleanup(revoke)
		return access
	}

	roAcc := grant(true)
	roSess := connectMCP(t, roAcc.URL, roAcc.Token)

	// 1. Run Mixed Effects via MCP run_analysis.
	mixedRes := callDispatch[app.AnalysisResult](t, roSess, "run_analysis",
		fmt.Sprintf(`{"id":%q,"sheet":"Study","version":%d,"spec":{"schema":1,"id":"lmm1","method":"mixed","range":"A1:E10","groups":["A"],"values":["B","C"],"mixed":{"estimator":"reml"}}}`, doc.ID, written.Version))
	if mixedRes.Total < 2 || mixedRes.Results[0].Mixed == nil || mixedRes.Results[0].Mixed.IsSingular {
		t.Fatalf("unexpected MCP mixed result: %+v", mixedRes)
	}
	evRun, evDone := <-events, <-events
	if evRun.ToolName != "edzet_run_analysis" || evRun.Status != "Running" || evDone.Status != "Done" {
		t.Fatalf("missing run_analysis follow events: %+v %+v", evRun, evDone)
	}

	// 2. Run Survival Cox PH via MCP run_analysis.
	coxRes := callDispatch[app.AnalysisResult](t, roSess, "run_analysis",
		fmt.Sprintf(`{"id":%q,"sheet":"Study","version":%d,"spec":{"schema":1,"id":"cox1","method":"survival","range":"A1:E10","values":["C"],"survival":{"task":"cox","time":"D","event":"E","timeOrigin":"study start","ties":"efron"}}}`, doc.ID, written.Version))
	if coxRes.Total != 1 || coxRes.Results[0].Survival == nil || coxRes.Results[0].Survival.Cox == nil {
		t.Fatalf("unexpected MCP cox result: %+v", coxRes)
	}
	<-events
	<-events

	// 3. Preview saving the mixed recipe, verify read-only apply denied, then apply via read-write grant.
	specJSON, _ := json.Marshal(mixedRes.Spec)
	prevPayload := fmt.Sprintf(`{"id":%q,"sheet":"Study","version":%d,"analyses":[{"op":"create","analysisId":"lmm1","spec":%s,"previewHash":%q}]}`,
		doc.ID, written.Version, string(specJSON), mixedRes.PreviewHash)
	plan := callDispatch[app.ChartPlan](t, roSess, "preview_chart", prevPayload)
	<-events
	<-events

	applyMap := map[string]any{}
	_ = json.Unmarshal([]byte(prevPayload), &applyMap)
	applyMap["previewHash"] = plan.PreviewHash
	applyMap["idempotencyKey"] = "mcp-m5-save-1"
	roApply, err := roSess.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_call_tool",
		Arguments: map[string]any{"name": "edzet_apply_chart_changes", "arguments": applyMap},
	})
	if err != nil || !roApply.IsError {
		t.Fatalf("expected read-only grant denial on apply_chart_changes: err=%v res=%+v", err, roApply)
	}

	rwAcc := grant(false)
	rwSess := connectMCP(t, rwAcc.URL, rwAcc.Token)
	applyJSON, _ := json.Marshal(applyMap)
	applied := callDispatch[app.ChartApplied](t, rwSess, "apply_chart_changes", string(applyJSON))
	if applied.Version != written.Version+1 {
		t.Fatalf("unexpected apply version: %+v", applied)
	}
	<-events
	<-events

	// 4. Verify get_analysis over MCP recomputes saved mixed recipe cleanly.
	got := callDispatch[app.AnalysisResult](t, rwSess, "get_analysis",
		fmt.Sprintf(`{"id":%q,"sheet":"Study","analysisId":"lmm1"}`, doc.ID))
	if got.SourceChanged || got.Results[0].Mixed == nil {
		t.Fatalf("unexpected MCP get_analysis result: %+v", got)
	}
}
