package store

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"

	"edzet/internal/model"
)

func TestUpgradeV1DocumentsAndDependents(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "workspace.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, query := range []string{"PRAGMA foreign_keys = ON", initialMigration, `
		INSERT INTO projects VALUES ('p', 'Project', NULL, 1, 'now', 'now', NULL);
		INSERT INTO style_profiles VALUES ('style', 'p', 'Style', 'formal', '', 1, 'now', 'now', NULL);
		INSERT INTO folders VALUES ('f', 'p', NULL, 'Folder', 2, 3, 'first', 'last', NULL);
		INSERT INTO documents VALUES
		('letter', 'p', 'f', 'letter', 'Letter', 'ސިޓީ', 'style', 3, 5, 'first', 'last', NULL),
		('story', 'p', NULL, 'story', 'Story', 'ވާހަކަ', NULL, 2, 6, 'first', 'last', NULL),
		('deleted', 'p', NULL, 'note', 'Deleted', 'Old note', NULL, 1, 2, 'first', 'last', 'deleted');
		INSERT INTO letter_metadata VALUES ('letter', 'personal', 'Sender', 'Recipient', '2025-01-01', 'Subject', 'Closing');
		INSERT INTO story_outlines VALUES ('story', 'Plot', 'Outline');
		INSERT INTO sections VALUES ('chapter', 'story', 'chapter', 'Chapter', 'Text', 0, 'first', 'last', NULL);
		INSERT INTO revisions VALUES ('r', 'story', 2, 'Saved', 'user', '{"kind":"story","title":"Story","body":"Old text","outline":{"plot":"Plot"},"sections":[]}', 'first');
		PRAGMA user_version = 1;
	`} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	queries := []string{
		"SELECT json_array(id,project_id,folder_id,kind,title,body,style_id,position,version,created_at,updated_at,deleted_at) FROM documents ORDER BY id",
		"SELECT json_array(document_id,variant,sender,recipient,letter_date,subject,closing) FROM letter_metadata",
		"SELECT json_array(document_id,plot,outline) FROM story_outlines",
		"SELECT json_array(id,document_id,kind,title,body,position,created_at,updated_at,deleted_at) FROM sections",
		"SELECT json_array(id,document_id,version,label,source,snapshot_json,created_at) FROM revisions",
		"SELECT sql FROM sqlite_schema WHERE type='index' AND sql IS NOT NULL AND name NOT IN ('content_types_project_name','documents_custom_type','vault_entries_project','ai_usage_created_at','revisions_created','revisions_doc_created','revisions_run','revisions_parent_run','revisions_thread','folders_parent') AND name NOT LIKE 'chat_%' ORDER BY name",
		"SELECT sql FROM sqlite_schema WHERE type='table' AND name NOT IN ('documents','templates','revisions','content_types','vault_entries','vault_roots','ai_usage') AND name NOT LIKE 'documents_fts%' AND name NOT LIKE 'chat_%' ORDER BY name",
	}
	read := func(db *sql.DB, query string) []string {
		t.Helper()
		values, err := list(t.Context(), db, func(row scanner) (string, error) {
			var value string
			err := row.Scan(&value)
			return value, err
		}, query)
		if err != nil {
			t.Fatal(err)
		}
		return values
	}
	before := make([][]string, len(queries))
	for i, query := range queries {
		before[i] = read(db, query)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s := openTestStore(t, dir)
	for i, query := range queries {
		if got := read(s.db, query); !reflect.DeepEqual(got, before[i]) {
			t.Fatalf("migration changed v1 data or schema for %s: got %v, want %v", query, got, before[i])
		}
	}
	ctx := t.Context()
	doc, err := s.GetDocument(ctx, "letter")
	if err != nil || doc.CustomTypeID != nil || doc.Version != 5 {
		t.Fatalf("upgraded letter: %+v, %v", doc, err)
	}
	_, err = s.db.Exec("UPDATE letter_metadata SET document_id = 'missing'")
	wantError(t, model.ErrValidation, classify(err))
	_, err = s.db.Exec("UPDATE documents SET folder_id = 'missing' WHERE id = 'letter'")
	wantError(t, model.ErrValidation, classify(err))
}

func TestCustomTypeSnapshotAndKindChanges(t *testing.T) {
	t.Parallel()
	s := openTestStore(t, t.TempDir())
	ctx := t.Context()
	project, err := s.CreateProject(ctx, model.Project{Name: "Project"})
	if err != nil {
		t.Fatal(err)
	}
	item, err := s.ContentTypes().Create(ctx, model.ContentType{Name: "Report"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := s.CreateDocument(ctx, model.Document{ProjectID: project.ID, Kind: model.DocumentKindCustom, CustomTypeID: &item.ID, Body: "Original"})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.CreateSnapshot(ctx, doc.ID, doc.Version, "Custom", model.RevisionUser)
	if err != nil || saved.Snapshot.CustomTypeID == nil || *saved.Snapshot.CustomTypeID != item.ID || saved.Snapshot.CustomTypeName != "Report" {
		t.Fatalf("custom snapshot: %+v, %v", saved, err)
	}
	doc.Kind, doc.CustomTypeID = model.DocumentLetter, nil
	doc, err = s.UpdateDocument(ctx, doc, doc.Version)
	if err != nil {
		t.Fatal(err)
	}
	letter, err := getLetter(ctx, s.reader(), doc.ID)
	if err != nil || letter.Variant != model.LetterOfficial {
		t.Fatalf("initialized letter: %+v, %v", letter, err)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE letter_metadata SET subject = 'Retain this' WHERE document_id = ?", doc.ID); err != nil {
		t.Fatal(err)
	}
	doc.Kind = model.DocumentStory
	doc, err = s.UpdateDocument(ctx, doc, doc.Version)
	if err != nil {
		t.Fatal(err)
	}
	if outline, err := getOutline(ctx, s.reader(), doc.ID); err != nil || outline.DocumentID != doc.ID {
		t.Fatalf("initialized outline: %+v, %v", outline, err)
	}
	doc, _, err = s.RestoreRevision(ctx, model.RestoreRequest{VersionedID: model.VersionedID{ID: doc.ID, Version: doc.Version}, RevisionID: saved.ID})
	if err != nil || doc.Kind != model.DocumentKindCustom || doc.CustomTypeID == nil || *doc.CustomTypeID != item.ID || doc.Body != "Original" {
		t.Fatalf("restored document: %+v, %v", doc, err)
	}
	doc.Kind, doc.CustomTypeID = model.DocumentLetter, nil
	if _, err := s.UpdateDocument(ctx, doc, doc.Version); err != nil {
		t.Fatal(err)
	}
	if letter, err := getLetter(ctx, s.reader(), doc.ID); err != nil || letter.Subject != "Retain this" {
		t.Fatalf("retained letter: %+v, %v", letter, err)
	}
}
