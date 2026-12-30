package remote

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestHTMLPreview(t *testing.T) {
	t.Parallel()
	w := workspace(t)
	f := openFolder(t, w)
	d := create(t, w, f.Workspace.ID, model.DocumentNote, "# Hello")
	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	req, _ := json.Marshal(map[string]string{"op": "html", "projectId": d.ProjectID, "documentId": d.ID})
	var reply struct {
		OK      bool
		Version int
		HTML    string
	}
	if err = json.Unmarshal(s.Handle(t.Context(), req), &reply); err != nil || !reply.OK || reply.Version != d.Version || !strings.Contains(reply.HTML, "<h1") {
		t.Fatal("missing saved preview", err)
	}
	ap := activeProject{path: f.Path, project: f.Workspace}
	for _, kind := range []model.DocumentKind{model.DocumentBrowser, model.DocumentSpreadsheet, model.DocumentPresentation} {
		other := d
		other.Kind = kind
		if string(s.htmlPreview(t.Context(), ap, other)) != string(failure("denied")) {
			t.Errorf("accepted %s", kind)
		}
	}
	d.Body = strings.Repeat("a", 512<<10+1)
	if string(s.htmlPreview(t.Context(), ap, d)) != string(failure("too_large")) {
		t.Fatal("accepted oversized input")
	}
	openFolder(t, w)
	if string(s.Handle(t.Context(), req)) != string(failure("denied")) {
		t.Fatal("returned stale preview")
	}
}
