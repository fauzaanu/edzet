package canvas

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestParseAndSerializeRoundTripAndUnknownFields(t *testing.T) {
	// Empty body produces a clean empty v1 scene.
	empty := ParseBody("")
	if empty.Corrupt || empty.ReadOnly || empty.Scene.Version != CurrentSchemaVersion || len(empty.Scene.Objects) != 0 {
		t.Fatalf("empty parse = %+v", empty)
	}

	raw := "```edzet-canvas\n" + `{
  "version": 1,
  "futureTopKey": {"hello": "world"},
  "meta": {
    "background": "dots",
    "gridSize": 24,
    "futureMeta": true
  },
  "objects": [
    {
      "id": "note_1",
      "type": "note",
      "x": 10,
      "y": 20,
      "width": 200,
      "height": 120,
      "text": "ދިވެހި <b>note</b>",
      "dir": "rtl",
      "style": {"noteColor": "yellow", "futureStyle": 42},
      "futureObjProp": ["a", "b"]
    },
    {
      "id": "card_media",
      "type": "card",
      "x": 300,
      "y": 40,
      "width": 260,
      "height": 180,
      "cardKind": "media",
      "asset": "assets/photo.png",
      "title": "Harbour photo",
      "target": {"mediaKind": "image", "poster": "assets/thumb.jpg", "futureTarget": "keep"}
    },
    {
      "id": "alien_1",
      "type": "sticky_3d_future",
      "x": 50,
      "y": 60,
      "width": 100,
      "height": 100,
      "zDepth": 99
    }
  ]
}` + "\n```\n"

	res := ParseBody(raw)
	if res.Corrupt || res.ReadOnly || res.ErrorMessage != "" {
		t.Fatalf("unexpected parse error: %+v", res)
	}
	if len(res.Scene.Objects) != 3 {
		t.Fatalf("objects = %d, want 3", len(res.Scene.Objects))
	}
	if string(res.Scene.Extra["futureTopKey"]) != `{"hello": "world"}` {
		t.Fatalf("futureTopKey lost: %s", res.Scene.Extra["futureTopKey"])
	}
	if string(res.Scene.Meta.Extra["futureMeta"]) != "true" {
		t.Fatalf("futureMeta lost: %s", res.Scene.Meta.Extra["futureMeta"])
	}
	if string(res.Scene.Objects[0].Extra["futureObjProp"]) != `["a", "b"]` {
		t.Fatalf("futureObjProp lost: %s", res.Scene.Objects[0].Extra["futureObjProp"])
	}
	if string(res.Scene.Objects[0].Style.Extra["futureStyle"]) != "42" {
		t.Fatalf("futureStyle lost: %s", res.Scene.Objects[0].Style.Extra["futureStyle"])
	}
	if string(res.Scene.Objects[1].Target.Extra["futureTarget"]) != `"keep"` {
		t.Fatalf("futureTarget lost: %s", res.Scene.Objects[1].Target.Extra["futureTarget"])
	}
	if res.Scene.Objects[2].Type != "sticky_3d_future" || string(res.Scene.Objects[2].Extra["zDepth"]) != "99" {
		t.Fatalf("unknown object type not preserved: %+v", res.Scene.Objects[2])
	}

	serialized, err := Serialize(res.Scene)
	if err != nil {
		t.Fatalf("Serialize failed: %v", err)
	}
	// Ensure literal assets/ paths (no \/ escaping) and no HTML escaping of <b>.
	if !strings.Contains(serialized, `"assets/photo.png"`) || !strings.Contains(serialized, `"assets/thumb.jpg"`) {
		t.Fatalf("serialized output missing literal asset paths:\n%s", serialized)
	}
	if !strings.Contains(serialized, `<b>note</b>`) {
		t.Fatalf("serialized output HTML-escaped text:\n%s", serialized)
	}

	res2 := ParseBody(serialized)
	if res2.Corrupt || res2.ReadOnly {
		t.Fatalf("round-trip parse failed: %+v", res2)
	}
	if string(res2.Scene.Extra["futureTopKey"]) == "" ||
		string(res2.Scene.Objects[2].Extra["zDepth"]) != "99" ||
		string(res2.Scene.Objects[0].Style.Extra["futureStyle"]) != "42" {
		t.Fatalf("unknown fields did not survive round-trip: %+v", res2.Scene)
	}
}

func TestNewerVersionAndCorruptBoards(t *testing.T) {
	newer := "```edzet-canvas\n{\"version\": 2, \"objects\": []}\n```\n"
	res := ParseBody(newer)
	if res.Corrupt || !res.ReadOnly || res.ReadOnlyReason != "newer_version" {
		t.Fatalf("newer version parse = %+v, want readOnly newer_version", res)
	}

	cases := []struct {
		name string
		body string
	}{
		{"missing fence", "# Just some markdown without canvas block"},
		{"unclosed fence", "```edzet-canvas\n{\"version\":1,\"objects\":[]}"},
		{"malformed json", "```edzet-canvas\n{not json}\n```"},
		{"non-object json", "```edzet-canvas\n[1,2,3]\n```"},
		{"missing version", "```edzet-canvas\n{\"objects\":[]}\n```"},
		{"zero version", "```edzet-canvas\n{\"version\":0,\"objects\":[]}\n```"},
		{"null objects field", "```edzet-canvas\n{\"version\":1,\"objects\":null}\n```"},
		{"null object element", "```edzet-canvas\n{\"version\":1,\"objects\":[null]}\n```"},
		{"object missing id", "```edzet-canvas\n{\"version\":1,\"objects\":[{\"type\":\"note\",\"x\":0,\"y\":0,\"width\":100,\"height\":80}]}\n```"},
		{"object missing type", "```edzet-canvas\n{\"version\":1,\"objects\":[{\"id\":\"n1\",\"x\":0,\"y\":0,\"width\":100,\"height\":80}]}\n```"},
		{"duplicate object ids", "```edzet-canvas\n{\"version\":1,\"objects\":[{\"id\":\"dup\",\"type\":\"note\",\"x\":0,\"y\":0,\"width\":100,\"height\":80},{\"id\":\"dup\",\"type\":\"note\",\"x\":10,\"y\":10,\"width\":100,\"height\":80}]}\n```"},
		{"negative width", "```edzet-canvas\n{\"version\":1,\"objects\":[{\"id\":\"n1\",\"type\":\"note\",\"x\":0,\"y\":0,\"width\":-10,\"height\":80}]}\n```"},
		{"out of range coordinate", "```edzet-canvas\n{\"version\":1,\"objects\":[{\"id\":\"n1\",\"type\":\"note\",\"x\":5000000,\"y\":0,\"width\":100,\"height\":80}]}\n```"},
		{"connector missing endpoints", "```edzet-canvas\n{\"version\":1,\"objects\":[{\"id\":\"c1\",\"type\":\"connector\",\"x\":0,\"y\":0,\"width\":100,\"height\":100}]}\n```"},
		{"unsafe asset traversal", "```edzet-canvas\n{\"version\":1,\"objects\":[{\"id\":\"card1\",\"type\":\"card\",\"cardKind\":\"media\",\"asset\":\"../secret.png\",\"x\":0,\"y\":0,\"width\":100,\"height\":100}]}\n```"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseBody(tc.body)
			if !got.Corrupt || !got.ReadOnly || got.ReadOnlyReason != "corrupt" || got.ErrorMessage == "" {
				t.Fatalf("got %+v, want corrupt read-only with error message", got)
			}
		})
	}
}

func TestValidationGuards(t *testing.T) {
	badObjects := []struct {
		name string
		obj  Object
	}{
		{"empty id", Object{Type: TypeNote, Width: 10, Height: 10}},
		{"nan x", Object{ID: "a", Type: TypeNote, X: math.NaN()}},
		{"out of range x", Object{ID: "a", Type: TypeNote, X: 2e6}},
		{"negative width", Object{ID: "a", Type: TypeNote, Width: -5}},
		{"traversal asset", Object{ID: "a", Type: TypeCard, CardKind: CardMedia, Asset: "assets/../secret.png"}},
		{"absolute asset", Object{ID: "a", Type: TypeCard, CardKind: CardMedia, Asset: "/etc/passwd"}},
		{"nested asset", Object{ID: "a", Type: TypeCard, CardKind: CardMedia, Asset: "assets/sub/pic.png"}},
		{"bad poster", Object{ID: "a", Type: TypeCard, CardKind: CardMedia, Asset: "assets/v.mp4", Target: &CardTarget{Poster: "../p.jpg"}}},
		{"bad frame bg", Object{ID: "a", Type: TypeFrame, Background: "notassets/bg.png"}},
		{"connector missing ends", Object{ID: "a", Type: TypeConnector}},
	}
	for _, tc := range badObjects {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateObject(tc.obj); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}
}

func TestOpsConnectorBindingsFrameMoveLockAndUndo(t *testing.T) {
	scene := NewScene()
	frame := Object{ID: "f1", Type: TypeFrame, X: 0, Y: 0, Width: 500, Height: 400, Title: "Group A"}
	n1 := Object{ID: "n1", Type: TypeNote, X: 20, Y: 50, Width: 100, Height: 60, FrameID: "f1", Text: "Child"}
	n2 := Object{ID: "n2", Type: TypeNote, X: 300, Y: 50, Width: 100, Height: 60, Text: "Outside overlap"}
	conn := Object{
		ID:   "c1",
		Type: TypeConnector,
		From: &ConnectorEnd{ObjectID: "n1", Side: "right"},
		To:   &ConnectorEnd{ObjectID: "n2", Side: "left"},
	}

	s1, _, err := ApplyOps(scene, []Op{
		{Op: OpAddObject, Object: &frame},
		{Op: OpAddObject, Object: &n1},
		{Op: OpAddObject, Object: &n2},
		{Op: OpAddObject, Object: &conn},
	})
	if err != nil {
		t.Fatalf("initial ops failed: %v", err)
	}
	// Connector should have snapped to n1.right (120, 80) -> n2.left (300, 80).
	c := s1.Objects[3]
	if c.From.X != 120 || c.From.Y != 80 || c.To.X != 300 || c.To.Y != 80 {
		t.Fatalf("connector initial endpoints = (%v,%v)->(%v,%v), want (120,80)->(300,80)", c.From.X, c.From.Y, c.To.X, c.To.Y)
	}

	// Moving frame moves f1 and its member n1, NOT n2 (even though n2 overlaps f1 visually!),
	// and updates c1.From accordingly.
	s2, invMove, err := ApplyOps(s1, []Op{
		{Op: OpMoveObjects, IDs: []string{"f1"}, DX: 50, DY: 25},
	})
	if err != nil {
		t.Fatalf("move frame failed: %v", err)
	}
	if s2.Objects[0].X != 50 || s2.Objects[1].X != 70 || s2.Objects[1].Y != 75 || s2.Objects[2].X != 300 {
		t.Fatalf("unexpected positions after frame move: f1=%+v n1=%+v n2=%+v", s2.Objects[0], s2.Objects[1], s2.Objects[2])
	}
	if s2.Objects[3].From.X != 170 || s2.Objects[3].From.Y != 105 || s2.Objects[3].To.X != 300 {
		t.Fatalf("connector did not track frame child move: %+v", s2.Objects[3])
	}

	// Undo move restores exact pre-move coordinates via ApplyInverseOps.
	s2Undo, _, err := ApplyInverseOps(s2, invMove)
	if err != nil {
		t.Fatalf("undo move failed: %v", err)
	}
	if s2Undo.Objects[1].X != 20 || s2Undo.Objects[3].From.X != 120 {
		t.Fatalf("undo move mismatch: n1=%+v c1=%+v", s2Undo.Objects[1], s2Undo.Objects[3])
	}

	// Public ApplyOps must reject internal undo ops (restore_objects / replace_objects).
	if _, _, err := ApplyOps(s2, invMove); err == nil {
		t.Fatal("expected public ApplyOps to reject internal replace_objects op")
	}

	// Deleting n1 detaches c1.From while preserving its last (170, 105) coordinates;
	// Undo restores n1 at original index AND restores c1.From.ObjectID == "n1"!
	s3, invDel, err := ApplyOps(s2, []Op{
		{Op: OpDeleteObjects, IDs: []string{"n1"}},
	})
	if err != nil {
		t.Fatalf("delete n1 failed: %v", err)
	}
	if len(s3.Objects) != 3 {
		t.Fatalf("objects after delete = %d, want 3", len(s3.Objects))
	}
	cAfterDel := s3.Objects[2]
	if cAfterDel.From.ObjectID != "" || cAfterDel.From.X != 170 || cAfterDel.From.Y != 105 || cAfterDel.To.ObjectID != "n2" {
		t.Fatalf("connector after delete = %+v", cAfterDel)
	}
	if _, _, err := ApplyOps(s3, invDel); err == nil {
		t.Fatal("expected public ApplyOps to reject internal restore_objects op")
	}
	s3Undo, _, err := ApplyInverseOps(s3, invDel)
	if err != nil {
		t.Fatalf("undo delete failed: %v", err)
	}
	if len(s3Undo.Objects) != 4 || s3Undo.Objects[1].ID != "n1" || s3Undo.Objects[3].From.ObjectID != "n1" {
		t.Fatalf("undo delete did not restore object index and connector binding: %+v", s3Undo.Objects)
	}

	// Lock n2: update, move, delete must all fail; unlock succeeds.
	lockTrue := true
	lockFalse := false
	sLocked, _, err := ApplyOps(s2, []Op{{Op: OpSetLocked, IDs: []string{"n2"}, Locked: &lockTrue}})
	if err != nil {
		t.Fatalf("lock failed: %v", err)
	}
	if _, _, err := ApplyOps(sLocked, []Op{{Op: OpMoveObjects, IDs: []string{"n2"}, DX: 10}}); err == nil {
		t.Fatal("expected move of locked object to fail")
	}
	if _, _, err := ApplyOps(sLocked, []Op{{Op: OpUpdateObject, ID: "n2", Patch: json.RawMessage(`{"text":"hijack"}`)}}); err == nil {
		t.Fatal("expected update of locked object to fail")
	}
	if _, _, err := ApplyOps(sLocked, []Op{{Op: OpDeleteObjects, IDs: []string{"n2"}}}); err == nil {
		t.Fatal("expected delete of locked object to fail")
	}
	sUnlocked, _, err := ApplyOps(sLocked, []Op{{Op: OpSetLocked, IDs: []string{"n2"}, Locked: &lockFalse}})
	if err != nil {
		t.Fatalf("unlock failed: %v", err)
	}
	if _, _, err := ApplyOps(sUnlocked, []Op{{Op: OpUpdateObject, ID: "n2", Patch: json.RawMessage(`{"width":200}`)}}); err != nil {
		t.Fatalf("update after unlock failed: %v", err)
	}

	// Add stroke + erase stroke + reorder.
	stroke := Object{ID: "st1", Type: TypeStroke, X: 10, Y: 10, Points: [][]float64{{0, 0}, {40, 20, 0.8}}}
	sStroke, _, err := ApplyOps(sUnlocked, []Op{{Op: OpAddStroke, Object: &stroke}})
	if err != nil {
		t.Fatalf("add stroke failed: %v", err)
	}
	if st := sStroke.Objects[len(sStroke.Objects)-1]; st.Width != 40 || st.Height != 20 || len(st.Points[0]) != 3 {
		t.Fatalf("stroke normalization = %+v", st)
	}
	if _, _, err := ApplyOps(sStroke, []Op{{Op: OpEraseStrokes, IDs: []string{"n2"}}}); err == nil {
		t.Fatal("expected erase_strokes on note to fail")
	}
	sErased, invErase, err := ApplyOps(sStroke, []Op{{Op: OpEraseStrokes, IDs: []string{"st1"}}})
	if err != nil || len(sErased.Objects) != 4 {
		t.Fatalf("erase stroke failed: %v", err)
	}
	sRestored, _, err := ApplyInverseOps(sErased, invErase)
	if err != nil || len(sRestored.Objects) != 5 {
		t.Fatalf("undo erase stroke failed: %v", err)
	}
	sReordered, invReorder, err := ApplyOps(sRestored, []Op{{Op: OpReorderObjects, IDs: []string{"f1"}, Order: "front"}})
	if err != nil || sReordered.Objects[len(sReordered.Objects)-1].ID != "f1" {
		t.Fatalf("reorder front failed: %v, order=%+v", err, sReordered.Objects)
	}
	sReorderedUndo, _, err := ApplyInverseOps(sReordered, invReorder)
	if err != nil || sReorderedUndo.Objects[0].ID != "f1" {
		t.Fatalf("undo reorder failed: %v", err)
	}
}

func TestJSONCanvasColorEditInvalidatesJCColorAndRejectsBadURL(t *testing.T) {
	if _, _, err := ImportJSONCanvas([]byte(`{"nodes":[{"id":"l1","type":"link","x":0,"y":0,"width":100,"height":80,"url":"javascript:alert(1)"}]}`), nil); err == nil {
		t.Fatal("expected javascript: link URL to be rejected on JSON Canvas import")
	}

	imported, _, err := ImportJSONCanvas([]byte(`{"nodes":[{"id":"t1","type":"text","x":0,"y":0,"width":120,"height":80,"color":"3","text":"Note"}]}`), nil)
	if err != nil {
		t.Fatalf("ImportJSONCanvas: %v", err)
	}
	// Editing style color via ApplyOps must clear stale jcColor so export uses the new color.
	edited, _, err := ApplyOps(imported, []Op{
		{Op: OpUpdateObject, ID: "t1", Patch: json.RawMessage(`{"style":{"noteColor":"sage","fillColor":"#dff0e4"}}`)},
	})
	if err != nil {
		t.Fatalf("ApplyOps style update: %v", err)
	}
	if _, has := edited.Objects[0].Extra["jcColor"]; has {
		t.Fatal("expected jcColor to be cleared when style color changed via ApplyOps")
	}
	exported, _, err := ExportJSONCanvas(edited)
	if err != nil {
		t.Fatalf("ExportJSONCanvas: %v", err)
	}
	if strings.Contains(string(exported), `"color": "3"`) {
		t.Fatalf("expected updated color in export, got:\n%s", string(exported))
	}

	// MergePreservedExtra must also drop jcColor when colors change on full save.
	next := imported.Clone()
	next.Objects[0].Style = &Style{NoteColor: "rose", FillColor: "#f7dce0"}
	next.Objects[0].Extra = nil
	merged := MergePreservedExtra(imported, next)
	if _, has := merged.Objects[0].Extra["jcColor"]; has {
		t.Fatal("expected MergePreservedExtra to drop stale jcColor after color edit")
	}
}

func TestBoundsAndObjectsInRegionOffscreenConnector(t *testing.T) {
	scene := NewScene()
	scene.Objects = []Object{
		{ID: "left", Type: TypeNote, X: -500, Y: 0, Width: 100, Height: 100},
		{ID: "right", Type: TypeNote, X: 500, Y: 0, Width: 100, Height: 100},
		{
			ID:      "bridge",
			Type:    TypeConnector,
			Routing: "straight",
			From:    &ConnectorEnd{X: -400, Y: 50, ObjectID: "left"},
			To:      &ConnectorEnd{X: 500, Y: 50, ObjectID: "right"},
			X:       -400, Y: 50, Width: 900, Height: 0,
		},
	}
	b := Bounds(scene)
	if b.X != -500 || b.Y != 0 || b.Width != 1100 || b.Height != 100 {
		t.Fatalf("Bounds = %+v", b)
	}
	// Region right in the middle: neither endpoint note is inside, only the crossing connector!
	hits := ObjectsInRegion(scene, Rect{X: -50, Y: 0, Width: 100, Height: 100})
	if len(hits) != 1 || hits[0].ID != "bridge" {
		t.Fatalf("ObjectsInRegion middle = %+v, want [bridge]", hits)
	}
	// Region far above connector chord should miss straight connector.
	miss := ObjectsInRegion(scene, Rect{X: -50, Y: -300, Width: 100, Height: 100})
	if len(miss) != 0 {
		t.Fatalf("ObjectsInRegion far = %+v, want empty", miss)
	}
}

func TestSearchTextBacklinksAssetsAndDiff(t *testing.T) {
	scene := NewScene()
	scene.Objects = []Object{
		{ID: "obj_secret_id_999", Type: TypeNote, X: 12345, Y: 67890, Width: 200, Height: 100, Text: "Maldives climate note [[TargetDoc]] #climate"},
		{ID: "txt_1", Type: TypeText, X: 10, Y: 10, Width: 100, Height: 40, Text: "ދިވެހި ސުރުޚީ"},
		{ID: "shp_1", Type: TypeShape, X: 10, Y: 10, Width: 100, Height: 40, Shape: "diamond", Label: "Decision Gate"},
		{ID: "frm_1", Type: TypeFrame, X: 0, Y: 0, Width: 400, Height: 400, Title: "Research Frame", Background: "assets/bg.png"},
		{ID: "con_1", Type: TypeConnector, From: &ConnectorEnd{X: 0, Y: 0}, To: &ConnectorEnd{X: 10, Y: 10}, Label: "supports"},
		{ID: "crd_doc", Type: TypeCard, CardKind: CardDocument, DocID: "doc-abc", Title: "Annual Report", Description: "Summary card"},
		{ID: "crd_media", Type: TypeCard, CardKind: CardMedia, Asset: "assets/chart.png", Title: "Chart", Target: &CardTarget{Poster: "assets/poster.jpg"}},
		{ID: "crd_url", Type: TypeCard, CardKind: CardURL, URL: "https://hidden-url-token.example/secret", Title: "Reference Link"},
		{ID: "str_1", Type: TypeStroke, X: 1, Y: 2, Width: 50, Height: 50, Points: [][]float64{{0, 0, 0.5}, {50, 50, 0.9}}},
	}
	body, err := Serialize(scene)
	if err != nil {
		t.Fatal(err)
	}

	searchText := ExtractSearchText(body)
	for _, want := range []string{"Maldives climate note", "ދިވެހި ސުރުޚީ", "Decision Gate", "Research Frame", "supports", "Annual Report", "Summary card", "Chart", "Reference Link"} {
		if !strings.Contains(searchText, want) {
			t.Errorf("ExtractSearchText missing %q in:\n%s", want, searchText)
		}
	}
	for _, forbid := range []string{"obj_secret_id_999", "12345", "67890", "hidden-url-token", "assets/chart.png", "edzet-canvas", "diamond"} {
		if strings.Contains(searchText, forbid) {
			t.Errorf("ExtractSearchText leaked %q in:\n%s", forbid, searchText)
		}
	}

	if ids := ExtractBacklinkDocIDs(body); !slices.Equal(ids, []string{"doc-abc"}) {
		t.Fatalf("ExtractBacklinkDocIDs = %v", ids)
	}
	if assets := ExtractAssetPaths(body); !slices.Equal(assets, []string{"assets/bg.png", "assets/chart.png", "assets/poster.jpg"}) {
		t.Fatalf("ExtractAssetPaths = %v", assets)
	}
	if notes := ExtractNoteTexts(body); len(notes) != 2 {
		t.Fatalf("ExtractNoteTexts = %v", notes)
	}

	// Diff between original and mutated scene.
	s2, _, err := ApplyOps(scene, []Op{
		{Op: OpUpdateObject, ID: "txt_1", Patch: json.RawMessage(`{"text":"Updated heading"}`)},
		{Op: OpDeleteObjects, IDs: []string{"str_1"}},
		{Op: OpAddObject, Object: &Object{ID: "n_new", Type: TypeNote, X: 0, Y: 0, Width: 100, Height: 80, Text: "New"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	body2, _ := Serialize(s2)
	diff := Diff(body, body2)
	if diff.AddedCount != 1 || diff.RemovedCount != 1 || diff.ModifiedCount != 1 {
		t.Fatalf("Diff = %+v", diff)
	}
	preview := BuildPreview(body2)
	if preview.ObjectCount != 9 || preview.CountsByType[TypeNote] != 2 {
		t.Fatalf("BuildPreview = %+v", preview)
	}
}

func TestJSONCanvasImportAndExport(t *testing.T) {
	fixture := `{
  "customTop": {"source": "obsidian"},
  "nodes": [
    {
      "id": "g1",
      "type": "group",
      "x": 0,
      "y": 0,
      "width": 600,
      "height": 400,
      "label": "Phase 1",
      "background": "assets/backdrop.png",
      "backgroundStyle": "cover",
      "xVendor": 123
    },
    {
      "id": "t1",
      "type": "text",
      "x": 20,
      "y": 30,
      "width": 200,
      "height": 100,
      "color": "3",
      "text": "Hello from JSON Canvas"
    },
    {
      "id": "f_doc",
      "type": "file",
      "x": 260,
      "y": 30,
      "width": 220,
      "height": 140,
      "file": "Notes/Spec.edzet",
      "subpath": "#Architecture"
    },
    {
      "id": "f_missing",
      "type": "file",
      "x": 260,
      "y": 200,
      "width": 220,
      "height": 120,
      "file": "Missing/Gone.md"
    },
    {
      "id": "l1",
      "type": "link",
      "x": 20,
      "y": 200,
      "width": 200,
      "height": 100,
      "url": "https://jsoncanvas.org/spec/1.0/"
    }
  ],
  "edges": [
    {
      "id": "e1",
      "fromNode": "t1",
      "fromSide": "right",
      "toNode": "f_doc",
      "toSide": "left",
      "toEnd": "arrow",
      "label": "references",
      "color": "#2563eb",
      "edgeVendor": "ok"
    },
    {
      "id": "e_dangling",
      "fromNode": "t1",
      "toNode": "nonexistent_node",
      "label": "broken"
    }
  ]
}`

	resolver := func(fp string) (string, string, string, bool) {
		switch fp {
		case "Notes/Spec.edzet":
			return "doc-spec-1", CardDocument, "", true
		case "assets/backdrop.png":
			return "", CardMedia, "assets/backdrop.png", true
		default:
			return "", "", "", false
		}
	}

	scene, report, err := ImportJSONCanvas([]byte(fixture), resolver)
	if err != nil {
		t.Fatalf("ImportJSONCanvas failed: %v", err)
	}
	if len(report.UnresolvedPaths) != 1 || report.UnresolvedPaths[0] != "Missing/Gone.md" {
		t.Fatalf("UnresolvedPaths = %v", report.UnresolvedPaths)
	}
	if len(report.DanglingEdges) != 1 || !strings.Contains(report.DanglingEdges[0], "e_dangling") {
		t.Fatalf("DanglingEdges = %v", report.DanglingEdges)
	}
	if string(scene.Extra["customTop"]) != `{"source": "obsidian"}` {
		t.Fatalf("customTop not preserved: %s", scene.Extra["customTop"])
	}
	// Verify stacking order preserved and visual overlap did NOT set frameId!
	if scene.Objects[0].ID != "g1" || scene.Objects[0].Type != TypeFrame || scene.Objects[0].Background != "assets/backdrop.png" {
		t.Fatalf("group import = %+v", scene.Objects[0])
	}
	if scene.Objects[1].ID != "t1" || scene.Objects[1].FrameID != "" {
		t.Fatalf("overlapping text node unexpectedly got frameId: %+v", scene.Objects[1])
	}
	if scene.Objects[2].DocID != "doc-spec-1" || scene.Objects[2].Target == nil || scene.Objects[2].Target.HeadingSlug != "architecture" {
		t.Fatalf("file node with subpath = %+v", scene.Objects[2])
	}
	if scene.Objects[4].CardKind != CardURL || scene.Objects[4].URL != "https://jsoncanvas.org/spec/1.0/" {
		t.Fatalf("link node = %+v", scene.Objects[4])
	}

	// Duplicate ID must fail import.
	if _, _, err := ImportJSONCanvas([]byte(`{"nodes":[{"id":"dup","type":"text","x":0,"y":0,"width":10,"height":10,"text":"a"},{"id":"dup","type":"text","x":0,"y":0,"width":10,"height":10,"text":"b"}]}`), nil); err == nil {
		t.Fatal("expected duplicate node id to fail")
	}

	// Add lossy native elements (stroke, shape, fractional coords, free connector, rotation) and inspect export.
	sceneWithNative := scene.Clone()
	sceneWithNative.Objects = append(sceneWithNative.Objects,
		Object{ID: "ink1", Type: TypeStroke, X: 5, Y: 5, Width: 20, Height: 20, Points: [][]float64{{0, 0, 0.5}, {20, 20, 0.5}}},
		Object{ID: "dia1", Type: TypeShape, X: 10.4, Y: 20.6, Width: 100, Height: 80, Rotation: 15, Shape: "diamond", Label: "Decide"},
		Object{ID: "free_c", Type: TypeConnector, From: &ConnectorEnd{X: 0, Y: 0}, To: &ConnectorEnd{X: 50, Y: 50}},
	)
	inspect := InspectJSONCanvasExport(sceneWithNative)
	if !inspect.Lossy || inspect.DroppedCount < 2 || inspect.RoundedCount < 1 || len(inspect.Warnings) == 0 {
		t.Fatalf("InspectJSONCanvasExport = %+v", inspect)
	}
	exported, expReport, err := ExportJSONCanvasWithResolver(sceneWithNative, func(docID string) string {
		if docID == "doc-spec-1" {
			return "Notes/Spec.edzet"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("ExportJSONCanvas failed: %v", err)
	}
	if !expReport.Lossy {
		t.Fatalf("expected lossy export report")
	}
	// Verify native scene was NOT mutated.
	if sceneWithNative.Objects[len(sceneWithNative.Objects)-2].X != 10.4 {
		t.Fatal("ExportJSONCanvas mutated input scene")
	}
	// Verify exported JSON Canvas is valid and preserves unknown keys.
	var parsedOut map[string]any
	if err := json.Unmarshal(exported, &parsedOut); err != nil {
		t.Fatalf("exported JSON invalid: %v\n%s", err, exported)
	}
	if _, ok := parsedOut["customTop"]; !ok {
		t.Fatalf("exported JSON lost customTop: %s", exported)
	}
	if !strings.Contains(string(exported), `"xVendor": 123`) || !strings.Contains(string(exported), `"edgeVendor": "ok"`) {
		t.Fatalf("exported JSON lost vendor unknown fields:\n%s", exported)
	}
}

func TestTextAliasNormalizationOnAddAndUpdate(t *testing.T) {
	scene := NewScene()

	// 1. Add objects using misplaced text/label/title aliases.
	s1, _, err := ApplyOps(scene, []Op{
		{
			Op: OpAddObject,
			Object: &Object{
				ID: "shp_from_text", Type: TypeShape, X: 0, Y: 0, Width: 180, Height: 80,
				Shape: "rounded", Text: "Shape From Text", Title: "Ignored Title",
			},
		},
		{
			Op: OpAddObject,
			Object: &Object{
				ID: "shp_from_title", Type: TypeShape, X: 200, Y: 0, Width: 180, Height: 80,
				Title: "Shape From Title",
			},
		},
		{
			Op: OpAddObject,
			Object: &Object{
				ID: "shp_keep_label", Type: TypeShape, X: 400, Y: 0, Width: 180, Height: 80,
				Label: "Canonical Label", Text: "Stray Text",
			},
		},
		{
			Op: OpAddObject,
			Object: &Object{
				ID: "conn_1", Type: TypeConnector,
				From: &ConnectorEnd{ObjectID: "shp_from_text"},
				To:   &ConnectorEnd{ObjectID: "shp_from_title"},
				Text: "Connector From Text",
			},
		},
		{
			Op: OpAddObject,
			Object: &Object{
				ID: "note_1", Type: TypeNote, X: 0, Y: 120, Width: 160, Height: 100,
				Label: "Note From Label", Title: "Unused Note Title",
			},
		},
		{
			Op: OpAddObject,
			Object: &Object{
				ID: "text_1", Type: TypeText, X: 200, Y: 120, Width: 160, Height: 40,
				Title: "Text From Title",
			},
		},
		{
			Op: OpAddObject,
			Object: &Object{
				ID: "frame_1", Type: TypeFrame, X: 0, Y: 260, Width: 400, Height: 200,
				Label: "Frame From Label", Text: "Unused Frame Text",
			},
		},
		{
			Op: OpAddObject,
			Object: &Object{
				ID: "card_1", Type: TypeCard, X: 450, Y: 260, Width: 260, Height: 160,
				CardKind: CardURL, URL: "https://example.com",
				Text: "Card From Text", Description: "Keep This Description",
			},
		},
		{
			Op: OpAddObject,
			Object: &Object{
				ID: "alien_1", Type: "future_widget", X: 750, Y: 0, Width: 120, Height: 120,
				Text: "Alien Text", Label: "Alien Label", Title: "Alien Title",
				Extra: map[string]json.RawMessage{"custom": json.RawMessage(`"ok"`)},
			},
		},
	})
	if err != nil {
		t.Fatalf("ApplyOps add aliases failed: %v", err)
	}

	byID := make(map[string]Object, len(s1.Objects))
	for _, o := range s1.Objects {
		byID[o.ID] = o
	}

	if o := byID["shp_from_text"]; o.Label != "Shape From Text" || o.Text != "" || o.Title != "" {
		t.Fatalf("shp_from_text = %+v", o)
	}
	if o := byID["shp_from_title"]; o.Label != "Shape From Title" || o.Text != "" || o.Title != "" {
		t.Fatalf("shp_from_title = %+v", o)
	}
	if o := byID["shp_keep_label"]; o.Label != "Canonical Label" || o.Text != "" || o.Title != "" {
		t.Fatalf("shp_keep_label = %+v", o)
	}
	if o := byID["conn_1"]; o.Label != "Connector From Text" || o.Text != "" || o.Title != "" {
		t.Fatalf("conn_1 = %+v", o)
	}
	if o := byID["note_1"]; o.Text != "Note From Label" || o.Label != "" || o.Title != "" {
		t.Fatalf("note_1 = %+v", o)
	}
	if o := byID["text_1"]; o.Text != "Text From Title" || o.Label != "" || o.Title != "" {
		t.Fatalf("text_1 = %+v", o)
	}
	if o := byID["frame_1"]; o.Title != "Frame From Label" || o.Label != "" || o.Text != "" {
		t.Fatalf("frame_1 = %+v", o)
	}
	if o := byID["card_1"]; o.Title != "Card From Text" || o.Description != "Keep This Description" || o.Label != "" || o.Text != "" {
		t.Fatalf("card_1 = %+v", o)
	}
	if o := byID["alien_1"]; o.Text != "Alien Text" || o.Label != "Alien Label" || o.Title != "Alien Title" || string(o.Extra["custom"]) != `"ok"` {
		t.Fatalf("unknown object type mutated: %+v", o)
	}

	// Verify ExtractSearchText and MatchObjectID find normalized objects.
	body, err := Serialize(s1)
	if err != nil {
		t.Fatalf("Serialize failed: %v", err)
	}
	searchText := ExtractSearchText(body)
	for _, want := range []string{
		"Shape From Text", "Shape From Title", "Canonical Label",
		"Connector From Text", "Note From Label", "Text From Title",
		"Frame From Label", "Card From Text", "Keep This Description",
	} {
		if !strings.Contains(searchText, want) {
			t.Errorf("ExtractSearchText missing %q in:\n%s", want, searchText)
		}
	}
	if got := MatchObjectID(body, "Shape From Text"); got != "shp_from_text" {
		t.Fatalf("MatchObjectID(shape) = %q, want shp_from_text", got)
	}
	if got := MatchObjectID(body, "Connector From Text"); got != "conn_1" {
		t.Fatalf("MatchObjectID(connector) = %q, want conn_1", got)
	}

	// 2. Patch existing objects with alias keys (overwriting existing canonical values)
	// while keeping canonical keys dominant when both appear and leaving unknown types untouched.
	s2, _, err := ApplyOps(s1, []Op{
		{Op: OpUpdateObject, ID: "shp_from_text", Patch: json.RawMessage(`{"text":"Updated Shape Label"}`)},
		{Op: OpUpdateObject, ID: "shp_keep_label", Patch: json.RawMessage(`{"label":"Explicit Label","text":"Dropped Alias"}`)},
		{Op: OpUpdateObject, ID: "conn_1", Patch: json.RawMessage(`{"title":"Updated Connector"}`)},
		{Op: OpUpdateObject, ID: "note_1", Patch: json.RawMessage(`{"label":"Updated Note"}`)},
		{Op: OpUpdateObject, ID: "text_1", Patch: json.RawMessage(`{"label":"Updated Text"}`)},
		{Op: OpUpdateObject, ID: "frame_1", Patch: json.RawMessage(`{"text":"Updated Frame"}`)},
		{Op: OpUpdateObject, ID: "card_1", Patch: json.RawMessage(`{"label":"Updated Card"}`)},
		{Op: OpUpdateObject, ID: "alien_1", Patch: json.RawMessage(`{"text":"Alien Text 2","custom":"still_ok"}`)},
	})
	if err != nil {
		t.Fatalf("ApplyOps patch aliases failed: %v", err)
	}

	byID2 := make(map[string]Object, len(s2.Objects))
	for _, o := range s2.Objects {
		byID2[o.ID] = o
	}

	if o := byID2["shp_from_text"]; o.Label != "Updated Shape Label" || o.Text != "" || o.Title != "" {
		t.Fatalf("patched shp_from_text = %+v", o)
	}
	if o := byID2["shp_keep_label"]; o.Label != "Explicit Label" || o.Text != "" || o.Title != "" {
		t.Fatalf("patched shp_keep_label = %+v", o)
	}
	if o := byID2["conn_1"]; o.Label != "Updated Connector" || o.Text != "" || o.Title != "" {
		t.Fatalf("patched conn_1 = %+v", o)
	}
	if o := byID2["note_1"]; o.Text != "Updated Note" || o.Label != "" || o.Title != "" {
		t.Fatalf("patched note_1 = %+v", o)
	}
	if o := byID2["text_1"]; o.Text != "Updated Text" || o.Label != "" || o.Title != "" {
		t.Fatalf("patched text_1 = %+v", o)
	}
	if o := byID2["frame_1"]; o.Title != "Updated Frame" || o.Label != "" || o.Text != "" {
		t.Fatalf("patched frame_1 = %+v", o)
	}
	if o := byID2["card_1"]; o.Title != "Updated Card" || o.Description != "Keep This Description" || o.Label != "" || o.Text != "" {
		t.Fatalf("patched card_1 = %+v", o)
	}
	if o := byID2["alien_1"]; o.Text != "Alien Text 2" || o.Label != "Alien Label" || o.Title != "Alien Title" || string(o.Extra["custom"]) != `"still_ok"` {
		t.Fatalf("patched alien_1 = %+v", o)
	}

	// 3. Explicit empty canonical patch clears label even if a previously saved board had stray text.
	legacyScene := NewScene()
	legacyScene.Objects = []Object{
		{ID: "legacy_shp", Type: TypeShape, X: 0, Y: 0, Width: 100, Height: 60, Label: "Old", Text: "OldStray"},
	}
	s3, _, err := ApplyOps(legacyScene, []Op{
		{Op: OpUpdateObject, ID: "legacy_shp", Patch: json.RawMessage(`{"label":""}`)},
	})
	if err != nil {
		t.Fatalf("ApplyOps clear legacy shape failed: %v", err)
	}
	if o := s3.Objects[0]; o.Label != "" || o.Text != "" || o.Title != "" {
		t.Fatalf("clearing canonical label resurrected stray text: %+v", o)
	}

	// 4. Previously saved legacy board with shape.text is still discoverable by ExtractSearchText / MatchObjectID.
	legacyBody := "```edzet-canvas\n{\"version\":1,\"objects\":[{\"id\":\"old_shp\",\"type\":\"shape\",\"x\":0,\"y\":0,\"width\":120,\"height\":60,\"text\":\"Legacy Saved Shape\"}]}\n```\n"
	if got := ExtractSearchText(legacyBody); !strings.Contains(got, "Legacy Saved Shape") {
		t.Fatalf("ExtractSearchText missed legacy shape.text: %q", got)
	}
	if got := MatchObjectID(legacyBody, "legacy saved"); got != "old_shp" {
		t.Fatalf("MatchObjectID missed legacy shape.text: %q", got)
	}
}

func TestExtractAssetPathsFromRichMarkdownNotesAndText(t *testing.T) {
	scene := NewScene()
	scene.Objects = []Object{
		{
			ID:     "note_img",
			Type:   TypeNote,
			X:      0,
			Y:      0,
			Width:  260,
			Height: 200,
			Text: strings.Join([]string{
				"Architecture Diagram",
				"",
				"![System Flow](assets/system-flow.png)",
				"![Encoded Photo](assets/design%20review.jpg \"Design Review\")",
				"![Dot Slash](./assets/diagram.webp)",
				"![Remote Rejected](https://example.com/remote.png)",
				"![Traversal Rejected](../secrets/key.png)",
				"![NonAsset Rejected](docs/other.png)",
				"```markdown",
				"![Inside Fence](assets/ignored-in-code.png)",
				"```",
			}, "\n"),
		},
		{
			ID:     "text_img",
			Type:   TypeText,
			X:      300,
			Y:      0,
			Width:  320,
			Height: 160,
			Text:   "## Roadmap\n\n![Duplicate](assets/system-flow.png)\n![Angle](<assets/roadmap card.png>)",
		},
		{
			ID:       "card_dup",
			Type:     TypeCard,
			CardKind: CardMedia,
			X:        640,
			Y:        0,
			Width:    240,
			Height:   180,
			Asset:    "assets/system-flow.png",
			Title:    "Flow",
		},
	}

	body, err := Serialize(scene)
	if err != nil {
		t.Fatal(err)
	}

	got := ExtractAssetPaths(body)
	want := []string{
		"assets/system-flow.png",
		"assets/design review.jpg",
		"assets/diagram.webp",
		"assets/roadmap card.png",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ExtractAssetPaths = %v, want %v", got, want)
	}
}

func TestNormalizeCardKindAndOpsAliasNormalization(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"  ", ""},
		{"spreadsheet", CardSpreadsheet},
		{"sheet", CardSpreadsheet},
		{"sheets", CardSpreadsheet},
		{"workbook", CardSpreadsheet},
		{"  SHEET ", CardSpreadsheet},
		{"chart", CardSpreadsheet},
		{"charts", CardSpreadsheet},
		{"graph", CardSpreadsheet},
		{"graphs", CardSpreadsheet},
		{"plot", CardSpreadsheet},
		{"plots", CardSpreadsheet},
		{"spreadsheet_chart", CardSpreadsheet},
		{"spreadsheet-chart", CardSpreadsheet},
		{"sheet_chart", CardSpreadsheet},
		{"sheet-chart", CardSpreadsheet},
		{"  CHART ", CardSpreadsheet},
		{"document", CardDocument},
		{"doc", CardDocument},
		{"docs", CardDocument},
		{"note", CardDocument},
		{"presentation", CardPresentation},
		{"slide", CardPresentation},
		{"slides", CardPresentation},
		{"deck", CardPresentation},
		{"design", CardDesign},
		{"media", CardMedia},
		{"url", CardURL},
		{"link", CardURL},
		{"browser", CardBrowser},
		{"FutureCustomKind", "FutureCustomKind"},
	}
	for _, tc := range cases {
		if got := NormalizeCardKind(tc.in); got != tc.want {
			t.Errorf("NormalizeCardKind(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	scene, _, err := ApplyOps(NewScene(), []Op{
		{
			Op: OpAddObject,
			Object: &Object{
				ID: "c1", Type: TypeCard, X: 0, Y: 0, Width: 280, Height: 180,
				CardKind: "sheet", DocID: "wb-1", Title: "Budget",
			},
		},
		{
			Op: OpAddObject,
			Object: &Object{
				ID: "c2", Type: TypeCard, X: 320, Y: 0, Width: 280, Height: 180,
				CardKind: "doc", DocID: "doc-1", Title: "Plan",
			},
		},
		{
			Op:    OpUpdateObject,
			ID:    "c2",
			Patch: json.RawMessage(`{"cardKind":"workbook"}`),
		},
	})
	if err != nil {
		t.Fatalf("ApplyOps: %v", err)
	}
	if scene.Objects[0].CardKind != CardSpreadsheet {
		t.Fatalf("added c1.CardKind = %q, want %q", scene.Objects[0].CardKind, CardSpreadsheet)
	}
	if scene.Objects[1].CardKind != CardSpreadsheet {
		t.Fatalf("patched c2.CardKind = %q, want %q", scene.Objects[1].CardKind, CardSpreadsheet)
	}

	// ParseBody also normalizes legacy/alias cardKind values on disk while preserving unknown future kinds.
	rawLegacy := "```edzet-canvas\n" + `{"version":1,"objects":[{"id":"legacy_sheet","type":"card","x":0,"y":0,"width":240,"height":160,"cardKind":"sheet","docId":"wb-1"},{"id":"future_card","type":"card","x":0,"y":200,"width":240,"height":160,"cardKind":"FutureWidget"}]}` + "\n```\n"
	parsed := ParseBody(rawLegacy)
	if parsed.Corrupt || parsed.ReadOnly || len(parsed.Scene.Objects) != 2 {
		t.Fatalf("ParseBody legacy = %+v", parsed)
	}
	if parsed.Scene.Objects[0].CardKind != CardSpreadsheet {
		t.Fatalf("parsed legacy_sheet.CardKind = %q, want %q", parsed.Scene.Objects[0].CardKind, CardSpreadsheet)
	}
	if parsed.Scene.Objects[1].CardKind != "FutureWidget" {
		t.Fatalf("parsed future_card.CardKind = %q, want FutureWidget", parsed.Scene.Objects[1].CardKind)
	}

	// Chart aliases report true via IsChartCardKindAlias and preserve chart display intent
	// across ApplyOps (add_object + update_object) and ParseBody.
	for _, alias := range []string{"chart", "charts", "graph", "graphs", "plot", "plots", "spreadsheet_chart", "spreadsheet-chart", "sheet_chart", "sheet-chart", " CHART "} {
		if !IsChartCardKindAlias(alias) {
			t.Errorf("IsChartCardKindAlias(%q) = false, want true", alias)
		}
	}
	for _, nonAlias := range []string{"", "spreadsheet", "sheet", "document", "FutureCustomKind"} {
		if IsChartCardKindAlias(nonAlias) {
			t.Errorf("IsChartCardKindAlias(%q) = true, want false", nonAlias)
		}
	}

	chartScene, _, err := ApplyOps(NewScene(), []Op{
		{
			Op: OpAddObject,
			Object: &Object{
				ID: "ch1", Type: TypeCard, X: 0, Y: 0, Width: 360, Height: 260,
				CardKind: "chart", DocID: "wb-1", Title: "36 months of spending",
			},
		},
		{
			Op: OpAddObject,
			Object: &Object{
				ID: "ch2", Type: TypeCard, X: 400, Y: 0, Width: 360, Height: 260,
				CardKind: "graph", DocID: "wb-1", Title: "Monthly Breakdown",
				Target: &CardTarget{SheetName: "Projection", ChartID: "ch_2"},
			},
		},
		{
			Op: OpAddObject,
			Object: &Object{
				ID: "ch3", Type: TypeCard, X: 0, Y: 300, Width: 320, Height: 200,
				CardKind: CardSpreadsheet, DocID: "wb-1", Title: "Switch Me",
				Target: &CardTarget{Mode: "range", SheetName: "Projection"},
			},
		},
		{
			Op:    OpUpdateObject,
			ID:    "ch3",
			Patch: json.RawMessage(`{"cardKind":"sheet_chart"}`),
		},
	})
	if err != nil {
		t.Fatalf("ApplyOps(chart aliases): %v", err)
	}
	if chartScene.Objects[0].CardKind != CardSpreadsheet || chartScene.Objects[0].Target == nil || chartScene.Objects[0].Target.Mode != "chart" {
		t.Fatalf("ch1 = %+v, want spreadsheet card with target.mode=chart", chartScene.Objects[0])
	}
	if chartScene.Objects[1].CardKind != CardSpreadsheet || chartScene.Objects[1].Target == nil || chartScene.Objects[1].Target.Mode != "chart" || chartScene.Objects[1].Target.ChartID != "ch_2" || chartScene.Objects[1].Target.SheetName != "Projection" {
		t.Fatalf("ch2 = %+v, want spreadsheet card with mode=chart preserving sheetName & chartId", chartScene.Objects[1])
	}
	if chartScene.Objects[2].CardKind != CardSpreadsheet || chartScene.Objects[2].Target == nil || chartScene.Objects[2].Target.Mode != "chart" || chartScene.Objects[2].Target.SheetName != "Projection" {
		t.Fatalf("ch3 = %+v, want patched spreadsheet card switched to mode=chart preserving sheetName", chartScene.Objects[2])
	}

	rawLegacyChart := "```edzet-canvas\n" + `{"version":1,"objects":[{"id":"legacy_chart","type":"card","x":0,"y":0,"width":360,"height":260,"cardKind":"chart","docId":"wb-1","title":"36 months of spending"},{"id":"legacy_sheet_chart","type":"card","x":400,"y":0,"width":360,"height":260,"cardKind":"spreadsheet_chart","docId":"wb-1","target":{"sheetName":"Projection"}}]}` + "\n```\n"
	parsedChart := ParseBody(rawLegacyChart)
	if parsedChart.Corrupt || parsedChart.ReadOnly || len(parsedChart.Scene.Objects) != 2 {
		t.Fatalf("ParseBody legacy chart = %+v", parsedChart)
	}
	if parsedChart.Scene.Objects[0].CardKind != CardSpreadsheet || parsedChart.Scene.Objects[0].Target == nil || parsedChart.Scene.Objects[0].Target.Mode != "chart" {
		t.Fatalf("parsed legacy_chart = %+v, want spreadsheet with target.mode=chart", parsedChart.Scene.Objects[0])
	}
	if parsedChart.Scene.Objects[1].CardKind != CardSpreadsheet || parsedChart.Scene.Objects[1].Target == nil || parsedChart.Scene.Objects[1].Target.Mode != "chart" || parsedChart.Scene.Objects[1].Target.SheetName != "Projection" {
		t.Fatalf("parsed legacy_sheet_chart = %+v, want spreadsheet with target.mode=chart and sheetName=Projection", parsedChart.Scene.Objects[1])
	}
}
