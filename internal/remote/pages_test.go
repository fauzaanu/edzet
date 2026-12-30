package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"edzet/internal/browser/trail"
	"edzet/internal/model"
)

func TestBrowserTrailProjection(t *testing.T) {
	t.Parallel()
	doc := trail.NewDocument()
	root := doc.AddRoot("https://example.invalid/private", "Coral atlas")
	child, err := doc.NavigateFrom(root.ID, "https://example.invalid/private?data=hidden", "")
	if err != nil {
		t.Fatal(err)
	}
	doc.Annotations = []trail.Annotation{{ID: "c1", NodeID: child.ID, Body: "private annotation", PageLevel: true}}
	reply := string(browserPreview(model.Document{Body: trail.SerializeStored(doc)}))
	for _, want := range []string{"Coral atlas", "Untitled page", `"parent":1`, `"active":true`, `"format":"browser"`} {
		if !strings.Contains(reply, want) {
			t.Fatalf("missing %q", want)
		}
	}
	for _, private := range []string{"private", "example.invalid", "hidden", "annotation", "active_node"} {
		if strings.Contains(reply, private) {
			t.Fatal("browser internals leaked")
		}
	}
}

func TestBrowserSessionListPreviewAndOpen(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	f := openFolder(t, w)
	project := f.Workspace.ID
	tr := trail.NewDocument()
	root := tr.AddRoot("https://example.invalid/private", "Coral atlas")
	if metric(model.Document{Kind: model.DocumentBrowser, Body: trail.SerializeStored(tr)}) != "1 page" {
		t.Fatal("incorrect singular page count")
	}
	if _, err := tr.NavigateFrom(root.ID, "https://example.invalid/study", "Research at example.invalid"); err != nil {
		t.Fatal(err)
	}
	d := create(t, w, project, model.DocumentBrowser, trail.SerializeStored(tr))
	opened := false
	s, err := NewSession(w, func(_ context.Context, p, id string) error {
		opened = p == project && id == d.ID
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var list struct{ Files []file }
	if json.Unmarshal(s.Handle(ctx, encode(request{Op: "list"})), &list) != nil || len(list.Files) != 1 {
		t.Fatal("missing Browser file")
	}
	item := list.Files[0]
	if item.ID != d.ID || item.Kind != model.DocumentBrowser || item.Metric != "2 pages" || item.Language != "" {
		t.Fatal("incorrect Browser listing")
	}
	call := func(op string) string { return string(s.Handle(ctx, encode(request{op, project, d.ID}))) }
	preview := call("preview")
	if strings.Contains(preview, "example.invalid") || !strings.Contains(preview, "Coral atlas") || !strings.Contains(preview, "Untitled page") {
		t.Fatal("unexpected saved trail projection")
	}
	for _, op := range []string{"source", "html", "workbook", "pages", "design"} {
		if call(op) != string(failure("denied")) {
			t.Fatalf("Browser allowed %s", op)
		}
	}
	if opened || call("open") != `{"ok":true}` || !opened {
		t.Fatal("only open should navigate to the Browser file")
	}
}

func TestPagesBoundToConnectionProjectVersionAndOrder(t *testing.T) {
	t.Parallel()
	w := workspace(t)
	f := openFolder(t, w)
	project := f.Workspace.ID
	d := create(t, w, project, model.DocumentNote, "test")
	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	data := bytes.Repeat([]byte("a"), pageChunk*2+3)
	peer, cancel := context.WithCancel(t.Context())
	defer cancel()
	ap := activeProject{path: f.Path, project: f.Workspace}
	start := func() {
		r := s.transferPages(peer, ap, d, data)
		if !bytes.Contains(r, []byte(`"format":"pdf"`)) || len(r) > 1<<20 {
			t.Fatal("invalid initial frame")
		}
	}
	next := command{request: request{"chunk", project, d.ID}, Version: d.Version, Offset: pageChunk}
	denied := func(ctx context.Context, q command) {
		if !bytes.Equal(s.Handle(ctx, encode(q)), failure("denied")) {
			t.Fatal("accepted invalid transfer")
		}
	}
	start()
	denied(t.Context(), next)
	for _, offset := range []int{pageChunk, pageChunk * 2} {
		q := next
		q.Offset = offset
		var got struct {
			Data   []byte
			Offset int
		}
		if json.Unmarshal(s.Handle(peer, encode(q)), &got) != nil || got.Offset != offset || !bytes.Equal(got.Data, data[offset:min(len(data), offset+pageChunk)]) {
			t.Fatal("chunk differs")
		}
	}
	denied(peer, next)
	for _, mutate := range []func(*command){func(q *command) { q.ProjectID = "other" }, func(q *command) { q.DocumentID = "other" }, func(q *command) { q.Version++ }, func(q *command) { q.Offset-- }} {
		start()
		q := next
		mutate(&q)
		denied(peer, q)
		denied(peer, next)
	}
	start()
	cancel()
	deadline := time.Now().Add(time.Second)
	for {
		s.mu.Lock()
		cleared := s.pages == nil
		s.mu.Unlock()
		if cleared {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("retained disconnected preview")
		}
		time.Sleep(time.Millisecond)
	}
	peer = t.Context()
	start()
	d.Body = "revision"
	if _, err := w.UpdateDocument(peer, d, d.Version); err != nil {
		t.Fatal(err)
	}
	denied(peer, next)
}
