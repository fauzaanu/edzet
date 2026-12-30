package remote

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"edzet/internal/app"
	"edzet/internal/browser/trail"
	"edzet/internal/model"
	"edzet/internal/remote/transport"
	"edzet/internal/remote/transport/transporttest"
	"edzet/internal/store"
	"edzet/internal/testutil"
)

var remoteDBTemplate testutil.WorkspaceDBTemplate

func openSeededStore(t testing.TB, dir string) *store.Store {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, "workspace.sqlite")); os.IsNotExist(err) {
		remoteDBTemplate.Seed(t, dir, func(ctx context.Context, d string) error {
			s, err := store.Open(ctx, d)
			if err != nil {
				return err
			}
			return s.Close()
		})
	}
	db, err := store.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func workspace(t *testing.T) *app.Workspace {
	t.Helper()
	db := openSeededStore(t, t.TempDir())
	t.Cleanup(func() { db.Close() })
	return app.NewWorkspace(db, nil)
}

func openFolder(t *testing.T, w *app.Workspace) model.OpenFolder {
	t.Helper()
	f, err := w.OpenFolder(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func create(t *testing.T, w *app.Workspace, p string, kind model.DocumentKind, body string) model.Document {
	t.Helper()
	d, err := w.CreateDocument(t.Context(), model.Document{Title: "ދިވެހި", Body: body, ProjectID: p, Kind: kind})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func (s *Session) testProjectID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastProjectID
}

// Exercise the real SQLite-backed owner, relay and encrypted transport. Only
// the platform-specific editor callback is replaced by an acknowledgement.
func TestEncryptedWorkspace(t *testing.T) {
	t.Parallel()
	w := workspace(t)
	foreign := openFolder(t, w)
	outside := create(t, w, foreign.Workspace.ID, model.DocumentNote, "private")
	f := openFolder(t, w)
	id := f.Workspace.ID
	folder, err := w.CreateFolder(t.Context(), model.Folder{ProjectID: id, Name: "Research"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := w.CreateDocument(t.Context(), model.Document{ProjectID: id, FolderID: &folder.ID, Title: "Journal", Kind: model.DocumentNote, Body: "saved text"})
	if err != nil {
		t.Fatal(err)
	}
	hidden := create(t, w, id, model.DocumentBrowser, "browser session")
	opened := make(chan string, 2)
	navigate := func(ctx context.Context, p, d string) error {
		opened <- p + "/" + d
		return nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := NewSession(nil, navigate); err == nil {
		t.Fatal("accepted nil workspace")
	}
	s, err := NewSession(w, navigate)
	if err != nil {
		t.Fatal(err)
	}
	relay := httptest.NewServer(transport.Relay())
	defer relay.Close()
	url := "ws" + strings.TrimPrefix(relay.URL, "http")
	var key [32]byte
	rand.Read(key[:])
	done := make(chan error, 1)
	go func() { done <- transport.Run(ctx, url, key, s.Handle) }()
	defer func() {
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	}()
	phone, err := transporttest.Dial(ctx, url, key)
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	call := func(op, p, d string) string {
		t.Helper()
		buf, err := phone.Request(ctx, encode(request{op, p, d}))
		if err != nil {
			t.Fatal(err)
		}
		return string(buf)
	}
	list := call("list", "", "")
	var result struct {
		OK        bool
		ProjectID string
		Files     []file
	}
	if json.Unmarshal([]byte(list), &result) != nil || !result.OK || result.ProjectID != id || len(result.Files) != 2 || !strings.Contains(list, doc.ID) || !strings.Contains(list, folder.Name) || !strings.Contains(list, doc.UpdatedAt) ||
		strings.Contains(list, f.Path) || strings.Contains(list, doc.Body) {
		t.Fatal("unexpected list")
	}
	for _, r := range []request{{"open", foreign.Workspace.ID, doc.ID}, {"open", id, outside.ID}, {"preview", id, outside.ID}, {"pages", id, hidden.ID}, {"design", id, hidden.ID}, {"open", id, "../bad"}} {
		if reply := call(r.Op, r.ProjectID, r.DocumentID); reply != string(failure("denied")) {
			t.Fatalf("unexpected reply %s", reply)
		}
	}
	if len(opened) != 0 {
		t.Fatal("unauthorized navigation")
	}
	if reply := call("preview", id, doc.ID); !strings.Contains(reply, "saved text") {
		t.Fatal(reply)
	}
	doc.Body = "updated"
	doc, err = w.UpdateDocument(ctx, doc, doc.Version)
	if err != nil {
		t.Fatal(err)
	}
	if reply := call("preview", id, doc.ID); !strings.Contains(reply, "updated") {
		t.Fatal(reply)
	}
	if reply := call("open", id, doc.ID); reply != `{"ok":true}` || len(opened) != 1 || <-opened != id+"/"+doc.ID {
		t.Fatal(reply)
	}
	if _, err := w.DeleteDocument(ctx, doc.ID, doc.Version); err != nil {
		t.Fatal(err)
	}
	if reply := call("open", id, doc.ID); reply != string(failure("denied")) {
		t.Fatal(reply)
	}
	next := openFolder(t, w)
	if reply := call("open", id, doc.ID); reply != string(failure("denied")) {
		t.Fatalf("stale project accepted: %s", reply)
	}
	nextList := call("list", "", "")
	var nextRes struct {
		OK        bool
		ProjectID string
	}
	if json.Unmarshal([]byte(nextList), &nextRes) != nil || !nextRes.OK || nextRes.ProjectID != next.Workspace.ID {
		t.Fatalf("list did not follow desktop folder switch: %s", nextList)
	}
}

func TestCommandsFailClosed(t *testing.T) {
	t.Parallel()
	w := workspace(t)
	f := openFolder(t, w)
	p := f.Workspace.ID
	d := create(t, w, p, model.DocumentNote, "a"+strings.Repeat("ދ", 33000))
	sheet := create(t, w, p, model.DocumentSpreadsheet, "")
	s, err := NewSession(w, func(context.Context, string, string) error { return errors.New("private editor error") })
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{`{"op":"list","path":"/"}`, `{"op":"list"}{}`, `{"op":"shell"}`, `{"op":"list","projectId":"other"}`, "", strings.Repeat(" ", 5000)} {
		if got := string(s.Handle(t.Context(), []byte(input))); got != string(failure("invalid")) {
			t.Error(got)
		}
	}
	call := func(op, id string) []byte { return s.Handle(t.Context(), encode(request{op, p, id})) }
	if got := call("open", d.ID); string(got) != string(failure("blocked")) {
		t.Error(string(got))
	}
	var sheetReply savedPreview
	if json.Unmarshal(call("preview", sheet.ID), &sheetReply) != nil || sheetReply.Format != "sheets" || len(sheetReply.Sheets) != 1 {
		t.Fatal("missing blank workbook")
	}
	var preview savedPreview
	if json.Unmarshal(call("preview", d.ID), &preview) != nil || !preview.Truncated || len(preview.Blocks) != 1 || len(preview.Blocks[0].Runs) != 1 {
		t.Fatal("invalid preview structure")
	}
	if text := preview.Blocks[0].Runs[0].Text; len(text) != 65535 || !strings.HasPrefix(d.Body, text) {
		t.Fatal("invalid UTF-8 preview boundary")
	}
}

func TestReaderDispatchAndStaleCommands(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	p := f.Workspace.ID
	s, err := NewSession(w, func(context.Context, string, string) error {
		t.Fatal("unexpected navigation")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	note := create(t, w, p, "field_log", "# Synthetic reef")
	sheet := create(t, w, p, model.DocumentSpreadsheet, "")
	browser := create(t, w, p, model.DocumentBrowser, trail.SerializeStored(trail.NewDocument()))
	call := func(op string, d model.Document) string {
		t.Helper()
		return string(s.Handle(ctx, encode(request{op, p, d.ID})))
	}
	if !strings.Contains(call("source", note), "Synthetic reef") || !strings.Contains(call("workbook", sheet), `"format":"sheets"`) || !strings.Contains(call("preview", browser), `"format":"browser"`) {
		t.Fatal("reader did not dispatch to the requested projection")
	}
	search := command{request: request{Op: "search", ProjectID: p}, Message: "reef"}
	if !strings.Contains(string(s.Handle(ctx, encode(search))), note.ID) {
		t.Fatal("missing plugin Markdown search match")
	}
	for _, op := range []string{"html", "source", "workbook", "design", "pages"} {
		if call(op, browser) != string(failure("denied")) {
			t.Fatalf("browser accepted %s", op)
		}
	}
	if call("design", note) != string(failure("denied")) || call("workbook", note) != string(failure("denied")) {
		t.Fatal("accepted unavailable mode")
	}
	css := "p { color: red; }"
	note.HTMLCSS = &css
	note, err = w.UpdateDocument(ctx, note, note.Version)
	if err != nil {
		t.Fatal(err)
	}
	w.SetHTMLDesign(func() bool { return false })
	if call("design", note) != string(failure("denied")) || strings.Contains(string(s.Handle(ctx, []byte(`{"op":"list"}`))), `"design":true`) {
		t.Fatal("disabled design exposed")
	}
	for _, op := range []string{"open", "source", "preview", "pages", "html", "workbook", "create"} {
		q := command{request: request{op, p, note.ID}, Version: note.Version}
		if string(s.Handle(ctx, encode(q))) != string(failure("invalid")) {
			t.Fatalf("unexpected revision accepted by %s", op)
		}
	}
}
