package remote

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/chat"
	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/presentations"
	"edzet/internal/remote/transport"
	"edzet/internal/spreadsheets"
)

func TestRenderCacheLRUAndClear(t *testing.T) {
	t.Parallel()
	c := newRenderCache(100)
	c.Put("a", []byte("1"), 40)
	c.Put("b", []byte("2"), 40)
	if c.Size() != 80 {
		t.Fatalf("size=%d want 80", c.Size())
	}
	// Touch "a" so "b" becomes LRU.
	if _, ok := c.Get("a"); !ok {
		t.Fatal("missing a")
	}
	c.Put("c", []byte("3"), 40)
	if _, ok := c.Get("b"); ok {
		t.Fatal("expected b to be evicted")
	}
	if _, ok := c.Get("a"); !ok {
		t.Fatal("expected a to stay")
	}
	if _, ok := c.Get("c"); !ok {
		t.Fatal("expected c to stay")
	}
	// Oversized single entry is ignored without corrupting cache.
	c.Put("huge", []byte("x"), 200)
	if _, ok := c.Get("huge"); ok {
		t.Fatal("cached oversized entry")
	}
	c.Clear()
	if c.Size() != 0 {
		t.Fatalf("expected 0 after Clear, got %d", c.Size())
	}
}

func TestCapsNegotiationGzipRevAndDocState(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := workspace(t)
	f := openFolder(t, w)
	p := f.Workspace.ID
	for i := range 20 {
		_, err := w.CreateDocument(ctx, model.Document{
			ProjectID: p,
			Title:     "Document Number " + strconv.Itoa(i),
			Kind:      model.DocumentNote,
			Body:      "Hello world body text " + strconv.Itoa(i),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	d := create(t, w, p, model.DocumentNote, "Initial body")
	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}

	// Negotiate gzip & bin on list.
	rid := int64(42)
	listRaw := s.Handle(ctx, encode(command{
		request: request{Op: "list"},
		RID:     &rid,
		Caps:    []string{"gzip", "bin", "mux", "pages_v2", "wb_v2", "chat_delta", "browser_v2"},
	}))
	if len(listRaw) == 0 || listRaw[0] != transport.FrameGzipJSON {
		t.Fatalf("expected 0x01 gzip frame for large list reply, got kind=0x%x", listRaw[0])
	}
	hdr, _, _, err := transport.UnpackFrame(listRaw, transport.MaxFramePayload)
	if err != nil {
		t.Fatal(err)
	}
	var listResp struct {
		OK    bool     `json:"ok"`
		RID   int64    `json:"rid"`
		Rev   string   `json:"rev"`
		Caps  []string `json:"caps"`
		Files []file   `json:"files"`
	}
	if err := json.Unmarshal(hdr, &listResp); err != nil || !listResp.OK || listResp.RID != 42 || listResp.Rev == "" || len(listResp.Caps) < 7 || len(listResp.Files) != 21 {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	// Conditional list with matching rev returns small 0x7B unchanged:true.
	unchangedRaw := s.Handle(ctx, encode(command{
		request: request{Op: "list"},
		Rev:     listResp.Rev,
	}))
	if unchangedRaw[0] != transport.FrameJSON {
		t.Fatalf("small unchanged reply should stay 0x7B, got 0x%x", unchangedRaw[0])
	}
	var unc struct {
		OK        bool     `json:"ok"`
		Unchanged bool     `json:"unchanged"`
		Rev       string   `json:"rev"`
		Caps      []string `json:"caps"`
	}
	if json.Unmarshal(unchangedRaw, &unc) != nil || !unc.OK || !unc.Unchanged || unc.Rev != listResp.Rev || len(unc.Caps) == 0 {
		t.Fatalf("unexpected unchanged list: %s", unchangedRaw)
	}

	// Mutating a document changes rev and returns full list.
	d.Title = "Renamed Doc"
	d, err = w.UpdateDocument(ctx, d, d.Version)
	if err != nil {
		t.Fatal(err)
	}
	changedRaw := s.Handle(ctx, encode(command{request: request{Op: "list"}, Rev: listResp.Rev}))
	hdr2, _, _, err := transport.UnpackFrame(changedRaw, transport.MaxFramePayload)
	if err != nil {
		t.Fatal(err)
	}
	var changed struct {
		Unchanged bool   `json:"unchanged"`
		Rev       string `json:"rev"`
		Files     []file `json:"files"`
	}
	if json.Unmarshal(hdr2, &changed) != nil || changed.Unchanged || changed.Rev == listResp.Rev || len(changed.Files) != 21 {
		t.Fatalf("expected changed list after doc update: %s", hdr2)
	}

	// docState returns lightweight version/title/updatedAt/exists.
	stateRaw := s.Handle(ctx, encode(command{request: request{Op: "docState", ProjectID: p, DocumentID: d.ID}}))
	var st struct {
		OK         bool   `json:"ok"`
		Exists     bool   `json:"exists"`
		DocumentID string `json:"documentId"`
		Version    int    `json:"version"`
		Title      string `json:"title"`
		UpdatedAt  string `json:"updatedAt"`
	}
	if json.Unmarshal(stateRaw, &st) != nil || !st.OK || !st.Exists || st.DocumentID != d.ID || st.Version != d.Version || st.Title != "Renamed Doc" || st.UpdatedAt == "" {
		t.Fatalf("unexpected docState: %s", stateRaw)
	}

	// Verify Manager.dispatch NEVER gzips a first list reply containing resumeKey.
	m := NewManager(w, func(context.Context, string, string) error { return nil }, false, nil, NewPairingStore(t.TempDir()))
	m.store.backend = plugins.NewMemorySecretBackend()
	m.status = Status{State: "waiting", ExpiresAt: time.Now().Add(invitationLifetime).UnixMilli()}
	g := &grant{session: s, cancel: func() {}, expiry: time.AfterFunc(invitationLifetime, func() {})}
	m.current = g
	peer2, cancel2 := context.WithCancel(t.Context())
	defer cancel2()
	firstList := m.dispatch(g, s, peer2, encode(command{request: request{Op: "list"}, Caps: []string{"gzip"}}))
	if len(firstList) == 0 || firstList[0] != transport.FrameJSON || !bytes.Contains(firstList, []byte(`"resumeKey"`)) {
		t.Fatalf("first list with resumeKey must be 0x7B uncompressed JSON, got kind=0x%x", firstList[0])
	}
}

func TestSidebarConditionalRev(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	p := f.Workspace.ID
	d := create(t, w, p, model.DocumentNote, "body")
	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	saveState := "dirty"
	s.sidebarReader = func(context.Context, string, bool) []byte {
		b, _ := json.Marshal([]sidebarRow{{ID: d.ID, Version: d.Version, Active: true, Save: saveState}})
		return b
	}
	r1 := s.Handle(ctx, encode(command{request: request{Op: "sidebar", ProjectID: p}}))
	var p1 struct {
		OK   bool         `json:"ok"`
		Rev  string       `json:"rev"`
		Rows []sidebarRow `json:"rows"`
	}
	if json.Unmarshal(r1, &p1) != nil || !p1.OK || p1.Rev == "" || len(p1.Rows) != 1 {
		t.Fatalf("unexpected sidebar: %s", r1)
	}
	r2 := s.Handle(ctx, encode(command{request: request{Op: "sidebar", ProjectID: p}, Rev: p1.Rev}))
	var p2 struct {
		OK        bool   `json:"ok"`
		Unchanged bool   `json:"unchanged"`
		Rev       string `json:"rev"`
	}
	if json.Unmarshal(r2, &p2) != nil || !p2.OK || !p2.Unchanged || p2.Rev != p1.Rev {
		t.Fatalf("expected unchanged sidebar: %s", r2)
	}
	saveState = "saving"
	r3 := s.Handle(ctx, encode(command{request: request{Op: "sidebar", ProjectID: p}, Rev: p1.Rev}))
	var p3 struct {
		Unchanged bool         `json:"unchanged"`
		Rev       string       `json:"rev"`
		Rows      []sidebarRow `json:"rows"`
	}
	if json.Unmarshal(r3, &p3) != nil || p3.Unchanged || p3.Rev == p1.Rev || len(p3.Rows) != 1 || p3.Rows[0].Save != "saving" {
		t.Fatalf("expected updated sidebar: %s", r3)
	}
}

func TestWorkbookSliceAndJsonStringLen(t *testing.T) {
	t.Parallel()
	// Verify zero-alloc jsonStringLen matches encoding/json.Marshal exactly.
	samples := []string{
		"", "hello", `quote"and\slash`, "<script>&tag>", "line\n\r\t",
		"\x00\x07\x1f", "ދިވެހި", "sep\u2028\u2029end", string([]byte{0xff, 0xfe}),
	}
	for _, sample := range samples {
		marshaled, err := json.Marshal(sample)
		if err != nil {
			t.Fatal(err)
		}
		if got := jsonStringLen(sample); got != len(marshaled) {
			t.Fatalf("jsonStringLen(%q) = %d, want %d (%s)", sample, got, len(marshaled), marshaled)
		}
	}

	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	p := f.Workspace.ID
	wb := spreadsheets.NewWorkbook("Budget", false)
	wb.Sheets[0].Freeze = spreadsheets.Freeze{Rows: 1, Cols: 2}
	for r := 1; r <= 200; r++ {
		wb.Sheets[0].Cells["A"+strconv.Itoa(r)] = "Row " + strconv.Itoa(r)
		wb.Sheets[0].Cells["B"+strconv.Itoa(r)] = strconv.Itoa(r * 10)
	}
	s2 := spreadsheets.NewSheet("Summary", true)
	s2.Cells["A1"] = "=Budget!B10+5"
	wb.Sheets = append(wb.Sheets, s2)
	wb.Active = 0
	body, err := spreadsheets.Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	d := create(t, w, p, model.DocumentSpreadsheet, body)
	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}

	// Default sheet (-1/omitted) slices first 50 rows with hasMore=true.
	raw := s.Handle(ctx, encode(command{
		request:  request{Op: "workbookSlice", ProjectID: p, DocumentID: d.ID},
		RowStart: 0,
		RowCount: 50,
	}))
	var sl struct {
		OK          bool                `json:"ok"`
		Format      string              `json:"format"`
		ActiveSheet int                 `json:"activeSheet"`
		SheetIndex  int                 `json:"sheetIndex"`
		RowStart    int                 `json:"rowStart"`
		RowCount    int                 `json:"rowCount"`
		HasMore     bool                `json:"hasMore"`
		Sheets      []workbookSheetMeta `json:"sheets"`
		Sheet       workbookSheet       `json:"sheet"`
	}
	if err := json.Unmarshal(raw, &sl); err != nil || !sl.OK || sl.Format != "workbook_v2" ||
		sl.ActiveSheet != 0 || sl.SheetIndex != 0 || !sl.HasMore || len(sl.Sheets) != 2 ||
		sl.Sheets[0].Rows != 200 || sl.Sheets[0].Cols != 2 || sl.Sheets[0].FrozenRows != 1 || sl.Sheets[0].FrozenCols != 2 ||
		len(sl.Sheet.Cells) != 100 {
		t.Fatalf("unexpected slice 0..50: %+v", sl)
	}

	// Last slice has hasMore=false.
	raw2 := s.Handle(ctx, encode(command{
		request:  request{Op: "workbookSlice", ProjectID: p, DocumentID: d.ID},
		RowStart: 150,
		RowCount: 100,
	}))
	var sl2 struct {
		OK      bool          `json:"ok"`
		HasMore bool          `json:"hasMore"`
		Sheet   workbookSheet `json:"sheet"`
	}
	if err := json.Unmarshal(raw2, &sl2); err != nil || !sl2.OK || sl2.HasMore || len(sl2.Sheet.Cells) != 100 {
		t.Fatalf("unexpected tail slice: %+v", sl2)
	}

	// Explicit sheet=1 evaluates cross-sheet formula from cached workbook.
	sheetOne := 1
	raw3 := s.Handle(ctx, encode(command{
		request: request{Op: "workbookSlice", ProjectID: p, DocumentID: d.ID},
		Sheet:   &sheetOne,
	}))
	var sl3 struct {
		OK         bool          `json:"ok"`
		SheetIndex int           `json:"sheetIndex"`
		HasMore    bool          `json:"hasMore"`
		Sheet      workbookSheet `json:"sheet"`
	}
	if err := json.Unmarshal(raw3, &sl3); err != nil || !sl3.OK || sl3.SheetIndex != 1 || sl3.HasMore ||
		len(sl3.Sheet.Cells) != 1 || sl3.Sheet.Cells[0][2] != "105" {
		t.Fatalf("unexpected sheet 1 slice: %s", raw3)
	}
}

func TestBinaryChatUploadAndChatDelta(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	driver := &phoneDriver{started: make(chan ai.Request, 1), finish: make(chan struct{}, 1)}
	runner := ai.NewRunner(t.TempDir(), nil, nil, nil)
	t.Cleanup(runner.Close)
	runner.RegisterHarness(driver)
	service := app.NewAI(w, runner)
	s, _ := phoneSession(t, w, f, phoneAI{service})
	service.SetChats(s.access.chats, nil)
	ended := make(chan ai.Terminal, 1)
	runner.OnTerminal(func(e ai.Terminal) { ended <- e })

	thread := phoneCall(t, s, command{request: request{Op: "newChat"}, Harness: "synthetic"}, true).Thread

	// 1. Binary 0x02 chatUpload (up to 256 KiB per chunk).
	payload := []byte("hello-binary-attachment-payload")
	initCmd := command{
		request: request{Op: "chatUpload", ProjectID: s.testProjectID()},
		Thread:  thread,
		Value:   `[{"name":"report.txt","size":` + strconv.Itoa(len(payload)) + `}]`,
	}
	var upInit struct {
		OK     bool   `json:"ok"`
		Upload string `json:"upload"`
	}
	if err := json.Unmarshal(s.Handle(ctx, encode(initCmd)), &upInit); err != nil || !upInit.OK || upInit.Upload == "" {
		t.Fatal("upload init failed")
	}

	// Reject oversized binary chunk (>256 KiB).
	tooBigHdr := encode(command{
		request: request{Op: "chatUpload", ProjectID: s.testProjectID()},
		Thread:  thread,
		Upload:  upInit.Upload,
		Binary:  true,
	})
	tooBigFrame, ok := transport.PackBinary(tooBigHdr, make([]byte, maxBinaryUploadChunk+1), false)
	if !ok {
		t.Fatal("pack oversized test frame")
	}
	if !bytes.Equal(s.Handle(ctx, tooBigFrame), failure("invalid")) {
		t.Fatal("accepted oversized binary upload chunk")
	}

	// Upload valid 0x02 binary chunk.
	partHdr := encode(command{
		request: request{Op: "chatUpload", ProjectID: s.testProjectID()},
		Thread:  thread,
		Upload:  upInit.Upload,
		Offset:  0,
		Binary:  true,
	})
	partFrame, ok := transport.PackBinary(partHdr, payload, false)
	if !ok {
		t.Fatal("pack binary upload frame")
	}
	if !bytes.Contains(s.Handle(ctx, partFrame), []byte(`"ok":true`)) {
		t.Fatal("binary upload chunk failed")
	}

	// 2. Send and verify chat_delta streaming on messages!
	phoneCall(t, s, command{
		request: request{Op: "send"},
		Thread:  thread,
		Upload:  upInit.Upload,
		Message: "Review attachment",
	}, true)
	req := phoneReceive(t, driver.started)
	if len(req.Attachments) != 1 || req.Attachments[0].Name != "report.txt" {
		t.Fatalf("staged binary attachment missing: %+v", req.Attachments)
	}

	// Full messages fetch captures lastMessageId, messageCount, streamOffset, activityOffset.
	fullRaw := s.Handle(ctx, encode(command{request: request{Op: "messages", ProjectID: s.testProjectID()}, Thread: thread}))
	var fullResp struct {
		OK             bool   `json:"ok"`
		Running        bool   `json:"running"`
		Stream         string `json:"stream"`
		StreamOffset   int    `json:"streamOffset"`
		ActivityOffset int    `json:"activityOffset"`
		MessageCount   int    `json:"messageCount"`
		LastMessageID  string `json:"lastMessageId"`
	}
	if err := json.Unmarshal(fullRaw, &fullResp); err != nil || !fullResp.OK || !fullResp.Running || fullResp.Stream != "Working" || fullResp.StreamOffset != len("Working") || fullResp.LastMessageID == "" {
		t.Fatalf("unexpected full running messages: %s", fullRaw)
	}

	// Delta poll with matching lastMessageId + lastMessageCount returns delta:true with empty delta.
	deltaRaw := s.Handle(ctx, encode(command{
		request:          request{Op: "messages", ProjectID: s.testProjectID()},
		Thread:           thread,
		StreamOffset:     &fullResp.StreamOffset,
		ActivityCount:    &fullResp.ActivityOffset,
		LastMessageID:    fullResp.LastMessageID,
		LastMessageCount: &fullResp.MessageCount,
	}))
	var deltaResp struct {
		OK                bool            `json:"ok"`
		Delta             bool            `json:"delta"`
		Running           bool            `json:"running"`
		StreamOffset      int             `json:"streamOffset"`
		StreamDelta       string          `json:"streamDelta"`
		ActivityOffset    int             `json:"activityOffset"`
		LiveActivityDelta []phoneActivity `json:"liveActivityDelta"`
	}
	if err := json.Unmarshal(deltaRaw, &deltaResp); err != nil || !deltaResp.OK || !deltaResp.Delta || !deltaResp.Running ||
		deltaResp.StreamOffset != len("Working") || deltaResp.StreamDelta != "" {
		t.Fatalf("unexpected delta messages: %s", deltaRaw)
	}

	// Delta poll with offset=0 gets full "Working" as streamDelta.
	zero := 0
	delta2Raw := s.Handle(ctx, encode(command{
		request:          request{Op: "messages", ProjectID: s.testProjectID()},
		Thread:           thread,
		StreamOffset:     &zero,
		ActivityCount:    &zero,
		LastMessageID:    fullResp.LastMessageID,
		LastMessageCount: &fullResp.MessageCount,
	}))
	if err := json.Unmarshal(delta2Raw, &deltaResp); err != nil || !deltaResp.Delta || deltaResp.StreamDelta != "Working" {
		t.Fatalf("expected streamDelta='Working', got %s", delta2Raw)
	}

	// Finish turn -> next poll falls back to full messages with running=false.
	driver.finish <- struct{}{}
	phoneReceive(t, ended)
	afterRaw := s.Handle(ctx, encode(command{
		request:          request{Op: "messages", ProjectID: s.testProjectID()},
		Thread:           thread,
		StreamOffset:     &fullResp.StreamOffset,
		ActivityCount:    &fullResp.ActivityOffset,
		LastMessageID:    fullResp.LastMessageID,
		LastMessageCount: &fullResp.MessageCount,
	}))
	var afterResp struct {
		OK      bool `json:"ok"`
		Delta   bool `json:"delta"`
		Running bool `json:"running"`
	}
	if err := json.Unmarshal(afterRaw, &afterResp); err != nil || !afterResp.OK || afterResp.Delta || afterResp.Running {
		t.Fatalf("expected full non-running response after completion: %s", afterRaw)
	}
}

func TestPagesV2ProgressiveDocsSlidesAndBinaryChunks(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := workspace(t)
	f := openFolder(t, w)
	p := f.Workspace.ID

	note := create(t, w, p, model.DocumentNote, "# Progressive Doc\n\nParagraph one.\n\n:::pagebreak\n\n# Page Two\n\nSecond page text.")
	deck := presentations.Deck{
		Settings: presentations.DefaultSettings("16:9"),
		Slides: []presentations.Slide{
			{ID: "s1", Layout: "title", Elements: []presentations.Element{{Type: "text", Text: "Slide One"}}},
			{ID: "s2", Layout: "blank", Elements: []presentations.Element{{Type: "text", Text: "Slide Two"}}},
		},
	}
	deckBody := presentations.Serialize(deck)
	pres := create(t, w, p, model.DocumentPresentation, deckBody)

	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	// Negotiate bin + gzip + pages_v2.
	s.setCaps(ctx, []string{"bin", "gzip", "pages_v2"})

	// 1 & 2. Progressive rich document + presentation slides PDF rendering.
	t.Run("progressive_pdf", func(t *testing.T) {
		if ok, err := export.PDFEngineAvailable(); err != nil {
			t.Fatal(err)
		} else if !ok {
			t.Skip("headless PDF browser unavailable")
		}

		startRaw := s.Handle(ctx, encode(command{
			request: request{Op: "pagesStart", ProjectID: p, DocumentID: note.ID},
			Mode:    "pages",
		}))
		hdr, pdf0, kind, err := transport.UnpackFrame(startRaw, transport.MaxFramePayload)
		if err != nil || kind != transport.FrameBinary || !bytes.HasPrefix(pdf0, []byte("%PDF-")) {
			t.Fatalf("pagesStart expected 0x02 PDF, err=%v kind=0x%x len=%d hdr=%s", err, kind, len(pdf0), hdr)
		}
		var startMeta struct {
			OK        bool   `json:"ok"`
			Format    string `json:"format"`
			PageCount int    `json:"pageCount"`
			PageIndex int    `json:"pageIndex"`
			Mime      string `json:"mime"`
			Pages     []struct {
				Width  float64 `json:"width"`
				Height float64 `json:"height"`
			} `json:"pages"`
		}
		if json.Unmarshal(hdr, &startMeta) != nil || !startMeta.OK || startMeta.Format != "pages_v2" ||
			startMeta.PageIndex != 0 || startMeta.PageCount < 1 || startMeta.Mime != "application/pdf" || len(startMeta.Pages) != startMeta.PageCount {
			t.Fatalf("unexpected pagesStart meta: %s", hdr)
		}
		// Fetch page 0 from LRU cache.
		p0Raw := s.Handle(ctx, encode(command{
			request: request{Op: "page", ProjectID: p, DocumentID: note.ID},
			Version: note.Version,
			Mode:    "pages",
			Index:   0,
		}))
		p0Hdr, p0PDF, p0Kind, err := transport.UnpackFrame(p0Raw, transport.MaxFramePayload)
		if err != nil || p0Kind != transport.FrameBinary || !bytes.Equal(p0PDF, pdf0) || !bytes.Contains(p0Hdr, []byte(`"format":"page_v2"`)) {
			t.Fatalf("page 0 cache fetch failed: err=%v kind=0x%x hdr=%s", err, p0Kind, p0Hdr)
		}

		// 2. Progressive presentation slides: Slide 0 immediate, then Slide 1!
		slide0Raw := s.Handle(ctx, encode(command{
			request: request{Op: "pagesStart", ProjectID: p, DocumentID: pres.ID},
			Mode:    "pages",
		}))
		s0Hdr, s0PDF, s0Kind, err := transport.UnpackFrame(slide0Raw, transport.MaxFramePayload)
		if err != nil || s0Kind != transport.FrameBinary || !bytes.HasPrefix(s0PDF, []byte("%PDF-")) {
			t.Fatalf("slide0 pagesStart failed: err=%v kind=0x%x hdr=%s", err, s0Kind, s0Hdr)
		}
		if json.Unmarshal(s0Hdr, &startMeta) != nil || startMeta.PageCount != 2 || startMeta.PageIndex != 0 {
			t.Fatalf("expected 2 slides, got %s", s0Hdr)
		}
		slide1Raw := s.Handle(ctx, encode(command{
			request: request{Op: "page", ProjectID: p, DocumentID: pres.ID},
			Version: pres.Version,
			Mode:    "pages",
			Index:   1,
		}))
		s1Hdr, s1PDF, s1Kind, err := transport.UnpackFrame(slide1Raw, transport.MaxFramePayload)
		if err != nil || s1Kind != transport.FrameBinary || !bytes.HasPrefix(s1PDF, []byte("%PDF-")) || !bytes.Contains(s1Hdr, []byte(`"pageIndex":1`)) {
			t.Fatalf("slide1 fetch failed: err=%v kind=0x%x hdr=%s", err, s1Kind, s1Hdr)
		}
	})

	// 3. Binary 0x02 chunk transfer (850 KiB chunks with "binary": true).
	bigPDF := bytes.Repeat([]byte("P"), binaryPageChunk+123)
	firstChunk := s.transferPages(ctx, activeProject{path: f.Path, project: f.Workspace}, note, bigPDF)
	cHdr, cBin, cKind, err := transport.UnpackFrame(firstChunk, transport.MaxFramePayload)
	if err != nil || cKind != transport.FrameBinary || len(cBin) != binaryPageChunk || !bytes.Contains(cHdr, []byte(`"binary":true`)) {
		t.Fatalf("expected 850KiB 0x02 binary chunk, err=%v kind=0x%x len=%d hdr=%s", err, cKind, len(cBin), cHdr)
	}
	// Concurrent docState, list, and sidebar polls must NOT cancel an in-flight chunk transfer!
	docStateDuringChunk := s.Handle(ctx, encode(command{request: request{Op: "docState", ProjectID: p, DocumentID: note.ID}}))
	if !bytes.Contains(docStateDuringChunk, []byte(`"exists":true`)) {
		t.Fatalf("docState during chunk failed: %s", docStateDuringChunk)
	}
	listDuringChunk := s.Handle(ctx, encode(command{request: request{Op: "list"}}))
	listJSON, _, _, listErr := transport.UnpackFrame(listDuringChunk, transport.MaxFramePayload)
	if listErr != nil || !bytes.Contains(listJSON, []byte(`"ok":true`)) {
		t.Fatalf("list during chunk failed: err=%v json=%s", listErr, listJSON)
	}
	s.sidebarReader = func(context.Context, string, bool) []byte {
		b, _ := json.Marshal([]sidebarRow{{ID: note.ID, Version: note.Version, Active: true, Save: "saved"}})
		return b
	}
	sidebarDuringChunk := s.Handle(ctx, encode(command{request: request{Op: "sidebar", ProjectID: p}}))
	sidebarJSON, _, _, sidebarErr := transport.UnpackFrame(sidebarDuringChunk, transport.MaxFramePayload)
	if sidebarErr != nil || !bytes.Contains(sidebarJSON, []byte(`"ok":true`)) {
		t.Fatalf("sidebar during chunk failed: err=%v json=%s", sidebarErr, sidebarJSON)
	}
	secondChunk := s.Handle(ctx, encode(command{
		request: request{Op: "chunk", ProjectID: p, DocumentID: note.ID},
		Version: note.Version,
		Offset:  binaryPageChunk,
	}))
	_, cBin2, cKind2, err := transport.UnpackFrame(secondChunk, transport.MaxFramePayload)
	if err != nil || cKind2 != transport.FrameBinary || len(cBin2) != 123 {
		t.Fatalf("expected second binary chunk len 123, err=%v kind=0x%x len=%d", err, cKind2, len(cBin2))
	}

	// 4. Verify near-1MiB page leaves RID headroom (falls back to too_large instead of dropping rid).
	nearMax := make([]byte, transport.MaxFramePayload-16)
	_, _ = rand.Read(nearMax) // incompressible
	meta := cachedPagesMeta{pageCount: 1}
	nearReply := s.encodePageStartReply(ctx, note.ID, note.Version, "pages", meta, cachedPagePDF{data: nearMax, width: 595, height: 842})
	if !bytes.Equal(nearReply, failure("too_large")) {
		t.Fatalf("expected too_large when page leaves insufficient RID headroom, got len=%d", len(nearReply))
	}
}

func TestChatDeltaDhivehiUTF8AndActivityTransitions(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	s, _ := phoneSession(t, w, f, &mockDeltaAI{})
	a := s.access
	a.threadLastMsg = map[string]threadMsgState{
		"t1": {count: 1, lastID: "m1", seq: 1, lastLive: []phoneActivity{
			{ID: "2-0", Name: "edzet_get_document", Title: "Read document", Status: "running", Summary: "In progress"},
		}},
	}
	th := chat.Thread{ID: "t1", ProjectID: s.testProjectID(), MessageCount: 1}
	run := ai.Run{
		RunID:  "r1",
		Status: "running",
		Scope:  ai.Scope{ProjectID: s.testProjectID()},
		Text:   "ދިވެހި ބަސް", // multibyte Thaana UTF-8
		Events: []ai.Event{
			{RunID: "r1", Scope: ai.Scope{ProjectID: s.testProjectID()}, Kind: "tool", CallID: "c1", ToolName: "edzet_get_document", Status: "Done"},
		},
	}

	// Valid UTF-8 byte boundary (after "ދިވެހި" = 12 bytes) + activity status transition at same count (1).
	cnt, actCnt, validOff := 1, 1, len("ދިވެހި")
	delta, ok := a.tryMessageDelta(s.testProjectID(), th, run, command{
		StreamOffset:     &validOff,
		ActivityCount:    &actCnt,
		LastMessageID:    "m1",
		LastMessageCount: &cnt,
	})
	if !ok {
		t.Fatal("expected valid delta")
	}
	if delta["streamDelta"] != " ބަސް" || delta["streamOffset"] != len(run.Text) {
		t.Fatalf("unexpected Dhivehi streamDelta: %#v", delta)
	}
	acts, _ := delta["liveActivityDelta"].([]phoneActivity)
	if len(acts) != 1 || acts[0].ID != "2-0" || acts[0].Status != "done" {
		t.Fatalf("expected running->done status transition in liveActivityDelta, got %#v", acts)
	}

	// Second poll with no changes emits empty liveActivityDelta.
	fullOff := len(run.Text)
	delta2, ok := a.tryMessageDelta(s.testProjectID(), th, run, command{
		StreamOffset:     &fullOff,
		ActivityCount:    &actCnt,
		LastMessageID:    "m1",
		LastMessageCount: &cnt,
	})
	if !ok || len(delta2["liveActivityDelta"].([]phoneActivity)) != 0 || delta2["streamDelta"] != "" {
		t.Fatalf("expected empty delta on steady state, got %#v", delta2)
	}

	// Mid-rune byte offset (1 byte into 2-byte Thaana letter) must safely reject delta so client gets full snapshot.
	badOff := 1
	if _, ok := a.tryMessageDelta(s.testProjectID(), th, run, command{
		StreamOffset:     &badOff,
		ActivityCount:    &actCnt,
		LastMessageID:    "m1",
		LastMessageCount: &cnt,
	}); ok {
		t.Fatal("mid-rune UTF-8 offset must not produce delta")
	}
	_ = ctx
}

type mockDeltaAI struct{}

func (*mockDeltaAI) ListHarnesses() []ai.Harness                     { return nil }
func (*mockDeltaAI) ListModels(context.Context, string) []ai.Model   { return nil }
func (*mockDeltaAI) StartChat(context.Context, app.ChatRequest) (string, error) { return "", nil }
func (*mockDeltaAI) GetRun(string) (ai.Run, error)                   { return ai.Run{}, nil }
func (*mockDeltaAI) CancelRun(string) error                          { return nil }
