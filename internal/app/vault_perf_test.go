package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/store"
)

func TestOpenFolderPopulatesSnapshotNoImmediateWatchResync(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := NewWorkspace(db, nil)
	defer w.CloseMediaVault()

	root := t.TempDir()
	for i := range 20 {
		writeVaultFile(t, root, fmt.Sprintf("Doc %02d.edzet", i), fmt.Sprintf("---\nedzet: 1\ntitle: Doc %02d\n---\nHello world %d\n", i, i))
	}
	settle(t, root)

	opened, err := w.OpenFolder(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if w.snapshot == nil {
		t.Fatal("expected OpenFolder to populate w.snapshot")
	}

	// Lock all files so any attempt to re-read them on the first WatchVault tick fails.
	names := make([]string, 20)
	for i := range 20 {
		names[i] = fmt.Sprintf("Doc %02d.edzet", i)
	}
	unlock := lockFiles(t, opened.Path, names...)
	syncsBefore := w.vaultSyncs
	ev, err := w.refreshVault(ctx, true)
	unlock()
	if err != nil {
		t.Fatalf("first refreshVault after OpenFolder failed: %v", err)
	}
	if w.vaultSyncs != syncsBefore || len(ev.EntityIDs) != 0 {
		t.Fatalf("expected 0 vaultSyncs on first background tick after settled OpenFolder, got %d (%+v)", w.vaultSyncs-syncsBefore, ev)
	}
}

func TestUpdateDocumentNoWatchEchoAndIncrementalLinks(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := NewWorkspace(db, nil)
	defer w.CloseMediaVault()

	root := t.TempDir()
	writeVaultFile(t, root, "Target.edzet", "---\nedzet: 1\ntitle: Target\n---\nTarget body\n")
	writeVaultFile(t, root, "Source.edzet", "---\nedzet: 1\ntitle: Source\n---\nLinks to [[Target]]\n")
	settle(t, root)

	opened, err := w.OpenFolder(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	docs := documentTitles(t, w, opened.Workspace.ID)
	src := docs["Source"]
	tgt := docs["Target"]

	// Verify initial backlink.
	if bl, err := w.Backlinks(tgt.ID); err != nil || len(bl) != 1 || bl[0].SourceID != src.ID {
		t.Fatalf("initial backlinks = %+v, %v", bl, err)
	}

	// Autosave #1: prose-only edit keeping link unchanged.
	src.Body = "Updated prose still linking to [[Target]]\n"
	src, err = w.UpdateDocument(ctx, src, src.Version)
	if err != nil {
		t.Fatal(err)
	}
	// WatchVault tick immediately after Edzet's own save must NOT trigger a resync!
	syncsBefore := w.vaultSyncs
	if ev, err := w.refreshVault(ctx, true); err != nil || w.vaultSyncs != syncsBefore || len(ev.EntityIDs) != 0 {
		t.Fatalf("WatchVault echoed Edzet's own UpdateDocument: syncs=%d ev=%+v err=%v", w.vaultSyncs-syncsBefore, ev, err)
	}
	if bl, err := w.Backlinks(tgt.ID); err != nil || len(bl) != 1 {
		t.Fatalf("backlinks after link-preserving edit = %+v, %v", bl, err)
	}

	// Autosave #2: remove link -> incremental backlink update must remove it.
	src.Body = "No more links here.\n"
	src, err = w.UpdateDocument(ctx, src, src.Version)
	if err != nil {
		t.Fatal(err)
	}
	if bl, err := w.Backlinks(tgt.ID); err != nil || len(bl) != 0 {
		t.Fatalf("backlinks after link removal = %+v, %v", bl, err)
	}

	// External edit right after our own save must still be detected.
	writeVaultFile(t, opened.Path, "Source.edzet", fmt.Sprintf("---\nedzet: 1\nid: %s\ntitle: Source\n---\nExternal edit [[Target]]\n", src.ID))
	ev, err := w.refreshVault(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(ev.DocumentIDs) != 1 || ev.DocumentIDs[0] != src.ID {
		t.Fatalf("external edit after internal save was missed: %+v", ev)
	}
	if bl, err := w.Backlinks(tgt.ID); err != nil || len(bl) != 1 {
		t.Fatalf("backlinks after external edit = %+v, %v", bl, err)
	}

	// OpenMediaFile serves media without holding vaultMu.
	mediaPath, err := w.ImportMediaBytes("dot.png", "aW1hZ2U=")
	if err != nil {
		t.Fatal(err)
	}
	f, info, mt, vp, err := w.OpenMediaFile(mediaPath)
	if err != nil {
		t.Fatalf("OpenMediaFile: %v", err)
	}
	_ = f.Close()
	if info.Size() != 5 || mt.MIME != "image/png" || filepath.Clean(vp) != filepath.Clean(opened.Path) {
		t.Fatalf("OpenMediaFile returned unexpected metadata: size=%d mime=%q vp=%q", info.Size(), mt.MIME, vp)
	}
}

func BenchmarkOpenFolderSteadyState(b *testing.B) {
	ctx := b.Context()
	dbDir := b.TempDir()
	db, err := store.Open(ctx, dbDir)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	root := b.TempDir()
	body := "---\nedzet: 1\n---\n" + strings.Repeat("Steady state vault note content. ދިވެހި ލިޔުން.\n\n", 40)
	for i := range 200 {
		folder := ""
		if i%3 == 0 {
			folder = fmt.Sprintf("Folder %d/", i%5)
		}
		writeVaultFile(b, root, fmt.Sprintf("%sNote %03d.edzet", folder, i), body)
	}
	settle(b, root)

	w := NewWorkspace(db, nil)
	if _, err := w.OpenFolder(ctx, root); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	for b.Loop() {
		if _, err := w.OpenFolder(ctx, root); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkInitVaultFastSteadyState(b *testing.B) {
	ctx := b.Context()
	dbDir := b.TempDir()
	db, err := store.Open(ctx, dbDir)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	root := b.TempDir()
	b.Setenv("EDZET_VAULT_DIR", root)
	body := "---\nedzet: 1\n---\n" + strings.Repeat("Steady state vault note content. ދިވެހި ލިޔުން.\n\n", 40)
	for i := range 200 {
		folder := ""
		if i%3 == 0 {
			folder = fmt.Sprintf("Folder %d/", i%5)
		}
		writeVaultFile(b, root, fmt.Sprintf("%sNote %03d.edzet", folder, i), body)
	}
	settle(b, root)

	seed := NewWorkspace(db, nil)
	if err := seed.InitVault(ctx); err != nil {
		b.Fatal(err)
	}
	seed.CloseMediaVault()

	b.ReportAllocs()
	for b.Loop() {
		w := NewWorkspace(db, nil)
		needsSync, err := w.InitVaultFast(ctx)
		if err != nil || !needsSync {
			b.Fatalf("InitVaultFast: needsSync=%v err=%v", needsSync, err)
		}
		w.CloseMediaVault()
	}
}

func BenchmarkUpdateDocumentInVault(b *testing.B) {
	ctx := b.Context()
	db, err := store.Open(ctx, b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	root := b.TempDir()
	body := "---\nedzet: 1\n---\n" + strings.Repeat("Vault paragraph with [[Note 001]] link.\n\n", 20)
	for i := range 200 {
		writeVaultFile(b, root, fmt.Sprintf("Note %03d.edzet", i), body)
	}
	settle(b, root)

	w := NewWorkspace(db, nil)
	opened, err := w.OpenFolder(ctx, root)
	if err != nil {
		b.Fatal(err)
	}
	docs, err := w.ListProjectDocuments(ctx, opened.Workspace.ID)
	if err != nil || len(docs) == 0 {
		b.Fatalf("ListProjectDocuments: %d, %v", len(docs), err)
	}
	cur := docs[0]
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		cur.Body = fmt.Sprintf("Autosave iteration %d referencing [[Note 001]].\n", i)
		cur, err = w.UpdateDocument(ctx, cur, cur.Version)
		if err != nil {
			b.Fatal(err)
		}
	}
}
