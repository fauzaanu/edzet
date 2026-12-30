package remote

import (
	"context"
	"encoding/json"
	"strconv"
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
	for i := range 13 {
		event := ai.Event{Kind: "mcp", ToolName: "edzet_browser_status", CallID: "private-" + strconv.Itoa(i), Status: "Running", Arguments: "private"}
		emit(event)
		event.Status = "Done"
		if i == 0 {
			event.Status = "Failed"
		}
		emit(event)
	}
	emit(ai.Event{Kind: "tool", ToolName: "private tool", Status: "Failed", Text: "private error"})
	d.started <- r
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-d.finish:
		emit(ai.Event{Kind: "mcp", ToolName: "edzet_update_document", CallID: "private id", Status: "Done", Text: "private result"})
		emit(ai.Event{Kind: "response", Text: "Finished"})
		return nil
	}
}

func TestChatActivityMessages(t *testing.T) {
	t.Parallel()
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
		data := s.Handle(t.Context(), encode(command{request: request{Op: "messages", ProjectID: s.testProjectID()}, Thread: thread}))
		var response struct{ Activity []phoneActivity }
		if json.Unmarshal(data, &response) != nil || strings.Contains(string(data), "private") || response.Activity == nil {
			t.Fatal("missing activity or private data in messages response")
		}
		return response.Activity
	}
	live := read()
	if len(live) != 16 || live[0].Name != "thinking" || live[1].Title != "Update document" ||
		live[1].Status != "running" || live[1].ID == "" || live[2].Name != "edzet_browser_status" ||
		live[2].Status != "failed" || live[15].Status != "failed" {
		t.Fatal("missing live tool call")
	}
	driver.finish <- struct{}{}
	phoneReceive(t, ended)
	for range 2 {
		rows := read()
		if len(rows) != 16 || rows[1].Status != "done" || rows[15].Name != "Tool call" || rows[15].Status != "failed" || rows[2].Status != "failed" || rows[1].ID == rows[2].ID || rows[1].ID != live[1].ID {
			t.Fatal("incorrect stored outcomes")
		}
	}
	phoneCall(t, s, command{request: request{Op: "send"}, Thread: thread, Message: "again"}, true)
	phoneReceive(t, driver.started)
	data := s.Handle(t.Context(), encode(command{request: request{Op: "messages", ProjectID: s.testProjectID()}, Thread: thread}))
	var reply struct{ ActivityByItem map[int][]phoneActivity }
	if json.Unmarshal(data, &reply) != nil || len(reply.ActivityByItem[1]) != 16 || strings.Contains(string(data), "private") {
		t.Fatal("missing or unsafe prior turn")
	}
	phoneCall(t, s, command{request: request{Op: "stop"}, Thread: thread}, true)
	phoneReceive(t, ended)
	for _, row := range read() {
		if row.Status == "running" {
			t.Fatal("stale running activity after stop")
		}
	}
}

func TestChatActivityScopeAndLimit(t *testing.T) {
	t.Parallel()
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
	if rows := chatActivity("p", thread, page, run, true); len(rows) != 51 || rows[50].Status != "failed" {
		t.Fatal("expected all 51 calls")
	}
	msg.ThreadID = "other"
	if len(chatActivity("p", thread, page, run, true)) != 0 {
		t.Fatal("unrelated thread")
	}
}

func TestChatActivityTimingAndPagination(t *testing.T) {
	t.Parallel()
	thread := chat.Thread{ProjectID: "p", ID: "t", Relation: chat.RelationChat}
	m := chat.Message{ThreadID: "t", Role: "assistant", Seq: 4, Activity: json.RawMessage(`[{"kind":"thinking","text":"private"},{"kind":"tool","toolName":"web_search","status":"Done"},{"kind":"mcp","toolName":"edzet_browser_private","status":"Running"}]`), Thoughts: json.RawMessage(`[4]`), Status: "cancelled"}
	page := chat.MessagePage{Items: []chat.Message{m}}
	answer := map[string]any{}
	messagePage(answer, page, ai.Run{}, false, false)
	projectActivity(answer, "p", thread, page, ai.Run{}, false)
	rows := answer["activityByItem"].(map[int][]phoneActivity)[0]
	if len(rows) != 3 || rows[0].Seconds != 4 || rows[1].Name != "Web search" || rows[2].Status != "cancelled" || strings.Contains(string(encode(answer)), "private") {
		t.Fatal("unsafe or missing paged activity")
	}
}

func TestChatActivityEnvelope(t *testing.T) {
	t.Parallel()
	thread := chat.Thread{ProjectID: "p", ID: "t", Relation: chat.RelationChat}
	page := chat.MessagePage{Items: []chat.Message{{Role: "user", RunID: "r", ThreadID: "t", Seq: 16, Text: strings.Repeat("&", 100<<10)}}}
	for i := range 15 {
		m := chat.Message{Role: "assistant", Seq: 15 - i, ThreadID: "t", Model: strings.Repeat("m", 200), Harness: strings.Repeat("h", 120),
			Activity: json.RawMessage("[" + strings.Repeat(`{"kind":"mcp","toolName":"edzet_update_presentation_theme","status":"Done"},`, 23) + `{"kind":"tool","toolName":"Read","status":"Done"}]`)}
		page.Items = append(page.Items, m)
	}
	run := ai.Run{RunID: "r", Scope: ai.Scope{ProjectID: "p"}, Text: strings.Repeat("<", 64<<10), Status: "running"}
	for i := range 24 {
		run.Events = append(run.Events, ai.Event{Kind: "mcp", Scope: run.Scope, RunID: "r", CallID: strconv.Itoa(i), ToolName: "edzet_update_presentation_theme", Status: "Running"})
	}
	for _, large := range []bool{true, false} {
		if !large {
			page.Items[0].Text = "hello"
			run.Text = ""
		}
		answer := map[string]any{"ok": true}
		messagePage(answer, page, run, true, true)
		projectActivity(answer, "p", thread, page, run, true)
		var result struct {
			OK             bool
			ActivityByItem map[int][]phoneActivity
		}
		if json.Unmarshal(encode(answer), &result) != nil || !result.OK || len(result.ActivityByItem) == 0 || (!large && len(result.ActivityByItem) != 15) {
			t.Fatal("activity exceeded envelope or lost normal history")
		}
	}
}
