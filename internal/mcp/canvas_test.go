package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/canvas"
	"edzet/internal/model"
	"edzet/internal/spreadsheets"
)

func TestCanvasMCPToolsAndLiveFollowing(t *testing.T) {
	t.Parallel()
	loop, workspace, _, _, _ := hybridLoopback(t)
	events := make(chan ai.Event, 32)
	loop.SetFollow(func(e ai.Event) { events <- e })
	loop.SetSubagents(nil)

	session := overHTTP(t, loop.URL+"?mode=full", loop.Token)

	// 1. Create canvas with initial objects and verify live follow reports ID without leaking private text.
	rawCreated := successful(t, session, "create_canvas", `{
		"title": "Architecture Board",
		"objects": [
			{"id": "f1", "type": "frame", "x": 0, "y": 0, "width": 600, "height": 400, "title": "Private Frame Title"},
			{"id": "n1", "type": "note", "x": 20, "y": 30, "width": 200, "height": 100, "frameId": "f1", "text": "Secret Sticky Content"},
			{"id": "s1", "type": "stroke", "x": 10, "y": 10, "points": [[0,0,0.5],[50,40,0.8]]}
		]
	}`)
	var created canvasSummaryResult
	if err := json.Unmarshal(rawCreated, &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Version != 2 || created.TotalObjects != 3 {
		t.Fatalf("created canvas = %+v", created)
	}
	first, last := <-events, <-events
	if first.Status != "Running" || last.Status != "Done" || last.Scope.DocumentID != created.ID {
		t.Fatalf("create_canvas follow events = %+v / %+v", first, last)
	}
	if strings.Contains(first.Arguments, "Secret Sticky") || strings.Contains(first.Arguments, "Private Frame") {
		t.Fatalf("create_canvas follow leaked content: %s", first.Arguments)
	}
	if !strings.Contains(first.Arguments, `"f1"`) {
		t.Fatalf("create_canvas follow should forward first objectId/frameId: %s", first.Arguments)
	}

	// 1b. list_canvases discovers the created board.
	var listed struct {
		Items []struct {
			ID          string `json:"id"`
			ObjectCount int    `json:"objectCount"`
		} `json:"items"`
	}
	if err := json.Unmarshal(successful(t, session, "list_canvases", `{}`), &listed); err != nil {
		t.Fatal(err)
	}
	<-events
	<-events
	if len(listed.Items) != 1 || listed.Items[0].ID != created.ID || listed.Items[0].ObjectCount != 3 {
		t.Fatalf("list_canvases = %+v", listed)
	}

	// 2. Get canvas omits stroke points by default and includes them when includePoints=true.
	var gotDefault canvasSummaryResult
	if err := json.Unmarshal(successful(t, session, "get_canvas", `{"id":"`+created.ID+`"}`), &gotDefault); err != nil {
		t.Fatal(err)
	}
	<-events
	<-events
	if gotDefault.Objects[2].Type != canvas.TypeStroke || len(gotDefault.Objects[2].Points) != 0 {
		t.Fatalf("expected stroke points omitted by default, got %+v", gotDefault.Objects[2])
	}

	var gotPoints canvasSummaryResult
	if err := json.Unmarshal(successful(t, session, "get_canvas", `{"id":"`+created.ID+`","includePoints":true,"objectId":"n1"}`), &gotPoints); err != nil {
		t.Fatal(err)
	}
	getStart, _ := <-events, <-events
	if !strings.Contains(getStart.Arguments, `"objectId"`) || !strings.Contains(getStart.Arguments, `"n1"`) {
		t.Fatalf("get_canvas follow missing objectId: %s", getStart.Arguments)
	}
	if len(gotPoints.Objects[2].Points) != 2 {
		t.Fatalf("expected stroke points included, got %+v", gotPoints.Objects[2].Points)
	}

	// 3. Edit canvas using connect, add_card, update_object, move_objects, and verify live follow coordinates.
	rawEdit := successful(t, session, "edit_canvas", `{
		"id": "`+created.ID+`",
		"version": 2,
		"objectId": "card_1",
		"frameId": "f1",
		"operations": [
			{"op": "add_card", "id": "card_1", "x": 300, "y": 40, "cardKind": "url", "url": "https://private.example/secret", "title": "Spec Link", "frameId": "f1"},
			{"op": "connect", "id": "conn_1", "fromId": "n1", "toId": "card_1", "label": "links to"},
			{"op": "update_object", "id": "n1", "patch": {"text": "Top Secret Updated Text"}}
		]
	}`)
	var edited canvasEditResult
	if err := json.Unmarshal(rawEdit, &edited); err != nil {
		t.Fatal(err)
	}
	if edited.Version != 3 || edited.AppliedCount != 3 || edited.Summary.ObjectCount != 5 {
		t.Fatalf("edit_canvas result = %+v", edited)
	}
	editStart, editDone := <-events, <-events
	if editStart.ToolName != "edzet_edit_canvas" || !strings.Contains(editStart.Arguments, `"objectId"`) || !strings.Contains(editStart.Arguments, `"card_1"`) || !strings.Contains(editStart.Arguments, `"f1"`) || editDone.Status != "Done" {
		t.Fatalf("edit_canvas follow = %+v / %+v", editStart, editDone)
	}
	if strings.Contains(editStart.Arguments, "Top Secret") || strings.Contains(editStart.Arguments, "private.example") {
		t.Fatalf("edit_canvas follow leaked content: %s", editStart.Arguments)
	}

	// 4. Stale version fails with conflict.
	stale := call(t, session, "edit_canvas", `{"id":"`+created.ID+`","version":2,"operations":[{"op":"delete_objects","ids":["n1"]}]}`)
	<-events
	<-events
	if !stale.IsError {
		t.Fatalf("expected stale version edit_canvas to fail, got %+v", stale)
	}

	// 5. Layout, block, export, and batch layout tools reject DocumentCanvas cleanly.
	if res := call(t, session, "update_document_layout", `{"id":"`+created.ID+`","version":3,"patch":{"page":{"size":"A4"}}}`); !res.IsError {
		t.Fatalf("expected update_document_layout to reject canvas, got %+v", res)
	}
	if res := call(t, session, "edit_document_blocks", `{"id":"`+created.ID+`","version":3,"operations":[]}`); !res.IsError {
		t.Fatalf("expected edit_document_blocks to reject canvas, got %+v", res)
	}
	if res := call(t, session, "export_document", `{"documentId":"`+created.ID+`","format":"pdf"}`); !res.IsError {
		t.Fatalf("expected export_document to reject canvas, got %+v", res)
	}
	if res := call(t, session, "batch", `{"commands":[{"operation":"update_document_layout","layoutPatch":{"id":"`+created.ID+`","version":3,"patch":{"page":{"size":"A4"}}}}]}`); !res.IsError {
		t.Fatalf("expected batch update_document_layout to reject canvas, got %+v", res)
	}

	// 6. Search Mode discovers canvas tools via category "canvas".
	searchSession := overHTTP(t, loop.URL, loop.Token)
	var catRes searchToolsResult
	if err := json.Unmarshal(successful(t, searchSession, "search_tools", `{"category":"canvas"}`), &catRes); err != nil {
		t.Fatal(err)
	}
	if catRes.TotalTools != 4 {
		t.Fatalf("expected 4 tools in canvas category, got %+v", catRes)
	}
	_ = workspace
}

func TestCanvasMCPAliasNormalizationAndSchemaDocs(t *testing.T) {
	t.Parallel()
	loop, workspace, _, _, _ := hybridLoopback(t)
	loop.SetSubagents(nil)
	session := overHTTP(t, loop.URL+"?mode=full", loop.Token)

	// 1. Verify create_canvas and edit_canvas tool descriptions and canvasObjectInput schema docs.
	toolsRes, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	toolByName := map[string]string{}
	schemaByName := map[string]string{}
	for _, tl := range toolsRes.Tools {
		toolByName[tl.Name] = tl.Description
		rawSchema, _ := json.Marshal(tl.InputSchema)
		schemaByName[tl.Name] = string(rawSchema)
	}
	for _, name := range []string{"edzet_create_canvas", "edzet_edit_canvas"} {
		desc := toolByName[name]
		if !strings.Contains(desc, "label for shape/connector") || !strings.Contains(desc, "title for frame/card") {
			t.Errorf("%s description missing canonical text field summary: %q", name, desc)
		}
		schema := schemaByName[name]
		for _, want := range []string{
			"For shape and connector: visible label text",
			"For text and note: visible body text",
			"For frame and card: visible title text",
			"rectangle, rounded (default), pill, ellipse, diamond, or triangle",
		} {
			if !strings.Contains(schema, want) {
				t.Errorf("%s input schema missing %q", name, want)
			}
		}
	}

	// 2. Create canvas passing text on shape, label on note, text on frame, text on card (with description).
	rawCreated := successful(t, session, "create_canvas", `{
		"title": "Alias Test Board",
		"objects": [
			{"id": "s1", "type": "shape", "x": 0, "y": 0, "width": 160, "height": 70, "shape": "pill", "text": "Start Step"},
			{"id": "n1", "type": "note", "x": 0, "y": 100, "width": 180, "height": 100, "label": "Sticky From Label"},
			{"id": "t1", "type": "text", "x": 220, "y": 100, "width": 180, "height": 40, "title": "Heading From Title"},
			{"id": "f1", "type": "frame", "x": -20, "y": -20, "width": 500, "height": 300, "text": "Frame From Text"},
			{"id": "c1", "type": "card", "x": 220, "y": 0, "width": 240, "height": 140, "cardKind": "url", "url": "https://example.com", "text": "Card From Text", "description": "Preserved Description"}
		]
	}`)
	var created canvasSummaryResult
	if err := json.Unmarshal(rawCreated, &created); err != nil {
		t.Fatal(err)
	}
	objs := map[string]canvas.Object{}
	for _, o := range created.Objects {
		objs[o.ID] = o
	}
	if o := objs["s1"]; o.Label != "Start Step" || o.Text != "" || o.Title != "" {
		t.Fatalf("create_canvas shape alias = %+v", o)
	}
	if o := objs["n1"]; o.Text != "Sticky From Label" || o.Label != "" || o.Title != "" {
		t.Fatalf("create_canvas note alias = %+v", o)
	}
	if o := objs["t1"]; o.Text != "Heading From Title" || o.Label != "" || o.Title != "" {
		t.Fatalf("create_canvas text alias = %+v", o)
	}
	if o := objs["f1"]; o.Title != "Frame From Text" || o.Text != "" || o.Label != "" {
		t.Fatalf("create_canvas frame alias = %+v", o)
	}
	if o := objs["c1"]; o.Title != "Card From Text" || o.Description != "Preserved Description" || o.Text != "" || o.Label != "" {
		t.Fatalf("create_canvas card alias = %+v", o)
	}

	// Verify ExtractSearchText & MatchObjectID on the saved document body.
	savedDoc, err := workspace.GetDocument(t.Context(), created.ID)
	if err != nil {
		t.Fatalf("GetDocument: %v", err)
	}
	if got := canvas.ExtractSearchText(savedDoc.Body); !strings.Contains(got, "Start Step") {
		t.Fatalf("ExtractSearchText missing normalized shape label: %q", got)
	}
	if got := canvas.MatchObjectID(savedDoc.Body, "Start Step"); got != "s1" {
		t.Fatalf("MatchObjectID = %q, want s1", got)
	}

	// 3. Edit canvas: add shape & connector with text alias, and patch existing shape/note/frame/card via aliases.
	successful(t, session, "edit_canvas", `{
		"id": "`+created.ID+`",
		"version": 2,
		"operations": [
			{"op": "add_object", "object": {"id": "s2", "type": "shape", "x": 300, "y": 200, "width": 160, "height": 70, "text": "End Step"}},
			{"op": "add_object", "object": {"id": "conn1", "type": "connector", "from": {"x": 0, "y": 0, "objectId": "s1"}, "to": {"x": 0, "y": 0, "objectId": "s2"}, "text": "Flows To"}},
			{"op": "update_object", "id": "s1", "patch": {"text": "Renamed Start"}},
			{"op": "update_object", "id": "n1", "patch": {"title": "Renamed Sticky"}},
			{"op": "update_object", "id": "f1", "patch": {"label": "Renamed Frame"}},
			{"op": "update_object", "id": "c1", "patch": {"label": "Renamed Card"}}
		]
	}`)

	var after canvasSummaryResult
	if err := json.Unmarshal(successful(t, session, "get_canvas", `{"id":"`+created.ID+`"}`), &after); err != nil {
		t.Fatal(err)
	}
	afterObjs := map[string]canvas.Object{}
	for _, o := range after.Objects {
		afterObjs[o.ID] = o
	}
	if o := afterObjs["s1"]; o.Label != "Renamed Start" || o.Text != "" {
		t.Fatalf("patched s1 = %+v", o)
	}
	if o := afterObjs["s2"]; o.Label != "End Step" || o.Text != "" {
		t.Fatalf("added s2 = %+v", o)
	}
	if o := afterObjs["conn1"]; o.Label != "Flows To" || o.Text != "" {
		t.Fatalf("added conn1 = %+v", o)
	}
	if o := afterObjs["n1"]; o.Text != "Renamed Sticky" || o.Title != "" || o.Label != "" {
		t.Fatalf("patched n1 = %+v", o)
	}
	if o := afterObjs["f1"]; o.Title != "Renamed Frame" || o.Label != "" || o.Text != "" {
		t.Fatalf("patched f1 = %+v", o)
	}
	if o := afterObjs["c1"]; o.Title != "Renamed Card" || o.Description != "Preserved Description" || o.Label != "" || o.Text != "" {
		t.Fatalf("patched c1 = %+v", o)
	}
}

func TestCanvasMCPCardKindSheetAliasNormalizationAndLivePreview(t *testing.T) {
	t.Parallel()
	loop, workspace, _, _, _ := hybridLoopback(t)
	loop.SetSubagents(nil)
	session := overHTTP(t, loop.URL+"?mode=full", loop.Token)

	projectID, err := targetProject(t.Context(), workspace, "")
	if err != nil {
		t.Fatalf("targetProject: %v", err)
	}
	wbDoc, err := workspace.CreateSpreadsheet(t.Context(), app.CreateSpreadsheetRequest{
		ProjectID: projectID,
		Title:     "Budget Workbook",
		SheetName: "Costs",
	})
	if err != nil {
		t.Fatalf("CreateSpreadsheet: %v", err)
	}
	if _, err := workspace.WriteRange(t.Context(), app.WriteRangeRequest{
		ID: wbDoc.ID, Version: wbDoc.Version, Sheet: "Costs", Range: "A1:B2",
		Values: [][]string{
			{"Category", "MVR"},
			{"Catering", "18000"},
		},
	}); err != nil {
		t.Fatalf("WriteRange: %v", err)
	}

	// 1. create_canvas with cardKind: "sheet" normalizes to "spreadsheet".
	rawCreated := successful(t, session, "create_canvas", `{
		"title": "Sheet Alias Board",
		"objects": [
			{"id": "card_create_sheet", "type": "card", "x": 0, "y": 0, "width": 320, "height": 220, "cardKind": "sheet", "docId": "`+wbDoc.ID+`", "title": "Budget"}
		]
	}`)
	var created canvasSummaryResult
	if err := json.Unmarshal(rawCreated, &created); err != nil {
		t.Fatal(err)
	}
	if len(created.Objects) != 1 || created.Objects[0].CardKind != canvas.CardSpreadsheet {
		t.Fatalf("create_canvas normalized cardKind = %+v, want %q", created.Objects, canvas.CardSpreadsheet)
	}

	// 2. edit_canvas with add_card (sheet/sheets/workbook/doc/slides) and update_object patching cardKind: "sheet".
	successful(t, session, "edit_canvas", `{
		"id": "`+created.ID+`",
		"version": 2,
		"operations": [
			{"op": "add_card", "id": "card_add_sheet", "x": 360, "y": 0, "cardKind": "sheet", "docId": "`+wbDoc.ID+`", "title": "Added Sheet"},
			{"op": "add_card", "id": "card_add_sheets", "x": 720, "y": 0, "cardKind": "sheets", "docId": "`+wbDoc.ID+`", "title": "Added Sheets"},
			{"op": "add_card", "id": "card_add_workbook", "x": 0, "y": 260, "cardKind": "workbook", "docId": "`+wbDoc.ID+`", "title": "Added Workbook"},
			{"op": "add_card", "id": "card_add_doc", "x": 360, "y": 260, "cardKind": "doc", "title": "Doc Alias"},
			{"op": "add_card", "id": "card_add_slides", "x": 720, "y": 260, "cardKind": "slides", "title": "Slides Alias"},
			{"op": "update_object", "id": "card_add_doc", "patch": {"cardKind": "sheet", "docId": "`+wbDoc.ID+`"}}
		]
	}`)

	var after canvasSummaryResult
	if err := json.Unmarshal(successful(t, session, "get_canvas", `{"id":"`+created.ID+`"}`), &after); err != nil {
		t.Fatal(err)
	}
	byID := map[string]canvas.Object{}
	for _, o := range after.Objects {
		byID[o.ID] = o
	}
	for _, id := range []string{"card_create_sheet", "card_add_sheet", "card_add_sheets", "card_add_workbook", "card_add_doc"} {
		obj, ok := byID[id]
		if !ok {
			t.Fatalf("missing object %q in canvas", id)
		}
		if obj.CardKind != canvas.CardSpreadsheet {
			t.Fatalf("object %q cardKind = %q, want %q", id, obj.CardKind, canvas.CardSpreadsheet)
		}
		prev, err := workspace.ResolveCardPreview(t.Context(), created.ID, obj)
		if err != nil {
			t.Fatalf("ResolveCardPreview(%s): %v", id, err)
		}
		if prev.Status != app.CardStatusOK || prev.CardKind != canvas.CardSpreadsheet || prev.Spreadsheet == nil {
			t.Fatalf("ResolveCardPreview(%s) = %+v, want live spreadsheet preview", id, prev)
		}
		if strings.Contains(prev.Message, "unsupported card kind") {
			t.Fatalf("ResolveCardPreview(%s) returned unsupported card kind warning: %q", id, prev.Message)
		}
	}
	if byID["card_add_slides"].CardKind != canvas.CardPresentation {
		t.Fatalf("card_add_slides cardKind = %q, want %q", byID["card_add_slides"].CardKind, canvas.CardPresentation)
	}
}

func TestCanvasMCPCardKindChartAliasNormalizationAndLivePreview(t *testing.T) {
	t.Parallel()
	loop, workspace, _, _, _ := hybridLoopback(t)
	loop.SetSubagents(nil)
	session := overHTTP(t, loop.URL+"?mode=full", loop.Token)

	projectID, err := targetProject(t.Context(), workspace, "")
	if err != nil {
		t.Fatalf("targetProject: %v", err)
	}

	// Workbook with two charts (reproducing the Commute vs Scoopy scenario).
	wb := spreadsheets.NewWorkbook("Projection", false)
	wb.Sheets[0].Cells = map[string]string{
		"A1": "Month", "B1": "Commute", "C1": "Scoopy",
		"A2": "M1", "B2": "1500", "C2": "24000",
		"A3": "M36", "B3": "54000", "C3": "37000",
	}
	wb.Sheets[0].Charts = []spreadsheets.Chart{
		{ID: "ch_first", Type: "bar", Range: "A1:C3", Title: "Overview"},
		{ID: "ch_36mo", Type: "line", Range: "A1:C3", Title: "36 months of spending"},
	}
	storedWB, err := spreadsheets.StoredValidated(wb)
	if err != nil {
		t.Fatalf("StoredValidated: %v", err)
	}
	wbDoc, err := workspace.CreateDocument(t.Context(), model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentSpreadsheet,
		Title:     "Commute vs Scoopy",
		Body:      storedWB,
	})
	if err != nil {
		t.Fatalf("CreateDocument(spreadsheet): %v", err)
	}

	// Zero-chart workbook for fallback testing.
	wbNoCharts, err := workspace.CreateSpreadsheet(t.Context(), app.CreateSpreadsheetRequest{
		ProjectID: projectID,
		Title:     "Inputs",
		SheetName: "Sheet1",
	})
	if err != nil {
		t.Fatalf("CreateSpreadsheet(no charts): %v", err)
	}
	if _, err := workspace.WriteRange(t.Context(), app.WriteRangeRequest{
		ID: wbNoCharts.ID, Version: wbNoCharts.Version, Sheet: "Sheet1", Range: "A1:B2",
		Values: [][]string{{"Item", "MVR"}, {"Taxi", "50"}},
	}); err != nil {
		t.Fatalf("WriteRange: %v", err)
	}

	// 1. create_canvas with cardKind: "chart" normalizes to "spreadsheet" + target.mode: "chart".
	rawCreated := successful(t, session, "create_canvas", `{
		"title": "Commute vs Scoopy — decision board",
		"objects": [
			{"id": "card_create_chart", "type": "card", "x": 0, "y": 0, "width": 360, "height": 260, "cardKind": "chart", "docId": "`+wbDoc.ID+`", "title": "36 months of spending"}
		]
	}`)
	var created canvasSummaryResult
	if err := json.Unmarshal(rawCreated, &created); err != nil {
		t.Fatal(err)
	}
	if len(created.Objects) != 1 || created.Objects[0].CardKind != canvas.CardSpreadsheet || created.Objects[0].Target == nil || created.Objects[0].Target.Mode != "chart" {
		t.Fatalf("create_canvas normalized chart card = %+v, want spreadsheet with target.mode=chart", created.Objects)
	}

	// 2. edit_canvas with add_card chart aliases, explicit chartId, zero-chart fallback, and update_object patching cardKind: "graph".
	successful(t, session, "edit_canvas", `{
		"id": "`+created.ID+`",
		"version": 2,
		"operations": [
			{"op": "add_card", "id": "card_add_chart", "x": 400, "y": 0, "cardKind": "chart", "docId": "`+wbDoc.ID+`", "title": "Auto Chart"},
			{"op": "add_card", "id": "card_add_charts", "x": 800, "y": 0, "cardKind": "charts", "docId": "`+wbDoc.ID+`", "title": "Explicit Chart", "target": {"chartId": "ch_36mo"}},
			{"op": "add_card", "id": "card_add_graph", "x": 0, "y": 300, "cardKind": "graph", "docId": "`+wbDoc.ID+`", "title": "Graph Alias"},
			{"op": "add_card", "id": "card_add_sheet_chart", "x": 400, "y": 300, "cardKind": "sheet_chart", "docId": "`+wbDoc.ID+`", "title": "Sheet Chart Alias"},
			{"op": "add_card", "id": "card_add_zero_chart", "x": 800, "y": 300, "cardKind": "chart", "docId": "`+wbNoCharts.ID+`", "title": "Zero Chart Fallback"},
			{"op": "add_card", "id": "card_patch_to_chart", "x": 0, "y": 600, "cardKind": "spreadsheet", "docId": "`+wbDoc.ID+`", "title": "Range To Chart", "target": {"mode": "range", "sheetName": "Projection"}},
			{"op": "update_object", "id": "card_patch_to_chart", "patch": {"cardKind": "plot"}}
		]
	}`)

	var after canvasSummaryResult
	if err := json.Unmarshal(successful(t, session, "get_canvas", `{"id":"`+created.ID+`"}`), &after); err != nil {
		t.Fatal(err)
	}
	byID := map[string]canvas.Object{}
	for _, o := range after.Objects {
		byID[o.ID] = o
	}

	chartCards := []struct {
		id          string
		wantChartID string
	}{
		{"card_create_chart", "ch_36mo"},
		{"card_add_chart", "ch_first"},
		{"card_add_charts", "ch_36mo"},
		{"card_add_graph", "ch_first"},
		{"card_add_sheet_chart", "ch_first"},
		{"card_patch_to_chart", "ch_first"},
	}
	for _, tc := range chartCards {
		obj, ok := byID[tc.id]
		if !ok {
			t.Fatalf("missing object %q in canvas", tc.id)
		}
		if obj.CardKind != canvas.CardSpreadsheet {
			t.Fatalf("object %q cardKind = %q, want %q", tc.id, obj.CardKind, canvas.CardSpreadsheet)
		}
		if obj.Target == nil || obj.Target.Mode != "chart" {
			t.Fatalf("object %q target = %+v, want mode=chart", tc.id, obj.Target)
		}
		prev, err := workspace.ResolveCardPreview(t.Context(), created.ID, obj)
		if err != nil {
			t.Fatalf("ResolveCardPreview(%s): %v", tc.id, err)
		}
		if prev.Status != app.CardStatusOK || prev.CardKind != canvas.CardSpreadsheet || prev.Spreadsheet == nil || prev.Spreadsheet.Chart == nil {
			t.Fatalf("ResolveCardPreview(%s) = %+v, want live chart preview", tc.id, prev)
		}
		if prev.Spreadsheet.Chart.ChartID != tc.wantChartID {
			t.Fatalf("ResolveCardPreview(%s) chartId = %q, want %q", tc.id, prev.Spreadsheet.Chart.ChartID, tc.wantChartID)
		}
		if strings.Contains(prev.Message, "unsupported card kind") {
			t.Fatalf("ResolveCardPreview(%s) returned unsupported card kind warning: %q", tc.id, prev.Message)
		}
	}

	// Zero-chart spreadsheet falls back cleanly to table preview.
	zeroObj := byID["card_add_zero_chart"]
	if zeroObj.CardKind != canvas.CardSpreadsheet || zeroObj.Target == nil || zeroObj.Target.Mode != "chart" {
		t.Fatalf("card_add_zero_chart = %+v, want spreadsheet with mode=chart", zeroObj)
	}
	zeroPrev, err := workspace.ResolveCardPreview(t.Context(), created.ID, zeroObj)
	if err != nil {
		t.Fatalf("ResolveCardPreview(card_add_zero_chart): %v", err)
	}
	if zeroPrev.Status != app.CardStatusOK || zeroPrev.Spreadsheet == nil || zeroPrev.Spreadsheet.Chart != nil || len(zeroPrev.Spreadsheet.Cells) < 2 {
		t.Fatalf("ResolveCardPreview(card_add_zero_chart) = %+v, want graceful spreadsheet table fallback", zeroPrev)
	}
}
