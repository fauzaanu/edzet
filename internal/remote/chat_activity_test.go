package remote

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/chat"
)

type activityDriver struct{ phoneDriver }

func (d *activityDriver) Run(ctx context.Context, r ai.Request, emit func(ai.Event)) error {
	emit(ai.Event{Kind: "thinking", Text: "private reasoning"})
	emit(ai.Event{Kind: "mcp", ToolName: "edzet_update_document", CallID: "private id", Arguments: `{"path":"/private/file"}`, Status: "Running"})
	d.started <- r
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-d.finish:
		emit(ai.Event{Kind: "mcp", ToolName: "edzet_update_document", CallID: "private id", Status: "Done", Text: "private result"})
		emit(ai.Event{Kind: "tool", ToolName: "private tool", Status: "Failed", Text: "private error"})
		emit(ai.Event{Kind: "response", Text: "Finished"})
		return nil
	}
}

func TestChatActivityMessages(t *testing.T) {
	w := workspace(t)
	f := openFolder(t, w)
	driver := &activityDriver{phoneDriver{started: make(chan ai.Request, 1), finish: make(chan struct{})}}
	runner := ai.NewRunner(t.TempDir(), nil, nil, nil)
	t.Cleanup(runner.Close)
	runner.RegisterHarness(driver)
	service := app.NewAI(w, runner)
	s, _ := phoneSession(t, w, f, phoneAI{service})
	service.SetChats(s.access.chats, nil)
	ended := make(chan ai.Terminal, 1)
	runner.OnTerminal(func(e ai.Terminal) { ended <- e })
	thread := phoneCall(t, s, command{request: request{Op: "newChat"}, Harness: "synthetic"}, true).Thread
	phoneCall(t, s, command{request: request{Op: "send"}, Thread: thread, Message: "Go"}, true)
	phoneReceive(t, driver.started)
	read := func() []phoneActivity {
		t.Helper()
		data := s.Handle(t.Context(), encode(command{request: request{Op: "messages", ProjectID: s.projectID}, Thread: thread}))
		var response struct{ Activity []phoneActivity }
		if json.Unmarshal(data, &response) != nil || strings.Contains(string(data), "private") || response.Activity == nil {
			t.Fatal("missing activity or private data in messages response")
		}
		return response.Activity
	}
	if rows := read(); len(rows) != 1 || rows[0].Title != "Update document" || rows[0].Status != "running" || rows[0].ID == "" {
		t.Fatal("missing live tool call")
	}
	close(driver.finish)
	phoneReceive(t, ended)
	for range 2 {
		rows := read()
		if len(rows) != 2 || rows[0].Status != "done" || rows[1].Title != "Tool call" || rows[1].Status != "failed" || rows[1].Summary == "" || rows[0].ID == rows[1].ID {
			t.Fatal("incorrect stored outcomes")
		}
	}
}

func TestChatActivityScopeAndLimit(t *testing.T) {
	thread := chat.Thread{ProjectID: "p", ID: "t", Relation: chat.RelationChat}
	page := chat.MessagePage{Items: []chat.Message{{ThreadID: "t", Role: "user", RunID: "r"}}}
	run := ai.Run{Scope: ai.Scope{ProjectID: "p"}, RunID: "r", Status: "running"}
	event := ai.Event{RunID: "r", Scope: run.Scope, Kind: "tool", ToolName: "Read", Status: "Running", CallID: "a"}
	run.Events = append(run.Events, event)
	event.Status = "Done"
	run.Events = append(run.Events, event, run.Events[0])
	event.Scope.ProjectID = "other"
	event.CallID = "b"
	run.Events = append(run.Events, event)
	event.Scope = run.Scope
	event.RunID = "other"
	run.Events = append(run.Events, event)
	if rows := chatActivity("p", thread, page, run, true); len(rows) != 1 || rows[0].Status != "done" {
		t.Fatal("duplicate, stale, or foreign event")
	}
	if len(chatActivity("other", thread, page, run, true)) != 0 || len(chatActivity("p", thread, page, run, false)) != 0 {
		t.Fatal("foreign project or older page")
	}
	page.Items[0].RunID = "other"
	if len(chatActivity("p", thread, page, run, true)) != 0 {
		t.Fatal("unrelated run")
	}
	msg := &page.Items[0]
	msg.Role = "assistant"
	msg.Activity = json.RawMessage("[" + strings.Repeat(`{"kind":"tool","toolName":"Read","status":"Done"},`, 50) + `{"kind":"tool","toolName":"private","status":"Failed"}]`)
	if rows := chatActivity("p", thread, page, run, true); len(rows) != 24 || rows[23].Status != "failed" {
		t.Fatal("expected last 24 calls")
	}
	msg.ThreadID = "other"
	if len(chatActivity("p", thread, page, run, true)) != 0 {
		t.Fatal("unrelated thread")
	}
}
