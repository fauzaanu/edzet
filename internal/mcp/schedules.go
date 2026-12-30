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
	tool(cat, "scheduling", "schedule_task", "Schedule a one-time follow-up in this chat (or set newThread=true with optional title to run in a fresh chat in this folder) after a delay or at a given time. Keep task to one brief plain-language sentence without raw UUIDs or repeated context: resuming this chat already keeps its conversation history, open document, and finished sub-agent results. Do not schedule just to wait on sub-agents because they wake this chat automatically. Runs once when Edzet is open.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in app.ScheduleRequest) (chat.Schedule, error) {
			in.Task = redact(in.Task)
			in.Title = redact(in.Title)
			return l.scheduler.Schedule(ctx, run.ThreadID, run.RunID, in)
		})
	tool(cat, "scheduling", "get_scheduled_task", "Read this chat's pending follow-up, if any.",
		func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (scheduleResult, error) {
			sched, err := l.chats.PendingScheduleForThread(ctx, run.ThreadID)
			return scheduleResult{Schedule: sched}, err
		})
	tool(cat, "scheduling", "cancel_scheduled_task", "Cancel this chat's pending follow-up by its schedule id.",
		func(ctx context.Context, _ *sdk.CallToolRequest, in struct {
			ID string `json:"id"`
		}) (cancelScheduleResult, error) {
			ok, err := l.chats.CancelSchedule(ctx, run.ThreadID, in.ID)
			return cancelScheduleResult{Cancelled: ok}, err
		})
}
