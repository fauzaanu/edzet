package remote

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/model"
)

type sidebarReply struct {
	OK                          bool
	DocumentID, FolderID, Error string
	Version                     int
}

func sidebarCall(t *testing.T, s *Session, q command, wantError string) sidebarReply {
	t.Helper()
	if q.ProjectID == "" {
		if q.ProjectID == "" {
		q.ProjectID = s.testProjectID()
	}
	}
	data := s.Handle(t.Context(), encode(q))
	var reply sidebarReply
	if json.Unmarshal(data, &reply) != nil || reply.OK != (wantError == "") || reply.Error != wantError {
		t.Fatalf("%s: got %s, expected error %q", q.Op, data, wantError)
	}
	if reply.OK && (reply.Version < 1 || (reply.DocumentID == "") == (reply.FolderID == "")) {
		t.Fatalf("missing target or version: %s", data)
	}
	return reply
}

func TestSidebarActions(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	var selected string
	s, err := NewSession(w, func(_ context.Context, project, id string) error {
		if project != f.Workspace.ID {
			t.Fatal("wrong project")
		}
		selected = id
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s.access = &access{}
	s.access.enabled.Store(true)
	defer s.access.revoke()
	makeItem := func(kind, title, folder string) sidebarReply {
		return sidebarCall(t, s, command{request: request{Op: "create"}, Kind: kind, Message: title, FolderID: folder}, "")
	}
	a := makeItem("folder", "First", "")
	b := makeItem("folder", "Second", "")
	b = sidebarCall(t, s, command{request: request{Op: "rename"}, FolderID: b.FolderID, Version: b.Version, Message: "  Renamed  "}, "")
	b = sidebarCall(t, s, command{request: request{Op: "reorder"}, FolderID: b.FolderID, Version: b.Version, Value: "up"}, "")
	folders, err := w.ListFolders(ctx, s.testProjectID(), nil)
	if err != nil || len(folders) != 2 || folders[0].Name != "Renamed" || folders[0].Version != b.Version {
		t.Fatalf("folder order: %+v %v", folders, err)
	}
	deck := makeItem("presentation", "Deck", a.FolderID)
	if d, p, err := w.GetPresentation(ctx, deck.DocumentID); err != nil || len(p.Slides) != 1 || !strings.Contains(d.Body, "Deck") {
		t.Fatalf("invalid starter deck: %v", err)
	}
	sheet := makeItem("spreadsheet", "Data", a.FolderID)
	if wb, err := w.GetWorkbook(ctx, sheet.DocumentID); err != nil || len(wb.Workbook.Sheets) != 1 {
		t.Fatalf("invalid workbook: %v", err)
	}
	browser := makeItem("browser", "Research", a.FolderID)
	if br, err := w.GetBrowserFile(ctx, browser.DocumentID); err != nil || len(br.Document.Nodes) != 0 {
		t.Fatalf("invalid browser: %v", err)
	}
	note := makeItem("note", "Notes", a.FolderID)
	rows, err := w.ListDocuments(ctx, s.testProjectID(), &a.FolderID)
	if err != nil || len(rows) != 4 || rows[0].ID != deck.DocumentID || rows[3].ID != note.DocumentID {
		t.Fatalf("create order: %v", err)
	}
	d := rows[3]
	d.Body = "saved text"
	d, err = w.UpdateDocument(ctx, d, d.Version)
	if err != nil {
		t.Fatal(err)
	}
	act := func(op, folder, value string) sidebarReply {
		t.Helper()
		r := sidebarCall(t, s, command{request: request{Op: op, DocumentID: d.ID}, Version: d.Version, Message: "Journal", FolderID: folder, Value: value}, "")
		if selected != d.ID {
			t.Fatal("desktop did not follow target")
		}
		selected = ""
		if op != "duplicate" {
			d.Version = r.Version
		}
		return r
	}
	act("rename", "", "")
	copyRow := act("duplicate", "", "")
	act("reorder", "", "down")
	rows, err = w.ListDocuments(ctx, s.testProjectID(), &a.FolderID)
	if err != nil || len(rows) != 5 || rows[3].ID != copyRow.DocumentID || rows[3].Body != d.Body || rows[4].ID != d.ID {
		t.Fatalf("duplicate or reorder failed: %v", err)
	}
	act("move", b.FolderID, "")
	if moved, err := w.GetDocument(ctx, d.ID); err != nil || moved.FolderID == nil || *moved.FolderID != b.FolderID {
		t.Fatalf("move failed: %v", err)
	}
	act("move", "", "")
	if moved, err := w.GetDocument(ctx, d.ID); err != nil || moved.FolderID != nil || moved.Title != "Journal" || moved.Body != d.Body {
		t.Fatalf("move to root failed: %v", err)
	}
}

func TestSidebarBoundaries(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	other := openFolder(t, w)
	outside := create(t, w, other.Workspace.ID, model.DocumentNote, "private")
	foreign, err := w.CreateFolder(ctx, model.Folder{ProjectID: other.Workspace.ID, Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	f := openFolder(t, w)
	d := create(t, w, f.Workspace.ID, model.DocumentNote, "original")
	local, err := w.CreateFolder(ctx, model.Folder{ProjectID: f.Workspace.ID, Name: "Local"})
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSession(w, func(context.Context, string, string) error { t.Fatal("unexpected navigation"); return nil })
	if err != nil {
		t.Fatal(err)
	}
	q := command{request: request{Op: "rename", DocumentID: d.ID}, Message: "New", Version: d.Version}
	sidebarCall(t, s, q, "denied")
	s.access = &access{}
	s.access.enabled.Store(true)
	defer s.access.revoke()
	for _, bad := range []command{
		{request: request{Op: "create", ProjectID: other.Workspace.ID}, Kind: "note", Message: "New"},
		{request: request{Op: "create"}, Kind: "folder", FolderID: local.ID, Message: "Nested"},
		{request: request{Op: "create"}, Kind: "note", FolderID: foreign.ID, Message: "New"},
		{request: request{Op: "create"}, Kind: "unknown", Message: "New"},
		{request: request{Op: "rename"}, FolderID: foreign.ID, Message: "New", Version: foreign.Version},
		{request: request{Op: "move", DocumentID: d.ID}, FolderID: foreign.ID, Version: d.Version},
		{request: request{Op: "duplicate", DocumentID: outside.ID}, Version: outside.Version},
	} {
		sidebarCall(t, s, bad, "denied")
	}
	sidebarCall(t, s, command{request: request{Op: "delete", DocumentID: d.ID}, Version: d.Version}, "invalid")
	sidebarCall(t, s, command{request: request{Op: "create"}, Kind: "note", Message: "  "}, "invalid")
	s.navigate = func(context.Context, string, string) error { return errors.New("dirty") }
	sidebarCall(t, s, q, "blocked")
	s.navigate = func(context.Context, string, string) error {
		d.Body = "desktop edit"
		d, err = w.UpdateDocument(ctx, d, d.Version)
		return err
	}
	sidebarCall(t, s, q, "conflict")
	s.navigate = func(context.Context, string, string) error { t.Fatal("stale request navigated"); return nil }
	sidebarCall(t, s, q, "conflict")
	if _, err := w.DuplicateProjectDocument(ctx, other.Workspace.ID, d.ID, d.Version); err == nil {
		t.Fatal("transaction accepted a foreign source")
	}
	q.Version = d.Version
	dup := command{request: request{Op: "duplicate", DocumentID: d.ID}, Version: d.Version}
	s.navigate = func(context.Context, string, string) error {
		d.Body = "desktop edit during duplicate"
		d, err = w.UpdateDocument(ctx, d, d.Version)
		return err
	}
	sidebarCall(t, s, dup, "conflict")
	if rows, err := w.ListProjectDocuments(ctx, s.testProjectID()); err != nil || len(rows) != 1 {
		t.Fatalf("stale duplicate created a document: %v", err)
	}
	q.Version = d.Version
	s.navigate = func(context.Context, string, string) error { s.access.revoke(); return nil }
	sidebarCall(t, s, q, "denied")
	s.access.enabled.Store(true)
	s.navigate = func(context.Context, string, string) error { openFolder(t, w); return nil }
	sidebarCall(t, s, q, "denied")
	sidebarCall(t, s, command{request: request{Op: "create", ProjectID: f.Workspace.ID}, Kind: "note", Message: "New"}, "denied")
	if saved, err := w.GetDocument(ctx, d.ID); err != nil || saved.Title != d.Title || saved.Body != "desktop edit during duplicate" || saved.Version != d.Version {
		t.Fatalf("desktop work changed: %v", err)
	}
}

func TestSidebarExternalConflict(t *testing.T) {
	t.Parallel()
	w := workspace(t)
	f := openFolder(t, w)
	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	s.access = &access{}
	s.access.enabled.Store(true)
	defer s.access.revoke()
	note := sidebarCall(t, s, command{request: request{Op: "create"}, Kind: "note", Message: "Draft"}, "")
	path := filepath.Join(f.Path, "Draft.edzet")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("new external text"), 0600); err != nil {
		t.Fatal(err)
	}
	sidebarCall(t, s, command{request: request{Op: "rename", DocumentID: note.DocumentID}, Version: note.Version, Message: "Changed"}, "conflict")
	if data, err := os.ReadFile(path); err != nil || string(data) != "new external text" {
		t.Fatalf("external edits lost: %v", err)
	}
}
