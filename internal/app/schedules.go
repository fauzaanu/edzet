package app

import (
	"context"
	"log"
	"strings"
	"time"

	"edzet/internal/ai"
	"edzet/internal/chat"
)

type ScheduleRequest struct {
	Task         string `json:"task" jsonschema:"What to check and how to finish the current request. Include relevant file or tab references, never credentials."`
	DelaySeconds int    `json:"delaySeconds,omitempty" jsonschema:"Seconds from now, 1 to 2592000. Supply this or runAt."`
	RunAt        string `json:"runAt,omitempty" jsonschema:"Future RFC3339 timestamp with timezone, within 30 days. Omit when using delaySeconds."`
}

func (a *AI) Schedule(ctx context.Context, threadID, runID string, req ScheduleRequest) (chat.Schedule, error) {
	task := strings.TrimSpace(req.Task)
	if task == "" || len(task) > 4096 || ai.TextRedactor()(task) != task || strings.Contains(task, "[redacted]") {
		return chat.Schedule{}, invalid("provide follow-up instructions up to 4096 bytes without credentials")
	}
	now := time.Now()
	var due time.Time
	switch {
	case req.DelaySeconds > 0 && req.DelaySeconds <= 30*86400 && req.RunAt == "":
		due = now.Add(time.Duration(req.DelaySeconds) * time.Second)
	case req.DelaySeconds == 0 && req.RunAt != "":
		var err error
		due, err = time.Parse(time.RFC3339, req.RunAt)
		if err != nil || !due.After(now) || due.After(now.Add(30*24*time.Hour)) {
			return chat.Schedule{}, invalid("runAt must be a future RFC3339 timestamp within 30 days")
		}
	default:
		return chat.Schedule{}, invalid("provide either delaySeconds (1 to 2592000) or runAt")
	}
	a.turnMu.Lock()
	defer a.turnMu.Unlock()
	a.mu.Lock()
	scheduled := a.threadRuns[runID].origin == chat.OriginScheduled
	live := runID != "" && a.active[threadID] == runID && !a.stopped[threadID]
	a.mu.Unlock()
	if !live {
		return chat.Schedule{}, invalid("only the current chat turn can schedule a follow-up")
	}
	t, err := a.chats.GetThread(ctx, threadID)
	if err != nil {
		return chat.Schedule{}, err
	}
	if t.Schedule != nil {
		if t.Schedule.Task == task {
			return *t.Schedule, nil
		}
		return chat.Schedule{}, invalid("this chat already has a follow-up, cancel it before scheduling another")
	}
	// Limit autonomous chains between user messages, including across restarts.
	count, err := a.chats.store().ScheduledRepliesSinceUser(ctx, threadID)
	if err != nil {
		return chat.Schedule{}, err
	}
	if scheduled {
		count++
	}
	if count >= 10 {
		return chat.Schedule{}, invalid("follow-up limit reached, wait for a user message")
	}
	item, err := a.chats.store().ScheduleChat(ctx, threadID, task, due)
	if err == nil {
		a.chats.changed(t, "updated", "")
		select {
		case a.scheduleChanged <- struct{}{}:
		default:
		}
	}
	return item, err
}

func (c *Chats) CancelSchedule(ctx context.Context, threadID, id string) (bool, error) {
	t, err := c.GetThread(ctx, threadID)
	if err != nil {
		return false, err
	}
	removed, err := c.store().RemoveSchedule(ctx, threadID, id)
	if removed && err == nil {
		c.changed(t, "updated", "")
	}
	return removed, err
}

// RunSchedules runs only in the desktop process. Recheck wall time after
// sleep and wait indefinitely when there is no pending work.
func (a *AI) RunSchedules(ctx context.Context) {
	for ctx.Err() == nil {
		next, err := a.chats.store().NextSchedule(ctx)
		var timer <-chan time.Time
		if err != nil {
			timer = time.After(10 * time.Second)
		} else if !next.IsZero() {
			if time.Until(next) <= 0 {
				if err := a.runDue(ctx, time.Now()); err != nil && ctx.Err() == nil {
					log.Print("Edzet could not process scheduled follow-ups")
				}
				timer = time.After(time.Second)
			} else {
				timer = time.After(min(time.Until(next), 30*time.Second))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-a.scheduleChanged:
		case <-timer:
		}
	}
}

func (a *AI) runDue(ctx context.Context, now time.Time) error {
	ids, err := a.chats.store().DueChats(ctx, now)
	if err != nil {
		return err
	}
	for _, id := range ids {
		a.turnMu.Lock()
		err = a.resumeSchedule(ctx, id, now)
		a.turnMu.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *AI) resumeSchedule(ctx context.Context, id string, now time.Time) error {
	a.mu.Lock()
	busy := a.active[id] != "" || a.stopped[id]
	a.mu.Unlock()
	if busy {
		return nil
	}
	t, err := a.chats.GetThread(ctx, id)
	if err != nil {
		return err
	}
	if t.Schedule == nil || t.ArchivedAt != "" {
		return nil
	}
	due, err := time.Parse(time.RFC3339, t.Schedule.DueAt)
	if err != nil || due.After(now) {
		return err
	}
	// Claim once before invoking the provider. A cancelled or replaced task
	// must never run, including after a restart.
	documentID, ok, err := a.chats.store().ClaimSchedule(ctx, id, t.Schedule.ID)
	if err != nil || !ok {
		return err
	}
	if _, err = a.workspace.SidebarFolder(ctx, t.ProjectID); err == nil {
		_, err = a.startThreadTurn(ctx, ChatRequest{ThreadID: id, Scope: ai.Scope{ProjectID: t.ProjectID, DocumentID: documentID}, Harness: t.Harness, Model: t.Model, Effort: t.Effort, SkillNames: t.SkillNames, SkillMode: t.SkillMode,
			Message: "Scheduled follow-up to this chat. Check the current state, respect later user instructions, and finish the requested work. If still waiting, schedule another check only if needed.\n" + t.Schedule.Task}, chat.OriginScheduled)
	}
	if err != nil {
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return a.chats.appendMessages(saveCtx, id, "", chat.Message{
			Role: "assistant", Harness: t.Harness, Model: t.Model, Origin: chat.OriginScheduled, Status: chat.StatusFailed,
			Error: "Scheduled follow-up could not start. Check the folder, document and AI provider.",
		})
	}
	return nil
}
