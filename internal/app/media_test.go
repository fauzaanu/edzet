package app

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"edzet/internal/canvas"
	"edzet/internal/convert"
	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/store"
	"edzet/internal/vault"
)

func mediaWorkspace(t testing.TB) (*Workspace, string) {
	t.Helper()
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	w := NewWorkspace(db, nil)
	opened, err := w.OpenFolder(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return w, opened.Workspace.ID
}

// naiveMediaUsers is the reference the indexed lookup must agree with: every
// document, in sidebar order, whose body contains a spelling of the path.
func naiveMediaUsers(t *testing.T, w *Workspace, project, path string) []string {
	t.Helper()
	ctx := t.Context()
	documents, err := w.ListDocuments(ctx, project, nil)
	if err != nil {
		t.Fatal(err)
	}
	folders, err := w.ListFolders(ctx, project, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		inside, err := w.ListDocuments(ctx, project, &folder.ID)
		if err != nil {
			t.Fatal(err)
		}
		documents = append(documents, inside...)
	}
	users := []string{}
	for _, document := range documents {
		if slices.ContainsFunc(vault.MediaReferences(path), func(form string) bool { return strings.Contains(document.Body, form) }) {
			users = append(users, document.ID)
		}
	}
	return users
}

func TestMediaReferencesMatchAFullScan(t *testing.T) {
	t.Parallel()
	w, project := mediaWorkspace(t)
	ctx := t.Context()
	media := map[string]string{}
	for _, name := range []string{"Cover Art.png", "a.jpg", "a.jpg.png", "photo (1).png", "ފޮޓޯ.png", "loose.wav", "twice.png", "legacy.png", "deleted-only.png", "other-project.png"} {
		path, err := w.ImportMediaBytes(name, "aW1hZ2U=")
		if err != nil {
			t.Fatal(err)
		}
		media[name] = path
	}
	folder, err := w.CreateFolder(ctx, model.Folder{ProjectID: project, Name: "Essays"})
	if err != nil {
		t.Fatal(err)
	}
	create := func(folderID *string, title, body string) model.Document {
		t.Helper()
		document, err := w.CreateDocument(ctx, model.Document{ProjectID: project, FolderID: folderID, Kind: model.DocumentNote, Title: title, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		return document
	}
	parens := strings.NewReplacer("%28", "(", "%29", ")").Replace(vault.MediaURL(media["photo (1).png"]))
	create(nil, "Encoded", "![Cover]("+vault.MediaURL(media["Cover Art.png"])+") and ![ފޮޓޯ]("+vault.MediaURL(media["ފޮޓޯ.png"])+")")
	create(nil, "Raw path", "See "+media["Cover Art.png"]+" and "+media["ފޮޓޯ.png"])
	create(&folder.ID, "Parens", "![]("+parens+") ![]("+vault.MediaURL(media["photo (1).png"])+")")
	create(&folder.ID, "Prefix", "![]("+media["a.jpg.png"]+")")
	create(nil, "Twice", "![]("+media["twice.png"]+")\n\n![]("+media["twice.png"]+") assets/ assets/missing.png assets")
	// Earlier and current media routes both end in the assets path.
	create(nil, "Earlier route", "<img src=\"/fusedocs-media/"+media["legacy.png"]+"\"> ![](/edzet-media/"+vault.MediaURL(media["legacy.png"])+")")
	create(&folder.ID, "No media", "Plain writing with no reference. ދިވެހި")
	gone := create(nil, "Deleted", "![]("+media["deleted-only.png"]+") ![]("+media["Cover Art.png"]+")")
	if _, err := w.DeleteDocument(ctx, gone.ID, gone.Version); err != nil {
		t.Fatal(err)
	}
	other, err := w.store.CreateProject(ctx, model.Project{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.CreateDocument(ctx, model.Document{ProjectID: other.ID, Kind: model.DocumentNote, Title: "Elsewhere",
		Body: "![](" + media["other-project.png"] + ")"}); err != nil {
		t.Fatal(err)
	}

	items, err := w.ListMedia(ctx)
	if err != nil || len(items) != len(media) {
		t.Fatalf("media = %d items, %v", len(items), err)
	}
	wantUsers := map[string]int{"Cover Art.png": 2, "a.jpg": 1, "a.jpg.png": 1, "photo (1).png": 1, "ފޮޓޯ.png": 2, "loose.wav": 0,
		"twice.png": 1, "legacy.png": 1, "deleted-only.png": 0, "other-project.png": 0}
	for _, item := range items {
		want := naiveMediaUsers(t, w, project, item.Path)
		if item.DocumentIDs == nil || !slices.Equal(item.DocumentIDs, want) || item.Orphan != (len(want) == 0) {
			t.Errorf("%s: users = %v orphan = %v, want %v", item.Path, item.DocumentIDs, item.Orphan, want)
		}
		if len(item.DocumentIDs) != wantUsers[item.Name] {
			t.Errorf("%s: %d users, want %d", item.Name, len(item.DocumentIDs), wantUsers[item.Name])
		}
	}

	// DeleteMedia refuses a referenced file with the same count, and deletes
	// an orphan, a file referenced only by a deleted document, and by force.
	for name, users := range wantUsers {
		err := w.DeleteMedia(ctx, media[name], false)
		if users == 0 {
			if err != nil {
				t.Errorf("orphan %s was not deleted: %v", name, err)
			}
			continue
		}
		if !errors.Is(err, model.ErrConflict) || !strings.Contains(err.Error(), fmt.Sprintf("is used by %d document(s)", users)) {
			t.Errorf("%s: delete = %v, want a conflict naming %d document(s)", name, err, users)
		}
	}
	if err := w.DeleteMedia(ctx, media["Cover Art.png"], true); err != nil {
		t.Fatal(err)
	}
	left, err := w.ListMedia(ctx)
	if err != nil || len(left) != 6 {
		t.Fatalf("media after deletes = %d, %v", len(left), err)
	}
}

func BenchmarkListMedia(b *testing.B) {
	w, project := mediaWorkspace(b)
	ctx := b.Context()
	paths := make([]string, 200)
	for i := range paths {
		path, err := w.ImportMediaBytes(fmt.Sprintf("image %03d.png", i), "aW1hZ2U=")
		if err != nil {
			b.Fatal(err)
		}
		paths[i] = path
	}
	folders := make([]*string, 5)
	for i := range 4 {
		folder, err := w.CreateFolder(ctx, model.Folder{ProjectID: project, Name: fmt.Sprintf("Folder %d", i)})
		if err != nil {
			b.Fatal(err)
		}
		folders[i+1] = &folder.ID
	}
	filler := strings.Repeat("Ordinary writing fills this paragraph. ދިވެހި ލިޔުން. ", 150)
	err := w.store.Atomic(ctx, func(tx *store.Store) error {
		for i := range 500 {
			body := filler
			if i%4 == 0 {
				body += "![](" + vault.MediaURL(paths[i%len(paths)]) + ")\n\n" + filler + "![](" + vault.MediaURL(paths[(i*7)%len(paths)]) + ")"
			}
			if _, err := tx.CreateDocument(ctx, model.Document{ProjectID: project, FolderID: folders[i%len(folders)],
				Kind: model.DocumentNote, Title: fmt.Sprintf("Document %d", i), Body: body}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		items, err := w.ListMedia(ctx)
		if err != nil || len(items) != 200 {
			b.Fatalf("ListMedia = %d, %v", len(items), err)
		}
	}
}

// The one-call listing the sidebar loads must equal the per-folder listings.
func TestListProjectDocumentsMatchesPerFolderListings(t *testing.T) {
	t.Parallel()
	w, project := mediaWorkspace(t)
	ctx := t.Context()
	var folders []model.Folder
	for _, name := range []string{"Zebra", "Alpha", "ދިވެހި"} {
		folder, err := w.CreateFolder(ctx, model.Folder{ProjectID: project, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		folders = append(folders, folder)
	}
	for i := range 12 {
		var folderID *string
		if i%4 != 0 {
			folderID = &folders[i%3].ID
		}
		document, err := w.CreateDocument(ctx, model.Document{ProjectID: project, FolderID: folderID, Kind: model.DocumentNote,
			Title: fmt.Sprintf("Document %d", i), Body: "Body"})
		if err != nil {
			t.Fatal(err)
		}
		if i == 5 {
			if _, err := w.DeleteDocument(ctx, document.ID, document.Version); err != nil {
				t.Fatal(err)
			}
		}
	}
	want, err := w.ListDocuments(ctx, project, nil)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := w.ListFolders(ctx, project, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range listed {
		inside, err := w.ListDocuments(ctx, project, &folder.ID)
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, inside...)
	}
	got, err := w.ListProjectDocuments(ctx, project)
	if err != nil || len(got) != 11 || len(got) != len(want) {
		t.Fatalf("ListProjectDocuments = %d documents, want %d: %v", len(got), len(want), err)
	}
	for i := range want {
		if got[i].ID != want[i].ID || got[i].Title != want[i].Title || got[i].Version != want[i].Version {
			t.Fatalf("document %d = %s %q, want %s %q", i, got[i].ID, got[i].Title, want[i].ID, want[i].Title)
		}
	}
	other, err := w.store.CreateProject(ctx, model.Project{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	if empty, err := w.ListProjectDocuments(ctx, other.ID); err != nil || len(empty) != 0 {
		t.Fatalf("another project lists %d documents: %v", len(empty), err)
	}
}

func TestCanvasMediaOrphanProtectionAndForceDelete(t *testing.T) {
	t.Parallel()
	w, project := mediaWorkspace(t)
	ctx := t.Context()

	cardImg, err := w.ImportMediaBytes("board-photo.png", "aW1hZ2U=")
	if err != nil {
		t.Fatal(err)
	}
	posterImg, err := w.ImportMediaBytes("video-poster.jpg", "cG9zdGVy")
	if err != nil {
		t.Fatal(err)
	}
	frameBg, err := w.ImportMediaBytes("frame-bg.png", "YmFja2dyb3VuZA==")
	if err != nil {
		t.Fatal(err)
	}
	orphanImg, err := w.ImportMediaBytes("unused.png", "dW51c2Vk")
	if err != nil {
		t.Fatal(err)
	}

	board, err := w.CreateCanvas(ctx, project, nil, "Media Board")
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.ApplyCanvasOps(ctx, board.ID, board.Version, "media-refs", []canvas.Op{
		{Op: canvas.OpAddObject, Object: &canvas.Object{
			ID: "f_bg", Type: canvas.TypeFrame, X: 0, Y: 0, Width: 500, Height: 400, Title: "Gallery", Background: frameBg,
		}},
		{Op: canvas.OpAddObject, Object: &canvas.Object{
			ID: "c_img", Type: canvas.TypeCard, X: 20, Y: 20, Width: 200, Height: 160,
			CardKind: canvas.CardMedia, Asset: cardImg, Title: "Board Photo",
			Target: &canvas.CardTarget{MediaKind: "image", Poster: posterImg},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// All three canvas-referenced media files must be non-orphan and list board.ID.
	items, err := w.ListMedia(ctx)
	if err != nil || len(items) != 4 {
		t.Fatalf("ListMedia = %+v, err=%v", items, err)
	}
	byPath := map[string]model.MediaItem{}
	for _, item := range items {
		byPath[item.Path] = item
	}
	for _, referenced := range []string{cardImg, posterImg, frameBg} {
		item := byPath[referenced]
		if item.Orphan || !slices.Contains(item.DocumentIDs, board.ID) {
			t.Fatalf("referenced canvas media %s marked orphan or missing board: %+v", referenced, item)
		}
		if err := w.DeleteMedia(ctx, referenced, false); !errors.Is(err, model.ErrConflict) {
			t.Fatalf("DeleteMedia(%s, force=false) = %v, want ErrConflict", referenced, err)
		}
	}
	if !byPath[orphanImg].Orphan {
		t.Fatalf("unused media %s should be orphan: %+v", orphanImg, byPath[orphanImg])
	}

	// Forced deletion removes file and leaves card repairable as missing_source.
	if err := w.DeleteMedia(ctx, cardImg, true); err != nil {
		t.Fatalf("DeleteMedia(force=true) failed: %v", err)
	}
	prev, err := w.ResolveCardPreview(ctx, board.ID, canvas.Object{
		ID: "c_img", Type: canvas.TypeCard, CardKind: canvas.CardMedia, Asset: cardImg,
	})
	if err != nil || prev.Status != CardStatusMissingSource {
		t.Fatalf("preview after forced media delete = %+v, err=%v", prev, err)
	}
}

func TestImportMediaBackgroundSidebarVault(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := NewWorkspace(db, nil)

	first, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	second, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if w.OpenVaultPath() != second.Path {
		t.Fatalf("active vault = %q, want %q", w.OpenVaultPath(), second.Path)
	}

	// Write a tiny PNG source file outside the vaults.
	src := filepath.Join(t.TempDir(), "gen.png")
	pngData := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
		0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
		0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
		0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
		0x42, 0x60, 0x82,
	}
	if err := os.WriteFile(src, pngData, 0o600); err != nil {
		t.Fatal(err)
	}

	// ImportMediaFile targeting the background sidebar vault succeeds even though
	// the foreground vault has switched to second.
	rel, err := w.ImportMediaFile(first.Path, src, "image")
	if err != nil {
		t.Fatalf("ImportMediaFile on background sidebar vault failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(first.Path, filepath.FromSlash(rel))); err != nil {
		t.Fatalf("imported media missing from background vault: %v", err)
	}

	// A path that is not in the sidebar is still rejected with ErrConflict.
	if _, err := w.ImportMediaFile(t.TempDir(), src, "image"); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("ImportMediaFile on non-sidebar vault = %v, want ErrConflict", err)
	}
}

func TestFolderAssetsAndFilesLifecycle(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var events []WorkspaceChangedEvent
	w := NewWorkspace(db, EventPublisher(func(ev WorkspaceChangedEvent) {
		events = append(events, ev)
	}))
	opened, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// BrowserAssetsDir returns <vault>/.edzet-assets.
	browserDir, err := w.BrowserAssetsDir()
	if err != nil {
		t.Fatalf("BrowserAssetsDir: %v", err)
	}
	if filepath.Base(browserDir) != vault.BrowserAssetsDir || filepath.Dir(browserDir) != opened.Path {
		t.Fatalf("BrowserAssetsDir = %q, want %q", browserDir, filepath.Join(opened.Path, vault.BrowserAssetsDir))
	}

	// Create files in .edzet-assets/, assets/, and vault root.
	if err := os.MkdirAll(browserDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(browserDir, "invoice.pdf"), []byte("%PDF-1.7"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ImportMediaBytes("cover.png", "aW1hZ2U="); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(opened.Path, "data.json"), []byte(`{"ok":true}`), 0o600); err != nil {
		t.Fatal(err)
	}

	assets, err := w.ListFolderAssets(ctx)
	if err != nil || len(assets) != 2 {
		t.Fatalf("ListFolderAssets = %+v, err=%v", assets, err)
	}

	entries, err := w.ListAllFolderFiles(ctx)
	if err != nil {
		t.Fatalf("ListAllFolderFiles: %v", err)
	}
	foundJSON := false
	for _, entry := range entries {
		if entry.Path == "data.json" && !entry.Openable && entry.Kind == "data" {
			foundJSON = true
		}
	}
	if !foundJSON {
		t.Fatalf("expected data.json in ListAllFolderFiles: %+v", entries)
	}

	// ResolveVaultFile confirms confinement and rejects traversal.
	resolved, err := w.ResolveVaultFile(".edzet-assets/invoice.pdf")
	if err != nil || resolved != filepath.Join(browserDir, "invoice.pdf") {
		t.Fatalf("ResolveVaultFile = %q, err=%v", resolved, err)
	}
	if _, err := w.ResolveVaultFile("../outside.txt"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("ResolveVaultFile traversal = %v, want ErrValidation", err)
	}

	// DeleteVaultAsset deletes PDF in .edzet-assets/ and emits delete_media.
	events = nil
	if err := w.DeleteVaultAsset(ctx, ".edzet-assets/invoice.pdf"); err != nil {
		t.Fatalf("DeleteVaultAsset: %v", err)
	}
	if _, err := os.Stat(filepath.Join(browserDir, "invoice.pdf")); !os.IsNotExist(err) {
		t.Fatalf("invoice.pdf still exists: %v", err)
	}
	sawDelete := false
	for _, ev := range events {
		if ev.Operation == "delete_media" {
			sawDelete = true
		}
	}
	if !sawDelete {
		t.Fatalf("expected delete_media workspace:changed event, got %+v", events)
	}
}

func makeMinimalDOCX(t *testing.T, paragraphs ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	body.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for _, p := range paragraphs {
		body.WriteString(`<w:p><w:r><w:t>`)
		body.WriteString(p)
		body.WriteString(`</w:t></w:r></w:p>`)
	}
	body.WriteString(`</w:body></w:document>`)
	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"word/document.xml":   body.String(),
	}
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReadVaultAssetConfinementFormatsAndPaging(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	w := NewWorkspace(db, nil)
	opened, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	browserAssets := filepath.Join(opened.Path, vault.BrowserAssetsDir)
	mediaAssets := filepath.Join(opened.Path, vault.MediaDir)
	if err := os.MkdirAll(browserAssets, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(mediaAssets, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Plain text / structured asset with offset/maxChars paging.
	bibContent := "@article{smith2024,\n  author = {Smith, Jane},\n  title = {Coral Reefs of Maldives},\n  year = {2024}\n}\n"
	if err := os.WriteFile(filepath.Join(browserAssets, "refs.bib"), []byte(bibContent), 0o600); err != nil {
		t.Fatal(err)
	}
	bibPage1, err := w.ReadVaultAsset(ctx, ReadAssetRequest{
		Path:     ".edzet-assets/refs.bib",
		Offset:   0,
		MaxChars: 30,
	})
	if err != nil {
		t.Fatalf("ReadVaultAsset bib page 1: %v", err)
	}
	if bibPage1.Kind != "text" || !bibPage1.Truncated || bibPage1.NextOffset != 30 || len([]rune(bibPage1.Text)) != 30 {
		t.Fatalf("unexpected bib page 1: %+v", bibPage1)
	}
	bibPage2, err := w.ReadVaultAsset(ctx, ReadAssetRequest{
		Path:     ".edzet-assets/refs.bib",
		Offset:   bibPage1.NextOffset,
		MaxChars: 500,
	})
	if err != nil {
		t.Fatalf("ReadVaultAsset bib page 2: %v", err)
	}
	if bibPage2.Truncated || bibPage1.Text+bibPage2.Text != bibContent {
		t.Fatalf("reconstructed bib text mismatch: %q", bibPage1.Text+bibPage2.Text)
	}

	// 2. DOCX asset in assets/ extracts readable text with paging.
	docxBytes := makeMinimalDOCX(t, "First DOCX paragraph", "Second DOCX paragraph")
	if err := os.WriteFile(filepath.Join(mediaAssets, "notes.docx"), docxBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	docxRes, err := w.ReadVaultAsset(ctx, ReadAssetRequest{Path: "assets/notes.docx"})
	if err != nil {
		t.Fatalf("ReadVaultAsset docx: %v", err)
	}
	if docxRes.Kind != "docx" || !strings.Contains(docxRes.Text, "First DOCX paragraph") || !strings.Contains(docxRes.Text, "Second DOCX paragraph") {
		t.Fatalf("unexpected docx result: %+v", docxRes)
	}

	// 3. Binary asset returns clear metadata without error.
	if err := os.WriteFile(filepath.Join(browserAssets, "archive.zip"), []byte("PK\x03\x04binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	binRes, err := w.ReadVaultAsset(ctx, ReadAssetRequest{Path: ".edzet-assets/archive.zip"})
	if err != nil {
		t.Fatalf("ReadVaultAsset zip: %v", err)
	}
	if binRes.Kind != "archive" || binRes.Text != "" || !strings.Contains(strings.ToLower(binRes.Note), "binary") {
		t.Fatalf("unexpected binary result: %+v", binRes)
	}

	// 4. Confinement: rejects traversal, root files, dotfiles, nested paths, and symlinks.
	if err := os.WriteFile(filepath.Join(opened.Path, "root-secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(t.TempDir(), "escape.txt")
	if err := os.WriteFile(outsideFile, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(browserAssets, "link.txt")); err != nil {
		t.Fatal(err)
	}
	for _, badPath := range []string{
		"../escape.txt",
		".edzet-assets/../root-secret.txt",
		"assets/../../escape.txt",
		"root-secret.txt",
		".edzet-assets/.hidden.txt",
		".edzet-assets/sub/file.txt",
		".edzet-assets/link.txt",
	} {
		if _, err := w.ReadVaultAsset(ctx, ReadAssetRequest{Path: badPath}); err == nil {
			t.Fatalf("expected ReadVaultAsset(%q) to fail", badPath)
		}
	}

	// 5. PDF asset with page-ranged extraction (runs when PDF extractor is available).
	if convert.Available("paper.pdf") {
		longBody := strings.Repeat("Coral ecology findings paragraph for page break verification.\n\n", 90)
		pdfData, err := export.Render(ctx, export.Document{
			Title:  "Maldives Marine Study",
			Blocks: []export.Block{{Text: longBody}},
		}, model.ExportPDF)
		if err != nil {
			t.Fatalf("export.Render PDF: %v", err)
		}
		if err := os.WriteFile(filepath.Join(browserAssets, "study.pdf"), pdfData, 0o600); err != nil {
			t.Fatal(err)
		}

		pdfRes, err := w.ReadVaultAsset(ctx, ReadAssetRequest{
			Path:      ".edzet-assets/study.pdf",
			StartPage: 1,
			EndPage:   1,
		})
		if err != nil {
			t.Fatalf("ReadVaultAsset PDF: %v", err)
		}
		if pdfRes.Kind != "pdf" || pdfRes.TotalPages < 2 || pdfRes.StartPage != 1 || pdfRes.EndPage != 1 || !pdfRes.Truncated {
			t.Fatalf("unexpected PDF page 1 result: %+v", pdfRes)
		}
		if !strings.Contains(pdfRes.Text, "--- Page 1 of ") || !strings.Contains(pdfRes.Text, "Maldives Marine Study") {
			t.Fatalf("unexpected PDF page 1 text: %q", pdfRes.Text)
		}

		// Out-of-range page fails with validation error.
		if _, err := w.ReadVaultAsset(ctx, ReadAssetRequest{
			Path:      ".edzet-assets/study.pdf",
			StartPage: pdfRes.TotalPages + 1,
		}); !errors.Is(err, model.ErrValidation) {
			t.Fatalf("expected ErrValidation for out-of-range startPage, got %v", err)
		}
	}
}

func TestBrowserAssetsDirForProjectAndNotifyMediaAdded(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var events []WorkspaceChangedEvent
	w := NewWorkspace(db, EventPublisher(func(ev WorkspaceChangedEvent) {
		events = append(events, ev)
	}))

	folderA, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	folderB, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// Folder B is foreground, Folder A is a sidebar folder card.
	dirA, err := w.BrowserAssetsDirForProject(ctx, folderA.Workspace.ID)
	if err != nil {
		t.Fatalf("BrowserAssetsDirForProject(A): %v", err)
	}
	if dirA != filepath.Join(folderA.Path, vault.BrowserAssetsDir) {
		t.Fatalf("BrowserAssetsDirForProject(A) = %q, want %q", dirA, filepath.Join(folderA.Path, vault.BrowserAssetsDir))
	}

	// Empty projectID falls back to foreground folder B.
	dirFallback, err := w.BrowserAssetsDirForProject(ctx, "")
	if err != nil {
		t.Fatalf("BrowserAssetsDirForProject(empty): %v", err)
	}
	if dirFallback != filepath.Join(folderB.Path, vault.BrowserAssetsDir) {
		t.Fatalf("BrowserAssetsDirForProject(empty) = %q, want %q", dirFallback, filepath.Join(folderB.Path, vault.BrowserAssetsDir))
	}

	// Symlink .edzet-assets inside Folder A is rejected.
	if err := os.Symlink(t.TempDir(), filepath.Join(folderA.Path, vault.BrowserAssetsDir)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.BrowserAssetsDirForProject(ctx, folderA.Workspace.ID); err == nil {
		t.Fatalf("expected symlink .edzet-assets to be rejected")
	}

	// NotifyMediaAddedForProject emits an import_media event tagged with the target project.
	w.NotifyMediaAddedForProject(folderA.Workspace.ID, ".edzet-assets/statement.csv")
	if len(events) == 0 {
		t.Fatalf("expected workspace change event")
	}
	last := events[len(events)-1]
	if last.Operation != "import_media" || len(last.ProjectIDs) != 1 || last.ProjectIDs[0] != folderA.Workspace.ID || len(last.Changes) != 1 || last.Changes[0].ID != ".edzet-assets/statement.csv" {
		t.Fatalf("unexpected NotifyMediaAddedForProject event: %+v", last)
	}
}
