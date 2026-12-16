package mcp

import (
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
)

func TestScheduleToolsOnlyForStoredChatGrant(t *testing.T) {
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
