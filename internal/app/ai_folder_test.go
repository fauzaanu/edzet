package app

import (
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/chat"
	"edzet/internal/model"
)

// A chat in a blank folder knows the folder and runs inside it, with or without
// a project in the request.
func TestChatRunWorksInTheFolderOnScreen(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, first, _ := spreadsheetWorkspace(t)
	a := &AI{workspace: w}
	run := func(scope ai.Scope) ai.Request {
		t.Helper()
		request, err := a.chatRun(ctx, ChatRequest{Scope: scope, Harness: "claude", Message: "Write a letter"})
		if err != nil {
			t.Fatal(err)
		}
		return request
	}
	check := func(request ai.Request, id, name, path string) {
		t.Helper()
		if request.Scope.ProjectID != id || request.Dir != path {
			t.Fatalf("run scope=%q dir=%q, want %q in %q", request.Scope.ProjectID, request.Dir, id, path)
		}
		for _, want := range []string{
			`Active folder: "` + name + `" (project=` + id + ")",
			`Working directory: "` + path + `"`,
			"Open document: none.", "Workspace rules (mandatory):",
		} {
			if !strings.Contains(request.Prompt, want) {
				t.Errorf("prompt lacks %q:\n%s", want, request.Prompt)
			}
		}
	}
	check(run(ai.Scope{ProjectID: first.Workspace.ID}), first.Workspace.ID, first.Name, first.Path)
	check(run(ai.Scope{}), first.Workspace.ID, first.Name, first.Path)

	second, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	check(run(ai.Scope{}), second.Workspace.ID, second.Name, second.Path)
	// A chat still scoped to another sidebar folder stays in that folder.
	check(run(ai.Scope{ProjectID: first.Workspace.ID}), first.Workspace.ID, first.Name, first.Path)

	// A folder taken off the sidebar is no longer a place to work in.
	if err := w.RemoveFolderCard(ctx, first.Path); err != nil {
		t.Fatal(err)
	}
	removed := run(ai.Scope{ProjectID: first.Workspace.ID})
	if removed.Dir != "" || strings.Contains(removed.Prompt, "Working directory") {
		t.Fatalf("run in a removed folder: dir=%q\n%s", removed.Dir, removed.Prompt)
	}
}

func TestBrowserGuidanceFollowsChatPermissions(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, folder, _ := spreadsheetWorkspace(t)
	a := &AI{workspace: w}
	access := ai.BrowserInteractive
	a.SetBrowserAccess(func() ai.BrowserAccess { return access })
	project := folder.Workspace.ID
	for _, withDocument := range []bool{false, true} {
		var id string
		if withDocument {
			id = must[model.Document](t)(w.CreateDocument(ctx, model.Document{ProjectID: project, Kind: model.DocumentNote, Title: "Poetry"})).ID
		}
		for _, harness := range []string{"codex", "claude", "antigravity", "openrouter"} {
			request := ChatRequest{Scope: ai.Scope{ProjectID: project, DocumentID: id}, Harness: harness, Message: "މިހާރުގެ އަގަކީ ކޮބާ؟"}
			run := must[ai.Request](t)(a.chatRunFor(ctx, request, threadTurn{threadID: "chat"}))
			for _, want := range []string{
				"inside Edzet", "any language", "even when implicit", "signed-in sites", "web research",
				"source lookup", "online verification", "offline", "edzet_browser_status first", "provider or harness search", "engine.installed",
				"not_installed", "without prompting", "allowAIAccess", "edzet_browser_open", "no file", "creating one",
				"projectId", "documentId", "tabId", "edzet_browser_navigate", "edzet_browser_snapshot",
				"edzet_browser_act", "cite visited URLs", "preserve Trails", request.Message,
			} {
				if !strings.Contains(run.Prompt, want) {
					t.Errorf("%s chat document=%q lacks %q", harness, id, want)
				}
			}
		}
	}
	writer := must[ai.Request](t)(a.childRun(ctx, chat.Thread{ProjectID: project}, "general", "Compare prices", ai.Harness{ID: "claude"}))
	if writer.ReadOnly || !strings.Contains(writer.Prompt, "edzet_browser_open") {
		t.Fatal("writable child lacks the browser workflow")
	}
	for _, role := range []string{"research", "review"} {
		for _, access = range []ai.BrowserAccess{ai.BrowserInteractive, ai.BrowserReadOnly, ai.BrowserDisabled} {
			child := must[ai.Request](t)(a.childRun(ctx, chat.Thread{ProjectID: project}, role, "inspect tabs", ai.Harness{ID: "codex"}))
			if !child.ReadOnly || child.BrowserAccess != access || strings.Contains(child.Prompt, "edzet_browser_open") != (access == ai.BrowserInteractive) || strings.Contains(child.Prompt, "edzet_browser_snapshot") != (access != ai.BrowserDisabled) {
				t.Fatalf("%s grant mismatch: %s", role, child.Prompt)
			}
			if access == ai.BrowserInteractive {
				for _, want := range []string{"multiple Browser files", "multiple tabs", "separate saved Trail", "newFileTitle", "documentId", "tabId", "edzet_browser_status first"} {
					if !strings.Contains(child.Prompt, want) {
						t.Errorf("%s missing %s", role, want)
					}
				}
			}
		}
	}
	access = ai.BrowserDisabled
	run := must[ai.Request](t)(a.chatRun(ctx, ChatRequest{Message: "browse"}))
	if strings.Contains(run.Prompt, "edzet_browser_") || !strings.Contains(run.Prompt, "Browser access is disabled") {
		t.Fatal("disabled browser should explain the limitation without suggesting tools")
	}
}
