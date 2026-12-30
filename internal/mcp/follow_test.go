package mcp

import (
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/browser"
)

func TestLiveFollowAcrossDesktopTransports(t *testing.T) {
	t.Parallel()
	loop, workspace, _, _, _ := hybridLoopback(t)
	events := make(chan ai.Event, 20)
	loop.SetFollow(func(e ai.Event) { events <- e })
	// The owner server can be rebuilt during startup.
	loop.SetSubagents(nil)
	owner := overHTTP(t, loop.URL, loop.Token)
	created := newDoc(t, owner, `{"title":"Private title","body":"Private body"}`)
	first, last := <-events, <-events
	if first.Status != "Running" || last.Status != "Done" || first.CallID != last.CallID || last.Scope.DocumentID != created.ID || created.ID == "" || strings.Contains(first.Arguments, "Private") {
		t.Fatal("owner create did not follow the returned document ID privately")
	}
	folder, err := workspace.GetOpenFolder(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx := ai.WithGrantOptions(t.Context(), ai.GrantOptions{RunID: "turn", ProjectID: folder.Workspace.ID})
	grant, revoke := loop.Grant(ctx, false, nil, nil)
	defer revoke()
	run := overHTTP(t, grant.URL, grant.Token)
	dispatch(t, run, "get_document_blocks", `{"id":"`+created.ID+`","from":1}`)
	first, last = <-events, <-events
	if first.ToolName != "edzet_get_document_blocks" || first.RunID != "turn" || first.Scope.ProjectID != folder.Workspace.ID || !strings.Contains(first.Arguments, created.ID) || !strings.Contains(first.Arguments, `"from": 1`) || last.Status != "Done" {
		t.Fatal("nested call did not carry its real target")
	}
	full := overHTTP(t, loop.URL+"?mode=full", loop.Token)
	successful(t, full, "update_document", `{"id":"`+created.ID+`","version":1,"body":"`+strings.Repeat("private", 3000)+`"}`)
	first, last = <-events, <-events
	if first.ToolName != "edzet_update_document" || !strings.Contains(first.Arguments, created.ID) || strings.Contains(first.Arguments, "private") || last.Status != "Done" {
		t.Fatal("oversized call lost target or exposed content")
	}
	call(t, run, "get_document", `{"id":"`+grant.Token+`"}`)
	first, last = <-events, <-events
	if strings.Contains(first.Arguments, grant.Token) || last.Status != "Failed" {
		t.Fatal("credential or failed status mishandled")
	}
}

func TestDesktopOwnerBrowserFollowsCurrentProject(t *testing.T) {
	t.Parallel()
	pages := make(chan browser.ChangedEvent, 4)
	loop, _, _ := setupBrowserMCPWithEvents(t, newMCPStubBrowserBackend(), func(event browser.ChangedEvent) {
		if event.AgentProjectID != "" {
			pages <- event
		}
	})
	loop.SetFollow(func(e ai.Event) {
		if strings.Contains(e.Arguments, "example.org") {
			t.Error("browser URL included in follow data")
		}
	})
	folder, err := loop.workspace.GetOpenFolder(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	session := overHTTP(t, loop.URL, loop.Token)
	successful(t, session, "browser_open", `{"newFileTitle":"Historical sources","url":"https://example.org"}`)
	select {
	case event := <-pages:
		if event.AgentProjectID != folder.Workspace.ID || event.TabID == "" {
			t.Fatal("incorrect target")
		}
	default:
		t.Fatal("external page did not follow the open workspace")
	}
}
