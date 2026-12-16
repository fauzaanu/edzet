package mcp

import (
	"context"
	"maps"
	"slices"

	"edzet/internal/app"
	"edzet/internal/chat"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// SetScheduler is called once before the first desktop run grant.
func (l *Loopback) SetScheduler(assistant *app.AI, chats *app.Chats) {
	l.scheduler, l.chats = assistant, chats
}

type cancelScheduleResult struct {
	Cancelled bool `json:"cancelled"`
}

type scheduleResult struct {
	Schedule *chat.Schedule `json:"schedule,omitempty"`
}

// The catalog belongs to this grant. Never add scheduling to the shared
// owner, external, read-only, inline, or child catalogs.
func (l *Loopback) registerSchedules(cat *toolCatalog, redact func(string) string) {
	run := cat.run
	if l.scheduler == nil || l.chats == nil || cat.readOnly || run == nil || run.Depth != 0 || run.ThreadID == "" || run.RunID == "" {
		return
	}
	cat.entries = slices.Clip(cat.entries)
	cat.byName = maps.Clone(cat.byName)
	cat.writeNames = maps.Clone(cat.writeNames)
	tool(cat, "scheduling", "schedule_task", "Schedule one follow-up in this chat after a delay or at a given time. Use for work still processing, such as browser image generation. Report the time and end the turn. Runs once when Edzet is open and this chat is idle. One pending task per chat.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in app.ScheduleRequest) (chat.Schedule, error) {
			in.Task = redact(in.Task)
			return l.scheduler.Schedule(ctx, run.ThreadID, run.RunID, in)
		})
	tool(cat, "scheduling", "get_scheduled_task", "Read this chat's pending follow-up, if any.",
		func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (scheduleResult, error) {
			t, err := l.chats.GetThread(ctx, run.ThreadID)
			return scheduleResult{Schedule: t.Schedule}, err
		})
	tool(cat, "scheduling", "cancel_scheduled_task", "Cancel this chat's pending follow-up by its schedule id.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
			ID string `json:"id"`
		}) (cancelScheduleResult, error) {
			ok, err := l.chats.CancelSchedule(ctx, run.ThreadID, in.ID)
			return cancelScheduleResult{Cancelled: ok}, err
		})
}
