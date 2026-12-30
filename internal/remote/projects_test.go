package remote

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestProjectsListNeverLeaksPathsAndDeduplicates(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	first := openFolder(t, w)
	second := openFolder(t, w)
	create(t, w, second.Workspace.ID, model.DocumentNote, "hello")

	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}

	// Extra fields rejected.
	if got := string(s.Handle(ctx, encode(command{request: request{Op: "projects", ProjectID: second.Workspace.ID}}))); got != string(failure("invalid")) {
		t.Fatalf("projects accepted extra projectId: %s", got)
	}

	raw := s.Handle(ctx, []byte(`{"op":"projects"}`))
	text := string(raw)
	if strings.Contains(text, first.Path) || strings.Contains(text, second.Path) || strings.Contains(text, filepath.Dir(first.Path)) {
		t.Fatalf("projects response leaked host filesystem path: %s", text)
	}
	var resp struct {
		OK              bool            `json:"ok"`
		ActiveProjectID string          `json:"activeProjectId"`
		Projects        []remoteProject `json:"projects"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil || !resp.OK {
		t.Fatalf("invalid projects response: err=%v body=%s", err, text)
	}
	if resp.ActiveProjectID != second.Workspace.ID || len(resp.Projects) != 2 {
		t.Fatalf("unexpected projects list: %+v", resp)
	}
	activeCount := 0
	for _, p := range resp.Projects {
		if p.Active {
			activeCount++
			if p.ID != second.Workspace.ID || p.Name != second.Workspace.Name {
				t.Fatalf("wrong active project: %+v", p)
			}
		}
	}
	if activeCount != 1 {
		t.Fatalf("expected 1 active project, got %d", activeCount)
	}

	// Removing a directory from disk excludes it from known projects.
	if err := os.RemoveAll(first.Path); err != nil {
		t.Fatal(err)
	}
	raw2 := s.Handle(ctx, []byte(`{"op":"projects"}`))
	var resp2 struct {
		OK       bool            `json:"ok"`
		Projects []remoteProject `json:"projects"`
	}
	if err := json.Unmarshal(raw2, &resp2); err != nil || !resp2.OK || len(resp2.Projects) != 1 {
		t.Fatalf("missing folder was not filtered out: %s", raw2)
	}
}

func TestSwitchProjectSecurityAndCapabilityErrors(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w := workspace(t)
	first := openFolder(t, w)
	firstDoc := create(t, w, first.Workspace.ID, model.DocumentNote, "doc one")
	second := openFolder(t, w)

	s, err := NewSession(w, func(context.Context, string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	s.access = &access{}

	// Unauthenticated (actions disabled) cannot switch projects.
	if got := string(s.Handle(ctx, encode(command{request: request{Op: "switchProject", ProjectID: first.Workspace.ID}}))); got != string(failure("denied")) {
		t.Fatalf("disabled access allowed switchProject: %s", got)
	}
	s.access.enabled.Store(true)

	// Extra fields rejected.
	if got := string(s.Handle(ctx, encode(command{request: request{Op: "switchProject", ProjectID: first.Workspace.ID, DocumentID: firstDoc.ID}}))); got != string(failure("invalid")) {
		t.Fatalf("switchProject accepted extra field: %s", got)
	}

	// Arbitrary filesystem paths and unknown IDs are strictly denied.
	outsideDir := t.TempDir()
	for _, badID := range []string{"", "/etc/passwd", outsideDir, first.Path, "unknown-id"} {
		got := string(s.Handle(ctx, encode(command{request: request{Op: "switchProject", ProjectID: badID}})))
		if got != string(failure("denied")) {
			t.Fatalf("switchProject(%q) = %s, want denied", badID, got)
		}
	}

	// Switching to already active project succeeds without invoking SwitchProject hook.
	switchCalls := 0
	s.switchProject = func(ctx context.Context, path string) (model.OpenFolder, error) {
		switchCalls++
		return w.OpenFolder(ctx, path)
	}
	sameReply := s.Handle(ctx, encode(command{request: request{Op: "switchProject", ProjectID: second.Workspace.ID}}))
	if !strings.Contains(string(sameReply), `"ok":true`) || switchCalls != 0 {
		t.Fatalf("already-active switch unexpected: calls=%d reply=%s", switchCalls, sameReply)
	}

	// ErrSwitchBlocked maps to failure("blocked").
	s.switchProject = func(context.Context, string) (model.OpenFolder, error) {
		return model.OpenFolder{}, ErrSwitchBlocked
	}
	if got := string(s.Handle(ctx, encode(command{request: request{Op: "switchProject", ProjectID: first.Workspace.ID}}))); got != string(failure("blocked")) {
		t.Fatalf("ErrSwitchBlocked mapped to %s, want blocked", got)
	}

	// Valid switch succeeds and switches active desktop project.
	s.switchProject = func(ctx context.Context, path string) (model.OpenFolder, error) {
		switchCalls++
		return w.OpenFolder(ctx, path)
	}
	okReply := s.Handle(ctx, encode(command{request: request{Op: "switchProject", ProjectID: first.Workspace.ID}}))
	var switched struct {
		OK          bool   `json:"ok"`
		ProjectID   string `json:"projectId"`
		ProjectName string `json:"projectName"`
	}
	if json.Unmarshal(okReply, &switched) != nil || !switched.OK || switched.ProjectID != first.Workspace.ID || switched.ProjectName != first.Workspace.Name || switchCalls != 1 {
		t.Fatalf("valid switch failed: calls=%d body=%s", switchCalls, okReply)
	}
	if strings.Contains(string(okReply), first.Path) {
		t.Fatalf("switchProject leaked host path: %s", okReply)
	}

	// Legacy peer (no "projects" cap) receives "denied" for stale projectId.
	if got := string(s.Handle(ctx, encode(command{request: request{Op: "docState", ProjectID: second.Workspace.ID, DocumentID: firstDoc.ID}}))); got != string(failure("denied")) {
		t.Fatalf("legacy peer stale project got %s, want denied", got)
	}

	// Peer with "projects" cap receives "project_changed" for stale projectId.
	peerCtx, cancelPeer := context.WithCancel(ctx)
	defer cancelPeer()
	s.Handle(peerCtx, []byte(`{"op":"list","caps":["projects"]}`))
	if got := string(s.Handle(peerCtx, encode(command{request: request{Op: "docState", ProjectID: second.Workspace.ID, DocumentID: firstDoc.ID}}))); got != string(failure("project_changed")) {
		t.Fatalf("projects-capable peer stale project got %s, want project_changed", got)
	}
	if got := string(s.Handle(peerCtx, encode(command{request: request{Op: "open", ProjectID: second.Workspace.ID, DocumentID: firstDoc.ID}}))); got != string(failure("project_changed")) {
		t.Fatalf("projects-capable peer stale open got %s, want project_changed", got)
	}
}
