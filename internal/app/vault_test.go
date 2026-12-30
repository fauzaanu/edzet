package app

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"edzet/internal/model"
	"edzet/internal/store"
)

func TestBackgroundScanKeepsPendingFolderUntilItHasADocument(t *testing.T) {
	t.Parallel()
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
	folder, err := w.CreateFolder(ctx, model.Folder{ProjectID: opened.Workspace.ID, Name: "Drafts"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.refreshVault(ctx, true); err != nil {
		t.Fatal(err)
	}
	if _, err := w.GetFolder(ctx, folder.ID); err != nil {
		t.Fatalf("background scan hid new folder: %v", err)
	}
	doc, err := w.CreateDocument(ctx, model.Document{ProjectID: folder.ProjectID, FolderID: &folder.ID, Kind: model.DocumentNote, Title: "Draft"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.DeleteDocument(ctx, doc.ID, doc.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := w.refreshVault(ctx, true); err != nil {
		t.Fatal(err)
	}
	folders, err := w.ListFolders(ctx, folder.ProjectID, nil)
	if err != nil || len(folders) != 0 {
		t.Fatalf("empty %s was still listed: %v, %v", filepath.Join(opened.Path, folder.Name), folders, err)
	}
}

// settle backdates every file and folder so the scan trusts their times.
func settle(t testing.TB, root string) {
	t.Helper()
	past := time.Now().Add(-time.Hour)
	err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(path, past, past)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func writeVaultFile(t testing.TB, root, name, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

// lockFiles makes the named documents unreadable until the returned func runs,
// so a scan that reads one of them fails.
func lockFiles(t *testing.T, root string, names ...string) func() {
	t.Helper()
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("needs file permissions that stop reads")
	}
	for _, name := range names {
		if err := os.Chmod(filepath.Join(root, filepath.FromSlash(name)), 0); err != nil {
			t.Fatal(err)
		}
	}
	return func() {
		for _, name := range names {
			if err := os.Chmod(filepath.Join(root, filepath.FromSlash(name)), 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func documentTitles(t *testing.T, w *Workspace, project string) map[string]model.Document {
	t.Helper()
	ctx := t.Context()
	result := map[string]model.Document{}
	add := func(folder *string) {
		documents, err := w.ListDocuments(ctx, project, folder)
		if err != nil {
			t.Fatal(err)
		}
		for _, document := range documents {
			result[document.Title] = document
		}
	}
	add(nil)
	folders, err := w.ListFolders(ctx, project, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		add(&folder.ID)
	}
	return result
}

func TestBackgroundScanReadsNothingWhenNothingChanged(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var published []WorkspaceChangedEvent
	w := NewWorkspace(db, EventPublisher(func(event WorkspaceChangedEvent) { published = append(published, event) }))
	root := t.TempDir()
	writeVaultFile(t, root, "Alpha.edzet", "---\nedzet: 1\n---\nAlpha body\n")
	writeVaultFile(t, root, "Old.dives", "Old format body\n")
	writeVaultFile(t, root, "Notes/Beta.edzet", "---\nedzet: 1\n---\nބީޓާ ލިޔުން\n")
	opened, err := w.OpenFolder(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	project := opened.Workspace.ID
	all := []string{"Alpha.edzet", "Old.dives", "Notes/Beta.edzet"}
	tick := func() WorkspaceChangedEvent {
		t.Helper()
		event, err := w.refreshVault(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		return event
	}
	// quiet runs background scans until the folder has settled, then checks
	// that further scans read no file, open no transaction and publish nothing.
	quiet := func() {
		t.Helper()
		settle(t, opened.Path)
		tick()
		tick()
		syncs, events := w.vaultSyncs, len(published)
		unlock := lockFiles(t, opened.Path, all...)
		for range 3 {
			if event := tick(); len(event.EntityIDs) != 0 {
				t.Fatalf("an unchanged folder reported changes: %+v", event)
			}
		}
		unlock()
		if w.vaultSyncs != syncs || len(published) != events {
			t.Fatalf("an unchanged folder ran %d sync transactions and published %d events", w.vaultSyncs-syncs, len(published)-events)
		}
	}
	quiet()
	before := documentTitles(t, w, project)
	if len(before) != 3 || before["Alpha"].Body != "Alpha body\n" || before["Beta"].FolderID == nil {
		t.Fatalf("indexed documents = %+v", before)
	}

	// An edit made outside Edzet shows on the next scan, which reads only
	// the edited file.
	writeVaultFile(t, opened.Path, "Alpha.edzet", "---\nedzet: 1\n---\nAlpha edited outside\n")
	unlock := lockFiles(t, opened.Path, "Old.dives", "Notes/Beta.edzet")
	event := tick()
	unlock()
	if len(event.DocumentIDs) != 1 || event.DocumentIDs[0] != before["Alpha"].ID {
		t.Fatalf("external edit event = %+v", event)
	}
	if got := documentTitles(t, w, project)["Alpha"]; got.Body != "Alpha edited outside\n" || got.ID != before["Alpha"].ID {
		t.Fatalf("external edit not indexed: %+v", got)
	}
	// A file written a moment ago is read again rather than trusted.
	syncs := w.vaultSyncs
	if event := tick(); w.vaultSyncs != syncs+1 || len(event.EntityIDs) != 0 {
		t.Fatalf("a just-written file was trusted by its time alone: %d syncs, %+v", w.vaultSyncs-syncs, event)
	}
	quiet()

	// A rename keeps the document, a new file is added and a removed file goes.
	if err := os.Rename(filepath.Join(opened.Path, "Old.dives"), filepath.Join(opened.Path, "Renamed.dives")); err != nil {
		t.Fatal(err)
	}
	tick()
	after := documentTitles(t, w, project)
	if after["Renamed"].ID != before["Old"].ID || after["Old"].ID != "" || len(after) != 3 {
		t.Fatalf("rename was not followed: %+v", after)
	}
	all = []string{"Alpha.edzet", "Renamed.dives", "Notes/Beta.edzet"}
	quiet()

	writeVaultFile(t, opened.Path, "Notes/Gamma.edzet", "---\nedzet: 1\n---\nGamma\n")
	tick()
	if after = documentTitles(t, w, project); after["Gamma"].Body != "Gamma\n" || *after["Gamma"].FolderID != *after["Beta"].FolderID {
		t.Fatalf("new file not indexed: %+v", after)
	}
	all = append(all, "Notes/Gamma.edzet")
	quiet()

	if err := os.Remove(filepath.Join(opened.Path, "Alpha.edzet")); err != nil {
		t.Fatal(err)
	}
	event = tick()
	if after = documentTitles(t, w, project); after["Alpha"].ID != "" || len(after) != 3 || len(event.DocumentIDs) != 1 {
		t.Fatalf("removed file still indexed: %+v, %+v", after, event)
	}
	all = []string{"Renamed.dives", "Notes/Beta.edzet", "Notes/Gamma.edzet"}
	quiet()

	// A change made through the app is checked against the folder again.
	created, err := w.CreateDocument(ctx, model.Document{ProjectID: project, Kind: model.DocumentNote, Title: "Made in app"})
	if err != nil {
		t.Fatal(err)
	}
	settle(t, opened.Path)
	syncs = w.vaultSyncs
	if event := tick(); w.vaultSyncs != syncs+1 || len(event.EntityIDs) != 0 {
		t.Fatalf("scan after an app change: %d syncs, %+v", w.vaultSyncs-syncs, event)
	}
	if got, err := w.GetDocument(ctx, created.ID); err != nil || got.Title != "Made in app" {
		t.Fatalf("app document after scan = %+v, %v", got, err)
	}

	// An explicit refresh always reads the folder again.
	tick()
	syncs = w.vaultSyncs
	if _, err := w.RefreshVault(ctx); err != nil || w.vaultSyncs != syncs+1 {
		t.Fatalf("explicit refresh ran %d syncs: %v", w.vaultSyncs-syncs, err)
	}
	// A symlink is never followed, by the stat scan or the full one.
	outside := filepath.Join(t.TempDir(), "Secret.edzet")
	writeVaultFile(t, filepath.Dir(outside), "Secret.edzet", "secret\n")
	if err := os.Symlink(outside, filepath.Join(opened.Path, "Linked.edzet")); err == nil {
		tick()
		if after = documentTitles(t, w, project); after["Linked"].ID != "" || after["Secret"].ID != "" {
			t.Fatalf("a symlinked document was indexed: %+v", after)
		}
	}
}

func BenchmarkRefreshVaultUnchanged(b *testing.B) {
	ctx := b.Context()
	db, err := store.Open(ctx, b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	w := NewWorkspace(db, nil)
	root := b.TempDir()
	body := "---\nedzet: 1\n---\n" + strings.Repeat("A paragraph of ordinary writing in the vault. ދިވެހި ލިޔުން\n\n", 200)
	for i := range 500 {
		folder := ""
		if i%2 == 1 {
			folder = fmt.Sprintf("Folder %d/", i%10)
		}
		writeVaultFile(b, root, fmt.Sprintf("%sDocument %03d.edzet", folder, i), body)
	}
	opened, err := w.OpenFolder(ctx, root)
	if err != nil {
		b.Fatal(err)
	}
	settle(b, opened.Path)
	run := func(b *testing.B, statOnly bool) {
		if _, err := w.refreshVault(ctx, true); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		for b.Loop() {
			if !statOnly {
				w.snapshot = nil // read every file, as each tick did before
			}
			if _, err := w.refreshVault(ctx, true); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.Run("stat", func(b *testing.B) { run(b, true) })
	b.Run("full", func(b *testing.B) { run(b, false) })
}

func TestAtomicSyncWithoutOpenVaultAndCacheInvalidation(t *testing.T) {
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

	// Prime the folder card cache for first (background) and verify initial count is 0.
	cards, err := w.ListFolderCards(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var firstCount int
	for _, c := range cards {
		if c.ProjectID == first.Workspace.ID {
			firstCount = c.Documents
		}
	}
	if firstCount != 0 {
		t.Fatalf("initial background card count = %d, want 0", firstCount)
	}

	// Mutate a document in the background project and verify folder card cache
	// invalidates immediately.
	if _, err := w.CreateDocument(ctx, model.Document{ProjectID: first.Workspace.ID, Title: "BG Doc", Body: "hello"}); err != nil {
		t.Fatal(err)
	}
	cards, err = w.ListFolderCards(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cards {
		if c.ProjectID == first.Workspace.ID {
			firstCount = c.Documents
		}
	}
	if firstCount != 1 {
		t.Fatalf("background card count after CreateDocument = %d, want 1", firstCount)
	}

	// Clear w.opened (simulating no active foreground folder) and verify
	// atomicSync still writes mutated project documents to disk.
	w.vaultMu.Lock()
	w.opened = ""
	w.activeProject = ""
	w.vaultMu.Unlock()

	if _, err := w.CreateDocument(ctx, model.Document{ProjectID: second.Workspace.ID, Title: "NoOpenSync", Body: "synced"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(second.Path, "NoOpenSync.edzet")); err != nil {
		t.Fatalf("expected NoOpenSync.edzet on disk when w.opened == \"\": %v", err)
	}
}
