package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"edzet/internal/chat"
	"edzet/internal/model"
	"edzet/internal/testutil"
	"github.com/google/uuid"
)

var storeDBTemplate testutil.WorkspaceDBTemplate

func openFreshTestStore(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func openTestStore(t *testing.T, dir string) *Store {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, databaseName)); os.IsNotExist(err) {
		storeDBTemplate.Seed(t, dir, func(ctx context.Context, d string) error {
			s, err := Open(ctx, d)
			if err != nil {
				return err
			}
			return s.Close()
		})
	}
	s, err := Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func wantError(t *testing.T, expected model.ErrorCode, err error) {
	t.Helper()
	if !errors.Is(err, expected) {
		t.Fatalf("wanted %s, got %v", expected, err)
	}
}

func TestMigrationWALForeignKeysAndPermissions(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "workspace #1")
	s := openFreshTestStore(t, dir)
	workspace, err := s.GetWorkspace(ctx)
	if err != nil || !workspace.Ready || workspace.SchemaVersion != schemaVersion {
		t.Fatalf("workspace = %+v, err = %v", workspace, err)
	}

	for pragma, want := range map[string]string{
		"journal_mode": "wal",
		"foreign_keys": "1",
		"busy_timeout": "5000",
	} {
		var got string
		if err := s.db.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
			t.Fatalf("%s = %q, want %q, err = %v", pragma, got, want, err)
		}
	}
	var tables int
	// The search index adds its virtual table and five shadow tables. Chat
	// threads and scheduled follow-ups add six tables.
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'documents_fts%'").Scan(&tables); err != nil || tables != 22 {
		t.Fatalf("schema has %d tables, err = %v", tables, err)
	}
	if got := s.db.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("writer max open connections = %d, want 1", got)
	}
	if s.readDB == nil {
		t.Fatal("expected readDB pool to be initialized")
	}
	if got := s.readDB.Stats().MaxOpenConnections; got < 4 {
		t.Fatalf("reader max open connections = %d, want >= 4", got)
	}
	for pragma, want := range map[string]string{
		"query_only":   "1",
		"foreign_keys": "1",
		"busy_timeout": "5000",
	} {
		var got string
		if err := s.readDB.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
			t.Fatalf("readDB %s = %q, want %q, err = %v", pragma, got, want, err)
		}
	}
	if runtime.GOOS != "windows" {
		for path, mode := range map[string]os.FileMode{
			dir:                                    0700,
			filepath.Join(dir, "workspace.sqlite"): 0600,
			filepath.Join(dir, "workspace.sqlite-wal"): 0600,
			filepath.Join(dir, "workspace.sqlite-shm"): 0600,
		} {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != mode {
				t.Fatalf("%s mode = %o, want %o", path, got, mode)
			}
		}
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO folders (id, project_id, name, position, version, created_at, updated_at)
		VALUES ('folder', 'absent', '', 0, 1, '', '')`)
	wantError(t, model.ErrValidation, classify(err))
}

func TestRejectsUnknownSchemaAndRollsBackBrokenMigration(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openFreshTestStore(t, dir)
	if _, err := s.db.ExecContext(t.Context(), "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	other, err := Open(t.Context(), dir)
	if other != nil {
		_ = other.Close()
	}
	wantError(t, model.ErrUnavailable, err)

	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "workspace.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	broken := &Store{db: db}
	if _, err := broken.db.Exec("CREATE TABLE templates (id TEXT)"); err != nil {
		t.Fatal(err)
	}
	// The collision occurs after several tables were created inside the migration.
	if err := broken.migrate(t.Context()); err == nil {
		t.Fatal("expected migration collision")
	}
	var version int
	if err := broken.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 0 {
		t.Fatalf("version = %d, err = %v", version, err)
	}
	var tables int
	if err := broken.db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE type = 'table'").Scan(&tables); err != nil || tables != 1 {
		t.Fatalf("expected only the original table, got %d, err = %v", tables, err)
	}
}

func TestWorkspaceCRUDVersionsAndVisibility(t *testing.T) {
	t.Parallel()
	s := openTestStore(t, t.TempDir())
	ctx := t.Context()
	p := createProject(t, s, "މަޝްރޫޢު")
	other := createProject(t, s, "Other")
	p.Name = "Updated"
	p, err := s.UpdateProject(ctx, p, 1)
	if err != nil || p.Version != 2 {
		t.Fatalf("project = %+v, err = %v", p, err)
	}
	_, err = s.UpdateProject(ctx, p, 1)
	wantError(t, model.ErrConflict, err)
	projects, err := s.ListProjects(ctx)
	if err != nil || len(projects) != 2 {
		t.Fatalf("projects = %+v, err = %v", projects, err)
	}

	parent := createFolder(t, s, p.ID, nil)
	child := createFolder(t, s, p.ID, &parent.ID)
	parent.ParentID = &child.ID
	_, err = s.UpdateFolder(ctx, parent, 1)
	wantError(t, model.ErrValidation, err)
	_, err = s.CreateFolder(ctx, model.Folder{ProjectID: other.ID, ParentID: &parent.ID})
	wantError(t, model.ErrValidation, err)
	folders, err := s.ListFolders(ctx, p.ID, &parent.ID)
	if err != nil || len(folders) != 1 || folders[0].ID != child.ID {
		t.Fatalf("folders = %+v, err = %v", folders, err)
	}

	doc := createDocument(t, s, p.ID, &child.ID, model.DocumentNote)
	doc.Body = "ދިވެހި (Edzet)"
	doc, err = s.UpdateDocument(ctx, doc, 1)
	if err != nil || doc.Version != 2 || doc.Body != "ދިވެހި (Edzet)" {
		t.Fatalf("document = %+v, err = %v", doc, err)
	}
	_, err = s.UpdateDocument(ctx, doc, 1)
	wantError(t, model.ErrConflict, err)
	if err := s.DeleteFolder(ctx, parent.ID, 1); err != nil {
		t.Fatal(err)
	}
	_, err = s.GetFolder(ctx, child.ID)
	wantError(t, model.ErrNotFound, err)
	_, err = s.GetDocument(ctx, doc.ID)
	wantError(t, model.ErrNotFound, err)
	var retained int
	if err := s.db.QueryRow("SELECT count(*) FROM documents WHERE id = ? AND deleted_at IS NULL", doc.ID).Scan(&retained); err != nil || retained != 1 {
		t.Fatalf("hidden document retained = %d, err = %v", retained, err)
	}
}

// Legacy letter, outline and section rows have no editing services, but
// snapshots still capture them so older documents keep their history.
func TestDocumentAggregateAndImmutableHistory(t *testing.T) {
	t.Parallel()
	s := openTestStore(t, t.TempDir())
	ctx := t.Context()
	p := createProject(t, s, "Writing")
	letter := createDocument(t, s, p.ID, nil, model.DocumentLetter)
	m, err := getLetter(ctx, s.reader(), letter.ID)
	if err != nil || m.Variant != model.LetterOfficial {
		t.Fatalf("letter = %+v, err = %v", m, err)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE letter_metadata SET subject = 'Keep', variant = 'personal' WHERE document_id = ?", letter.ID); err != nil {
		t.Fatal(err)
	}
	saved, err := s.CreateSnapshot(ctx, letter.ID, letter.Version, "Letter", model.RevisionUser)
	if err != nil || saved.Snapshot.Letter == nil || saved.Snapshot.Letter.Subject != "Keep" {
		t.Fatalf("letter snapshot = %+v, err = %v", saved, err)
	}

	story := createDocument(t, s, p.ID, nil, model.DocumentStory)
	if _, err := s.db.ExecContext(ctx, "UPDATE story_outlines SET plot = 'Plot' WHERE document_id = ?", story.ID); err != nil {
		t.Fatal(err)
	}
	now := timestamp()
	if _, err := s.db.ExecContext(ctx, "INSERT INTO sections ("+sectionColumns+") VALUES ('chapter-1', ?, 'chapter', '', 'First', 0, ?, ?, NULL)", story.ID, now, now); err != nil {
		t.Fatal(err)
	}
	revision, err := s.CreateSnapshot(ctx, story.ID, story.Version, "Before editing", model.RevisionUser)
	if err != nil || len(revision.Snapshot.Sections) != 1 || revision.Snapshot.Outline.Plot != "Plot" {
		t.Fatalf("revision = %+v, err = %v", revision, err)
	}
	if err := s.DeleteDocument(ctx, story.ID, story.Version); err != nil {
		t.Fatal(err)
	}
	stored, err := s.GetRevision(ctx, revision.ID)
	if err != nil || len(stored.Snapshot.Sections) != 1 || stored.Snapshot.Sections[0].Body != "First" || stored.Version != story.Version {
		t.Fatalf("stored revision = %+v, err = %v", stored, err)
	}
}

func TestSeedsAndSettingsSurviveReopen(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTestStore(t, dir)
	ctx := t.Context()
	var styles int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM style_profiles").Scan(&styles); err != nil || styles != 4 {
		t.Fatalf("legacy styles = %d, err = %v", styles, err)
	}
	templates, err := s.Templates().List(ctx, nil)
	if err != nil || len(templates) != 6 {
		t.Fatalf("templates = %+v, err = %v", templates, err)
	}
	for _, template := range templates {
		if _, err := uuid.Parse(template.ID); err != nil {
			t.Fatal(err)
		}
		if err := validateTemplate(template); err != nil {
			t.Fatalf("invalid seed %s: %v", template.Name, err)
		}
		var snapshot model.DocumentSnapshot
		if err := json.Unmarshal(template.Content, &snapshot); err != nil || !strings.HasPrefix(snapshot.Body, "# ") {
			t.Fatalf("starter %s has no Markdown body: %q, %v", template.Name, snapshot.Body, err)
		}
	}
	styleID := seedID("style", string(model.RegisterHighest))
	if _, err := s.db.ExecContext(ctx, "UPDATE style_profiles SET instructions = 'Custom style' WHERE id = ?", styleID); err != nil {
		t.Fatal(err)
	}
	template := templates[0]
	template.Name = "Custom template"
	if _, err := s.Templates().Update(ctx, template, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.Templates().Delete(ctx, templates[1].ID, 1); err != nil {
		t.Fatal(err)
	}

	_, err = s.UpdateSetting(ctx, "token", json.RawMessage(`"example"`), 0)
	wantError(t, model.ErrValidation, err)
	_, err = s.UpdateSetting(ctx, model.SettingFontSize, json.RawMessage(`200`), 0)
	wantError(t, model.ErrValidation, err)
	_, err = s.UpdateSetting(ctx, model.SettingFontSize, json.RawMessage(`22`), 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.UpdateSetting(ctx, model.SettingFontSize, json.RawMessage(`24`), 0)
	wantError(t, model.ErrConflict, err)
	if _, err := s.UpdateSetting(ctx, model.SettingDhivehiFontFamily, json.RawMessage(`"A_Waheed"`), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateSetting(ctx, model.SettingEnglishFontFamily, json.RawMessage(`""`), 0); err != nil {
		t.Fatal(err)
	}
	_, err = s.UpdateSetting(ctx, model.SettingDhivehiFontFamily, json.RawMessage(`"Bad;Font"`), 1)
	wantError(t, model.ErrValidation, err)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := openTestStore(t, dir)
	var instructions string
	if err := reopened.db.QueryRowContext(ctx, "SELECT instructions FROM style_profiles WHERE id = ?", styleID).Scan(&instructions); err != nil || instructions != "Custom style" {
		t.Fatalf("reopened style = %q, err = %v", instructions, err)
	}
	template, err = reopened.Templates().Get(ctx, template.ID)
	if err != nil || template.Version != 2 || template.Name != "Custom template" {
		t.Fatalf("reopened template = %+v, err = %v", template, err)
	}
	_, err = reopened.Templates().Get(ctx, templates[1].ID)
	wantError(t, model.ErrNotFound, err)
	setting, err := reopened.GetSetting(ctx, model.SettingFontSize)
	if err != nil || setting.Version != 1 || string(setting.Value) != "22" {
		t.Fatalf("reopened setting = %+v, err = %v", setting, err)
	}
	listed, err := reopened.ListSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	listedByKey := make(map[model.SettingKey]model.Setting, len(listed))
	for _, item := range listed {
		listedByKey[item.Key] = item
	}
	if dv := listedByKey[model.SettingDhivehiFontFamily]; string(dv.Value) != `"A_Waheed"` || dv.Version != 1 {
		t.Fatalf("dhivehiFontFamily = %+v", dv)
	}
	if en := listedByKey[model.SettingEnglishFontFamily]; string(en.Value) != `""` || en.Version != 1 {
		t.Fatalf("englishFontFamily = %+v", en)
	}
}

func createProject(t *testing.T, s *Store, name string) model.Project {
	t.Helper()
	p, err := s.CreateProject(t.Context(), model.Project{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func createFolder(t *testing.T, s *Store, projectID string, parentID *string) model.Folder {
	t.Helper()
	folder, err := s.CreateFolder(t.Context(), model.Folder{ProjectID: projectID, ParentID: parentID})
	if err != nil {
		t.Fatal(err)
	}
	return folder
}

func createDocument(t *testing.T, s *Store, projectID string, folderID *string, kind model.DocumentKind) model.Document {
	t.Helper()
	doc, err := s.CreateDocument(t.Context(), model.Document{ProjectID: projectID, FolderID: folderID, Kind: kind})
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestOneOfTwoConcurrentEditsWins(t *testing.T) {
	t.Parallel()
	s := openTestStore(t, t.TempDir())
	p := createProject(t, s, "Original")
	results := make(chan error, 2)
	for _, name := range []string{"First", "Second"} {
		go func() {
			candidate := p
			candidate.Name = name
			_, err := s.UpdateProject(context.Background(), candidate, 1)
			results <- err
		}()
	}
	first, second := <-results, <-results
	if first == nil {
		wantError(t, model.ErrConflict, second)
	} else if second == nil {
		wantError(t, model.ErrConflict, first)
	} else {
		t.Fatalf("both edits failed: %v, %v", first, second)
	}
}

func TestEnglishSeedsReplaceUneditedLegacyStarters(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTestStore(t, dir)
	ctx := t.Context()
	legacyLetter := `{"kind":"letter","body":"","sections":[],"letter":{"variant":"official"}}`
	edited := seedID("template", "note")
	if _, err := s.db.ExecContext(ctx, `
		UPDATE style_profiles SET name = 'އެންމެ މާތް' WHERE id = ?;`, seedID("style", string(model.RegisterHighest))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE templates SET name = 'ރަސްމީ ސިޓީ', kind = 'letter', content_json = ? WHERE id = ?`,
		legacyLetter, seedID("template", "official-letter")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE templates SET name = 'Mine', version = 2 WHERE id = ?`, edited); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "PRAGMA user_version = 6"); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	reopened := openTestStore(t, dir)
	var style string
	if err := reopened.db.QueryRowContext(ctx, "SELECT name FROM style_profiles WHERE id = ?", seedID("style", string(model.RegisterHighest))).Scan(&style); err != nil || style != "Formal" {
		t.Fatalf("style = %q, err = %v", style, err)
	}
	letter, err := reopened.Templates().Get(ctx, seedID("template", "official-letter"))
	if err != nil || letter.Name != "Letter" || letter.Kind != model.DocumentNote || validateTemplate(letter) != nil {
		t.Fatalf("letter = %+v, err = %v", letter, err)
	}
	mine, err := reopened.Templates().Get(ctx, edited)
	if err != nil || mine.Name != "Mine" {
		t.Fatalf("edited template = %+v, err = %v", mine, err)
	}
}

func TestSQLiteFileURI(t *testing.T) {
	t.Parallel()
	query := url.Values{}
	query.Add("_pragma", "busy_timeout(3000)")
	query.Add("_pragma", "foreign_keys(1)")
	query.Add("_pragma", "journal_mode(WAL)")
	encoded := query.Encode()

	cases := []struct {
		name string
		path string
		want string
	}{
		{
			name: "windows drive path",
			path: `C:\Users\fauza\AppData\Local\Edzet\workspace.db`,
			want: "file:///C:/Users/fauza/AppData/Local/Edzet/workspace.db?" + encoded,
		},
		{
			name: "windows forward slash drive path",
			path: "C:/Users/fauza/AppData/Local/Edzet/workspace.db",
			want: "file:///C:/Users/fauza/AppData/Local/Edzet/workspace.db?" + encoded,
		},
		{
			name: "windows drive path with spaces hash percent question",
			path: `D:\The Work Never ends\100% #1?\workspace.db`,
			want: "file:///D:/The%20Work%20Never%20ends/100%25%20%231%3F/workspace.db?" + encoded,
		},
		{
			name: "windows unc path",
			path: `\\pineapple\Kingston\docs\workspace.db`,
			want: "file:////pineapple/Kingston/docs/workspace.db?" + encoded,
		},
		{
			name: "posix path with spaces and hash",
			path: "/Users/alice/My Vault #1/workspace.db",
			want: "file:///Users/alice/My%20Vault%20%231/workspace.db?" + encoded,
		},
		{
			name: "in-memory database",
			path: ":memory:",
			want: "file::memory:?" + encoded,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := sqliteFileURI(tc.path, query)
			if got != tc.want {
				t.Fatalf("sqliteFileURI(%q) = %q, want %q", tc.path, got, tc.want)
			}
			parsed, err := url.Parse(got)
			if err != nil {
				t.Fatalf("url.Parse(%q): %v", got, err)
			}
			if parsed.Host != "" {
				t.Fatalf("sqliteFileURI(%q) produced non-empty URI authority %q in %q", tc.path, parsed.Host, got)
			}
		})
	}

	// Verify SQLite parses the in-memory URI and rejects non-empty authority forms.
	memDB, err := sql.Open("sqlite", sqliteFileURI(":memory:", query))
	if err != nil {
		t.Fatal(err)
	}
	defer memDB.Close()
	var fk int
	if err := memDB.QueryRowContext(t.Context(), "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("in-memory PRAGMA foreign_keys = %d, err = %v", fk, err)
	}
}

func TestOpenStoreWithSpecialDirectoryNames(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	for _, folder := range []string{
		"The Work Never ends #1",
		"100% ready #2",
		"ދިވެހި #3",
	} {
		t.Run(folder, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), folder)
			s := openTestStore(t, dir)
			for pragma, want := range map[string]string{
				"journal_mode": "wal",
				"foreign_keys": "1",
				"busy_timeout": "5000",
			} {
				var got string
				if err := s.db.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
					t.Fatalf("%s = %q, want %q, err = %v", pragma, got, want, err)
				}
			}
		})
	}
}

func TestRetiredStyleAssignmentsStayInert(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTestStore(t, dir)
	ctx := t.Context()
	project, err := s.CreateProject(ctx, model.Project{Name: "Legacy"})
	if err != nil {
		t.Fatal(err)
	}
	document, err := s.CreateDocument(ctx, model.Document{ProjectID: project.ID, Kind: model.DocumentNote, Title: "Old"})
	if err != nil {
		t.Fatal(err)
	}
	styleID := seedID("style", string(model.RegisterFormal))
	// A style deleted by an older build still satisfies the foreign key.
	if _, err := s.db.ExecContext(ctx, `UPDATE style_profiles SET deleted_at = updated_at WHERE id = ?1`, styleID); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"UPDATE documents SET style_id = ?", "UPDATE projects SET default_style_id = ?"} {
		if _, err := s.db.ExecContext(ctx, query, styleID); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.Close()
	s = openTestStore(t, dir)
	revision, err := s.CreateSnapshot(ctx, document.ID, document.Version, "Legacy", model.RevisionUser)
	if err != nil {
		t.Fatal(err)
	}
	document.Body, document.StyleID = "Edited", nil
	document, err = s.UpdateDocument(ctx, document, document.Version)
	if err != nil || document.StyleID == nil || *document.StyleID != styleID {
		t.Fatalf("update = %+v, %v", document, err)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE revisions SET snapshot_json = json_set(snapshot_json, '$.styleId', 'unknown-style') WHERE id = ?`, revision.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.RestoreRevision(ctx, model.RestoreRequest{VersionedID: model.VersionedID{ID: document.ID, Version: document.Version}, RevisionID: revision.ID}); err != nil {
		t.Fatal(err)
	}
	project.Name = "Renamed"
	project, err = s.UpdateProject(ctx, project, project.Version)
	if err != nil || project.DefaultStyleID == nil || *project.DefaultStyleID != styleID {
		t.Fatalf("project = %+v, %v", project, err)
	}
}

// A version 11 workspace gains the chat tables and keeps its rows.
func TestChatThreadsMigrationKeepsExistingRows(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTestStore(t, dir)
	ctx := t.Context()
	project, err := s.CreateProject(ctx, model.Project{Name: "Vault"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := s.CreateDocument(ctx, model.Document{ProjectID: project.ID, Title: "Letter", Kind: model.DocumentNote, Body: "ސިޓީ"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO ai_usage (id, harness, model, prompt_chars, status, created_at)
		VALUES ('run-1', 'claude', 'haiku', 12, 'done', '2026-01-01T00:00:00.000000000Z')`); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"chat_schedules", "chat_imports", "chat_subagents", "chat_thread_sessions", "chat_messages", "chat_threads"} {
		if _, err := s.db.ExecContext(ctx, "DROP TABLE "+table); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.ExecContext(ctx, "PRAGMA user_version = 11"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded := openTestStore(t, dir)
	workspace, err := upgraded.GetWorkspace(ctx)
	if err != nil || !workspace.Ready || workspace.SchemaVersion != schemaVersion {
		t.Fatalf("workspace = %+v, %v", workspace, err)
	}
	kept, err := upgraded.GetDocument(ctx, doc.ID)
	if err != nil || kept.Body != "ސިޓީ" || kept.Version != doc.Version || kept.ProjectID != project.ID {
		t.Fatalf("document = %+v, %v", kept, err)
	}
	var usage int
	if err := upgraded.db.QueryRowContext(ctx, "SELECT prompt_chars FROM ai_usage WHERE id = 'run-1'").Scan(&usage); err != nil || usage != 12 {
		t.Fatalf("usage = %d, %v", usage, err)
	}
	rows, err := upgraded.db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("the upgrade left invalid foreign keys")
	}
	var enabled bool
	thread, err := upgraded.CreateChatThread(ctx, chat.Thread{ProjectID: project.ID, SubagentsOn: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := upgraded.db.QueryRowContext(ctx, "SELECT subagents_enabled FROM chat_threads WHERE id = ?", thread.ID).Scan(&enabled); err != nil || !enabled {
		t.Fatalf("subagents_enabled = %v, %v", enabled, err)
	}
	// The column default is on.
	if _, err := upgraded.db.ExecContext(ctx, `INSERT INTO chat_threads (id, project_id, root_thread_id, created_at, updated_at)
		VALUES ('raw', ?, 'raw', 'now', 'now')`, project.ID); err != nil {
		t.Fatal(err)
	}
	if err := upgraded.db.QueryRowContext(ctx, "SELECT subagents_enabled FROM chat_threads WHERE id = 'raw'").Scan(&enabled); err != nil || !enabled {
		t.Fatalf("default subagents_enabled = %v, %v", enabled, err)
	}
}
