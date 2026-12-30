package vault_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/store"
	"edzet/internal/vault"
)

func require[T any](t *testing.T) func(T, error) T {
	t.Helper()
	return func(value T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestFileRoundTrip(t *testing.T) {
	t.Parallel()
	input := "---\r\nfuse: 1\r\ntitle: ލިޔުން\r\ncustom: {labels: [draft, 3], nested: {ready: true}}\r\n---\r\n\r\n\r\n# Thaana\r\n\r\n- [x] Done\r\n"
	file := require[vault.File](t)(vault.Parse("fallback.fuse", []byte(input)))
	if file.Title("fallback.fuse") != "ލިޔުން" || file.Body != "\r\n# Thaana\r\n\r\n- [x] Done\r\n" {
		t.Fatalf("incorrect parsed file: %q, %q", file.Title("fallback.fuse"), file.Body)
	}
	var before, after map[string]any
	require[bool](t)(file.Decode("custom", &before))
	check(t, file.Set("title", "Updated"))
	roundTrip := require[vault.File](t)(vault.Parse("fallback.fuse", require[[]byte](t)(file.Bytes())))
	require[bool](t)(roundTrip.Decode("custom", &after))
	if !reflect.DeepEqual(before, after) || roundTrip.Title("fallback.fuse") != "Updated" || roundTrip.Body != file.Body {
		t.Fatalf("round trip lost data: %#v, %q, %q", after, roundTrip.Title("fallback.fuse"), roundTrip.Body)
	}
	for _, body := range []string{"# GFM\n\n| a | b |\n| - | - |\n", "---\n\n# Heading\n", ""} {
		plain := require[vault.File](t)(vault.Parse("notes/My Journal.fuse", []byte(body)))
		if plain.Title("notes/My Journal.fuse") != "My Journal" || plain.Body != body || string(require[[]byte](t)(plain.Bytes())) != body {
			t.Fatalf("plain file mismatch: %q", plain.Body)
		}
	}
	if _, err := vault.Parse("invalid.fuse", []byte("---\n[a, b]\n---\n")); err == nil {
		t.Fatal("accepted invalid frontmatter")
	}
	if _, err := vault.Parse("invalid.fuse", []byte{0xff}); err == nil {
		t.Fatal("accepted invalid UTF-8")
	}
}

func TestConfinement(t *testing.T) {
	t.Parallel()
	root, outside := t.TempDir(), t.TempDir()
	external := filepath.Join(outside, "external.fuse")
	check(t, os.WriteFile(external, []byte("outside"), 0600))
	check(t, os.Symlink(outside, filepath.Join(root, "escape")))
	check(t, os.Symlink(external, filepath.Join(root, "link.fuse")))
	disk := require[*vault.Disk](t)(vault.Open(root))
	defer disk.Close()
	for _, path := range []string{external, "../external.fuse", "valid/../external.fuse", "link.fuse", "escape/external.fuse"} {
		if _, err := disk.Read(path); err == nil {
			t.Errorf("read accepted %q", path)
		}
		if err := disk.Write(path, []byte("overwritten"), false); err == nil {
			t.Errorf("write accepted %q", path)
		}
		if err := disk.Remove(path); err == nil {
			t.Errorf("remove accepted %q", path)
		}
	}
	if len(require[[]vault.Entry](t)(disk.Scan())) != 0 || string(require[[]byte](t)(os.ReadFile(external))) != "outside" {
		t.Fatal("scan or writes crossed vault boundary")
	}
	check(t, disk.Write("valid.fuse", []byte("inside"), true))
	if err := disk.Rename("valid.fuse", "escape/created.fuse"); err == nil {
		t.Fatal("rename crossed vault boundary")
	}
	if err := disk.Mkdir("escape/new"); err == nil {
		t.Fatal("mkdir crossed vault boundary")
	}
}

func workspace(t *testing.T) (*app.Workspace, *store.Store, string, model.OpenFolder, *[]app.WorkspaceChangedEvent) {
	t.Helper()
	dir := t.TempDir()
	db := require[*store.Store](t)(store.Open(t.Context(), t.TempDir()))
	t.Cleanup(func() { check(t, db.Close()) })
	var events []app.WorkspaceChangedEvent
	w := app.NewWorkspace(db, app.EventPublisher(func(event app.WorkspaceChangedEvent) { events = append(events, event) }))
	opened := require[model.OpenFolder](t)(w.OpenFolder(t.Context(), dir))
	return w, db, opened.Path, opened, &events
}

func TestWorkspaceDiskOperations(t *testing.T) {
	t.Parallel()
	w, _, root, opened, _ := workspace(t)
	ctx, id := t.Context(), opened.Workspace.ID
	a := require[model.Folder](t)(w.CreateFolder(ctx, model.Folder{ProjectID: id, Name: "Drafts"}))
	b := require[model.Folder](t)(w.CreateFolder(ctx, model.Folder{ProjectID: id, Name: "Archive"}))
	doc := require[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: id, FolderID: &a.ID, Kind: model.DocumentNote, Title: "Story", Body: "# Draft"}))
	duplicate := require[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: id, FolderID: &a.ID, Kind: model.DocumentNote, Title: "Story", Body: "Second"}))
	read := func(path string) string { return string(require[[]byte](t)(os.ReadFile(filepath.Join(root, path)))) }
	if !strings.Contains(read("Drafts/Story.edzet"), doc.ID) || !strings.Contains(read("Drafts/Story 2.edzet"), duplicate.ID) {
		t.Fatal("create did not allocate distinct .edzet files")
	}

	doc.Title, doc.Body = "Revised", "Updated **Markdown**"
	doc = require[model.Document](t)(w.UpdateDocument(ctx, doc, doc.Version))
	doc = require[model.Document](t)(w.MoveDocument(ctx, model.DocumentMove{VersionedID: model.VersionedID{ID: doc.ID, Version: doc.Version}, ProjectID: id, FolderID: &b.ID}))
	if !strings.Contains(read("Archive/Revised.edzet"), doc.Body) {
		t.Fatal("document update or move did not reach disk")
	}
	b.Name = "Final"
	b = require[model.Folder](t)(w.UpdateFolder(ctx, b, b.Version))
	if _, err := w.MoveFolder(ctx, model.FolderMove{VersionedID: model.VersionedID{ID: b.ID, Version: b.Version}, ParentID: &a.ID}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("nested folder move must be rejected: %v", err)
	}
	if !strings.Contains(read("Final/Revised.edzet"), doc.Body) {
		t.Fatal("folder rename did not carry its documents")
	}
	require[model.WorkspaceChangedEvent](t)(w.DeleteDocument(ctx, doc.ID, doc.Version))
	require[model.WorkspaceChangedEvent](t)(w.DeleteFolder(ctx, a.ID, a.Version))
	require[model.WorkspaceChangedEvent](t)(w.DeleteFolder(ctx, b.ID, b.Version))
	for _, path := range []string{"Archive", "Final", "Drafts", "Final/Revised.edzet"} {
		if _, err := os.Stat(filepath.Join(root, path)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("old path remains: %s: %v", path, err)
		}
	}
	if _, err := w.GetDocument(ctx, duplicate.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("deleted descendant still listed: %v", err)
	}

	_, err := w.Batch(ctx, []model.Command{
		{Operation: "create_folder", Folder: &model.Folder{ProjectID: id, Name: "Rolled back"}},
		{Operation: "delete_document", Target: &model.VersionedID{ID: "missing", Version: 1}},
	})
	if err == nil {
		t.Fatal("batch should have failed")
	}
	if _, err := os.Stat(filepath.Join(root, "Rolled back")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed batch left a directory: %v", err)
	}
}

func TestExternalResyncAndSwitching(t *testing.T) {
	w, db, root, opened, events := workspace(t)
	ctx, id := t.Context(), opened.Workspace.ID
	path := filepath.Join(root, "Inbox.fuse")
	check(t, os.WriteFile(path, []byte("# External draft"), 0600))
	require[model.WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	docs := require[[]model.Document](t)(w.ListDocuments(ctx, id, nil))
	if len(docs) != 1 || docs[0].Title != "Inbox" || docs[0].Body != "# External draft" {
		t.Fatalf("unexpected imported documents: %+v", docs)
	}
	doc := docs[0]
	check(t, os.WriteFile(path, []byte("---\ncustom: [keep, me]\n---\n\nExternal edit"), 0600))
	doc.Body = "Local draft"
	if _, err := w.UpdateDocument(ctx, doc, doc.Version); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale write succeeded: %v", err)
	}
	event := require[model.WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	if event.Versions[doc.ID] <= doc.Version || len(event.DocumentIDs) != 1 {
		t.Fatalf("external edit did not emit version change: %+v", event)
	}
	doc = require[model.Document](t)(w.GetDocument(ctx, doc.ID))
	if doc.Body != "External edit" {
		t.Fatalf("body = %q", doc.Body)
	}
	doc.Body = "Local edit after refresh"
	doc = require[model.Document](t)(w.UpdateDocument(ctx, doc, doc.Version))
	file := require[vault.File](t)(vault.Parse(path, require[[]byte](t)(os.ReadFile(path))))
	var custom []string
	if !require[bool](t)(file.Decode("custom", &custom)) || !reflect.DeepEqual(custom, []string{"keep", "me"}) {
		t.Fatalf("custom frontmatter lost: %v", custom)
	}
	require[model.Revision](t)(w.CreateSnapshot(ctx, model.SnapshotRequest{VersionedID: model.VersionedID{ID: doc.ID, Version: doc.Version}, Label: "before move", Source: model.RevisionUser}))
	check(t, os.Mkdir(filepath.Join(root, "Moved"), 0755))
	check(t, os.Rename(path, filepath.Join(root, "Moved", "Renamed.fuse")))
	require[model.WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	moved := require[model.Document](t)(w.GetDocument(ctx, doc.ID))
	if moved.FolderID == nil || moved.Version <= doc.Version {
		t.Fatalf("external rename lost document identity: %+v", moved)
	}
	version := moved.Version
	check(t, os.Rename(filepath.Join(root, "Moved"), filepath.Join(root, "Renamed Folder")))
	require[model.WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	rename := require[model.Folder](t)(w.GetFolder(ctx, *moved.FolderID))
	if rename.Name != "Renamed Folder" {
		t.Fatalf("external folder rename lost its ID: %+v", rename)
	}
	if require[model.Document](t)(w.GetDocument(ctx, doc.ID)).Version <= version {
		t.Fatal("external ancestor rename did not reconcile the document")
	}
	other := require[model.OpenFolder](t)(w.OpenFolder(ctx, t.TempDir()))
	if other.Workspace.ID == id || len(require[[]model.Document](t)(w.ListDocuments(ctx, other.Workspace.ID, nil))) != 0 {
		t.Fatal("switch mixed folder contents")
	}
	restarted := app.NewWorkspace(db, nil)
	t.Setenv("EDZET_VAULT_DIR", "")
	check(t, restarted.InitVault(ctx))
	if got := require[model.OpenFolder](t)(restarted.GetOpenFolder(ctx)); got != other {
		t.Fatalf("selected folder was not persisted: %+v", got)
	}
	reopened := require[model.OpenFolder](t)(w.OpenFolder(ctx, root))
	if reopened.Workspace.ID != id || !reflect.DeepEqual(require[[]string](t)(w.ListRecentFolders(ctx)), []string{root, other.Path}) {
		t.Fatal("reopening lost workspace identity or recent paths")
	}
	revisions := require[[]model.Revision](t)(w.ListRevisions(ctx, doc.ID))
	if len(revisions) != 2 || revisions[0].Kind != model.RevisionKindExternalBefore || revisions[1].Label != "before move" || len(*events) < 7 {
		t.Fatalf("sidecar revisions or change events were lost: %+v (events=%d)", revisions, len(*events))
	}
	check(t, os.Remove(filepath.Join(root, "Renamed Folder", "Renamed.fuse")))
	require[model.WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	if _, err := w.GetDocument(ctx, doc.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("externally deleted file still visible: %v", err)
	}
}

func TestLegacyDataMaterializesAndRetainsHistory(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", root)
	db := require[*store.Store](t)(store.Open(ctx, t.TempDir()))
	defer db.Close()
	w := app.NewWorkspace(db, nil)
	primary := require[model.Project](t)(db.CreateProject(ctx, model.Project{Name: "A Legacy"}))
	secondary := require[model.Project](t)(db.CreateProject(ctx, model.Project{Name: "B Legacy"}))
	folder := require[model.Folder](t)(w.CreateFolder(ctx, model.Folder{ProjectID: primary.ID, Name: "Letters"}))
	// Older databases hold letter details; a legacy letter template recreates one.
	letterTemplate := require[model.Template](t)(w.CreateTemplate(ctx, model.Template{ProjectID: &primary.ID, Name: "Legacy letter", Kind: model.DocumentLetter,
		Content: json.RawMessage(`{"kind":"letter","title":"Invitation","body":"Join us","styleId":null,"sections":[],"letter":{"documentId":"","variant":"personal","sender":"","recipient":"މަރިޔަމް","letterDate":"","subject":"","closing":""}}`)}))
	doc := require[model.Document](t)(w.ApplyTemplate(ctx, model.TemplateApplication{TemplateID: letterTemplate.ID, ProjectID: primary.ID, FolderID: &folder.ID}))
	require[model.Revision](t)(w.CreateSnapshot(ctx, model.SnapshotRequest{VersionedID: model.VersionedID{ID: doc.ID, Version: doc.Version}, Source: model.RevisionUser}))
	require[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: secondary.ID, Kind: model.DocumentNote, Title: "Second", Body: "# Portable"}))
	check(t, w.InitVault(ctx))
	opened := require[model.OpenFolder](t)(w.GetOpenFolder(ctx))
	if opened.Workspace.ID != primary.ID {
		t.Fatal("legacy workspace identity changed")
	}
	recent := require[[]string](t)(w.ListRecentFolders(ctx))
	if len(recent) != 2 || !strings.Contains(string(require[[]byte](t)(os.ReadFile(filepath.Join(recent[1], "Second.edzet")))), "# Portable") {
		t.Fatalf("secondary workspace migration missing: %v", recent)
	}
	path := filepath.Join(opened.Path, "Letters", "Invitation.edzet")
	raw := require[[]byte](t)(os.ReadFile(path))
	if !strings.Contains(string(raw), "މަރިޔަމް") || !strings.Contains(string(raw), "Join us") || len(require[[]model.Revision](t)(w.ListRevisions(ctx, doc.ID))) != 1 {
		t.Fatalf("migration lost letter details or history: %s", raw)
	}

	// Open older copies with a fresh sidecar. Saving keeps their name and keys.
	for _, old := range []struct{ extension, key string }{{".fuse", "fuse"}, {".DIVES", "dives"}} {
		portableRoot := t.TempDir()
		earlier := strings.NewReplacer("\nedzet: 1", "\n"+old.key+": 1", "\nedzet_details:", "\n"+old.key+"_details:").Replace(string(raw))
		earlierPath := filepath.Join(portableRoot, "Invitation"+old.extension)
		check(t, os.WriteFile(earlierPath, []byte(earlier), 0600))
		portableDB := require[*store.Store](t)(store.Open(ctx, t.TempDir()))
		defer portableDB.Close()
		portable := app.NewWorkspace(portableDB, nil)
		require[model.OpenFolder](t)(portable.OpenFolder(ctx, portableRoot))
		if letter := require[model.Revision](t)(portable.CreateSnapshot(ctx, model.SnapshotRequest{VersionedID: model.VersionedID{ID: doc.ID, Version: require[model.Document](t)(portable.GetDocument(ctx, doc.ID)).Version}, Source: model.RevisionUser})).Snapshot.Letter; letter == nil || letter.Recipient != "މަރިޔަމް" || letter.Variant != model.LetterPersonal {
			t.Fatalf("portable letter lost metadata: %+v", letter)
		}
		if got := string(require[[]byte](t)(os.ReadFile(earlierPath))); got != earlier {
			t.Fatalf("opening the vault rewrote the %s file", old.extension)
		}
		saved := require[model.Document](t)(portable.GetDocument(ctx, doc.ID))
		saved.Body = "Join us tomorrow"
		saved = require[model.Document](t)(portable.UpdateDocument(ctx, saved, saved.Version))
		kept := string(require[[]byte](t)(os.ReadFile(earlierPath)))
		for _, want := range []string{"\n" + old.key + ": 1\n", "\n" + old.key + "_details:", "މަރިޔަމް", saved.Body} {
			if !strings.Contains(kept, want) {
				t.Fatalf("saved %s lost %q: %s", old.extension, want, kept)
			}
		}
		if strings.Contains(kept, "edzet") {
			t.Fatalf("saved %s was migrated: %s", old.extension, kept)
		}
		// A new title renames the file but keeps its format.
		saved.Title = "Renamed"
		require[model.Document](t)(portable.UpdateDocument(ctx, saved, saved.Version))
		require[[]byte](t)(os.ReadFile(filepath.Join(portableRoot, "Renamed"+old.extension)))
	}
}

func TestShallowVaultListing(t *testing.T) {
	t.Parallel()
	w, _, root, opened, _ := workspace(t)
	ctx, project := t.Context(), opened.Workspace.ID
	for _, name := range []string{"assets", ".git", "node_modules", "Empty", "Nested only/Sub", "Drafts/Sub"} {
		check(t, os.MkdirAll(filepath.Join(root, name), 0755))
	}
	for _, name := range []string{
		"Root.fuse", "Drafts/Direct.FUSE", "Drafts/Sub/Nested.fuse", "Nested only/Sub/Deep.fuse",
		".git/Internal.fuse", "assets/cover.png", "node_modules/package.json", "Root.md",
	} {
		check(t, os.WriteFile(filepath.Join(root, name), []byte("# Draft"), 0600))
	}
	disk := require[*vault.Disk](t)(vault.Open(root))
	defer disk.Close()
	var paths []string
	for _, entry := range require[[]vault.Entry](t)(disk.Scan()) {
		paths = append(paths, entry.Path)
	}
	if want := []string{"Drafts", "Drafts/Direct.FUSE", "Root.fuse"}; !reflect.DeepEqual(paths, want) {
		t.Fatalf("scan paths = %q, want %q", paths, want)
	}

	require[model.WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	folders := require[[]model.Folder](t)(w.ListFolders(ctx, project, nil))
	if len(folders) != 1 || folders[0].Name != "Drafts" {
		t.Fatalf("visible folders: %+v", folders)
	}
	drafts := folders[0].ID
	if children := require[[]model.Folder](t)(w.ListFolders(ctx, project, &drafts)); len(children) != 0 {
		t.Fatalf("nested folders are visible: %+v", children)
	}
	if docs := require[[]model.Document](t)(w.ListDocuments(ctx, project, &drafts)); len(docs) != 1 || docs[0].Title != "Direct" {
		t.Fatalf("unexpected documents in Drafts: %+v", docs)
	}

	pending := require[model.Folder](t)(w.CreateFolder(ctx, model.Folder{ProjectID: project, Name: "New folder"}))
	pending.Name = "Renamed"
	pending = require[model.Folder](t)(w.UpdateFolder(ctx, pending, pending.Version))
	if folders := require[[]model.Folder](t)(w.ListFolders(ctx, project, nil)); len(folders) != 2 {
		t.Fatalf("new folder unavailable for writing: %+v", folders)
	}
	require[model.WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	if _, err := w.GetFolder(ctx, pending.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("empty folder kept after explicit refresh: %v", err)
	}
	if info, err := os.Stat(filepath.Join(root, pending.Name)); err != nil || !info.IsDir() {
		t.Fatalf("refresh did not preserve the new folder on disk: %v", err)
	}
}

func TestDocumentHTMLCSSRoundTrip(t *testing.T) {
	t.Parallel()
	w, _, root, opened, _ := workspace(t)
	ctx := t.Context()
	css := "@page { margin: 20mm; }\nmain { color: teal; }\np::before { content: \"ދިވެހި: #---\"; }\n"
	body := "# Report\n\nFirst draft."
	filename := filepath.Join(root, "Report.fuse")
	check(t, os.WriteFile(filename, []byte("---\ncustom: keep me\n---\n\n"+body), 0600))
	require[app.WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	docs := require[[]model.Document](t)(w.ListDocuments(ctx, opened.Workspace.ID, nil))
	if len(docs) != 1 {
		t.Fatalf("expected one document, got %d", len(docs))
	}
	original := docs[0]
	edit := original
	edit.HTMLCSS = &css
	updated := require[model.Document](t)(w.UpdateDocument(ctx, edit, original.Version))
	readFile := func() vault.File {
		t.Helper()
		return require[vault.File](t)(vault.Parse(filename, require[[]byte](t)(os.ReadFile(filename))))
	}
	file := readFile()
	if got := file.HTMLCSS(); got == nil || *got != css || file.Body != body || file.String("custom") != "keep me" {
		t.Fatalf("CSS or document content changed during write: %v, %q", got, file.Body)
	}
	exports := app.NewExports(w, root)
	saved := require[string](t)(exports.PreviewHTML(ctx, updated.ID, nil))
	override := "main { color: purple; }"
	draft := require[string](t)(exports.PreviewHTML(ctx, updated.ID, &override))
	clean := ""
	plain := require[string](t)(exports.PreviewHTML(ctx, updated.ID, &clean))
	if !strings.Contains(saved, "color: teal") || !strings.Contains(draft, override) ||
		strings.Contains(draft, "color: teal") || strings.Contains(plain, "color: teal") {
		t.Fatal("preview did not respect the saved, temporary, and empty styles")
	}

	// Changes on disk are authoritative.
	check(t, file.SetHTMLCSS(&override))
	check(t, os.WriteFile(filename, require[[]byte](t)(file.Bytes()), 0600))
	require[app.WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	indexed := require[model.Document](t)(w.GetDocument(ctx, updated.ID))
	if indexed.HTMLCSS == nil || *indexed.HTMLCSS != override || indexed.Version <= updated.Version {
		t.Fatalf("external design was not indexed: %+v", indexed)
	}
	indexed.HTMLCSS = &clean
	reset := require[model.Document](t)(w.UpdateDocument(ctx, indexed, indexed.Version))
	if reset.HTMLCSS != nil || readFile().HTMLCSS() != nil {
		t.Fatal("reset left a custom design in the index or file")
	}
}

func TestDocumentDirectionRoundTrip(t *testing.T) {
	t.Parallel()
	w, _, root, opened, _ := workspace(t)
	ctx := t.Context()
	filename := filepath.Join(root, "Worksheet.fuse")
	source := "---\nfuse: 1\ntitle: Worksheet\ndirection: rtl\ncustom: keep me\n---\n\n1. މުސްކުޅި\n"
	check(t, os.WriteFile(filename, []byte(source), 0600))
	require[app.WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	docs := require[[]model.Document](t)(w.ListDocuments(ctx, opened.Workspace.ID, nil))
	if len(docs) != 1 || docs[0].Direction != model.DirectionRTL {
		t.Fatalf("expected indexed direction rtl, got %+v", docs)
	}

	edit := docs[0]
	edit.Direction = model.DirectionLTR
	updated := require[model.Document](t)(w.UpdateDocument(ctx, edit, edit.Version))
	readFile := func() vault.File {
		t.Helper()
		return require[vault.File](t)(vault.Parse(filename, require[[]byte](t)(os.ReadFile(filename))))
	}
	file := readFile()
	if updated.Direction != model.DirectionLTR || file.Direction() != model.DirectionLTR || file.String("custom") != "keep me" {
		t.Fatalf("direction ltr did not persist: %+v, %q", updated, file.String("direction"))
	}

	copied := require[model.Document](t)(w.DuplicateDocument(ctx, updated.ID))
	if copied.Direction != model.DirectionLTR {
		t.Fatalf("duplicate lost direction: %+v", copied)
	}

	updated.Direction = model.DirectionAuto
	autoDoc := require[model.Document](t)(w.UpdateDocument(ctx, updated, updated.Version))
	file = readFile()
	if autoDoc.Direction != model.DirectionAuto || file.Has("direction") || file.String("custom") != "keep me" {
		t.Fatalf("auto direction should be omitted from frontmatter: %+v, has=%v", autoDoc, file.Has("direction"))
	}

	// Invalid direction is rejected cleanly.
	autoDoc.Direction = model.DocumentDirection("diagonal")
	if _, err := w.UpdateDocument(ctx, autoDoc, autoDoc.Version); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected validation error, got %v", err)
	}
}

func TestDuplicateAndSaveKeepOpaqueFrontmatter(t *testing.T) {
	t.Parallel()
	w, _, root, opened, _ := workspace(t)
	ctx, project := t.Context(), opened.Workspace.ID
	check(t, os.MkdirAll(filepath.Join(root, "Essays"), 0755))
	original := "---\nfuse: 1\ntitle: Monsoon\ntags:\n  - weather\n  - ދިވެހި\nreviewer: Aishath # kept by another tool\nfuse_details:\n  letter:\n    variant: personal\n    recipient: Legacy\ncustom_type_id: legacy-type\n---\n\nRain over the lagoon.\n"
	check(t, os.WriteFile(filepath.Join(root, "Essays", "Monsoon.fuse"), []byte(original), 0600))
	require[model.WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	folders := require[[]model.Folder](t)(w.ListFolders(ctx, project, nil))
	if len(folders) != 1 {
		t.Fatalf("folders = %+v", folders)
	}
	docs := require[[]model.Document](t)(w.ListDocuments(ctx, project, &folders[0].ID))
	if len(docs) != 1 {
		t.Fatalf("documents = %+v", docs)
	}
	source := docs[0]

	copied := require[model.Document](t)(w.DuplicateDocument(ctx, source.ID))
	raw := string(require[[]byte](t)(os.ReadFile(filepath.Join(root, "Essays", "Monsoon (Copy).edzet"))))
	for _, want := range []string{"edzet: 1", "edzet_details:", "title: Monsoon (Copy)", "id: " + copied.ID, "- weather", "- ދިވެހި", "reviewer: Aishath # kept by another tool", "Rain over the lagoon."} {
		if !strings.Contains(raw, want) {
			t.Errorf("duplicate lost %q:\n%s", want, raw)
		}
	}
	if strings.Contains(raw, source.ID) {
		t.Fatal("duplicate kept the source identity")
	}

	source.Body = "Rain over the lagoon, again."
	require[model.Document](t)(w.UpdateDocument(ctx, source, source.Version))
	saved := string(require[[]byte](t)(os.ReadFile(filepath.Join(root, "Essays", "Monsoon.fuse"))))
	for _, want := range []string{"- weather", "reviewer: Aishath # kept by another tool", "fuse: 1", "fuse_details:", "recipient: Legacy", "custom_type_id: legacy-type", "again."} {
		if !strings.Contains(saved, want) {
			t.Errorf("save lost %q:\n%s", want, saved)
		}
	}
	if hits := require[[]model.DocumentMatch](t)(w.SearchDocuments(ctx, "again", nil, 0)); len(hits) != 1 || hits[0].ID != source.ID {
		t.Fatalf("search after save = %+v", hits)
	}
}

func TestVaultMediaListingAndOrphans(t *testing.T) {
	t.Parallel()
	w, _, root, opened, events := workspace(t)
	ctx, project := t.Context(), opened.Workspace.ID
	used := require[string](t)(w.ImportMediaBytes("Cover Art.png", "aW1hZ2U="))
	orphan := require[string](t)(w.ImportMediaBytes("loose.wav", "YXVkaW8="))
	doc := require[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: project, Kind: model.DocumentNote, Title: "Cover",
		Body: "![Cover](" + vault.MediaURL(used) + ")"}))
	items := require[[]model.MediaItem](t)(w.ListMedia(ctx))
	if len(items) != 2 || items[0].Path != used || items[0].Orphan || len(items[0].DocumentIDs) != 1 || items[0].DocumentIDs[0] != doc.ID ||
		items[1].Path != orphan || !items[1].Orphan || items[1].DocumentIDs == nil {
		t.Fatalf("media = %+v", items)
	}
	if err := w.DeleteMedia(ctx, used, false); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("referenced media delete: %v", err)
	}
	before := len(*events)
	check(t, w.DeleteMedia(ctx, orphan, false))
	if len(*events) != before+1 || (*events)[len(*events)-1].Operation != "delete_media" {
		t.Fatal("media deletion did not publish a workspace change")
	}
	if err := w.DeleteMedia(ctx, orphan, true); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("missing media delete: %v", err)
	}
	if err := w.DeleteMedia(ctx, "Cover.edzet", true); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("document delete through media: %v", err)
	}
	check(t, w.DeleteMedia(ctx, used, true))
	if _, err := os.Stat(filepath.Join(root, "Cover.edzet")); err != nil {
		t.Fatalf("media deletion touched a document: %v", err)
	}
	if items := require[[]model.MediaItem](t)(w.ListMedia(ctx)); len(items) != 0 {
		t.Fatalf("media after delete = %+v", items)
	}
}

func TestFolderCardsKeepOrderCountsAndRemoval(t *testing.T) {
	ctx := t.Context()
	first, second := t.TempDir(), t.TempDir()
	check(t, os.WriteFile(filepath.Join(first, "One.fuse"), []byte("---\nfuse: 1\n---\nOne"), 0o644))
	check(t, os.Mkdir(filepath.Join(first, "Notes"), 0o755))
	check(t, os.WriteFile(filepath.Join(first, "Notes", "Two.md.dives"), []byte("Two"), 0o644))
	check(t, os.WriteFile(filepath.Join(first, "Notes", "skip.txt"), []byte("not a document"), 0o644))
	t.Setenv("EDZET_VAULT_DIR", first)
	db := require[*store.Store](t)(store.Open(ctx, t.TempDir()))
	defer db.Close()
	w := app.NewWorkspace(db, nil)
	check(t, w.InitVault(ctx))
	opened := require[model.OpenFolder](t)(w.OpenFolder(ctx, second))
	cards := require[[]model.FolderCard](t)(w.ListFolderCards(ctx))
	if len(cards) != 2 || cards[1].Path != opened.Path || !cards[1].Active || cards[0].Active || cards[0].Documents != 2 || cards[1].Documents != 0 {
		t.Fatalf("cards = %+v", cards)
	}
	// Switching back keeps the order the folders were added in.
	require[model.OpenFolder](t)(w.OpenFolder(ctx, cards[0].Path))
	cards = require[[]model.FolderCard](t)(w.ListFolderCards(ctx))
	if !cards[0].Active || cards[1].Path != opened.Path {
		t.Fatalf("switch reordered cards: %+v", cards)
	}
	firstPath := cards[0].Path
	check(t, w.RemoveFolderCard(ctx, firstPath))
	cards = require[[]model.FolderCard](t)(w.ListFolderCards(ctx))
	if len(cards) != 1 || cards[0].Active || cards[0].Path != opened.Path || w.OpenVaultPath() != "" {
		t.Fatalf("removal activated another folder: %+v", cards)
	}
	t.Setenv("EDZET_VAULT_DIR", "")
	restart := func() {
		t.Helper()
		w = app.NewWorkspace(db, nil)
		check(t, w.InitVault(ctx))
		if w.OpenVaultPath() != "" {
			t.Fatalf("restart opened %q", w.OpenVaultPath())
		}
	}
	restart()
	require[model.OpenFolder](t)(w.OpenFolder(ctx, opened.Path))
	check(t, w.RemoveFolderCard(ctx, opened.Path))
	restart()
	if cards := require[[]model.FolderCard](t)(w.ListFolderCards(ctx)); len(cards) != 0 {
		t.Fatalf("expected empty sidebar, got %+v", cards)
	}
	if _, err := os.Stat(filepath.Join(firstPath, "One.fuse")); err != nil {
		t.Fatalf("removing a card touched its files: %v", err)
	}
	if again := require[model.OpenFolder](t)(w.OpenFolder(ctx, opened.Path)); again.Workspace.ID != opened.Workspace.ID {
		t.Fatal("reopening the removed folder lost its identity")
	}
	if _, err := w.UpdateSettings(ctx, []model.SettingUpdate{{Key: "openVaults", Value: []byte(`[]`)}}); err == nil {
		t.Fatal("generic settings may not edit the card list")
	}
}
