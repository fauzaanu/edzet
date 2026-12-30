package remote

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"unicode/utf8"

	"edzet/internal/browser/trail"
	"edzet/internal/canvas"
	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/remote/transport"
	"edzet/internal/spreadsheets"
	"edzet/internal/vault"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / max(1, w)),
				G: uint8((y * 255) / max(1, h)),
				B: 180,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func unpackReply(t *testing.T, raw []byte) []byte {
	t.Helper()
	hdr, _, _, err := transport.UnpackFrame(raw, 8<<20)
	if err != nil {
		t.Fatalf("UnpackFrame: %v", err)
	}
	return hdr
}

func TestCanvasProjectionAllObjectTypesAndCards(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	foreign := openFolder(t, w)
	foreignDoc := create(t, w, foreign.Workspace.ID, model.DocumentNote, "Top secret foreign vault content")

	f := openFolder(t, w)
	projectID := f.Workspace.ID

	// Import a real raster PNG into the active vault's assets/ directory.
	disk, err := vault.Open(f.Path)
	if err != nil {
		t.Fatal(err)
	}
	pngBytes := makeTestPNG(t, 480, 320)
	assetPath, err := disk.ImportMediaBytes("diagram.png", base64.StdEncoding.EncodeToString(pngBytes))
	if err != nil {
		disk.Close()
		t.Fatal(err)
	}
	disk.Close()

	// Create linked documents of every supported type + another canvas board.
	longNoteText := strings.Repeat("ހެލޯ ", 120) + "[hidden](https://secret.example/path)"
	linkedNote, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentNote,
		Title:     "Field Notes",
		Body:      "# Summary\n\n" + longNoteText,
		Direction: model.DirectionRTL,
	})
	if err != nil {
		t.Fatal(err)
	}

	deck := presentations.Deck{Settings: presentations.DefaultSettings(presentations.Size16x9)}
	s1 := deck.NewSlide("title")
	s1.SetPlaceholder("title", "Opening Slide")
	s2 := deck.NewSlide("title")
	s2.SetPlaceholder("title", "Q4 Roadmap")
	deck.Slides = []presentations.Slide{s1, s2}
	linkedDeck, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentPresentation,
		Title:     "Strategy Deck",
		Body:      presentations.Serialize(deck),
	})
	if err != nil {
		t.Fatal(err)
	}

	wb := spreadsheets.NewWorkbook("Budget", false)
	wb.Sheets[0].Cells["A1"] = "Item"
	wb.Sheets[0].Cells["B1"] = "Cost"
	wb.Sheets[0].Cells["A2"] = "Hosting"
	wb.Sheets[0].Cells["B2"] = "=40+60"
	wbBody, err := spreadsheets.Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	linkedSheet, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentSpreadsheet,
		Title:     "Q1 Budget",
		Body:      wbBody,
	})
	if err != nil {
		t.Fatal(err)
	}

	tr := trail.NewDocument()
	tr.Nodes = []trail.TrailNode{{ID: "n1", Title: "Edzet Docs", URL: "https://edzet.com/guide", Active: true}}
	tr.Meta.ActiveNode = "n1"
	tr.Annotations = []trail.Annotation{{ID: "a1", NodeID: "n1", Quote: "Offline-first studio"}}
	linkedBrowser, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentBrowser,
		Title:     "Research Trail",
		Body:      trail.SerializeStored(tr),
	})
	if err != nil {
		t.Fatal(err)
	}

	otherCanvas, err := w.CreateCanvas(ctx, projectID, nil, "Nested Board")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.ApplyCanvasOps(ctx, otherCanvas.ID, otherCanvas.Version, "seed-other", []canvas.Op{{
		Op: canvas.OpAddObject,
		Object: &canvas.Object{
			ID:     "other-note",
			Type:   canvas.TypeNote,
			X:      10,
			Y:      10,
			Width:  200,
			Height: 120,
			Text:   "NEVER_RECURSIVELY_LEAK",
		},
	}}); err != nil {
		t.Fatal(err)
	}

	// Create target canvas board with all 7 native types + edge-case cards + Extra.
	board, err := w.CreateCanvas(ctx, projectID, nil, "Architecture Board")
	if err != nil {
		t.Fatal(err)
	}

	strokePts := make([][]float64, 500)
	for i := range strokePts {
		strokePts[i] = []float64{float64(i) * 2.0, float64(i%25) * 3.0, 0.75}
	}
	sw := 3.0
	op := 0.85
	fs := 18.0
	cr := 12.0

	scene := canvas.NewScene()
	scene.Meta = canvas.SceneMeta{
		Background: "grid",
		GridSize:   32,
		Extra:      map[string]json.RawMessage{"secretMetaExtra": json.RawMessage(`"meta_secret"`)},
	}
	scene.Objects = []canvas.Object{
		{
			ID:     "frame-1",
			Type:   canvas.TypeFrame,
			X:      0,
			Y:      0,
			Width:  1200,
			Height: 900,
			Locked: true,
			Title:  "System Overview",
			Background: assetPath, // Must NOT leak into remote JSON!
			Style: &canvas.Style{
				FillColor: "#f8fafc",
				Extra:     map[string]json.RawMessage{"secretStyle": json.RawMessage(`"style_secret"`)},
			},
			Extra: map[string]json.RawMessage{"secretObjExtra": json.RawMessage(`"obj_secret"`)},
		},
		{
			ID:      "note-1",
			Type:    canvas.TypeNote,
			X:       40,
			Y:       60,
			Width:   240,
			Height:  160,
			FrameID: "frame-1",
			Text:    "މުހިންމު ނޯޓް",
			Dir:     "rtl",
			Style:   &canvas.Style{NoteColor: "yellow", FontSize: &fs, TextAlign: "right"},
		},
		{
			ID:     "text-1",
			Type:   canvas.TypeText,
			X:      320,
			Y:      60,
			Width:  300,
			Height: 100,
			Text:   strings.Repeat("ދ", 3500), // > 8192 bytes UTF-8 (each Thaana rune is 2 bytes -> 7000? Let's make sure > 8192)
			Dir:    "auto",
			Style:  &canvas.Style{TextColor: "#111111", FontFamily: "sans"},
		},
		{
			ID:       "shape-1",
			Type:     canvas.TypeShape,
			X:        40,
			Y:        260,
			Width:    180,
			Height:   100,
			Rotation: 15,
			Shape:    "rectangle",
			Label:    "API Gateway",
			Style: &canvas.Style{
				FillColor:    "#e0f2fe",
				StrokeColor:  "#0284c7",
				StrokeWidth:  &sw,
				Opacity:      &op,
				CornerRadius: &cr,
				Dash:         "dashed",
			},
		},
		{
			ID:         "conn-1",
			Type:       canvas.TypeConnector,
			X:          220,
			Y:          140,
			Width:      100,
			Height:     170,
			Label:      "feeds",
			Routing:    "elbow",
			StartArrow: "none",
			EndArrow:   "arrow",
			From:       &canvas.ConnectorEnd{X: 280, Y: 140, ObjectID: "note-1", Side: "right"},
			To:         &canvas.ConnectorEnd{X: 320, Y: 110, ObjectID: "text-1", Side: "left"},
		},
		{
			ID:     "stroke-1",
			Type:   canvas.TypeStroke,
			X:      50,
			Y:      400,
			Width:  998,
			Height: 72,
			Points: strokePts,
			Style:  &canvas.Style{StrokeColor: "#dc2626", StrokeWidth: &sw},
		},
		{
			ID:       "card-doc",
			Type:     canvas.TypeCard,
			X:        640,
			Y:        60,
			Width:    260,
			Height:   180,
			CardKind: canvas.CardDocument,
			DocID:    linkedNote.ID,
			Title:    "Notes Card",
			Target:   &canvas.CardTarget{Mode: "heading", HeadingText: "Summary"},
		},
		{
			ID:       "card-pres",
			Type:     canvas.TypeCard,
			X:        640,
			Y:        260,
			Width:    260,
			Height:   180,
			CardKind: canvas.CardPresentation,
			DocID:    linkedDeck.ID,
			Target:   &canvas.CardTarget{Mode: "slide", SlideID: s2.ID},
		},
		{
			ID:       "card-sheet",
			Type:     canvas.TypeCard,
			X:        640,
			Y:        460,
			Width:    260,
			Height:   180,
			CardKind: canvas.CardSpreadsheet,
			DocID:    linkedSheet.ID,
			Target:   &canvas.CardTarget{SheetName: "Budget", RangeRef: "A1:B2"},
		},
		{
			ID:       "card-browser",
			Type:     canvas.TypeCard,
			X:        920,
			Y:        60,
			Width:    260,
			Height:   180,
			CardKind: canvas.CardBrowser,
			DocID:    linkedBrowser.ID,
			Target:   &canvas.CardTarget{TrailNodeID: "n1", AnnotationID: "a1"},
		},
		{
			ID:       "card-canvas-nested",
			Type:     canvas.TypeCard,
			X:        920,
			Y:        260,
			Width:    260,
			Height:   180,
			CardKind: canvas.CardDocument,
			DocID:    otherCanvas.ID,
		},
		{
			ID:       "card-canvas-self",
			Type:     canvas.TypeCard,
			X:        920,
			Y:        460,
			Width:    260,
			Height:   180,
			CardKind: canvas.CardDocument,
			DocID:    board.ID,
		},
		{
			ID:       "card-foreign",
			Type:     canvas.TypeCard,
			X:        920,
			Y:        660,
			Width:    260,
			Height:   180,
			CardKind: canvas.CardDocument,
			DocID:    foreignDoc.ID,
		},
		{
			ID:          "card-media",
			Type:        canvas.TypeCard,
			X:           40,
			Y:           520,
			Width:       260,
			Height:      200,
			CardKind:    canvas.CardMedia,
			Asset:       assetPath,
			Title:       "System Diagram",
			Description: "Architecture overview",
		},
		{
			ID:       "card-url",
			Type:     canvas.TypeCard,
			X:        320,
			Y:        520,
			Width:    260,
			Height:   140,
			CardKind: canvas.CardURL,
			URL:      "https://edzet.com/docs",
			Title:    "Edzet Docs",
		},
		{
			ID:       "card-unsafe-url",
			Type:     canvas.TypeCard,
			X:        320,
			Y:        680,
			Width:    260,
			Height:   140,
			CardKind: canvas.CardURL,
			URL:      "file:///Users/secret/private.txt",
		},
	}
	// Make text-1 strictly > 8192 bytes (each Thaana char is 2 bytes -> 5000 chars = 10000 bytes).
	scene.Objects[2].Text = strings.Repeat("ދ", 5000)

	saved, err := w.SaveCanvas(ctx, board.ID, board.Version, scene)
	if err != nil {
		t.Fatal(err)
	}

	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}

	// Negotiate gzip + canvas_v1 + projects on a dedicated peer context.
	gzipPeer, cancelGzip := context.WithCancel(ctx)
	defer cancelGzip()
	listRaw := s.Handle(gzipPeer, []byte(`{"op":"list","caps":["gzip","canvas_v1","projects"]}`))
	listJSON := unpackReply(t, listRaw)
	var listRes struct {
		OK   bool     `json:"ok"`
		Caps []string `json:"caps"`
	}
	if err := json.Unmarshal(listJSON, &listRes); err != nil || !listRes.OK {
		t.Fatalf("list failed: %s", listJSON)
	}
	hasCanvasCap := false
	for _, c := range listRes.Caps {
		if c == "canvas_v1" {
			hasCanvasCap = true
		}
	}
	if !hasCanvasCap {
		t.Fatalf("serverCaps missing canvas_v1: %v", listRes.Caps)
	}
	if !s.capsFor(gzipPeer).canvasV1 {
		t.Fatal("peerCaps.canvasV1 not parsed")
	}

	// Fetch canvas with gzip peer.
	reqBytes := encode(command{request: request{Op: "canvas", ProjectID: projectID, DocumentID: board.ID}})
	rawReply := s.Handle(gzipPeer, reqBytes)
	if len(rawReply) == 0 || rawReply[0] != transport.FrameGzipJSON {
		t.Fatalf("expected gzipped canvas reply, got first byte %#x", rawReply[0])
	}
	if len(rawReply) > transport.MaxFramePayload {
		t.Fatalf("reply exceeds MaxFramePayload: %d", len(rawReply))
	}
	jsonReply := unpackReply(t, rawReply)

	// Verify no secret/path leakage anywhere in the serialized reply.
	for _, forbidden := range []string{
		f.Path,
		foreign.Path,
		assetPath,
		"assets/",
		"meta_secret",
		"style_secret",
		"obj_secret",
		"NEVER_RECURSIVELY_LEAK",
		"Top secret foreign vault content",
		"file:///Users/secret/private.txt",
		"https://secret.example/path",
	} {
		if bytes.Contains(jsonReply, []byte(forbidden)) {
			t.Fatalf("canvas reply leaked forbidden string %q", forbidden)
		}
	}

	var got remoteCanvasReply
	if err := json.Unmarshal(jsonReply, &got); err != nil {
		t.Fatalf("unmarshal canvas reply: %v", err)
	}
	if !got.OK || got.Format != "canvas" || got.DocumentID != board.ID || got.Title != "Architecture Board" ||
		got.Version != int(saved.Version) || got.ReadOnly || got.Corrupt || got.Truncated {
		t.Fatalf("unexpected header: %+v", got)
	}
	if got.Meta.Background != "grid" || got.Meta.GridSize != 32 {
		t.Fatalf("unexpected meta: %+v", got.Meta)
	}
	if got.Counts.Frame != 1 || got.Counts.Note != 1 || got.Counts.Text != 1 || got.Counts.Shape != 1 ||
		got.Counts.Connector != 1 || got.Counts.Stroke != 1 || got.Counts.Card != 10 {
		t.Fatalf("unexpected counts: %+v", got.Counts)
	}
	if got.Bounds.Width <= 0 || got.Bounds.Height <= 0 {
		t.Fatalf("expected positive bounds: %+v", got.Bounds)
	}

	byID := make(map[string]remoteCanvasObject, len(got.Objects))
	for _, o := range got.Objects {
		byID[o.ID] = o
	}

	// Verify text clipping & valid UTF-8.
	txtObj := byID["text-1"]
	if len(txtObj.Text) > maxCanvasNoteTextBytes || len(txtObj.Text) < maxCanvasNoteTextBytes-4 || !utf8.ValidString(txtObj.Text) {
		t.Fatalf("unexpected clipped text len=%d valid=%v", len(txtObj.Text), utf8.ValidString(txtObj.Text))
	}

	// Verify stroke decimation preserves endpoints and respects max 128 points.
	strokeObj := byID["stroke-1"]
	if len(strokeObj.Points) != maxCanvasStrokePoints {
		t.Fatalf("expected %d decimated stroke points, got %d", maxCanvasStrokePoints, len(strokeObj.Points))
	}
	firstPt := strokeObj.Points[0]
	lastPt := strokeObj.Points[len(strokeObj.Points)-1]
	if firstPt[0] != 0 || lastPt[0] != 998 || len(firstPt) != 3 {
		t.Fatalf("stroke decimation did not preserve endpoints: first=%v last=%v", firstPt, lastPt)
	}

	// Verify connector fields.
	connObj := byID["conn-1"]
	if connObj.Routing != "elbow" || connObj.EndArrow != "arrow" || connObj.From == nil || connObj.From.ObjectID != "note-1" || connObj.To == nil || connObj.To.ObjectID != "text-1" {
		t.Fatalf("unexpected connector: %+v", connObj)
	}

	// Verify linked document cards.
	docCard := byID["card-doc"]
	if docCard.Card == nil || docCard.Card.Status != "ok" || docCard.Card.FileKind != "note" ||
		docCard.Card.FileTitle != "Field Notes" || docCard.Card.TargetLabel != "Summary" ||
		utf8.RuneCountInString(docCard.Card.Excerpt) == 0 || utf8.RuneCountInString(docCard.Card.Excerpt) > maxCanvasExcerptRunes {
		t.Fatalf("unexpected doc card: %+v", docCard.Card)
	}

	presCard := byID["card-pres"]
	if presCard.Card == nil || presCard.Card.Status != "ok" || presCard.Card.FileKind != "presentation" ||
		presCard.Card.SlideCount != 2 || !strings.Contains(presCard.Card.TargetLabel, "Q4 Roadmap") {
		t.Fatalf("unexpected presentation card: %+v", presCard.Card)
	}

	sheetCard := byID["card-sheet"]
	if sheetCard.Card == nil || sheetCard.Card.Status != "ok" || sheetCard.Card.FileKind != "spreadsheet" ||
		sheetCard.Card.SheetName != "Budget" || sheetCard.Card.RangeRef != "A1:B2" || !strings.Contains(sheetCard.Card.Excerpt, "100") {
		t.Fatalf("unexpected spreadsheet card: %+v", sheetCard.Card)
	}

	browserCard := byID["card-browser"]
	if browserCard.Card == nil || browserCard.Card.Status != "ok" || browserCard.Card.FileKind != "browser" ||
		browserCard.Card.Host != "edzet.com" || !strings.Contains(browserCard.Card.Excerpt, "Offline-first") {
		t.Fatalf("unexpected browser card: %+v", browserCard.Card)
	}

	// Verify non-recursive canvas guard and cross-project isolation.
	if c := byID["card-canvas-nested"].Card; c == nil || c.Status != "unavailable" || c.FileKind != "canvas" {
		t.Fatalf("expected non-recursive canvas guard: %+v", c)
	}
	if c := byID["card-canvas-self"].Card; c == nil || c.Status != "unavailable" {
		t.Fatalf("expected self canvas guard: %+v", c)
	}
	if c := byID["card-foreign"].Card; c == nil || c.Status != "missing_source" || c.FileTitle != "" {
		t.Fatalf("expected foreign card isolated: %+v", c)
	}

	// Verify media card thumbnail (JPEG base64 <= 24 KiB) when gzip is enabled.
	mediaCard := byID["card-media"]
	if mediaCard.Card == nil || mediaCard.Card.Status != "ok" || mediaCard.Card.MediaKind != "image" ||
		mediaCard.Card.MIME != "image/png" || mediaCard.Card.ThumbData == "" {
		t.Fatalf("expected media card with thumbnail: %+v", mediaCard.Card)
	}
	if len(mediaCard.Card.ThumbData) > maxCanvasThumbBytes {
		t.Fatalf("thumbnail exceeds 24 KiB: %d", len(mediaCard.Card.ThumbData))
	}
	decodedThumb, err := base64.StdEncoding.DecodeString(mediaCard.Card.ThumbData)
	if err != nil {
		t.Fatalf("invalid base64 thumbData: %v", err)
	}
	thumbImg, err := jpeg.Decode(bytes.NewReader(decodedThumb))
	if err != nil {
		t.Fatalf("thumbData is not valid JPEG: %v", err)
	}
	if max(thumbImg.Bounds().Dx(), thumbImg.Bounds().Dy()) > maxCanvasThumbDim {
		t.Fatalf("thumbnail not downscaled: %v", thumbImg.Bounds())
	}

	// Verify URL cards.
	if urlCard := byID["card-url"]; urlCard.URL != "https://edzet.com/docs" || urlCard.Card == nil || urlCard.Card.Status != "ok" || urlCard.Card.Host != "edzet.com" {
		t.Fatalf("unexpected url card: %+v", urlCard)
	}
	if unsafeCard := byID["card-unsafe-url"]; unsafeCard.URL != "" || unsafeCard.Card == nil || unsafeCard.Card.Status != "unavailable" {
		t.Fatalf("unsafe URL card was not blocked: %+v", unsafeCard)
	}

	// Verify cache hit on repeat call for same (project, doc, version, allowGzip=true).
	key := canvasCacheKey{projectID: projectID, docID: board.ID, version: saved.Version, allowGzip: true}
	if _, ok := s.getCache().Get(key); !ok {
		t.Fatal("expected canvas projection to be cached")
	}
	repeatRaw := s.Handle(gzipPeer, reqBytes)
	if !bytes.Equal(unpackReply(t, repeatRaw), jsonReply) {
		t.Fatal("cached reply mismatch")
	}

	// Verify non-gzip peer gets a separate cache entry with NO thumbData.
	plainPeer, cancelPlain := context.WithCancel(ctx)
	defer cancelPlain()
	plainRaw := s.Handle(plainPeer, reqBytes)
	if plainRaw[0] != transport.FrameJSON {
		t.Fatalf("expected uncompressed JSON for non-gzip peer, got %#x", plainRaw[0])
	}
	var plainGot remoteCanvasReply
	if err := json.Unmarshal(plainRaw, &plainGot); err != nil || !plainGot.OK {
		t.Fatalf("plain canvas failed: %s", plainRaw)
	}
	for _, o := range plainGot.Objects {
		if o.ID == "card-media" && o.Card != nil && o.Card.ThumbData != "" {
			t.Fatal("non-gzip peer should not receive thumbData")
		}
	}

	// Verify version bump invalidates stale cache entry and serves new version.
	updatedRes, err := w.ApplyCanvasOps(ctx, board.ID, saved.Version, "bump", []canvas.Op{{
		Op: canvas.OpAddObject,
		Object: &canvas.Object{
			ID:     "note-v3",
			Type:   canvas.TypeNote,
			X:      100,
			Y:      100,
			Width:  200,
			Height: 120,
			Text:   "Fresh note in v3",
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	v3JSON := unpackReply(t, s.Handle(gzipPeer, reqBytes))
	var v3Got remoteCanvasReply
	if err := json.Unmarshal(v3JSON, &v3Got); err != nil || !v3Got.OK || v3Got.Version != int(updatedRes.Version) {
		t.Fatalf("expected updated version %d, got %+v", updatedRes.Version, v3Got)
	}
	if v3Got.Counts.Note != 2 {
		t.Fatalf("expected 2 notes after version bump, got %d", v3Got.Counts.Note)
	}
}

func TestCanvasTruncationAndStrokePointBudget(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	projectID := f.Workspace.ID

	// 1. Object cap at 2500 sets truncated=true.
	board, err := w.CreateCanvas(ctx, projectID, nil, "Huge Board")
	if err != nil {
		t.Fatal(err)
	}
	bigScene := canvas.NewScene()
	bigScene.Objects = make([]canvas.Object, 2520)
	for i := range bigScene.Objects {
		bigScene.Objects[i] = canvas.Object{
			ID:     "n" + string(rune('a'+i%26)) + "_" + strings.Repeat("x", 1) + "_" + jsonInt(i),
			Type:   canvas.TypeNote,
			X:      float64((i % 50) * 10),
			Y:      float64((i / 50) * 10),
			Width:  8,
			Height: 8,
		}
	}
	if _, err := w.SaveCanvas(ctx, board.ID, board.Version, bigScene); err != nil {
		t.Fatal(err)
	}

	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	peer, cancel := context.WithCancel(ctx)
	defer cancel()
	s.setCaps(peer, []string{"gzip", "canvas_v1"})

	raw := unpackReply(t, s.Handle(peer, encode(command{request: request{Op: "canvas", ProjectID: projectID, DocumentID: board.ID}})))
	var got remoteCanvasReply
	if err := json.Unmarshal(raw, &got); err != nil || !got.OK {
		t.Fatalf("huge board failed: %s", raw)
	}
	if len(got.Objects) != maxCanvasObjects || !got.Truncated {
		t.Fatalf("expected %d objects with truncated=true, got len=%d truncated=%v", maxCanvasObjects, len(got.Objects), got.Truncated)
	}

	// 2. Ink-heavy board caps total stroke points at <= 40,000 and per-stroke <= 128.
	inkBoard, err := w.CreateCanvas(ctx, projectID, nil, "Ink Board")
	if err != nil {
		t.Fatal(err)
	}
	inkScene := canvas.NewScene()
	inkScene.Objects = make([]canvas.Object, 400)
	for i := range inkScene.Objects {
		pts := make([][]float64, 200)
		for j := range pts {
			pts[j] = []float64{float64(j), float64(j % 10), 0.5}
		}
		inkScene.Objects[i] = canvas.Object{
			ID:     "s_" + jsonInt(i),
			Type:   canvas.TypeStroke,
			X:      float64(i * 10),
			Y:      0,
			Width:  200,
			Height: 10,
			Points: pts,
		}
	}
	if _, err := w.SaveCanvas(ctx, inkBoard.ID, inkBoard.Version, inkScene); err != nil {
		t.Fatal(err)
	}
	inkRaw := unpackReply(t, s.Handle(peer, encode(command{request: request{Op: "canvas", ProjectID: projectID, DocumentID: inkBoard.ID}})))
	var inkGot remoteCanvasReply
	if err := json.Unmarshal(inkRaw, &inkGot); err != nil || !inkGot.OK {
		t.Fatalf("ink board failed: %s", inkRaw)
	}
	totalPts := 0
	for _, o := range inkGot.Objects {
		if len(o.Points) > maxCanvasStrokePoints {
			t.Fatalf("stroke %s exceeded per-stroke cap: %d", o.ID, len(o.Points))
		}
		if len(o.Points) < 2 {
			t.Fatalf("stroke %s starved: %d points", o.ID, len(o.Points))
		}
		totalPts += len(o.Points)
	}
	if totalPts > maxCanvasTotalStrokePts {
		t.Fatalf("total stroke points %d exceeded %d", totalPts, maxCanvasTotalStrokePts)
	}
}

func TestCanvasCorruptReadOnlyAndErrors(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	projectID := f.Workspace.ID

	corruptDoc := create(t, w, projectID, model.DocumentCanvas, "```edzet-canvas\n{invalid json\n```")
	newerDoc := create(t, w, projectID, model.DocumentCanvas, "```edzet-canvas\n{\"version\":99,\"objects\":[]}\n```")
	noteDoc := create(t, w, projectID, model.DocumentNote, "plain note")
	oversizedDoc := create(t, w, projectID, model.DocumentCanvas, strings.Repeat("a", maxCanvasRawBodyBytes+1))

	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}

	// Corrupt board reports corrupt=true, readOnly=true, readOnlyReason="corrupt".
	var corruptReply remoteCanvasReply
	raw := s.Handle(ctx, encode(command{request: request{Op: "canvas", ProjectID: projectID, DocumentID: corruptDoc.ID}}))
	if err := json.Unmarshal(raw, &corruptReply); err != nil || !corruptReply.OK || !corruptReply.Corrupt || !corruptReply.ReadOnly || corruptReply.ReadOnlyReason != "corrupt" {
		t.Fatalf("unexpected corrupt reply: %s", raw)
	}

	// Newer schema board reports readOnly=true, readOnlyReason="newer_version", corrupt=false.
	var newerReply remoteCanvasReply
	raw = s.Handle(ctx, encode(command{request: request{Op: "canvas", ProjectID: projectID, DocumentID: newerDoc.ID}}))
	if err := json.Unmarshal(raw, &newerReply); err != nil || !newerReply.OK || newerReply.Corrupt || !newerReply.ReadOnly || newerReply.ReadOnlyReason != "newer_version" {
		t.Fatalf("unexpected newer reply: %s", raw)
	}

	// Non-canvas document rejected with denied.
	if got := s.Handle(ctx, encode(command{request: request{Op: "canvas", ProjectID: projectID, DocumentID: noteDoc.ID}})); !bytes.Equal(got, failure("denied")) {
		t.Fatalf("expected denied for non-canvas, got %s", got)
	}

	// Externally-written board with unsafe media traversal path never opens or leaks path.
	traversalBody := "```edzet-canvas\n" +
		`{"version":1,"meta":{"background":"dots","gridSize":24},"objects":[{"id":"bad-media","type":"card","x":0,"y":0,"width":200,"height":150,"cardKind":"media","asset":"../../etc/passwd"}]}` +
		"\n```\n"
	traversalDoc := create(t, w, projectID, model.DocumentCanvas, traversalBody)
	travRaw := s.Handle(ctx, encode(command{request: request{Op: "canvas", ProjectID: projectID, DocumentID: traversalDoc.ID}}))
	if bytes.Contains(travRaw, []byte("etc/passwd")) || bytes.Contains(travRaw, []byte("..")) {
		t.Fatalf("traversal path leaked: %s", travRaw)
	}
	var travReply remoteCanvasReply
	if err := json.Unmarshal(travRaw, &travReply); err != nil || !travReply.OK || len(travReply.Objects) != 1 ||
		travReply.Objects[0].Card == nil || travReply.Objects[0].Card.Status != "unavailable" || travReply.Objects[0].Card.ThumbData != "" {
		t.Fatalf("unexpected traversal media card projection: %s", travRaw)
	}

	// Oversized canvas rejected with too_large.
	if got := s.Handle(ctx, encode(command{request: request{Op: "canvas", ProjectID: projectID, DocumentID: oversizedDoc.ID}})); !bytes.Equal(got, failure("too_large")) {
		t.Fatalf("expected too_large, got %s", got)
	}

	// Version/Offset non-zero rejected with invalid.
	if got := s.Handle(ctx, encode(command{request: request{Op: "canvas", ProjectID: projectID, DocumentID: newerDoc.ID}, Version: 1})); !bytes.Equal(got, failure("invalid")) {
		t.Fatalf("expected invalid for version!=0, got %s", got)
	}
	if got := s.Handle(ctx, encode(command{request: request{Op: "canvas", ProjectID: projectID, DocumentID: newerDoc.ID}, Offset: 10})); !bytes.Equal(got, failure("invalid")) {
		t.Fatalf("expected invalid for offset!=0, got %s", got)
	}
}

func TestCanvasActionsAddEditConflictAndGuards(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	projectID := f.Workspace.ID

	board, err := w.CreateCanvas(ctx, projectID, nil, "Action Board")
	if err != nil {
		t.Fatal(err)
	}
	corruptDoc := create(t, w, projectID, model.DocumentCanvas, "```edzet-canvas\n{broken\n```")
	newerDoc := create(t, w, projectID, model.DocumentCanvas, "```edzet-canvas\n{\"version\":9,\"objects\":[]}\n```")

	var navTarget string
	s, err := NewSession(w, func(_ context.Context, proj, doc string) error {
		navTarget = proj + "/" + doc
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	peer, cancel := context.WithCancel(ctx)
	defer cancel()
	s.setCaps(peer, []string{"projects", "canvas_v1"})

	// Unallowed (no active grant) -> denied.
	if got := s.Handle(peer, encode(command{
		request: request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID},
		Version: int(board.Version),
		Kind:    "addNote",
		Text:    "Blocked note",
	})); !bytes.Equal(got, failure("denied")) {
		t.Fatalf("expected denied when unallowed, got %s", got)
	}

	// Grant remote write access.
	s.access = &access{}
	s.access.enabled.Store(true)
	defer s.access.revoke()

	// Version <= 0 -> invalid.
	if got := s.Handle(peer, encode(command{
		request: request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID},
		Version: 0,
		Kind:    "addNote",
		Text:    "Hello",
	})); !bytes.Equal(got, failure("invalid")) {
		t.Fatalf("expected invalid for version=0, got %s", got)
	}

	// 1. addNote on empty board uses default (40, 40), 240x160, color yellow.
	raw := s.Handle(peer, encode(command{
		request: request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID},
		Version: int(board.Version),
		Kind:    "addNote",
		Text:    "  First remote note  ",
	}))
	var act1 struct {
		OK         bool   `json:"ok"`
		DocumentID string `json:"documentId"`
		Version    int    `json:"version"`
		UpdatedAt  string `json:"updatedAt"`
		ObjectID   string `json:"objectId"`
		Error      string `json:"error"`
	}
	if err := json.Unmarshal(raw, &act1); err != nil || !act1.OK || act1.DocumentID != board.ID ||
		act1.Version != int(board.Version)+1 || !strings.HasPrefix(act1.ObjectID, "m_") || act1.UpdatedAt == "" {
		t.Fatalf("addNote #1 failed: %s", raw)
	}
	if navTarget != projectID+"/"+board.ID {
		t.Fatalf("expected desktop navigate to board, got %q", navTarget)
	}
	navTarget = ""

	loaded, err := w.GetCanvas(ctx, board.ID)
	if err != nil || len(loaded.Scene.Objects) != 1 {
		t.Fatalf("unexpected board after addNote #1: %v %+v", err, loaded)
	}
	n1 := loaded.Scene.Objects[0]
	if n1.ID != act1.ObjectID || n1.X != 40 || n1.Y != 40 || n1.Width != 240 || n1.Height != 160 ||
		n1.Text != "First remote note" || n1.Style == nil || n1.Style.NoteColor != "yellow" {
		t.Fatalf("unexpected default note geometry/style: %+v", n1)
	}

	// 2. addNote on non-empty board without x/y places beside existing bounds + 40px gutter.
	raw = s.Handle(peer, encode(command{
		request: request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID},
		Version: act1.Version,
		Kind:    "addNote",
		Text:    "Second note",
		Color:   "blue",
		Width:   50,   // clamped to 120
		Height:  1000, // clamped to 600
	}))
	var act2 struct {
		OK       bool   `json:"ok"`
		Version  int    `json:"version"`
		ObjectID string `json:"objectId"`
	}
	if err := json.Unmarshal(raw, &act2); err != nil || !act2.OK || act2.Version != act1.Version+1 {
		t.Fatalf("addNote #2 failed: %s", raw)
	}
	loaded, err = w.GetCanvas(ctx, board.ID)
	if err != nil || len(loaded.Scene.Objects) != 2 {
		t.Fatalf("unexpected board after addNote #2: %v", err)
	}
	n2 := loaded.Scene.Objects[1]
	if n2.X != 320 || n2.Y != 40 || n2.Width != 120 || n2.Height != 600 || n2.Style == nil || n2.Style.NoteColor != "blue" {
		t.Fatalf("unexpected second note placement/clamping: %+v", n2)
	}

	// 3. addNote with custom x/y.
	cx, cy := -120.5, 250.25
	raw = s.Handle(peer, encode(command{
		request: request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID},
		Version: act2.Version,
		Kind:    "addNote",
		Text:    "Custom pos",
		Color:   "pink",
		X:       &cx,
		Y:       &cy,
		Width:   999, // clamped to 800
		Height:  20,  // clamped to 80
	}))
	var act3 struct {
		OK       bool   `json:"ok"`
		Version  int    `json:"version"`
		ObjectID string `json:"objectId"`
	}
	if err := json.Unmarshal(raw, &act3); err != nil || !act3.OK {
		t.Fatalf("addNote #3 failed: %s", raw)
	}
	loaded, _ = w.GetCanvas(ctx, board.ID)
	n3 := loaded.Scene.Objects[2]
	if n3.X != cx || n3.Y != cy || n3.Width != 800 || n3.Height != 80 || n3.Style.NoteColor != "pink" {
		t.Fatalf("unexpected custom note: %+v", n3)
	}

	// 4. editNote updates text and color.
	raw = s.Handle(peer, encode(command{
		request:  request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID},
		Version:  act3.Version,
		Kind:     "editNote",
		ObjectID: n1.ID,
		Text:     "Edited note text",
		Color:    "green",
	}))
	var act4 struct {
		OK       bool   `json:"ok"`
		Version  int    `json:"version"`
		ObjectID string `json:"objectId"`
	}
	if err := json.Unmarshal(raw, &act4); err != nil || !act4.OK || act4.ObjectID != n1.ID {
		t.Fatalf("editNote failed: %s", raw)
	}
	loaded, _ = w.GetCanvas(ctx, board.ID)
	if loaded.Scene.Objects[0].Text != "Edited note text" || loaded.Scene.Objects[0].Style.NoteColor != "green" {
		t.Fatalf("editNote did not persist: %+v", loaded.Scene.Objects[0])
	}

	// 5. Stale version -> conflict.
	if got := s.Handle(peer, encode(command{
		request:  request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID},
		Version:  act3.Version,
		Kind:     "editNote",
		ObjectID: n1.ID,
		Text:     "Stale edit",
	})); !bytes.Equal(got, failure("conflict")) {
		t.Fatalf("expected conflict on stale version, got %s", got)
	}

	// 6. Add a locked note, a text object, and a shape to test editNote guards.
	opRes, err := w.ApplyCanvasOps(ctx, board.ID, int64(act4.Version), "setup-guards", []canvas.Op{
		{Op: canvas.OpAddObject, Object: &canvas.Object{ID: "locked-note", Type: canvas.TypeNote, X: 0, Y: 0, Width: 200, Height: 100, Text: "Locked", Locked: true}},
		{Op: canvas.OpAddObject, Object: &canvas.Object{ID: "plain-text", Type: canvas.TypeText, X: 0, Y: 120, Width: 200, Height: 60, Text: "Heading"}},
		{Op: canvas.OpAddObject, Object: &canvas.Object{ID: "box-shape", Type: canvas.TypeShape, X: 0, Y: 200, Width: 100, Height: 100, Shape: "rectangle", Label: "Box"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Locked note -> denied.
	if got := s.Handle(peer, encode(command{
		request:  request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID},
		Version:  int(opRes.Version),
		Kind:     "editNote",
		ObjectID: "locked-note",
		Text:     "Unlock attempt",
	})); !bytes.Equal(got, failure("denied")) {
		t.Fatalf("expected denied on locked note, got %s", got)
	}

	// Shape object -> denied.
	if got := s.Handle(peer, encode(command{
		request:  request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID},
		Version:  int(opRes.Version),
		Kind:     "editNote",
		ObjectID: "box-shape",
		Text:     "Shape edit",
	})); !bytes.Equal(got, failure("denied")) {
		t.Fatalf("expected denied on shape, got %s", got)
	}

	// Text object -> allowed!
	raw = s.Handle(peer, encode(command{
		request:  request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID},
		Version:  int(opRes.Version),
		Kind:     "editNote",
		ObjectID: "plain-text",
		Text:     "Updated heading",
	}))
	var act5 struct {
		OK      bool `json:"ok"`
		Version int  `json:"version"`
	}
	if err := json.Unmarshal(raw, &act5); err != nil || !act5.OK {
		t.Fatalf("expected editNote on text object to succeed, got %s", raw)
	}

	// Corrupt and readOnly boards -> denied.
	for _, bad := range []model.Document{corruptDoc, newerDoc} {
		if got := s.Handle(peer, encode(command{
			request: request{Op: "canvasAction", ProjectID: projectID, DocumentID: bad.ID},
			Version: bad.Version,
			Kind:    "addNote",
			Text:    "Should fail",
		})); !bytes.Equal(got, failure("denied")) {
			t.Fatalf("expected denied on %s, got %s", bad.ID, got)
		}
	}

	// Invalid inputs -> invalid.
	for _, badCmd := range []command{
		{request: request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID}, Version: act5.Version, Kind: "addNote", Text: "   "},
		{request: request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID}, Version: act5.Version, Kind: "addNote", Text: strings.Repeat("a", maxCanvasAddNoteBytes+1)},
		{request: request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID}, Version: act5.Version, Kind: "addNote", Text: "Hi", Color: "neon"},
		{request: request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID}, Version: act5.Version, Kind: "editNote", ObjectID: "", Text: "Hi"},
		{request: request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID}, Version: act5.Version, Kind: "deleteAll"},
	} {
		if got := s.Handle(peer, encode(badCmd)); !bytes.Equal(got, failure("invalid")) {
			t.Fatalf("expected invalid for %+v, got %s", badCmd, got)
		}
	}

	// Switch desktop project -> project_changed for both op:"canvas" and op:"canvasAction".
	openFolder(t, w)
	if got := s.Handle(peer, encode(command{
		request: request{Op: "canvas", ProjectID: projectID, DocumentID: board.ID},
	})); !bytes.Equal(got, failure("project_changed")) {
		t.Fatalf("expected project_changed on canvas, got %s", got)
	}
	if got := s.Handle(peer, encode(command{
		request: request{Op: "canvasAction", ProjectID: projectID, DocumentID: board.ID},
		Version: act5.Version,
		Kind:    "addNote",
		Text:    "After switch",
	})); !bytes.Equal(got, failure("project_changed")) {
		t.Fatalf("expected project_changed on canvasAction, got %s", got)
	}
}

func TestCanvasSupportingRemoteEndpoints(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	projectID := f.Workspace.ID

	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	s.access = &access{}
	s.access.enabled.Store(true)
	defer s.access.revoke()

	// 1. sidebarAction create kind:"canvas".
	created := sidebarCall(t, s, command{request: request{Op: "create", ProjectID: projectID}, Kind: "canvas", Message: "Product Roadmap"}, "")
	board, err := w.GetCanvas(ctx, created.DocumentID)
	if err != nil || board.Title != "Product Roadmap" {
		t.Fatalf("sidebar create canvas failed: %v %+v", err, board)
	}

	// Verify metric & language on empty board ("0 items", "").
	assertListItem := func(wantMetric string) {
		t.Helper()
		var listRes struct {
			OK    bool   `json:"ok"`
			Files []file `json:"files"`
		}
		raw := s.Handle(ctx, []byte(`{"op":"list"}`))
		if err := json.Unmarshal(raw, &listRes); err != nil || !listRes.OK || len(listRes.Files) != 1 {
			t.Fatalf("unexpected list: %s", raw)
		}
		item := listRes.Files[0]
		if item.ID != created.DocumentID || item.Kind != model.DocumentCanvas || item.Language != "" || item.Metric != wantMetric {
			t.Fatalf("unexpected canvas list item: %+v (want metric %q)", item, wantMetric)
		}
	}
	assertListItem("0 items")

	// Add 1 note -> "1 item", add another -> "2 items".
	res1, err := w.ApplyCanvasOps(ctx, board.ID, board.Version, "op1", []canvas.Op{{
		Op: canvas.OpAddObject,
		Object: &canvas.Object{
			ID:     "n1",
			Type:   canvas.TypeNote,
			X:      10,
			Y:      20,
			Width:  200,
			Height: 120,
			Text:   "Launch milestone alpha",
			Style:  &canvas.Style{NoteColor: "yellow"},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	assertListItem("1 item")

	if _, err := w.ApplyCanvasOps(ctx, board.ID, res1.Version, "op2", []canvas.Op{{
		Op: canvas.OpAddObject,
		Object: &canvas.Object{
			ID:     "f1",
			Type:   canvas.TypeFrame,
			X:      0,
			Y:      0,
			Width:  400,
			Height: 300,
			Title:  "Quarter Two Goals",
		},
	}}); err != nil {
		t.Fatal(err)
	}
	assertListItem("2 items")

	// 2. op:"search" matches human-visible canvas text, not raw JSON syntax.
	searchRaw := s.Handle(ctx, encode(command{request: request{Op: "search", ProjectID: projectID}, Message: "milestone"}))
	var searchRes struct {
		OK       bool              `json:"ok"`
		Snippets map[string]string `json:"snippets"`
	}
	if err := json.Unmarshal(searchRaw, &searchRes); err != nil || !searchRes.OK || !strings.Contains(searchRes.Snippets[board.ID], "Launch milestone alpha") {
		t.Fatalf("search did not match canvas note text: %s", searchRaw)
	}
	jsonKeyRaw := s.Handle(ctx, encode(command{request: request{Op: "search", ProjectID: projectID}, Message: "noteColor"}))
	var jsonKeyRes struct {
		OK       bool              `json:"ok"`
		Snippets map[string]string `json:"snippets"`
	}
	if err := json.Unmarshal(jsonKeyRaw, &jsonKeyRes); err != nil || !jsonKeyRes.OK || len(jsonKeyRes.Snippets) != 0 {
		t.Fatalf("search matched internal JSON syntax: %s", jsonKeyRaw)
	}

	// 3. pages, pagesStart, page, html all reject canvas with denied.
	for _, op := range []string{"pages", "pagesStart", "page", "html"} {
		req := command{request: request{Op: op, ProjectID: projectID, DocumentID: board.ID}}
		if got := s.Handle(ctx, encode(req)); !bytes.Equal(got, failure("denied")) {
			t.Fatalf("op %q should deny canvas, got %s", op, got)
		}
	}

	// 4. op:"preview" returns clean summary blocks without raw fenced JSON.
	prevRaw := s.Handle(ctx, encode(command{request: request{Op: "preview", ProjectID: projectID, DocumentID: board.ID}}))
	if bytes.Contains(prevRaw, []byte("edzet-canvas")) || bytes.Contains(prevRaw, []byte("noteColor")) {
		t.Fatalf("preview leaked raw canvas JSON: %s", prevRaw)
	}
	var prev savedPreview
	if err := json.Unmarshal(prevRaw, &prev); err != nil || !prev.OK || prev.Format != "document" || len(prev.Blocks) < 2 {
		t.Fatalf("unexpected canvas preview: %s", prevRaw)
	}
	if !strings.Contains(prev.Blocks[0].Runs[0].Text, "2 items") {
		t.Fatalf("expected item count in preview heading, got %+v", prev.Blocks[0])
	}
}

func TestCanvasSpreadsheetChartCardsAndCacheInvalidation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	projectID := f.Workspace.ID

	// Build a workbook with a Sankey flow chart on "Flows" and a Column chart on "Revenue".
	wb := spreadsheets.NewWorkbook("Flows", false)
	flows := wb.Sheets[0]
	flows.Cells["A1"] = "Source"
	flows.Cells["B1"] = "Target"
	flows.Cells["C1"] = "Amount"
	flows.Cells["A2"] = "Grants"
	flows.Cells["B2"] = "Research"
	flows.Cells["C2"] = "420"
	flows.Cells["A3"] = "Grants"
	flows.Cells["B3"] = "Operations"
	flows.Cells["C3"] = "180"
	flows.Cells["A4"] = "Research"
	flows.Cells["B4"] = "Publishing"
	flows.Cells["C4"] = "260"
	flows.Charts = []spreadsheets.Chart{
		{
			Schema: spreadsheets.ChartSchema,
			ID:     "ch-sankey",
			Type:   "sankey",
			Title:  "Funding Flow",
			Range:  "A1:C4",
			Graph:  &spreadsheets.GraphOptions{Source: "A", Target: "B", Weight: "C"},
		},
	}

	rev, err := wb.AddSheet("Revenue", false, 1)
	if err != nil {
		t.Fatal(err)
	}
	rev.Cells["A1"] = "Quarter"
	rev.Cells["B1"] = "Sales"
	rev.Cells["A2"] = "Q1"
	rev.Cells["B2"] = "120"
	rev.Cells["A3"] = "Q2"
	rev.Cells["B3"] = "210"
	rev.Cells["A4"] = "Q3"
	rev.Cells["B4"] = "340"
	rev.Charts = []spreadsheets.Chart{
		{
			Schema: spreadsheets.ChartSchema,
			ID:     "ch-column",
			Type:   "column",
			Title:  "Quarterly Sales",
			Range:  "A1:B4",
		},
	}

	wbBody, err := spreadsheets.Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	sheetDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentSpreadsheet,
		Title:     "Finance Workbook",
		Body:      wbBody,
	})
	if err != nil {
		t.Fatal(err)
	}

	board, err := w.CreateCanvas(ctx, projectID, nil, "Executive Charts")
	if err != nil {
		t.Fatal(err)
	}
	scene := canvas.NewScene()
	scene.Objects = []canvas.Object{
		{
			ID:       "card-sankey",
			Type:     canvas.TypeCard,
			X:        20,
			Y:        20,
			Width:    420,
			Height:   300,
			CardKind: canvas.CardSpreadsheet,
			DocID:    sheetDoc.ID,
			Target:   &canvas.CardTarget{Mode: "chart", SheetName: "Flows", ChartID: "ch-sankey"},
		},
		{
			ID:       "card-column",
			Type:     canvas.TypeCard,
			X:        460,
			Y:        20,
			Width:    420,
			Height:   300,
			CardKind: canvas.CardSpreadsheet,
			DocID:    sheetDoc.ID,
			Target:   &canvas.CardTarget{Mode: "chart", SheetName: "Revenue", ChartID: "ch-column"},
		},
		{
			ID:       "card-renamed-sheet",
			Type:     canvas.TypeCard,
			X:        20,
			Y:        340,
			Width:    420,
			Height:   300,
			CardKind: canvas.CardSpreadsheet,
			DocID:    sheetDoc.ID,
			Target:   &canvas.CardTarget{Mode: "chart", SheetName: "OldFlowsName", ChartID: "ch-sankey"},
		},
		{
			ID:       "card-missing-chart",
			Type:     canvas.TypeCard,
			X:        460,
			Y:        340,
			Width:    320,
			Height:   200,
			CardKind: canvas.CardSpreadsheet,
			DocID:    sheetDoc.ID,
			Target:   &canvas.CardTarget{Mode: "chart", SheetName: "Flows", ChartID: "ch-deleted"},
		},
	}
	if _, err := w.SaveCanvas(ctx, board.ID, board.Version, scene); err != nil {
		t.Fatal(err)
	}

	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	reqBytes := encode(command{request: request{Op: "canvas", ProjectID: projectID, DocumentID: board.ID}})

	// 1. Gzip peer receives live SVG charts, metadata, renamed-sheet fallback, and missing_target.
	gzipPeer, cancelGzip := context.WithCancel(ctx)
	defer cancelGzip()
	s.setCaps(gzipPeer, []string{"gzip", "canvas_v1", "projects"})

	rawGzip := s.Handle(gzipPeer, reqBytes)
	if len(rawGzip) == 0 || rawGzip[0] != transport.FrameGzipJSON {
		t.Fatalf("expected gzipped canvas reply, got %#x", rawGzip[0])
	}
	jsonGzip := unpackReply(t, rawGzip)
	if bytes.Contains(jsonGzip, []byte(f.Path)) {
		t.Fatalf("canvas chart reply leaked host path %q", f.Path)
	}

	var got remoteCanvasReply
	if err := json.Unmarshal(jsonGzip, &got); err != nil || !got.OK {
		t.Fatalf("unmarshal gzip canvas reply: %v (%s)", err, jsonGzip)
	}
	byID := make(map[string]remoteCanvasObject, len(got.Objects))
	for _, o := range got.Objects {
		byID[o.ID] = o
	}

	sankey := byID["card-sankey"].Card
	if sankey == nil || sankey.Status != "ok" || sankey.ChartID != "ch-sankey" || sankey.ChartType != "sankey" ||
		sankey.ChartTitle != "Funding Flow" || sankey.SheetName != "Flows" || sankey.RangeRef != "A1:C4" ||
		sankey.TargetLabel != "Sankey · Flows" || sankey.Excerpt == "" {
		t.Fatalf("unexpected sankey card metadata: %+v", sankey)
	}
	if !strings.HasPrefix(sankey.ChartSVG, "<svg") || !strings.Contains(sankey.ChartSVG, "Funding Flow") || !strings.Contains(sankey.ChartSVG, "Grants") {
		t.Fatalf("expected rendered Sankey SVG, got len=%d prefix=%q", len(sankey.ChartSVG), clipRunes(sankey.ChartSVG, 80))
	}

	col := byID["card-column"].Card
	if col == nil || col.Status != "ok" || col.ChartID != "ch-column" || col.ChartType != "column" ||
		col.ChartTitle != "Quarterly Sales" || col.SheetName != "Revenue" || col.RangeRef != "A1:B4" ||
		col.TargetLabel != "Column · Revenue" || col.Excerpt == "" {
		t.Fatalf("unexpected column card metadata: %+v", col)
	}
	if !strings.HasPrefix(col.ChartSVG, "<svg") || !strings.Contains(col.ChartSVG, "Quarterly Sales") {
		t.Fatalf("expected rendered Column SVG, got len=%d", len(col.ChartSVG))
	}

	renamed := byID["card-renamed-sheet"].Card
	if renamed == nil || renamed.Status != "ok" || renamed.ChartID != "ch-sankey" || renamed.SheetName != "Flows" ||
		renamed.TargetLabel != "Sankey · Flows" || !strings.HasPrefix(renamed.ChartSVG, "<svg") {
		t.Fatalf("renamed-sheet chart fallback failed: %+v", renamed)
	}

	missing := byID["card-missing-chart"].Card
	if missing == nil || missing.Status != "missing_target" || missing.ChartSVG != "" {
		t.Fatalf("expected missing_target for deleted chart, got %+v", missing)
	}

	// 2. Non-gzip peer gets chart metadata & excerpt fallback, but NO ChartSVG.
	plainPeer, cancelPlain := context.WithCancel(ctx)
	defer cancelPlain()
	plainRaw := s.Handle(plainPeer, reqBytes)
	if len(plainRaw) == 0 || plainRaw[0] != transport.FrameJSON {
		t.Fatalf("expected uncompressed JSON for non-gzip peer, got %#x", plainRaw[0])
	}
	var plainGot remoteCanvasReply
	if err := json.Unmarshal(plainRaw, &plainGot); err != nil || !plainGot.OK {
		t.Fatalf("plain canvas failed: %s", plainRaw)
	}
	for _, o := range plainGot.Objects {
		if o.ID == "card-sankey" {
			if o.Card == nil || o.Card.ChartSVG != "" || o.Card.ChartType != "sankey" || o.Card.Excerpt == "" {
				t.Fatalf("expected non-gzip sankey fallback without SVG: %+v", o.Card)
			}
		}
	}

	// 3. Editing the linked spreadsheet invalidates the cached canvas projection even though canvas version is unchanged.
	flows.Cells["A2"] = "Endowment"
	flows.Charts[0].Title = "Revised Funding Flow"
	updatedBody, err := spreadsheets.Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	sheetDoc.Body = updatedBody
	if _, err := w.UpdateDocument(ctx, sheetDoc, sheetDoc.Version); err != nil {
		t.Fatal(err)
	}

	freshJSON := unpackReply(t, s.Handle(gzipPeer, reqBytes))
	var freshGot remoteCanvasReply
	if err := json.Unmarshal(freshJSON, &freshGot); err != nil || !freshGot.OK {
		t.Fatalf("fresh canvas after sheet edit failed: %v", err)
	}
	var freshSankey *remoteCanvasCard
	for _, o := range freshGot.Objects {
		if o.ID == "card-sankey" {
			freshSankey = o.Card
			break
		}
	}
	if freshSankey == nil || freshSankey.ChartTitle != "Revised Funding Flow" ||
		!strings.Contains(freshSankey.ChartSVG, "Revised Funding Flow") ||
		!strings.Contains(freshSankey.ChartSVG, "Endowment") {
		t.Fatalf("stale canvas cache served after linked sheet update: title=%q hasEndowment=%v",
			freshSankey.ChartTitle, strings.Contains(freshSankey.ChartSVG, "Endowment"))
	}
}

func TestCanvasChartSVGBudgetEnforcement(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	projectID := f.Workspace.ID

	// Unit-check byte limits directly on canvasThumbBudget.
	b := &canvasThumbBudget{allowGzip: true}
	if got := b.takeChartSVG(make([]byte, maxCanvasChartSVGBytes+1)); got != "" {
		t.Fatalf("expected oversized single chart SVG to be rejected")
	}
	chunk := bytes.Repeat([]byte("a"), maxCanvasChartSVGBytes)
	accepted := 0
	for i := 0; i < 6; i++ {
		if b.takeChartSVG(chunk) != "" {
			accepted++
		}
	}
	if accepted != maxCanvasChartSVGTotal/maxCanvasChartSVGBytes {
		t.Fatalf("expected %d max-sized chunks before total cap, got %d", maxCanvasChartSVGTotal/maxCanvasChartSVGBytes, accepted)
	}

	// End-to-end count cap: 15 valid chart cards on one canvas -> at most maxCanvasChartSVGCount (12) emit ChartSVG.
	wb := spreadsheets.NewWorkbook("Metrics", false)
	sh := wb.Sheets[0]
	sh.Cells["A1"] = "Label"
	sh.Cells["B1"] = "Value"
	sh.Cells["A2"] = "Alpha"
	sh.Cells["B2"] = "10"
	sh.Cells["A3"] = "Beta"
	sh.Cells["B3"] = "25"
	sh.Charts = []spreadsheets.Chart{
		{Schema: spreadsheets.ChartSchema, ID: "ch-1", Type: "column", Title: "Mini Chart", Range: "A1:B3"},
	}
	wbBody, err := spreadsheets.Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	sheetDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentSpreadsheet,
		Title:     "Metrics Sheet",
		Body:      wbBody,
	})
	if err != nil {
		t.Fatal(err)
	}

	board, err := w.CreateCanvas(ctx, projectID, nil, "Many Charts")
	if err != nil {
		t.Fatal(err)
	}
	scene := canvas.NewScene()
	for i := 0; i < maxCanvasChartSVGCount+3; i++ {
		scene.Objects = append(scene.Objects, canvas.Object{
			ID:       "chart-card-" + jsonInt(i),
			Type:     canvas.TypeCard,
			X:        float64((i % 5) * 300),
			Y:        float64((i / 5) * 240),
			Width:    260,
			Height:   200,
			CardKind: canvas.CardSpreadsheet,
			DocID:    sheetDoc.ID,
			Target:   &canvas.CardTarget{Mode: "chart", SheetName: "Metrics", ChartID: "ch-1"},
		})
	}
	if _, err := w.SaveCanvas(ctx, board.ID, board.Version, scene); err != nil {
		t.Fatal(err)
	}

	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	peer, cancel := context.WithCancel(ctx)
	defer cancel()
	s.setCaps(peer, []string{"gzip", "canvas_v1", "projects"})

	raw := unpackReply(t, s.Handle(peer, encode(command{request: request{Op: "canvas", ProjectID: projectID, DocumentID: board.ID}})))
	var got remoteCanvasReply
	if err := json.Unmarshal(raw, &got); err != nil || !got.OK {
		t.Fatalf("many charts canvas failed: %v", err)
	}
	svgCount := 0
	svgTotal := 0
	for _, o := range got.Objects {
		if o.Card == nil || o.Card.Status != "ok" || o.Card.ChartID != "ch-1" || o.Card.Excerpt == "" {
			t.Fatalf("card %s missing chart metadata/excerpt: %+v", o.ID, o.Card)
		}
		if o.Card.ChartSVG != "" {
			if len(o.Card.ChartSVG) > maxCanvasChartSVGBytes {
				t.Fatalf("card %s SVG exceeded per-chart cap: %d", o.ID, len(o.Card.ChartSVG))
			}
			svgCount++
			svgTotal += len(o.Card.ChartSVG)
		}
	}
	if svgCount != maxCanvasChartSVGCount {
		t.Fatalf("expected exactly %d chart SVGs, got %d", maxCanvasChartSVGCount, svgCount)
	}
	if svgTotal > maxCanvasChartSVGTotal {
		t.Fatalf("total chart SVG bytes %d exceeded %d", svgTotal, maxCanvasChartSVGTotal)
	}
}

func jsonInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
