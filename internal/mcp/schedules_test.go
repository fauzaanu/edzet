package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestScheduleToolsOnlyForStoredChatGrant(t *testing.T) {
	t.Parallel()
	l := &Loopback{}
	l.SetScheduler(&app.AI{}, &app.Chats{})
	for _, tc := range []struct {
		opts           ai.GrantOptions
		readOnly, want bool
	}{
		{ai.GrantOptions{}, false, false},
		{ai.GrantOptions{ThreadID: "chat", RunID: "id"}, true, false},
		{ai.GrantOptions{ThreadID: "child", RunID: "id", Depth: 1}, false, false},
		{ai.GrantOptions{ThreadID: "chat", RunID: "id"}, false, true},
	} {
		root := newToolCatalog(tc.readOnly, nil, nil)
		view := root.forRun(tc.opts)
		l.registerSchedules(view, ai.TextRedactor())
		for _, name := range []string{"edzet_schedule_task", "edzet_get_scheduled_task", "edzet_cancel_scheduled_task"} {
			if (view.byName[name] != nil) != tc.want || root.byName[name] != nil || root.writeNames[name] {
				t.Fatalf("unexpected exposure %s: %+v", name, tc)
			}
		}
	}
}

func TestScheduleToolRedactsTitleCredentials(t *testing.T) {
	t.Parallel()
	l := &Loopback{}
	l.SetScheduler(&app.AI{}, &app.Chats{})
	root := newToolCatalog(false, nil, nil)
	view := root.forRun(ai.GrantOptions{ThreadID: "chat", RunID: "run-1"})
	l.registerSchedules(view, ai.TextRedactor())
	entry := view.byName["edzet_schedule_task"]
	if entry == nil {
		t.Fatal("edzet_schedule_task missing")
	}
	for _, secret := range []string{
		"Authorization: Bearer secret-token-12345",
		"api_key=sk-synthetic-1234567890",
	} {
		raw, err := json.Marshal(app.ScheduleRequest{
			Task:         "Check status",
			Title:        secret,
			DelaySeconds: 60,
			NewThread:    true,
		})
		if err != nil {
			t.Fatal(err)
		}
		res, err := entry.invoke(context.Background(), &sdk.CallToolRequest{
			Params: &sdk.CallToolParamsRaw{
				Name:      "edzet_schedule_task",
				Arguments: raw,
			},
		}, raw)
		if err == nil && (res == nil || !res.IsError) {
			t.Fatalf("expected error for secret title %q, got %+v", secret, res)
		}
		if res != nil && len(res.Content) > 0 {
			if tc, ok := res.Content[0].(*sdk.TextContent); ok && !strings.Contains(tc.Text, "title") {
				t.Fatalf("expected title validation error for %q, got %q", secret, tc.Text)
			}
		}
	}
}
