package remote

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
)

type settingsDriver struct{ *phoneDriver }

func (settingsDriver) ListModels(context.Context) ([]ai.Model, error) {
	return []ai.Model{
		{Label: "Default"},
		{ID: "reason", Label: "Reason", Efforts: []string{"high", "unsupported", "low"}},
		{ID: "plain"},
		{ID: "image", ImageOnly: true},
		{ID: "--invalid"},
	}, nil
}

func TestChatSettings(t *testing.T) {
	t.Parallel()
	w := workspace(t)
	f := openFolder(t, w)
	driver := settingsDriver{&phoneDriver{started: make(chan ai.Request, 1), finish: make(chan struct{}, 1)}}
	runner := ai.NewRunner(t.TempDir(), nil, nil, nil)
	t.Cleanup(runner.Close)
	runner.RegisterHarness(driver)
	service := app.NewAI(w, runner)
	s, m := phoneSession(t, w, f, phoneAI{service})
	service.SetChats(s.access.chats, nil)
	ended := make(chan ai.Terminal, 1)
	runner.OnTerminal(func(e ai.Terminal) { ended <- e })

	q := command{request: request{Op: "chatSettings", ProjectID: s.testProjectID()}, Harness: "synthetic"}
	phoneCall(t, s, q, true)
	q.Harness = "offline"
	phoneCall(t, s, q, false)
	q.Harness = "synthetic"
	q.ProjectID = "other"
	var denied phoneReply
	if json.Unmarshal(s.Handle(t.Context(), encode(q)), &denied) != nil || denied.Error != "denied" {
		t.Fatal("foreign project allowed")
	}
	q.ProjectID = s.testProjectID()
	var catalog struct{ Models []chatModel }
	want := []chatModel{{Label: "Default", Efforts: []string{}}, {ID: "reason", Label: "Reason", Efforts: []string{"low", "high"}}, {ID: "plain", Label: "plain", Efforts: []string{}}}
	if json.Unmarshal(s.Handle(t.Context(), encode(q)), &catalog) != nil || !reflect.DeepEqual(catalog.Models, want) {
		t.Fatalf("catalog = %+v", catalog.Models)
	}

	reason, high, unknown, medium, plain, empty := "reason", "high", "unknown", "medium", "plain", ""
	q.Op = "newChat"
	q.Model = &unknown
	phoneCall(t, s, q, false)
	q.Model, q.Effort = &reason, &medium
	phoneCall(t, s, q, false)
	q.Effort = &high
	thread := phoneCall(t, s, q, true).Thread
	check := func(model, effort string) {
		t.Helper()
		items := phoneCall(t, s, command{request: request{Op: "threads"}}, true).Items
		if len(items) != 1 || items[0]["model"] != model || items[0]["effort"] != effort {
			t.Fatalf("thread settings = %+v", items)
		}
	}
	check(reason, high)
	send := command{request: request{Op: "send"}, Thread: thread, Message: "Continue", Model: &plain, Effort: &high}
	phoneCall(t, s, send, false)
	send.Model, send.Effort = &unknown, nil
	phoneCall(t, s, send, false)
	check(reason, high)

	turn := func(model, effort string) {
		t.Helper()
		phoneCall(t, s, send, true)
		req := phoneReceive(t, driver.started)
		if req.Model != model || req.Effort != effort {
			t.Fatalf("provider got %q %q", req.Model, req.Effort)
		}
		var reply struct {
			Model, Effort string
			Activity      []phoneActivity
		}
		messages := command{request: request{Op: "messages", ProjectID: s.testProjectID()}, Thread: thread}
		if json.Unmarshal(s.Handle(t.Context(), encode(messages)), &reply) != nil || reply.Model != model || reply.Effort != effort || reply.Activity == nil {
			t.Fatal("messages did not include current settings and activity")
		}
		driver.finish <- struct{}{}
		phoneReceive(t, ended)
		check(model, effort)
	}
	send.Model = nil
	turn(reason, high)
	send.Model = &plain
	turn(plain, "")
	send.Model = &reason
	turn(reason, "low")
	send.Model, send.Effort = nil, &high
	turn(reason, high)
	send.Model, send.Effort = &empty, nil
	turn("", "")
	m.Stop()
	q.Op = "chatSettings"
	phoneCall(t, s, q, false)
}
