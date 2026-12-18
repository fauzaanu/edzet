package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/canvas"
)

func TestCanvasMCPToolsAndLiveFollowing(t *testing.T) {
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
