package app

import (
	"cmp"
	"context"
	"log"
	"strings"
	"time"

	"edzet/internal/ai"
	"edzet/internal/chat"
)

type ScheduleRequest struct {
	Task         string `json:"task" jsonschema:"Brief plain-language one-sentence note of what to do when this runs. Resuming keeps chat history, open document, and sub-agent results; never include UUIDs, repeated context, or credentials."`
	DelaySeconds int    `json:"delaySeconds,omitempty" jsonschema:"Seconds from now, 1 to 2592000. Supply this or runAt."`
	RunAt        string `json:"runAt,omitempty" jsonschema:"Future RFC3339 timestamp with timezone, within 30 days. Omit when using delaySeconds."`
	NewThread    bool   `json:"newThread,omitempty" jsonschema:"When true, run the scheduled task in a fresh chat thread in this folder instead of resuming this chat."`
	Title        string `json:"title,omitempty" jsonschema:"Optional short label for the scheduled follow-up (also used as the thread title when newThread=true)."`
}

const scheduleTimestampFormat = "2006-01-02T15:04:05.000000000Z"

func validateScheduleTask(raw string) (string, error) {
	task := strings.TrimSpace(raw)
	if task == "" || len(task) > 4096 || ai.TextRedactor()(task) != task || strings.Contains(task, "[redacted]") {
		return "", invalid("provide follow-up instructions up to 4096 bytes without credentials")
	}
	return task, nil
}

func validateScheduleTitle(raw string) (string, error) {
	title := strings.TrimSpace(raw)
	if len(title) > 200 || ai.TextRedactor()(title) != title || strings.Contains(title, "[redacted]") {
		return "", invalid("provide a title up to 200 bytes without credentials")
	}
	return title, nil
}

func resolveScheduleDue(delaySeconds int, runAt string, now time.Time) (time.Time, error) {
	switch {
	case delaySeconds > 0 && delaySeconds <= 30*86400 && runAt == "":
		return now.Add(time.Duration(delaySeconds) * time.Second), nil
	case delaySeconds == 0 && runAt != "":
		due, err := time.Parse(time.RFC3339, runAt)
		if err != nil || !due.After(now) || due.After(now.Add(30*24*time.Hour)) {
			return time.Time{}, invalid("runAt must be a future RFC3339 timestamp within 30 days")
		}
		return due, nil
	default:
		return time.Time{}, invalid("provide either delaySeconds (1 to 2592000) or runAt")
	}
}

func (a *AI) wakeScheduler() {
	select {
	case a.scheduleChanged <- struct{}{}:
	default:
	}
}

func (a *AI) notifyThreadSchedule(ctx context.Context, threadID string) {
	if threadID == "" {
		return
	}
	if t, err := a.chats.GetThread(ctx, threadID); err == nil {
		a.chats.changed(t, "updated", "")
	}
}

func (a *AI) Schedule(ctx context.Context, threadID, runID string, req ScheduleRequest) (chat.Schedule, error) {
	task, err := validateScheduleTask(req.Task)
	if err != nil {
		return chat.Schedule{}, err
	}
	title, err := validateScheduleTitle(req.Title)
	if err != nil {
		return chat.Schedule{}, err
	}
	due, err := resolveScheduleDue(req.DelaySeconds, req.RunAt, time.Now())
	if err != nil {
		return chat.Schedule{}, err
	}
	a.turnMu.Lock()
	defer a.turnMu.Unlock()
	a.mu.Lock()
	runInfo := a.threadRuns[runID]
	scheduled := runInfo.origin == chat.OriginScheduled
	inheritedDepth := max(runInfo.chainDepth, a.threadChainDepth[threadID])
	live := runID != "" && a.active[threadID] == runID && !a.stopped[threadID]
	a.mu.Unlock()
	if !live {
		return chat.Schedule{}, invalid("only the current chat turn can schedule a follow-up")
	}
	t, err := a.chats.GetThread(ctx, threadID)
	if err != nil {
		return chat.Schedule{}, err
	}
	if t.ArchivedAt != "" || t.Relation != chat.RelationChat {
		return chat.Schedule{}, invalid("chat unavailable or already scheduled")
	}
	if t.ProjectID == "" {
		return chat.Schedule{}, invalid("scheduled follow-ups require a folder-linked chat")
	}
	// Limit autonomous chains between user messages, including across restarts
	// and new-thread transitions.
	count, err := a.chats.store().ScheduledRepliesSinceUser(ctx, threadID)
	if err != nil {
		return chat.Schedule{}, err
	}
	if scheduled {
		count++
	}
	count = max(count, t.ChainDepth, inheritedDepth)
	maxChain := a.agentSettings(ctx).MaxScheduledChain
	if count >= maxChain {
		return chat.Schedule{}, invalid("follow-up limit reached, wait for a user message")
	}
	wantMode := chat.ScheduleTargetExisting
	if req.NewThread {
		wantMode = chat.ScheduleTargetNewThread
	}
	existing, err := a.chats.store().PendingScheduleForThread(ctx, threadID)
	if err != nil {
		return chat.Schedule{}, err
	}
	if existing != nil {
		if existing.Task == task && existing.TargetMode == wantMode {
			return *existing, nil
		}
		return chat.Schedule{}, invalid("this chat already has a follow-up, cancel it before scheduling another")
	}
	if runInfo.scheduledOnce {
		return chat.Schedule{}, invalid("this chat already has a follow-up, cancel it before scheduling another")
	}
	var item chat.Schedule
	if req.NewThread {
		item, err = a.chats.store().CreateSchedule(ctx, chat.Schedule{
			ProjectID:        t.ProjectID,
			TargetMode:       chat.ScheduleTargetNewThread,
			DocumentID:       t.DocumentID,
			Title:            cmp.Or(title, summarizePrompt(task)),
			Task:             task,
			DueAt:            due.UTC().Format(scheduleTimestampFormat),
			Harness:          t.Harness,
			Model:            t.Model,
			Effort:           t.Effort,
			SkillMode:        t.SkillMode,
			SkillNames:       t.SkillNames,
			SubagentsEnabled: t.SubagentsOn,
			ChainDepth:       count + 1,
			SourceThreadID:   threadID,
		})
	} else {
		item, err = a.chats.store().CreateSchedule(ctx, chat.Schedule{
			ProjectID:        t.ProjectID,
			ThreadID:         threadID,
			TargetMode:       chat.ScheduleTargetExisting,
			DocumentID:       t.DocumentID,
			Title:            cmp.Or(title, t.Title),
			Task:             task,
			DueAt:            due.UTC().Format(scheduleTimestampFormat),
			SkillMode:        t.SkillMode,
			SkillNames:       t.SkillNames,
			SubagentsEnabled: t.SubagentsOn,
			ChainDepth:       count + 1,
			SourceThreadID:   threadID,
		})
	}
	if err == nil {
		a.mu.Lock()
		if info, ok := a.threadRuns[runID]; ok {
			info.scheduledOnce = true
			a.threadRuns[runID] = info
		}
		a.mu.Unlock()
		if !req.NewThread {
			a.chats.changed(t, "updated", "")
		}
		a.wakeScheduler()
	}
	return item, err
}

func (a *AI) ListSchedules(ctx context.Context, req chat.ListSchedulesRequest) ([]chat.Schedule, error) {
	return a.chats.store().ListSchedules(ctx, req)
}

func (a *AI) CreateSchedule(ctx context.Context, req chat.CreateScheduleRequest) (chat.Schedule, error) {
	if _, err := a.workspace.SidebarFolder(ctx, req.ProjectID); err != nil {
		return chat.Schedule{}, err
	}
	task, err := validateScheduleTask(req.Task)
	if err != nil {
		return chat.Schedule{}, err
	}
	title, err := validateScheduleTitle(req.Title)
	if err != nil {
		return chat.Schedule{}, err
	}
	due, err := resolveScheduleDue(req.DelaySeconds, req.RunAt, time.Now())
	if err != nil {
		return chat.Schedule{}, err
	}
	targetMode := strings.TrimSpace(req.TargetMode)
	if targetMode == "" {
		if req.ThreadID != "" {
			targetMode = chat.ScheduleTargetExisting
		} else {
			targetMode = chat.ScheduleTargetNewThread
		}
	}
	if targetMode != chat.ScheduleTargetExisting && targetMode != chat.ScheduleTargetNewThread {
		return chat.Schedule{}, invalid("targetMode must be existing_thread or new_thread")
	}
	if targetMode == chat.ScheduleTargetExisting {
		if req.ThreadID == "" {
			return chat.Schedule{}, invalid("threadId is required for existing_thread schedules")
		}
		t, err := a.chats.GetThread(ctx, req.ThreadID)
		if err != nil {
			return chat.Schedule{}, err
		}
		if t.ProjectID != req.ProjectID {
			return chat.Schedule{}, invalid("thread does not belong to the selected project")
		}
	}
	subagents := true
	if req.SubagentsEnabled != nil {
		subagents = *req.SubagentsEnabled
	}
	item, err := a.chats.store().CreateSchedule(ctx, chat.Schedule{
		ProjectID:        req.ProjectID,
		ThreadID:         req.ThreadID,
		TargetMode:       targetMode,
		DocumentID:       req.DocumentID,
		Title:            cmp.Or(title, summarizePrompt(task)),
		Task:             task,
		DueAt:            due.UTC().Format(scheduleTimestampFormat),
		Harness:          strings.TrimSpace(req.Harness),
		Model:            strings.TrimSpace(req.Model),
		Effort:           strings.TrimSpace(req.Effort),
		SkillMode:        strings.TrimSpace(req.SkillMode),
		SkillNames:       req.SkillNames,
		SubagentsEnabled: subagents,
	})
	if err != nil {
		return chat.Schedule{}, err
	}
	a.wakeScheduler()
	a.notifyThreadSchedule(ctx, item.ThreadID)
	return item, nil
}

func (a *AI) UpdateSchedule(ctx context.Context, id string, req chat.UpdateScheduleRequest) (chat.Schedule, error) {
	item, err := a.chats.store().GetSchedule(ctx, id)
	if err != nil {
		return chat.Schedule{}, err
	}
	if req.Title != nil {
		title, err := validateScheduleTitle(*req.Title)
		if err != nil {
			return chat.Schedule{}, err
		}
		item.Title = title
	}
	if req.Task != nil {
		task, err := validateScheduleTask(*req.Task)
		if err != nil {
			return chat.Schedule{}, err
		}
		item.Task = task
	}
	if req.DueAt != nil || req.DelaySeconds != nil {
		delay := 0
		if req.DelaySeconds != nil {
			delay = *req.DelaySeconds
		}
		runAt := ""
		if req.DueAt != nil {
			runAt = strings.TrimSpace(*req.DueAt)
		}
		due, err := resolveScheduleDue(delay, runAt, time.Now())
		if err != nil {
			return chat.Schedule{}, err
		}
		item.DueAt = due.UTC().Format(scheduleTimestampFormat)
	}
	if req.Paused != nil {
		item.Paused = *req.Paused
	}
	if req.TargetMode != nil {
		mode := strings.TrimSpace(*req.TargetMode)
		if mode != chat.ScheduleTargetExisting && mode != chat.ScheduleTargetNewThread {
			return chat.Schedule{}, invalid("targetMode must be existing_thread or new_thread")
		}
		if mode == chat.ScheduleTargetExisting && item.ThreadID == "" {
			return chat.Schedule{}, invalid("existing_thread requires a bound thread")
		}
		item.TargetMode = mode
	}
	if req.Harness != nil {
		item.Harness = strings.TrimSpace(*req.Harness)
	}
	if req.Model != nil {
		item.Model = strings.TrimSpace(*req.Model)
	}
	if req.Effort != nil {
		item.Effort = strings.TrimSpace(*req.Effort)
	}
	updated, err := a.chats.store().UpdateSchedule(ctx, item)
	if err != nil {
		return chat.Schedule{}, err
	}
	a.wakeScheduler()
	a.notifyThreadSchedule(ctx, updated.ThreadID)
	return updated, nil
}

func (a *AI) SetSchedulePaused(ctx context.Context, id string, paused bool) (chat.Schedule, error) {
	updated, err := a.chats.store().SetSchedulePaused(ctx, id, paused)
	if err != nil {
		return chat.Schedule{}, err
	}
	a.wakeScheduler()
	a.notifyThreadSchedule(ctx, updated.ThreadID)
	return updated, nil
}

func (a *AI) DeleteSchedule(ctx context.Context, id string) (bool, error) {
	removed, ok, err := a.chats.store().RemoveScheduleByID(ctx, id)
	if err != nil || !ok {
		return ok, err
	}
	a.wakeScheduler()
	a.notifyThreadSchedule(ctx, removed.ThreadID)
	return true, nil
}

func (a *AI) RunScheduleNow(ctx context.Context, id string) (string, error) {
	a.turnMu.Lock()
	defer a.turnMu.Unlock()
	sched, err := a.chats.store().GetSchedule(ctx, id)
	if err != nil {
		return "", err
	}
	if _, err := a.workspace.SidebarFolder(ctx, sched.ProjectID); err != nil {
		return "", err
	}
	if sched.TargetMode != chat.ScheduleTargetNewThread && sched.ThreadID != "" {
		a.mu.Lock()
		busy := a.active[sched.ThreadID] != "" || a.steering[sched.ThreadID]
		a.mu.Unlock()
		if busy {
			return "", invalid("this chat is currently running; wait or stop it before sending the scheduled task")
		}
	}
	claimed, ok, err := a.chats.store().ClaimScheduleByID(ctx, id)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", invalid("scheduled task is no longer pending")
	}
	a.wakeScheduler()
	if claimed.TargetMode != chat.ScheduleTargetNewThread && claimed.ThreadID != "" {
		a.mu.Lock()
		delete(a.stopped, claimed.ThreadID)
		a.mu.Unlock()
	}
	runID, _, err := a.executeClaimedSchedule(ctx, claimed)
	return runID, err
}

func (c *Chats) PendingScheduleForThread(ctx context.Context, threadID string) (*chat.Schedule, error) {
	return c.store().PendingScheduleForThread(ctx, threadID)
}

func (c *Chats) CancelSchedule(ctx context.Context, threadID, id string) (bool, error) {
	t, err := c.GetThread(ctx, threadID)
	if err != nil {
		return false, err
	}
	removed, err := c.store().RemoveScheduleForThread(ctx, threadID, id)
	if removed && err == nil {
		if c.onScheduleCancelled != nil {
			c.onScheduleCancelled(threadID)
		}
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
	schedules, err := a.chats.store().DueSchedules(ctx, now)
	if err != nil {
		return err
	}
	for _, sched := range schedules {
		a.turnMu.Lock()
		err = a.resumeSchedule(ctx, sched, now)
		a.turnMu.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *AI) resumeSchedule(ctx context.Context, sched chat.Schedule, now time.Time) error {
	due, err := time.Parse(time.RFC3339Nano, sched.DueAt)
	if err != nil || due.After(now) || sched.Paused {
		return nil
	}
	isNewThread := sched.TargetMode == chat.ScheduleTargetNewThread || sched.ThreadID == ""
	if isNewThread {
		if _, err := a.workspace.SidebarFolder(ctx, sched.ProjectID); err != nil {
			_, _ = a.SetSchedulePaused(ctx, sched.ID, true)
			return nil
		}
	} else {
		a.mu.Lock()
		busy := a.active[sched.ThreadID] != "" || a.stopped[sched.ThreadID] || a.steering[sched.ThreadID]
		a.mu.Unlock()
		if busy {
			return nil
		}
		t, err := a.chats.GetThread(ctx, sched.ThreadID)
		if err != nil || t.ArchivedAt != "" {
			return nil
		}
	}
	// Claim conditionally before invoking the provider so a paused or
	// rescheduled task is never executed or lost.
	claimed, ok, err := a.chats.store().ClaimDueSchedule(ctx, sched.ID, sched.DueAt, now)
	if err != nil || !ok {
		return err
	}
	_, targetThreadID, err := a.executeClaimedSchedule(ctx, claimed)
	if err != nil && targetThreadID != "" {
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return a.chats.appendMessages(saveCtx, targetThreadID, "", chat.Message{
			Role: "assistant", Harness: claimed.Harness, Model: claimed.Model, Origin: chat.OriginScheduled, Status: chat.StatusFailed,
			Error: "Scheduled follow-up could not start. Check the folder, document and AI provider.",
		})
	}
	return nil
}

func (a *AI) executeClaimedSchedule(ctx context.Context, sched chat.Schedule) (string, string, error) {
	if _, err := a.workspace.SidebarFolder(ctx, sched.ProjectID); err != nil {
		return "", sched.ThreadID, err
	}
	if sched.TargetMode == chat.ScheduleTargetNewThread || sched.ThreadID == "" {
		docID := sched.DocumentID
		if docID != "" {
			if _, err := a.workspace.GetDocument(ctx, docID); err != nil {
				docID = ""
			}
		}
		subagents := sched.SubagentsEnabled
		created, err := a.chats.CreateThread(ctx, chat.CreateThreadRequest{
			ProjectID:   sched.ProjectID,
			DocumentID:  docID,
			Title:       cmp.Or(strings.TrimSpace(sched.Title), summarizePrompt(sched.Task)),
			Harness:     sched.Harness,
			Model:       sched.Model,
			Effort:      sched.Effort,
			SkillMode:   sched.SkillMode,
			SkillNames:  sched.SkillNames,
			SubagentsOn: &subagents,
		})
		if err != nil {
			restored := sched
			restored.Paused = true
			restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if _, restoreErr := a.chats.store().CreateSchedule(restoreCtx, restored); restoreErr != nil {
				log.Printf("Edzet could not restore failed scheduled task %s: %v", sched.ID, restoreErr)
			}
			return "", "", err
		}
		nextDepth := max(sched.ChainDepth, 1)
		if err := a.chats.store().SetThreadChainDepth(ctx, created.ID, nextDepth); err != nil {
			log.Printf("Edzet could not persist schedule chain depth for thread %s: %v", created.ID, err)
		}
		runID, err := a.startThreadTurn(ctx, ChatRequest{
			ThreadID:   created.ID,
			Scope:      ai.Scope{ProjectID: created.ProjectID, DocumentID: created.DocumentID},
			Harness:    created.Harness,
			Model:      created.Model,
			Effort:     created.Effort,
			SkillNames: created.SkillNames,
			SkillMode:  created.SkillMode,
			Message:    sched.Task,
		}, chat.OriginScheduled, false, nextDepth)
		return runID, created.ID, err
	}
	t, err := a.chats.GetThread(ctx, sched.ThreadID)
	if err != nil {
		return "", sched.ThreadID, err
	}
	priorReplies, _ := a.chats.store().ScheduledRepliesSinceUser(ctx, t.ID)
	nextDepth := max(sched.ChainDepth, max(priorReplies, t.ChainDepth)+1)
	if err := a.chats.store().SetThreadChainDepth(ctx, t.ID, nextDepth); err != nil {
		log.Printf("Edzet could not persist schedule chain depth for thread %s: %v", t.ID, err)
	}
	runID, err := a.startThreadTurn(ctx, ChatRequest{
		ThreadID:   t.ID,
		Scope:      ai.Scope{ProjectID: t.ProjectID, DocumentID: sched.DocumentID},
		Harness:    cmp.Or(sched.Harness, t.Harness),
		Model:      cmp.Or(sched.Model, t.Model),
		Effort:     cmp.Or(sched.Effort, t.Effort),
		SkillNames: t.SkillNames,
		SkillMode:  cmp.Or(sched.SkillMode, t.SkillMode),
		Message:    sched.Task,
	}, chat.OriginScheduled, false, nextDepth)
	return runID, t.ID, err
}
