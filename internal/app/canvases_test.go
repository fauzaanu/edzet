package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"edzet/internal/canvas"
	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
	"edzet/internal/store"
)

func canvasTestWorkspace(t *testing.T) (*Workspace, *Exports, string, string) {
	t.Helper()
	dbDir := t.TempDir()
	vaultDir := t.TempDir()
	db, err := store.Open(t.Context(), dbDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	w := NewWorkspace(db, nil)
	opened, err := w.OpenFolder(t.Context(), vaultDir)
	if err != nil {
		t.Fatal(err)
	}
	return w, NewExports(w, dbDir), opened.Workspace.ID, vaultDir
}

func TestCanvasNativeLifecycleSearchHistoryAndRecovery(t *testing.T) {
	t.Parallel()
	w, exports, projectID, vaultDir := canvasTestWorkspace(t)
	ctx := t.Context()

	// Create board in root.
	board, err := w.CreateCanvas(ctx, projectID, nil, "Field Strategy")
	if err != nil {
		t.Fatalf("CreateCanvas: %v", err)
	}
	if board.Version != 1 || board.ReadOnly || board.Corrupt || len(board.Scene.Objects) != 0 {
		t.Fatalf("unexpected created board: %+v", board)
	}

	// Add objects via ApplyCanvasOps.
	note := canvas.Object{
		ID: "note_1", Type: canvas.TypeNote, X: 98765, Y: 43210, Width: 240, Height: 120,
		Text: "Coral survey [[Research Note]] #ocean",
	}
	frame := canvas.Object{
		ID: "frame_1", Type: canvas.TypeFrame, X: 0, Y: 0, Width: 600, Height: 400,
		Title: "ދިވެހި ޕްލޭން",
	}
	opRes, err := w.ApplyCanvasOps(ctx, board.ID, board.Version, "op-1", []canvas.Op{
		{Op: canvas.OpAddObject, Object: &frame},
		{Op: canvas.OpAddObject, Object: &note},
	})
	if err != nil {
		t.Fatalf("ApplyCanvasOps: %v", err)
	}
	if opRes.Version != 2 || len(opRes.Scene.Objects) != 2 {
		t.Fatalf("opRes = %+v", opRes)
	}

	// Snapshot v2 before editing further.
	snapV2, err := w.CreateSnapshot(ctx, model.SnapshotRequest{
		VersionedID: model.VersionedID{ID: board.ID, Version: int(opRes.Version)},
		Label:       "Baseline",
		Source:      model.RevisionUser,
	})
	if err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}

	// Update note text and verify RevisionPreview & CompareRevisions.
	opRes2, err := w.ApplyCanvasOps(ctx, board.ID, opRes.Version, "op-2", []canvas.Op{
		{Op: canvas.OpUpdateObject, ID: "note_1", Patch: json.RawMessage(`{"text":"Updated coral survey #ocean"}`)},
	})
	if err != nil {
		t.Fatalf("ApplyCanvasOps update: %v", err)
	}
	preview, err := w.PreviewRevision(ctx, snapV2.ID)
	if err != nil || preview.Canvas == nil || preview.Canvas.ObjectCount != 2 {
		t.Fatalf("PreviewRevision = %+v, err=%v", preview, err)
	}
	diff, err := w.CompareRevisionWithCurrent(ctx, board.ID, snapV2.ID)
	if err != nil || diff.Canvas == nil || diff.Canvas.ModifiedCount != 1 {
		t.Fatalf("CompareRevisionWithCurrent = %+v, err=%v", diff, err)
	}

	// Search matches visible text (English & Dhivehi) and excludes coordinates/IDs.
	hits, err := w.SearchDocuments(ctx, "Updated coral survey", nil, 10)
	if err != nil || len(hits) != 1 || hits[0].ID != board.ID {
		t.Fatalf("SearchDocuments visible = %+v, err=%v", hits, err)
	}
	if strings.Contains(hits[0].Snippet, "98765") || strings.Contains(hits[0].Snippet, "edzet-canvas") {
		t.Fatalf("SearchDocuments snippet leaked raw canvas JSON: %q", hits[0].Snippet)
	}
	noHits, err := w.SearchDocuments(ctx, "98765", nil, 10)
	if err != nil || len(noHits) != 0 {
		t.Fatalf("SearchDocuments unexpectedly matched coordinate: %+v, err=%v", noHits, err)
	}

	// Rename & move board into a folder.
	folder, err := w.CreateFolder(ctx, model.Folder{ProjectID: projectID, Name: "Boards"})
	if err != nil {
		t.Fatal(err)
	}
	rawDoc, err := w.GetDocument(ctx, board.ID)
	if err != nil {
		t.Fatal(err)
	}
	rawDoc.Title = "Field Strategy Renamed"
	renamed, err := w.UpdateDocument(ctx, rawDoc, rawDoc.Version)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := w.MoveDocument(ctx, model.DocumentMove{
		VersionedID: model.VersionedID{ID: renamed.ID, Version: renamed.Version},
		ProjectID:   projectID,
		FolderID:    &folder.ID,
	})
	if err != nil || moved.FolderID == nil || *moved.FolderID != folder.ID {
		t.Fatalf("MoveDocument = %+v, err=%v", moved, err)
	}

	// Duplicate board has independent revision history.
	dup, err := w.DuplicateDocument(ctx, moved.ID)
	if err != nil || dup.Kind != model.DocumentCanvas {
		t.Fatalf("DuplicateDocument = %+v, err=%v", dup, err)
	}
	dupRevs, err := w.ListRevisions(ctx, dup.ID)
	if err != nil || len(dupRevs) != 0 {
		t.Fatalf("duplicate should have empty independent history, got %d, err=%v", len(dupRevs), err)
	}

	// Restore revision on original board.
	restored, err := w.RestoreRevision(ctx, model.RestoreRequest{
		VersionedID: model.VersionedID{ID: moved.ID, Version: moved.Version},
		RevisionID:  snapV2.ID,
	})
	if err != nil {
		t.Fatalf("RestoreRevision: %v", err)
	}
	reloaded, err := w.GetCanvas(ctx, restored.ID)
	if err != nil || len(reloaded.Scene.Objects) != 2 || reloaded.Scene.Objects[1].Text != "Coral survey [[Research Note]] #ocean" {
		t.Fatalf("restored canvas = %+v, err=%v", reloaded, err)
	}

	// Guards reject document layout, generic exports, and mail merge on canvas.
	if _, err := w.UpdateDocumentLayout(ctx, board.ID, int(reloaded.Version), map[string]any{"page": map[string]any{"size": "A4"}}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("UpdateDocumentLayout expected ErrValidation, got %v", err)
	}
	if _, err := w.GetDocumentBlocks(ctx, board.ID, 0, 10); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("GetDocumentBlocks expected ErrValidation, got %v", err)
	}
	if _, err := w.GetDocumentReport(ctx, board.ID); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("GetDocumentReport expected ErrValidation, got %v", err)
	}
	if _, err := exports.ExportDocument(ctx, model.ExportRequest{DocumentID: board.ID, Format: model.ExportPDF}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("ExportDocument expected ErrValidation, got %v", err)
	}
	if _, err := w.InspectMailMerge(ctx, InspectMailMergeRequest{DocumentID: board.ID}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("InspectMailMerge expected ErrValidation, got %v", err)
	}

	// Write a corrupt board and a newer-version board directly on disk, plus a healthy note;
	// reopen vault and verify the healthy files remain usable while bad boards open read-only.
	corruptContent := "---\nedzet: 1\ntitle: Corrupt Board\nkind: canvas\n---\n\n```edzet-canvas\n{broken json\n```\n"
	newerContent := "---\nedzet: 1\ntitle: Future Board\nkind: canvas\n---\n\n```edzet-canvas\n{\"version\":99,\"objects\":[]}\n```\n"
	healthyNote := "---\nedzet: 1\ntitle: Healthy Note\nkind: note\n---\n\nStill completely usable.\n"
	for name, content := range map[string]string{
		"Corrupt Board.edzet": corruptContent,
		"Future Board.edzet":  newerContent,
		"Healthy Note.edzet":  healthyNote,
	} {
		if err := os.WriteFile(filepath.Join(vaultDir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.OpenFolder(ctx, vaultDir); err != nil {
		t.Fatalf("reopen vault with corrupt/newer boards failed: %v", err)
	}
	rootDocs, err := w.ListDocuments(ctx, projectID, nil)
	if err != nil {
		t.Fatal(err)
	}
	byTitle := map[string]model.Document{}
	for _, d := range rootDocs {
		byTitle[d.Title] = d
	}
	noteDoc, ok := byTitle["Healthy Note"]
	if !ok || !strings.Contains(noteDoc.Body, "Still completely usable") {
		t.Fatalf("healthy note damaged by corrupt canvas: %+v", byTitle)
	}
	corruptBoard, err := w.GetCanvas(ctx, byTitle["Corrupt Board"].ID)
	if err != nil || !corruptBoard.Corrupt || !corruptBoard.ReadOnly || corruptBoard.ReadOnlyReason != "corrupt" || !strings.Contains(corruptBoard.RawBody, "{broken json") {
		t.Fatalf("corruptBoard = %+v, err=%v", corruptBoard, err)
	}
	newerBoard, err := w.GetCanvas(ctx, byTitle["Future Board"].ID)
	if err != nil || newerBoard.Corrupt || !newerBoard.ReadOnly || newerBoard.ReadOnlyReason != "newer_version" {
		t.Fatalf("newerBoard = %+v, err=%v", newerBoard, err)
	}

	// Delete duplicate board cleanly.
	if _, err := w.DeleteDocument(ctx, dup.ID, dup.Version); err != nil {
		t.Fatalf("DeleteDocument canvas: %v", err)
	}
	_ = opRes2
}

func TestCanvasSaveIntegrityAndConflictSafety(t *testing.T) {
	t.Parallel()
	w, _, projectID, _ := canvasTestWorkspace(t)
	ctx := t.Context()

	// Create board with an unknown top-level key directly to test preservation across SaveCanvas.
	rawWithExtra := "```edzet-canvas\n{\"version\":1,\"vendorFlag\":true,\"meta\":{\"background\":\"dots\",\"gridSize\":24},\"objects\":[]}\n```\n"
	doc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID, Kind: model.DocumentCanvas, Title: "Integrity Board", Body: rawWithExtra,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Stale version fails with ErrConflict.
	opened, err := w.GetCanvas(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	scene := opened.Scene.Clone()
	scene.Extra = nil // simulate frontend stripping unknown top-level key
	scene.Objects = append(scene.Objects, canvas.Object{
		ID: "n1", Type: canvas.TypeNote, X: 10, Y: 20, Width: 120, Height: 80, Text: "v2",
	})
	saved, err := w.SaveCanvas(ctx, doc.ID, opened.Version, scene)
	if err != nil || saved.Version != 2 {
		t.Fatalf("SaveCanvas v1->v2: %+v, %v", saved, err)
	}
	if _, err := w.SaveCanvas(ctx, doc.ID, 1, scene); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale SaveCanvas expected ErrConflict, got %v", err)
	}

	// Verify vendorFlag survived SaveCanvas!
	afterSave, err := w.GetCanvas(ctx, doc.ID)
	if err != nil || string(afterSave.Scene.Extra["vendorFlag"]) != "true" {
		t.Fatalf("SaveCanvas dropped unknown extra key: %+v, err=%v", afterSave.Scene.Extra, err)
	}

	// Concurrent rename during save bumps version so save at old version gets ErrConflict and keeps new title!
	curDoc, err := w.GetDocument(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	curDoc.Title = "Renamed Concurrently"
	renamed, err := w.UpdateDocument(ctx, curDoc, curDoc.Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.SaveCanvas(ctx, doc.ID, saved.Version, scene); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("save after concurrent rename expected ErrConflict, got %v", err)
	}
	checked, err := w.GetDocument(ctx, doc.ID)
	if err != nil || checked.Title != "Renamed Concurrently" || checked.Version != renamed.Version {
		t.Fatalf("concurrent rename lost: %+v", checked)
	}

	// Never overwrites corrupt or newer-version board.
	corruptDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID, Kind: model.DocumentCanvas, Title: "Corrupt", Body: "```edzet-canvas\n{invalid\n```",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.SaveCanvas(ctx, corruptDoc.ID, int64(corruptDoc.Version), canvas.NewScene()); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("SaveCanvas on corrupt board expected ErrValidation, got %v", err)
	}
	if _, err := w.ApplyCanvasOps(ctx, corruptDoc.ID, int64(corruptDoc.Version), "op", []canvas.Op{
		{Op: canvas.OpAddObject, Object: &canvas.Object{ID: "x", Type: canvas.TypeNote, Width: 10, Height: 10}},
	}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("ApplyCanvasOps on corrupt board expected ErrValidation, got %v", err)
	}
	stillCorrupt, err := w.GetDocument(ctx, corruptDoc.ID)
	if err != nil || stillCorrupt.Body != corruptDoc.Body {
		t.Fatalf("corrupt body was mutated: %q", stillCorrupt.Body)
	}

	newerDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID, Kind: model.DocumentCanvas, Title: "Newer", Body: "```edzet-canvas\n{\"version\":5,\"objects\":[]}\n```",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.SaveCanvas(ctx, newerDoc.ID, int64(newerDoc.Version), canvas.NewScene()); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("SaveCanvas on newer board expected ErrValidation, got %v", err)
	}
}

func TestCanvasResolveCardPreviewAllSourcesIsolationAndBacklinks(t *testing.T) {
	t.Parallel()
	w, _, projectID, vaultDir := canvasTestWorkspace(t)
	ctx := t.Context()

	board, err := w.CreateCanvas(ctx, projectID, nil, "Research Board")
	if err != nil {
		t.Fatal(err)
	}

	// 1. Presentation source with 2 slides.
	deck := presentations.Deck{
		Settings: presentations.DefaultSettings(presentations.Size16x9),
		Slides: []presentations.Slide{
			{ID: "slide-a", Layout: presentations.LayoutTitle, Elements: []presentations.Element{{ID: "t1", Type: presentations.ElementText, Placeholder: "title", Text: "Cover Slide"}}},
			{ID: "slide-b", Layout: presentations.LayoutTitleContent, Elements: []presentations.Element{{ID: "t2", Type: presentations.ElementText, Placeholder: "title", Text: "Key Findings"}}},
		},
	}
	deckBody := presentations.Serialize(deck)
	deckDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID, Kind: model.DocumentPresentation, Title: "Atoll Deck", Body: deckBody,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Cover preview.
	pCover, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c-pres", Type: canvas.TypeCard, CardKind: canvas.CardPresentation, DocID: deckDoc.ID,
	})
	if err != nil || pCover.Status != CardStatusOK || pCover.Presentation == nil || pCover.Presentation.ResolvedSlideID != "slide-a" || pCover.Presentation.SlideCount != 2 {
		t.Fatalf("presentation cover preview = %+v, err=%v", pCover, err)
	}

	// Pinned slide survives reorder!
	reorderedDeck := deck
	reorderedDeck.Slides = []presentations.Slide{deck.Slides[1], deck.Slides[0]}
	deckDoc.Body = presentations.Serialize(reorderedDeck)
	deckDoc, err = w.UpdateDocument(ctx, deckDoc, deckDoc.Version)
	if err != nil {
		t.Fatal(err)
	}
	pPinned, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c-pres-pin", Type: canvas.TypeCard, CardKind: canvas.CardPresentation, DocID: deckDoc.ID,
		Target: &canvas.CardTarget{Mode: "slide", SlideID: "slide-b"},
	})
	if err != nil || pPinned.Status != CardStatusOK || pPinned.Presentation.SlideIndex != 0 || pPinned.Presentation.ResolvedSlideID != "slide-b" {
		t.Fatalf("pinned slide after reorder = %+v, err=%v", pPinned, err)
	}

	// Missing pinned slide returns missing_target (never silently jumps to another slide!).
	pMissing, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c-pres-miss", Type: canvas.TypeCard, CardKind: canvas.CardPresentation, DocID: deckDoc.ID,
		Target: &canvas.CardTarget{Mode: "slide", SlideID: "deleted-slide-id"},
	})
	if err != nil || pMissing.Status != CardStatusMissingTarget {
		t.Fatalf("missing slide preview = %+v, err=%v", pMissing, err)
	}
	// Verify source presentation version & body untouched by previews.
	deckAfter, _ := w.GetDocument(ctx, deckDoc.ID)
	if deckAfter.Version != deckDoc.Version || deckAfter.Body != deckDoc.Body {
		t.Fatal("ResolveCardPreview mutated source presentation")
	}

	// 2. Document source: heading, ambiguous headings, removed heading, move & rename.
	noteDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID, Kind: model.DocumentNote, Title: "Climate Note", Direction: model.DirectionAuto,
		Body: "# Intro\nOpening paragraph.\n\n## Findings\nCoral bleaching summary.\n\n## Duplicate\nFirst.\n\n## Duplicate\nSecond.\n",
	})
	if err != nil {
		t.Fatal(err)
	}
	dHeading, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c-doc", Type: canvas.TypeCard, CardKind: canvas.CardDocument, DocID: noteDoc.ID,
		Target: &canvas.CardTarget{Mode: "heading", HeadingSlug: "findings"},
	})
	if err != nil || dHeading.Status != CardStatusOK || dHeading.Document == nil || !strings.Contains(dHeading.Document.Excerpt, "Coral bleaching") {
		t.Fatalf("doc heading preview = %+v, err=%v", dHeading, err)
	}
	dAmbig, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c-doc-ambig", Type: canvas.TypeCard, CardKind: canvas.CardDocument, DocID: noteDoc.ID,
		Target: &canvas.CardTarget{Mode: "heading", HeadingSlug: "duplicate"},
	})
	if err != nil || dAmbig.Status != CardStatusMissingTarget || dAmbig.Document == nil || len(dAmbig.Document.AmbiguousHeadings) != 2 {
		t.Fatalf("ambiguous heading preview = %+v, err=%v", dAmbig, err)
	}
	dGone, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c-doc-gone", Type: canvas.TypeCard, CardKind: canvas.CardDocument, DocID: noteDoc.ID,
		Target: &canvas.CardTarget{Mode: "heading", HeadingSlug: "removed-section"},
	})
	if err != nil || dGone.Status != CardStatusMissingTarget {
		t.Fatalf("removed heading preview = %+v, err=%v", dGone, err)
	}

	// Move & rename document -> card still resolves by docId!
	folder, err := w.CreateFolder(ctx, model.Folder{ProjectID: projectID, Name: "Archive"})
	if err != nil {
		t.Fatal(err)
	}
	noteDoc.Title = "Climate Note Renamed"
	noteDoc, err = w.UpdateDocument(ctx, noteDoc, noteDoc.Version)
	if err != nil {
		t.Fatal(err)
	}
	noteDoc, err = w.MoveDocument(ctx, model.DocumentMove{
		VersionedID: model.VersionedID{ID: noteDoc.ID, Version: noteDoc.Version}, ProjectID: projectID, FolderID: &folder.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	dMoved, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c-doc-moved", Type: canvas.TypeCard, CardKind: canvas.CardDocument, DocID: noteDoc.ID,
	})
	if err != nil || dMoved.Status != CardStatusOK || dMoved.Title != "Climate Note Renamed" {
		t.Fatalf("moved/renamed doc preview = %+v, err=%v", dMoved, err)
	}

	// 3. Spreadsheet source: B3:D6 with formula, error, RTL, and renamed tab -> missing_target.
	wbDoc, err := w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{ProjectID: projectID, Title: "Sites Sheet", SheetName: "Sites", RTL: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteRange(ctx, WriteRangeRequest{
		ID: wbDoc.ID, Version: wbDoc.Version, Sheet: "Sites", Range: "B3:D5",
		Values: [][]string{
			{"Island", "Count", "Double"},
			{"Addu", "12", "=C4*2"},
			{"Fuvahmulah", "0", "=1/C5"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	sPrev, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c-sheet", Type: canvas.TypeCard, CardKind: canvas.CardSpreadsheet, DocID: wbDoc.ID,
		Target: &canvas.CardTarget{SheetName: "Sites", RangeRef: "B3:D6"},
	})
	if err != nil || sPrev.Status != CardStatusOK || sPrev.Spreadsheet == nil {
		t.Fatalf("spreadsheet preview = %+v, err=%v", sPrev, err)
	}
	sp := sPrev.Spreadsheet
	if !slices.Equal(sp.ColLabels, []string{"B", "C", "D"}) || !slices.Equal(sp.RowLabels, []string{"3", "4", "5", "6"}) || !sp.RTL {
		t.Fatalf("spreadsheet labels/rtl = %+v", sp)
	}
	if sp.Cells[1][2].Display != "24" || !sp.Cells[1][2].IsFormula || sp.Cells[1][2].IsError {
		t.Fatalf("formula cell D4 = %+v", sp.Cells[1][2])
	}
	if !sp.Cells[2][2].IsError || !sp.Cells[2][2].IsFormula {
		t.Fatalf("error cell D5 = %+v", sp.Cells[2][2])
	}
	if !sp.Cells[3][0].IsEmpty {
		t.Fatalf("empty cell B6 = %+v", sp.Cells[3][0])
	}

	// Renamed sheet tab returns missing_target (never jumps to another tab!).
	wbLatest, _ := w.GetWorkbook(ctx, wbDoc.ID)
	if _, err := w.RenameSheet(ctx, SheetChange{ID: wbDoc.ID, Version: wbLatest.Version, Sheet: "Sites", Name: "Atolls"}); err != nil {
		t.Fatal(err)
	}
	sRenamed, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c-sheet-missing", Type: canvas.TypeCard, CardKind: canvas.CardSpreadsheet, DocID: wbDoc.ID,
		Target: &canvas.CardTarget{SheetName: "Sites", RangeRef: "B3:D6"},
	})
	if err != nil || sRenamed.Status != CardStatusMissingTarget {
		t.Fatalf("renamed sheet preview = %+v, err=%v", sRenamed, err)
	}

	// 4. Media source & security: valid asset, traversal blocked, symlink blocked.
	imgPath, err := w.ImportMediaBytes("reef.png", "aW1hZ2U=")
	if err != nil {
		t.Fatal(err)
	}
	mPrev, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c-media", Type: canvas.TypeCard, CardKind: canvas.CardMedia, Asset: imgPath,
	})
	if err != nil || mPrev.Status != CardStatusOK || mPrev.Media == nil || mPrev.Media.MediaKind != "image" || !strings.HasPrefix(mPrev.Media.MediaURL, "/edzet-media/") {
		t.Fatalf("media preview = %+v, err=%v", mPrev, err)
	}
	mTrav, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c-media-bad", Type: canvas.TypeCard, CardKind: canvas.CardMedia, Asset: "assets/../secret.png",
	})
	if err != nil || mTrav.Status != CardStatusUnavailable {
		t.Fatalf("traversal media preview = %+v, err=%v", mTrav, err)
	}
	if runtime.GOOS != "windows" {
		outside := filepath.Join(t.TempDir(), "outside.png")
		_ = os.WriteFile(outside, []byte("secret"), 0600)
		_ = os.Symlink(outside, filepath.Join(vaultDir, "assets", "escape.png"))
		mSym, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
			ID: "c-media-sym", Type: canvas.TypeCard, CardKind: canvas.CardMedia, Asset: "assets/escape.png",
		})
		if err != nil || mSym.Status == CardStatusOK {
			t.Fatalf("symlink media preview should be blocked, got %+v, err=%v", mSym, err)
		}
	}

	// 5. Inert URL card.
	uPrev, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c-url", Type: canvas.TypeCard, CardKind: canvas.CardURL, URL: "https://edzet.com/docs",
	})
	if err != nil || uPrev.Status != CardStatusOK || uPrev.URL == nil || uPrev.URL.Host != "edzet.com" {
		t.Fatalf("url preview = %+v, err=%v", uPrev, err)
	}

	// 6. Recursive canvas-in-canvas prevention & cross-vault isolation.
	otherBoard, err := w.CreateCanvas(ctx, projectID, nil, "Other Board")
	if err != nil {
		t.Fatal(err)
	}
	for _, targetID := range []string{board.ID, otherBoard.ID} {
		rec, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
			ID: "c-rec", Type: canvas.TypeCard, CardKind: canvas.CardDocument, DocID: targetID,
		})
		if err != nil || rec.Status != CardStatusUnavailable {
			t.Fatalf("recursive canvas preview (%s) = %+v, err=%v", targetID, rec, err)
		}
	}
	otherProj, err := w.store.CreateProject(ctx, model.Project{Name: "OtherVault"})
	if err != nil {
		t.Fatal(err)
	}
	otherDoc, err := w.store.CreateDocument(ctx, model.Document{
		ProjectID: otherProj.ID, Kind: model.DocumentNote, Title: "Private", Body: "Secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	iso, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c-iso", Type: canvas.TypeCard, CardKind: canvas.CardDocument, DocID: otherDoc.ID,
	})
	if err != nil || iso.Status != CardStatusUnavailable {
		t.Fatalf("cross-vault preview = %+v, err=%v", iso, err)
	}

	// 7. ListCardTargets for deck, doc, sheet, and rejection for canvas.
	if opts, err := w.ListCardTargets(ctx, deckDoc.ID); err != nil || len(opts.Slides) != 2 {
		t.Fatalf("ListCardTargets deck = %+v, %v", opts, err)
	}
	if opts, err := w.ListCardTargets(ctx, noteDoc.ID); err != nil || len(opts.Headings) != 4 {
		t.Fatalf("ListCardTargets doc = %+v, %v", opts, err)
	}
	if opts, err := w.ListCardTargets(ctx, wbDoc.ID); err != nil || len(opts.Sheets) != 1 || opts.Sheets[0].Name != "Atolls" {
		t.Fatalf("ListCardTargets sheet = %+v, %v", opts, err)
	}
	if _, err := w.ListCardTargets(ctx, otherBoard.ID); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("ListCardTargets canvas expected ErrValidation, got %v", err)
	}

	// 8. Backlinks & tags from canvas cards and notes.
	if _, err := w.ApplyCanvasOps(ctx, board.ID, board.Version, "links", []canvas.Op{
		{Op: canvas.OpAddObject, Object: &canvas.Object{ID: "card_link", Type: canvas.TypeCard, CardKind: canvas.CardDocument, DocID: noteDoc.ID, Width: 200, Height: 120}},
		{Op: canvas.OpAddObject, Object: &canvas.Object{ID: "note_tag", Type: canvas.TypeNote, Width: 200, Height: 120, Text: "See [[Atoll Deck]] #marine"}},
	}); err != nil {
		t.Fatal(err)
	}
	backlinks, err := w.Backlinks(noteDoc.ID)
	if err != nil || len(backlinks) != 1 || backlinks[0].SourceID != board.ID {
		t.Fatalf("canvas card backlinks = %+v, err=%v", backlinks, err)
	}
	deckBacklinks, err := w.Backlinks(deckDoc.ID)
	if err != nil || len(deckBacklinks) != 1 || deckBacklinks[0].SourceID != board.ID {
		t.Fatalf("canvas note wikilink backlinks = %+v, err=%v", deckBacklinks, err)
	}
	tags := w.TagCounts()
	if !slices.ContainsFunc(tags, func(tc model.TagCount) bool { return tc.Tag == "marine" }) {
		t.Fatalf("canvas note tag missing from TagCounts: %+v", tags)
	}

	// 9. JSON Canvas import/inspect/export via Workspace.
	jcRaw := `{"nodes":[{"id":"n1","type":"text","x":10,"y":20,"width":200,"height":100,"text":"Imported"},{"id":"f1","type":"file","x":250,"y":20,"width":200,"height":120,"file":"assets/reef.png"}],"edges":[{"id":"e1","fromNode":"n1","toNode":"f1"}]}`
	imp, err := w.ImportJSONCanvas(ctx, projectID, nil, "Imported Board", jcRaw)
	if err != nil || len(imp.Document.Scene.Objects) != 3 {
		t.Fatalf("ImportJSONCanvas = %+v, err=%v", imp, err)
	}
	// Add a stroke to make export lossy.
	if _, err := w.ApplyCanvasOps(ctx, imp.Document.ID, imp.Document.Version, "ink", []canvas.Op{
		{Op: canvas.OpAddStroke, Object: &canvas.Object{ID: "s1", Type: canvas.TypeStroke, X: 0, Y: 0, Points: [][]float64{{0, 0, 0.5}, {10, 10, 0.5}}}},
	}); err != nil {
		t.Fatal(err)
	}
	inspect, err := w.InspectJSONCanvasExport(ctx, imp.Document.ID)
	if err != nil || !inspect.Lossy || inspect.DroppedCount != 1 {
		t.Fatalf("InspectJSONCanvasExport = %+v, err=%v", inspect, err)
	}
	if _, err := w.ExportJSONCanvas(ctx, imp.Document.ID, false); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("ExportJSONCanvas(acceptLossy=false) expected ErrValidation, got %v", err)
	}
	exported, err := w.ExportJSONCanvas(ctx, imp.Document.ID, true)
	if err != nil || !strings.Contains(exported, `"assets/reef.png"`) {
		t.Fatalf("ExportJSONCanvas(acceptLossy=true) = %q, err=%v", exported, err)
	}
	// Verify native scene still has its stroke untouched.
	afterExport, err := w.GetCanvas(ctx, imp.Document.ID)
	if err != nil || len(afterExport.Scene.Objects) != 4 {
		t.Fatalf("ExportJSONCanvas altered native scene: %+v", afterExport)
	}
}

func TestCanvasParitySlidesChartsBrowserAndListCanvases(t *testing.T) {
	t.Parallel()
	w, _, projectID, _ := canvasTestWorkspace(t)
	ctx := t.Context()

	board, err := w.CreateCanvas(ctx, projectID, nil, "Parity Board")
	if err != nil {
		t.Fatal(err)
	}

	// 1. Presentation missing slide still returns Slides list so UI can recover inline.
	deck := presentations.Deck{
		Settings: presentations.DefaultSettings(presentations.Size16x9),
		Slides: []presentations.Slide{
			{ID: "s1", Layout: presentations.LayoutTitle, Elements: []presentations.Element{{ID: "e1", Type: presentations.ElementText, Placeholder: "title", Text: "Intro"}}},
			{ID: "s2", Layout: presentations.LayoutTitleContent, Elements: []presentations.Element{{ID: "e2", Type: presentations.ElementText, Placeholder: "title", Text: "Metrics"}}},
		},
	}
	deckDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentPresentation,
		Title:     "Q4 Review",
		Body:      presentations.Serialize(deck),
	})
	if err != nil {
		t.Fatal(err)
	}
	missingSlide, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "p_miss", Type: canvas.TypeCard, CardKind: canvas.CardPresentation, DocID: deckDoc.ID,
		Target: &canvas.CardTarget{Mode: "slide", SlideID: "deleted-slide"},
	})
	if err != nil || missingSlide.Status != CardStatusMissingTarget || missingSlide.Presentation == nil || len(missingSlide.Presentation.Slides) != 2 {
		t.Fatalf("expected missing_target with 2 slide options, got %+v, err=%v", missingSlide, err)
	}

	// 2. Spreadsheet live chart preview + sheet rename fallback + ListCharts + ListCardTargets.
	wb := spreadsheets.NewWorkbook("Sales", false)
	wb.Sheets[0].Cells = map[string]string{
		"A1": "Quarter", "B1": "Revenue", "C1": "Profit",
		"A2": "Q1", "B2": "100", "C2": "=B2*0.25",
		"A3": "Q2", "B3": "160", "C3": "=B3*0.25",
	}
	wb.Sheets[0].Charts = []spreadsheets.Chart{
		{ID: "ch_rev", Type: "bar", Range: "A1:C3", Title: "Quarterly Growth"},
	}
	storedWB, err := spreadsheets.StoredValidated(wb)
	if err != nil {
		t.Fatal(err)
	}
	wbDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentSpreadsheet,
		Title:     "Finance",
		Body:      storedWB,
	})
	if err != nil {
		t.Fatal(err)
	}
	chartPrev, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c_chart", Type: canvas.TypeCard, CardKind: canvas.CardSpreadsheet, DocID: wbDoc.ID,
		Target: &canvas.CardTarget{Mode: "chart", SheetName: "OldRenamedSheet", ChartID: "ch_rev"},
	})
	if err != nil || chartPrev.Status != CardStatusOK || chartPrev.Spreadsheet == nil || chartPrev.Spreadsheet.Chart == nil {
		t.Fatalf("chart preview failed: %+v, err=%v", chartPrev, err)
	}
	if len(chartPrev.Spreadsheet.Chart.Labels) != 2 || len(chartPrev.Spreadsheet.Chart.Series) != 2 || chartPrev.Spreadsheet.Chart.Series[1].Values[1] == nil || *chartPrev.Spreadsheet.Chart.Series[1].Values[1] != 40 {
		t.Fatalf("unexpected evaluated chart data: %+v", chartPrev.Spreadsheet.Chart)
	}
	missingChart, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c_chart_gone", Type: canvas.TypeCard, CardKind: canvas.CardSpreadsheet, DocID: wbDoc.ID,
		Target: &canvas.CardTarget{Mode: "chart", ChartID: "gone"},
	})
	if err != nil || missingChart.Status != CardStatusMissingTarget || missingChart.Spreadsheet == nil || len(missingChart.Spreadsheet.Charts) != 1 {
		t.Fatalf("expected missing_target with chart options, got %+v, err=%v", missingChart, err)
	}
	if opts, err := w.ListCardTargets(ctx, wbDoc.ID); err != nil || len(opts.Charts) != 1 || opts.Charts[0].ID != "ch_rev" {
		t.Fatalf("ListCardTargets charts = %+v, err=%v", opts, err)
	}
	if list, err := w.ListCharts(ctx, ChartListRequest{ChartTarget: ChartTarget{ID: wbDoc.ID}, AllSheets: true}); err != nil || len(list.Charts) != 1 || list.Charts[0].ID != "ch_rev" || len(list.WorkbookCharts) != 1 || list.WorkbookCharts[0].SheetName != "Sales" {
		t.Fatalf("ListCharts = %+v, err=%v", list, err)
	}

	// 3. Browser trail card preview & ListCardTargets.
	browserBody := "<!-- edzet:browser {\"active_node\":\"n1\",\"zoom\":1,\"appearance\":\"system\",\"viewport\":\"responsive\"} -->\n## Trail\n\n- [n1] [Edzet Docs](https://edzet.com/docs) *(active)*\n"
	browserDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentBrowser,
		Title:     "Research Trail",
		Body:      browserBody,
	})
	if err != nil {
		t.Fatal(err)
	}
	bPrev, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c_web", Type: canvas.TypeCard, CardKind: canvas.CardBrowser, DocID: browserDoc.ID,
		Target: &canvas.CardTarget{BrowserDocID: browserDoc.ID, TrailNodeID: "n1"},
	})
	if err != nil || bPrev.Status != CardStatusOK || bPrev.Browser == nil || bPrev.Browser.Host != "edzet.com" {
		t.Fatalf("browser card preview = %+v, err=%v", bPrev, err)
	}
	if opts, err := w.ListCardTargets(ctx, browserDoc.ID); err != nil || len(opts.TrailNodes) != 1 || opts.TrailNodes[0].ID != "n1" {
		t.Fatalf("ListCardTargets browser = %+v, err=%v", opts, err)
	}

	// 4. ListCanvases
	canvases, err := w.ListCanvases(ctx, projectID)
	if err != nil || len(canvases) != 1 || canvases[0].ID != board.ID {
		t.Fatalf("ListCanvases = %+v, err=%v", canvases, err)
	}
}

func TestCanvasResolveCardPreviewCardKindAliases(t *testing.T) {
	t.Parallel()
	w, _, projectID, _ := canvasTestWorkspace(t)
	ctx := t.Context()

	board, err := w.CreateCanvas(ctx, projectID, nil, "Alias Resolution Board")
	if err != nil {
		t.Fatal(err)
	}

	wbDoc, err := w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{ProjectID: projectID, Title: "Nikkah Budget", SheetName: "Budget"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteRange(ctx, WriteRangeRequest{
		ID: wbDoc.ID, Version: wbDoc.Version, Sheet: "Budget", Range: "A1:B2",
		Values: [][]string{
			{"Item", "Cost"},
			{"Venue", "25000"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	noteDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID, Kind: model.DocumentNote, Title: "Nikkah Plan",
		Body: "# Schedule\nCeremony at 4 PM.\n",
	})
	if err != nil {
		t.Fatal(err)
	}

	deck := presentations.Deck{
		Settings: presentations.DefaultSettings(presentations.Size16x9),
		Slides: []presentations.Slide{
			{ID: "s1", Layout: presentations.LayoutTitle, Elements: []presentations.Element{{ID: "t1", Type: presentations.ElementText, Placeholder: "title", Text: "Overview"}}},
		},
	}
	deckDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID, Kind: model.DocumentPresentation, Title: "Event Deck",
		Body: presentations.Serialize(deck),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Spreadsheet aliases ("sheet", "sheets", "workbook", uppercase "Sheet") all resolve cleanly as live spreadsheet cards.
	for _, alias := range []string{"sheet", "sheets", "workbook", "Sheet"} {
		prev, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
			ID: "c_" + alias, Type: canvas.TypeCard, CardKind: alias, DocID: wbDoc.ID,
			Target: &canvas.CardTarget{SheetName: "Budget", RangeRef: "A1:B2"},
		})
		if err != nil {
			t.Fatalf("ResolveCardPreview(%q) error: %v", alias, err)
		}
		if prev.Status != CardStatusOK || prev.CardKind != canvas.CardSpreadsheet || prev.Spreadsheet == nil {
			t.Fatalf("ResolveCardPreview(%q) = %+v, want live spreadsheet preview", alias, prev)
		}
		if strings.Contains(prev.Message, "unsupported card kind") {
			t.Fatalf("ResolveCardPreview(%q) returned unsupported card kind warning: %q", alias, prev.Message)
		}
		if len(prev.Spreadsheet.Cells) < 2 || prev.Spreadsheet.Cells[1][1].Display != "25000" {
			t.Fatalf("ResolveCardPreview(%q) cells = %+v", alias, prev.Spreadsheet.Cells)
		}
	}

	// Document & presentation aliases resolve cleanly too.
	for _, alias := range []string{"doc", "docs", "note"} {
		prev, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
			ID: "c_" + alias, Type: canvas.TypeCard, CardKind: alias, DocID: noteDoc.ID,
		})
		if err != nil || prev.Status != CardStatusOK || prev.CardKind != canvas.CardDocument || prev.Document == nil {
			t.Fatalf("ResolveCardPreview(%q) = %+v, err=%v", alias, prev, err)
		}
	}
	for _, alias := range []string{"slide", "slides", "deck"} {
		prev, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
			ID: "c_" + alias, Type: canvas.TypeCard, CardKind: alias, DocID: deckDoc.ID,
		})
		if err != nil || prev.Status != CardStatusOK || prev.CardKind != canvas.CardPresentation || prev.Presentation == nil {
			t.Fatalf("ResolveCardPreview(%q) = %+v, err=%v", alias, prev, err)
		}
	}

	// Unknown card kind still reports unavailable with unsupported card kind.
	bad, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c_bad", Type: canvas.TypeCard, CardKind: "nonexistent_kind", DocID: wbDoc.ID,
	})
	if err != nil || bad.Status != CardStatusUnavailable || !strings.Contains(bad.Message, "unsupported card kind") {
		t.Fatalf("ResolveCardPreview(nonexistent_kind) = %+v, err=%v", bad, err)
	}
}

func TestCanvasResolveCardPreviewChartKindAliases(t *testing.T) {
	t.Parallel()
	w, _, projectID, _ := canvasTestWorkspace(t)
	ctx := t.Context()

	board, err := w.CreateCanvas(ctx, projectID, nil, "Commute vs Scoopy — decision board")
	if err != nil {
		t.Fatal(err)
	}

	// Workbook with two charts so we can test auto-select first chart, title matching, and explicit chartId.
	wb := spreadsheets.NewWorkbook("Projection", false)
	wb.Sheets[0].Cells = map[string]string{
		"A1": "Month", "B1": "Commute", "C1": "Scoopy",
		"A2": "M1", "B2": "1500", "C2": "24000",
		"A3": "M12", "B3": "18000", "C3": "28500",
		"A4": "M36", "B4": "54000", "C4": "37000",
	}
	wb.Sheets[0].Charts = []spreadsheets.Chart{
		{ID: "ch_monthly", Type: "bar", Range: "A1:C4", Title: "Monthly Breakdown"},
		{ID: "ch_36mo", Type: "line", Range: "A1:C4", Title: "36 months of spending"},
	}
	storedWB, err := spreadsheets.StoredValidated(wb)
	if err != nil {
		t.Fatal(err)
	}
	wbWithCharts, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentSpreadsheet,
		Title:     "Commute vs Scoopy",
		Body:      storedWB,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Workbook with zero charts to verify graceful table fallback.
	wbEmptyCharts, err := w.CreateSpreadsheet(ctx, CreateSpreadsheetRequest{
		ProjectID: projectID,
		Title:     "Raw Assumptions",
		SheetName: "Inputs",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteRange(ctx, WriteRangeRequest{
		ID: wbEmptyCharts.ID, Version: wbEmptyCharts.Version, Sheet: "Inputs", Range: "A1:B2",
		Values: [][]string{
			{"Metric", "Value"},
			{"Fuel/mo", "350"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Chart cardKind aliases without chartId auto-select the first chart when title doesn't match.
	for _, alias := range []string{"chart", "charts", "graph", "plot", "spreadsheet_chart", "sheet_chart", "Chart"} {
		prev, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
			ID: "c_" + alias, Type: canvas.TypeCard, CardKind: alias, DocID: wbWithCharts.ID,
			Title: "Overview Chart",
		})
		if err != nil {
			t.Fatalf("ResolveCardPreview(%q) error: %v", alias, err)
		}
		if prev.Status != CardStatusOK || prev.CardKind != canvas.CardSpreadsheet || prev.Spreadsheet == nil || prev.Spreadsheet.Chart == nil {
			t.Fatalf("ResolveCardPreview(%q) = %+v, want live chart preview", alias, prev)
		}
		if strings.Contains(prev.Message, "unsupported card kind") {
			t.Fatalf("ResolveCardPreview(%q) returned unsupported card kind warning: %q", alias, prev.Message)
		}
		if prev.Spreadsheet.Chart.ChartID != "ch_monthly" {
			t.Fatalf("ResolveCardPreview(%q) auto-selected chart = %q, want ch_monthly", alias, prev.Spreadsheet.Chart.ChartID)
		}
	}

	// 2. When card title matches a chart title (as in "36 months of spending"), select that chart.
	byTitle, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c_title_match", Type: canvas.TypeCard, CardKind: "chart", DocID: wbWithCharts.ID,
		Title: "36 months of spending",
	})
	if err != nil || byTitle.Status != CardStatusOK || byTitle.Spreadsheet == nil || byTitle.Spreadsheet.Chart == nil {
		t.Fatalf("ResolveCardPreview(title match) = %+v, err=%v", byTitle, err)
	}
	if byTitle.Spreadsheet.Chart.ChartID != "ch_36mo" || byTitle.Spreadsheet.Chart.Type != "line" {
		t.Fatalf("ResolveCardPreview(title match) chart = %+v, want ch_36mo line chart", byTitle.Spreadsheet.Chart)
	}
	if len(byTitle.Spreadsheet.Chart.Labels) != 3 || len(byTitle.Spreadsheet.Chart.Series) != 2 || byTitle.Spreadsheet.Chart.Series[1].Values[2] == nil || *byTitle.Spreadsheet.Chart.Series[1].Values[2] != 37000 {
		t.Fatalf("unexpected evaluated chart data: %+v", byTitle.Spreadsheet.Chart)
	}

	// 3. Explicit chartId on a "chart" alias card selects that exact chart.
	explicit, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c_explicit", Type: canvas.TypeCard, CardKind: "chart", DocID: wbWithCharts.ID,
		Title:  "Custom Card Title",
		Target: &canvas.CardTarget{ChartID: "ch_36mo"},
	})
	if err != nil || explicit.Status != CardStatusOK || explicit.Spreadsheet == nil || explicit.Spreadsheet.Chart == nil || explicit.Spreadsheet.Chart.ChartID != "ch_36mo" {
		t.Fatalf("ResolveCardPreview(explicit chartId) = %+v, err=%v", explicit, err)
	}

	// 4. Spreadsheet with zero charts falls back gracefully to table preview instead of failing.
	fallback, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c_zero_charts", Type: canvas.TypeCard, CardKind: "chart", DocID: wbEmptyCharts.ID,
		Title: "No Charts Yet",
	})
	if err != nil {
		t.Fatalf("ResolveCardPreview(zero charts) error: %v", err)
	}
	if fallback.Status != CardStatusOK || fallback.CardKind != canvas.CardSpreadsheet || fallback.Spreadsheet == nil {
		t.Fatalf("ResolveCardPreview(zero charts) = %+v, want graceful spreadsheet table preview", fallback)
	}
	if fallback.Spreadsheet.Chart != nil {
		t.Fatalf("ResolveCardPreview(zero charts) unexpectedly returned Chart = %+v", fallback.Spreadsheet.Chart)
	}
	if len(fallback.Spreadsheet.Cells) < 2 || fallback.Spreadsheet.Cells[1][1].Display != "350" {
		t.Fatalf("ResolveCardPreview(zero charts) cells = %+v", fallback.Spreadsheet.Cells)
	}
	if strings.Contains(fallback.Message, "unsupported card kind") {
		t.Fatalf("ResolveCardPreview(zero charts) returned unsupported card kind warning: %q", fallback.Message)
	}

	// 5. Explicit deleted chartId still reports missing_target.
	deletedChart, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c_deleted_chart", Type: canvas.TypeCard, CardKind: "chart", DocID: wbWithCharts.ID,
		Target: &canvas.CardTarget{ChartID: "ch_removed"},
	})
	if err != nil || deletedChart.Status != CardStatusMissingTarget {
		t.Fatalf("ResolveCardPreview(deleted chartId) = %+v, err=%v", deletedChart, err)
	}
}

func TestCanvasResolveCardPreviewChartTypesAndNullableValues(t *testing.T) {
	t.Parallel()
	w, _, projectID, _ := canvasTestWorkspace(t)
	ctx := t.Context()

	board, err := w.CreateCanvas(ctx, projectID, nil, "Chart Fidelity Board")
	if err != nil {
		t.Fatal(err)
	}

	wb := spreadsheets.NewWorkbook("Metrics", false)
	wb.Sheets[0].Cells = map[string]string{
		"A1": "Month", "B1": "Revenue", "C1": "Margin",
		"A2": "Jan", "B2": "100", "C2": "0",
		"A3": "Feb", "C3": "=1/0",
		"A4": "Mar", "B4": "not-a-number", "C4": "25.5",
		"D1": "X", "E1": "Y",
		"D2": "1.5", "E2": "10",
		"D3": "2.5", "E3": "",
		"D4": "3.5", "E4": "30",
	}
	wb.Sheets[0].Charts = []spreadsheets.Chart{
		{ID: "ch_area", Type: "area", Range: "A1:C4", Title: "Area Trend"},
		{ID: "ch_scatter", Type: "scatter", Range: "D1:E4", Title: "XY Scatter"},
		{ID: "ch_doughnut", Type: "doughnut", Range: "A1:B4", Title: "Share Ring"},
		{ID: "ch_horizontal", Type: "horizontal", Range: "A1:C4", Title: "Horizontal Bars"},
		{ID: "ch_stacked", Type: "stacked_bar", Range: "A1:C4", Title: "Stacked Bars"},
	}
	storedWB, err := spreadsheets.Stored(wb)
	if err != nil {
		t.Fatal(err)
	}
	wbDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentSpreadsheet,
		Title:     "Metrics WB",
		Body:      storedWB,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Area chart preserves type "area" and represents blanks, errors, and text
	//    as JSON null (nil *float64) while preserving explicit zero (0).
	areaPrev, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c_area", Type: canvas.TypeCard, CardKind: canvas.CardSpreadsheet, DocID: wbDoc.ID,
		Target: &canvas.CardTarget{Mode: "chart", ChartID: "ch_area"},
	})
	if err != nil || areaPrev.Status != CardStatusOK || areaPrev.Spreadsheet == nil || areaPrev.Spreadsheet.Chart == nil {
		t.Fatalf("area chart preview = %+v, err=%v", areaPrev, err)
	}
	ch := areaPrev.Spreadsheet.Chart
	if ch.Type != "area" {
		t.Fatalf("area chart type = %q, want %q", ch.Type, "area")
	}
	if len(ch.Series) != 2 || len(ch.Series[0].Values) != 3 || len(ch.Series[1].Values) != 3 {
		t.Fatalf("unexpected area series shape: %+v", ch.Series)
	}
	// Revenue: [100, null (blank), null (text)]
	if ch.Series[0].Values[0] == nil || *ch.Series[0].Values[0] != 100 {
		t.Fatalf("Revenue[0] = %v, want 100", ch.Series[0].Values[0])
	}
	if ch.Series[0].Values[1] != nil {
		t.Fatalf("Revenue[1] (blank) = %v, want nil", *ch.Series[0].Values[1])
	}
	if ch.Series[0].Values[2] != nil {
		t.Fatalf("Revenue[2] (text) = %v, want nil", *ch.Series[0].Values[2])
	}
	// Margin: [0 (explicit zero), null (#DIV/0! error), 25.5]
	if ch.Series[1].Values[0] == nil || *ch.Series[1].Values[0] != 0 {
		t.Fatalf("Margin[0] (explicit 0) = %v, want 0", ch.Series[1].Values[0])
	}
	if ch.Series[1].Values[1] != nil {
		t.Fatalf("Margin[1] (formula error) = %v, want nil", *ch.Series[1].Values[1])
	}
	if ch.Series[1].Values[2] == nil || *ch.Series[1].Values[2] != 25.5 {
		t.Fatalf("Margin[2] = %v, want 25.5", ch.Series[1].Values[2])
	}

	// Verify JSON serialization emits literal nulls for missing/error cells and 0 for zero.
	encoded, err := json.Marshal(ch)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `[100,null,null]`) || !strings.Contains(string(encoded), `[0,null,25.5]`) {
		t.Fatalf("chart JSON did not preserve nulls and zero faithfully: %s", encoded)
	}

	// 2. Scatter chart preserves type "scatter" and emits both X and Y series.
	scatterPrev, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c_scatter", Type: canvas.TypeCard, CardKind: canvas.CardSpreadsheet, DocID: wbDoc.ID,
		Target: &canvas.CardTarget{Mode: "chart", ChartID: "ch_scatter"},
	})
	if err != nil || scatterPrev.Status != CardStatusOK || scatterPrev.Spreadsheet == nil || scatterPrev.Spreadsheet.Chart == nil {
		t.Fatalf("scatter chart preview = %+v, err=%v", scatterPrev, err)
	}
	sch := scatterPrev.Spreadsheet.Chart
	if sch.Type != "scatter" {
		t.Fatalf("scatter chart type = %q, want %q", sch.Type, "scatter")
	}
	if len(sch.Series) != 2 || sch.Series[0].Name != "X" || sch.Series[1].Name != "Y" {
		t.Fatalf("scatter series = %+v, want X and Y series", sch.Series)
	}
	if sch.Series[0].Values[0] == nil || *sch.Series[0].Values[0] != 1.5 || sch.Series[1].Values[1] != nil {
		t.Fatalf("scatter values = %+v", sch.Series)
	}

	// 3. Other chart types (doughnut, horizontal, stacked_bar) are preserved verbatim.
	for _, tc := range []struct {
		id       string
		wantType string
	}{
		{"ch_doughnut", "doughnut"},
		{"ch_horizontal", "horizontal"},
		{"ch_stacked", "stacked_bar"},
	} {
		prev, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
			ID: "c_" + tc.id, Type: canvas.TypeCard, CardKind: canvas.CardSpreadsheet, DocID: wbDoc.ID,
			Target: &canvas.CardTarget{Mode: "chart", ChartID: tc.id},
		})
		if err != nil || prev.Status != CardStatusOK || prev.Spreadsheet == nil || prev.Spreadsheet.Chart == nil {
			t.Fatalf("ResolveCardPreview(%s) = %+v, err=%v", tc.id, prev, err)
		}
		if prev.Spreadsheet.Chart.Type != tc.wantType {
			t.Fatalf("ResolveCardPreview(%s) type = %q, want %q", tc.id, prev.Spreadsheet.Chart.Type, tc.wantType)
		}
	}
}

func TestWorkspaceFlushCanvasSavedImmediateAndErrorRecovery(t *testing.T) {
	t.Parallel()
	w, _, projectID, vaultDir := canvasTestWorkspace(t)
	ctx := t.Context()
	t.Cleanup(func() { _ = w.CloseCanvasSync(ctx) })

	// Use a very long debounce so nothing flushes automatically during the test.
	w.canvasSync.setTimings(30*time.Second, 60*time.Second)

	board, err := w.CreateCanvas(ctx, projectID, nil, "Direct Flush Board")
	if err != nil {
		t.Fatalf("CreateCanvas: %v", err)
	}

	// 1. FlushCanvasSaved flushes dirty in-memory edits immediately without waiting for debounce.
	sc1 := board.Scene.Clone()
	sc1.Objects = []canvas.Object{
		{ID: "n1", Type: canvas.TypeNote, X: 120, Y: 60, Width: 200, Height: 100, Text: "Flushed synchronously"},
	}
	saved1, err := w.SaveCanvas(ctx, board.ID, board.Version, sc1)
	if err != nil {
		t.Fatalf("SaveCanvas 1: %v", err)
	}
	if w.canvasSync.flushCount.Load() != 0 {
		t.Fatalf("expected 0 background flushes before FlushCanvasSaved, got %d", w.canvasSync.flushCount.Load())
	}
	flushed1, err := w.FlushCanvasSaved(ctx, board.ID)
	if err != nil {
		t.Fatalf("FlushCanvasSaved immediate: %v", err)
	}
	if flushed1.ID != board.ID || flushed1.Version != saved1.Version || flushed1.UpdatedAt != saved1.UpdatedAt || flushed1.FlushError != "" {
		t.Fatalf("FlushCanvasSaved = %+v, want id=%s version=%d updatedAt=%s", flushed1, board.ID, saved1.Version, saved1.UpdatedAt)
	}
	if w.canvasSync.flushCount.Load() != 1 || w.canvasSync.hasDirty() {
		t.Fatalf("expected 1 flush and clean state, got flushes=%d dirty=%v", w.canvasSync.flushCount.Load(), w.canvasSync.hasDirty())
	}
	diskPath := filepath.Join(vaultDir, "Direct Flush Board.edzet")
	rawDisk, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatalf("read disk canvas: %v", err)
	}
	if parsed := canvas.ParseBody(string(rawDisk)); parsed.Corrupt || len(parsed.Scene.Objects) != 1 || parsed.Scene.Objects[0].Text != "Flushed synchronously" {
		t.Fatalf("disk body mismatch after FlushCanvasSaved: %+v", parsed)
	}

	// 2. Clean canvas FlushCanvasSaved succeeds cleanly without unnecessary disk writes.
	flushedClean, err := w.FlushCanvasSaved(ctx, board.ID)
	if err != nil || flushedClean.Version != saved1.Version || flushedClean.FlushError != "" {
		t.Fatalf("clean FlushCanvasSaved = %+v, err=%v", flushedClean, err)
	}
	if w.canvasSync.flushCount.Load() != 1 {
		t.Fatalf("expected clean FlushCanvasSaved to skip redundant disk write, got flushes=%d", w.canvasSync.flushCount.Load())
	}

	// 3. Flush error surfacing when the vault root is temporarily unavailable and clean recovery once restored.
	// Using os.Rename instead of os.Chmod works identically on POSIX and Windows.
	offlineVaultDir := filepath.Join(t.TempDir(), "vault-offline")
	if err := os.Rename(vaultDir, offlineVaultDir); err != nil {
		t.Fatalf("move vaultDir offline: %v", err)
	}
	t.Cleanup(func() { _ = os.Rename(offlineVaultDir, vaultDir) })

	sc2 := sc1.Clone()
	sc2.Objects[0].Text = "Recovered after retry"
	saved2, err := w.SaveCanvas(ctx, board.ID, saved1.Version, sc2)
	if err != nil {
		t.Fatalf("SaveCanvas 2: %v", err)
	}
	if _, err := w.FlushCanvasSaved(ctx, board.ID); err == nil {
		t.Fatal("expected FlushCanvasSaved to surface exact persistence error when vault is unavailable")
	}
	if w.CanvasFlushError(board.ID) == nil {
		t.Fatal("expected CanvasFlushError to remain set after failed flush")
	}
	liveErr, err := w.GetCanvas(ctx, board.ID)
	if err != nil || liveErr.FlushError == "" {
		t.Fatalf("expected GetCanvas to expose FlushError after failed flush, got %+v, err=%v", liveErr, err)
	}

	if err := os.Rename(offlineVaultDir, vaultDir); err != nil {
		t.Fatalf("restore vaultDir: %v", err)
	}
	flushed2, err := w.FlushCanvasSaved(ctx, board.ID)
	if err != nil {
		t.Fatalf("FlushCanvasSaved recovery: %v", err)
	}
	if flushed2.Version != saved2.Version || flushed2.FlushError != "" {
		t.Fatalf("recovered FlushCanvasSaved = %+v, want version=%d clean FlushError", flushed2, saved2.Version)
	}
	if err := w.CanvasFlushError(board.ID); err != nil {
		t.Fatalf("expected CanvasFlushError to clear after recovery, got %v", err)
	}
	rawDisk2, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatalf("read recovered disk canvas: %v", err)
	}
	if parsed2 := canvas.ParseBody(string(rawDisk2)); parsed2.Corrupt || len(parsed2.Scene.Objects) != 1 || parsed2.Scene.Objects[0].Text != "Recovered after retry" {
		t.Fatalf("recovered disk body mismatch: %+v", parsed2)
	}

	// 4. Validation errors for empty ID, non-canvas document, and unknown ID.
	if _, err := w.FlushCanvasSaved(ctx, ""); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("empty ID FlushCanvasSaved error = %v, want ErrValidation", err)
	}
	noteDoc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentNote,
		Title:     "Plain Note",
		Body:      "not a canvas",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.FlushCanvasSaved(ctx, noteDoc.ID); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("non-canvas FlushCanvasSaved error = %v, want ErrValidation", err)
	}
	if _, err := w.FlushCanvasSaved(ctx, "missing-canvas-id"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing ID FlushCanvasSaved error = %v, want ErrNotFound", err)
	}
}
