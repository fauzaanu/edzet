package remote

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/chat"
)

const (
	maxQueuedPerThread  = 5
	maxQueuedTextBytes  = 64 << 10
)

// Optional interfaces satisfied by *app.AI and cmd/edzet's phoneAssistant.
type activeRunFinder interface {
	ActiveRunForThread(threadID string) (string, bool)
}

type runOriginReader interface {
	RunOrigin(runID string) string
}

type steerAssistant interface {
	SteerChat(ctx context.Context, req app.ChatRequest) (string, error)
}

type scheduleLister interface {
	ListSchedules(ctx context.Context, req chat.ListSchedulesRequest) ([]chat.Schedule, error)
}

type usageReader interface {
	GetUsage(ctx context.Context) ([]ai.HarnessUsage, error)
}

type queuedMessage struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	CreatedAt string `json:"createdAt"`
}

// SetSubagents wires the sub-agent coordinator for remote subagent parity ops.
func (m *Manager) SetSubagents(subagents *app.Subagents) {
	m.mu.Lock()
	m.subagents = subagents
	if m.current != nil && m.current.access != nil {
		m.current.access.subagents = subagents
	}
	m.mu.Unlock()
}

// OnThreadRunEnded auto-drains the next queued follow-up message when a thread's
// run finishes normally (not user-cancelled).
func (m *Manager) OnThreadRunEnded(threadID, status string) {
	if status != "completed" && status != "done" {
		return
	}
	m.mu.Lock()
	g := m.current
	m.mu.Unlock()
	if g == nil || g.access == nil || !g.access.enabled.Load() {
		return
	}
	g.access.drainNextQueued(threadID, g.session)
}

func (a *access) threadForRun(runID string) string {
	if runID == "" {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for tid, rid := range a.runs {
		if rid == runID {
			return tid
		}
	}
	return ""
}

func (a *access) listQueued(threadID string) []queuedMessage {
	a.mu.Lock()
	defer a.mu.Unlock()
	items := a.queued[threadID]
	if len(items) == 0 {
		return nil
	}
	out := make([]queuedMessage, len(items))
	copy(out, items)
	return out
}

func (a *access) enqueueMessage(threadID, text string) ([]queuedMessage, bool) {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > maxQueuedTextBytes {
		return nil, false
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	item := queuedMessage{
		ID:        "q_" + hex.EncodeToString(b[:]),
		Text:      text,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.queued == nil {
		a.queued = make(map[string][]queuedMessage)
	}
	if len(a.queued[threadID]) >= maxQueuedPerThread {
		return nil, false
	}
	a.queued[threadID] = append(a.queued[threadID], item)
	out := make([]queuedMessage, len(a.queued[threadID]))
	copy(out, a.queued[threadID])
	return out, true
}

func (a *access) cancelQueuedMessage(threadID, queueID string) ([]queuedMessage, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	list := a.queued[threadID]
	found := false
	next := make([]queuedMessage, 0, len(list))
	for _, item := range list {
		if item.ID == queueID {
			found = true
			continue
		}
		next = append(next, item)
	}
	if len(next) == 0 {
		delete(a.queued, threadID)
	} else {
		a.queued[threadID] = next
	}
	out := make([]queuedMessage, len(next))
	copy(out, next)
	return out, found
}

func (a *access) drainNextQueued(threadID string, s *Session) {
	a.mu.Lock()
	list := a.queued[threadID]
	if len(list) == 0 || !a.enabled.Load() {
		a.mu.Unlock()
		return
	}
	next := list[0]
	if len(list) == 1 {
		delete(a.queued, threadID)
	} else {
		a.queued[threadID] = list[1:]
	}
	remaining := append([]queuedMessage(nil), a.queued[threadID]...)
	life := a.life
	a.mu.Unlock()

	if life == nil || life.Err() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(life, 15*time.Second)
	defer cancel()
	t, err := a.chats.GetThread(ctx, threadID)
	if err != nil || t.ArchivedAt != "" {
		return
	}
	id, err := a.ai.StartChat(ctx, app.ChatRequest{
		Remote:     true,
		ThreadID:   t.ID,
		Scope:      ai.Scope{ProjectID: t.ProjectID, DocumentID: t.DocumentID},
		Message:    next.Text,
		Harness:    t.Harness,
		Model:      t.Model,
		Effort:     t.Effort,
		SkillMode:  t.SkillMode,
		SkillNames: t.SkillNames,
	})
	if err == nil && id != "" {
		a.mu.Lock()
		if a.life == life {
			a.runs[t.ID] = id
		}
		a.mu.Unlock()
	}
	if s != nil && s.push != nil {
		s.push.PushChatImmediate(t.ID, map[string]any{
			"projectId": t.ProjectID,
			"threadId":  t.ID,
			"event":     "queue",
			"queued":    remaining,
		})
	}
}

func (s *Session) handleSubscribe(ctx context.Context, req command) []byte {
	if s.push != nil {
		s.push.SetSubscription(req.ProjectID, req.Thread, req.Follow)
	}
	return encode(map[string]any{"ok": true})
}

func (s *Session) handleUsage(ctx context.Context, req command) []byte {
	if !s.allowed() {
		return failure("denied")
	}
	reader, ok := s.access.ai.(usageReader)
	if !ok {
		return encode(map[string]any{
			"ok":        true,
			"updatedAt": time.Now().UnixMilli(),
			"entries":   []any{},
		})
	}
	raw, err := reader.GetUsage(ctx)
	if err != nil {
		return failure("unavailable")
	}
	entries := make([]map[string]any, 0, len(raw))
	for _, u := range raw {
		harness := u.Harness
		if harness == "agy" {
			harness = "antigravity"
		}
		if !chat.ValidHarness(harness) {
			continue
		}
		quota := make([]map[string]any, 0, len(u.Quota))
		for _, q := range u.Quota {
			pct := q.LeftPercent
			if pct < 0 {
				pct = 0
			} else if pct > 100 {
				pct = 100
			}
			quota = append(quota, map[string]any{
				"group":       phoneText(q.Group, 64),
				"period":      phoneText(q.Period, 32),
				"leftPercent": pct,
				"resetAt":     phoneText(q.ResetAt, 64),
				"paused":      q.Paused,
			})
		}
		entries = append(entries, map[string]any{
			"harness":                harness,
			"label":                  phoneText(u.Label, 120),
			"available":              u.Available,
			"observedAt":             phoneText(u.ObservedAt, 64),
			"permissionsUnavailable": u.PermissionsUnavailable,
			"quota":                  quota,
		})
	}
	return encode(map[string]any{
		"ok":        true,
		"updatedAt": time.Now().UnixMilli(),
		"entries":   entries,
	})
}

func (s *Session) handleSteer(ctx, life, peer context.Context, ap activeProject, t chat.Thread, q command) []byte {
	a := s.access
	steerer, ok := a.ai.(steerAssistant)
	if !ok {
		return failure("unavailable")
	}
	if q.DocumentID != "" {
		t.DocumentID = q.DocumentID
	}
	agents, validOptions := a.options(q.Options, &t)
	if !validOptions || (strings.TrimSpace(q.Message) == "" && q.Upload == "") || (q.DocumentID == "" && !s.chatDocument(ctx, ap.project.ID, t.DocumentID)) || !a.selectChatSettings(ctx, &t, q) {
		return failure("denied")
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	files, ok := a.takeFiles(ctx, peer, q)
	if len(files) > 0 {
		defer func() {
			if files != nil {
				a.ai.(composerService).DiscardRemoteFiles(files)
			}
		}()
	}
	if !ok || ctx.Err() != nil || life.Err() != nil {
		return failure("invalid")
	}
	id, err := steerer.SteerChat(ctx, app.ChatRequest{
		Attachments:      files,
		SubagentsEnabled: agents,
		Remote:           true,
		ThreadID:         t.ID,
		Scope:            ai.Scope{ProjectID: ap.project.ID, DocumentID: t.DocumentID},
		Message:          q.Message,
		Harness:          t.Harness,
		Model:            t.Model,
		Effort:           t.Effort,
		SkillMode:        t.SkillMode,
		SkillNames:       t.SkillNames,
	})
	if err != nil || id == "" {
		return failure("unavailable")
	}
	files = nil
	a.mu.Lock()
	if a.life == life {
		a.runs[t.ID] = id
	}
	a.mu.Unlock()
	return encode(map[string]any{"ok": true, "runId": id})
}

func projectSubagent(task chat.Subagent) map[string]any {
	var elapsedMs int64
	if task.CreatedAt != "" {
		if start, err := time.Parse(time.RFC3339, task.CreatedAt); err == nil {
			end := time.Now()
			if task.FinishedAt != "" {
				if fin, err := time.Parse(time.RFC3339, task.FinishedAt); err == nil {
					end = fin
				}
			}
			if d := end.Sub(start).Milliseconds(); d > 0 {
				elapsedMs = d
			}
		}
	}
	return map[string]any{
		"taskId":        task.TaskID,
		"childThreadId": task.ChildThreadID,
		"title":         phoneText(task.Title, 160),
		"role":          phoneText(task.Role, 64),
		"harness":       task.Harness,
		"model":         phoneText(task.Model, 120),
		"status":        task.Status,
		"workState":     task.WorkState,
		"summary":       phoneText(task.Summary, 1024),
		"error":         phoneText(task.Error, 512),
		"createdAt":     task.CreatedAt,
		"finishedAt":    task.FinishedAt,
		"elapsedMs":     elapsedMs,
	}
}

func (s *Session) handleSubagents(ctx context.Context, ap activeProject, q command) []byte {
	a := s.access
	t, err := a.chats.GetThread(ctx, q.Thread)
	if err != nil || t.ProjectID != ap.project.ID || t.ArchivedAt != "" {
		return failure("denied")
	}
	if a.subagents == nil {
		return encode(map[string]any{"ok": true, "items": []any{}})
	}
	tasks, err := a.subagents.List(ctx, t.ID)
	if err != nil {
		return failure("unavailable")
	}
	items := make([]map[string]any, 0, len(tasks))
	for _, task := range tasks {
		items = append(items, projectSubagent(task))
	}
	return encode(map[string]any{"ok": true, "items": items})
}

func (s *Session) handleSubagentMessages(ctx context.Context, ap activeProject, q command) []byte {
	a := s.access
	if a.subagents == nil || q.TaskID == "" {
		return failure("denied")
	}
	parent, err := a.chats.GetThread(ctx, q.Thread)
	if err != nil || parent.ProjectID != ap.project.ID || parent.ArchivedAt != "" {
		return failure("denied")
	}
	task, err := a.subagents.Get(ctx, q.TaskID)
	if err != nil || task.ParentThreadID != parent.ID || task.ChildThreadID == "" {
		return failure("denied")
	}
	child, err := a.chats.GetThread(ctx, task.ChildThreadID)
	if err != nil || child.ProjectID != ap.project.ID {
		return failure("denied")
	}
	page, err := a.chats.ListMessages(ctx, child.ID, q.Cursor, 16)
	if err != nil {
		return failure("unavailable")
	}
	var run ai.Run
	running := false
	if task.ChildRunID != "" {
		if r, err := a.ai.GetRun(task.ChildRunID); err == nil && r.Scope.ProjectID == ap.project.ID {
			run = r
			running = r.Status == "queued" || r.Status == "running"
		}
	}
	answer := map[string]any{"ok": true, "readOnly": true}
	messagePage(answer, page, run, running, q.Cursor == "")
	projectActivity(answer, ap.project.ID, child, page, run, q.Cursor == "")
	return encode(answer)
}

func (s *Session) handleCancelSubagent(ctx context.Context, ap activeProject, q command) []byte {
	a := s.access
	if a.subagents == nil || q.TaskID == "" {
		return failure("denied")
	}
	parent, err := a.chats.GetThread(ctx, q.Thread)
	if err != nil || parent.ProjectID != ap.project.ID || parent.ArchivedAt != "" {
		return failure("denied")
	}
	task, err := a.subagents.Get(ctx, q.TaskID)
	if err != nil || task.ParentThreadID != parent.ID {
		return failure("denied")
	}
	cancelled, err := a.subagents.CancelByUser(ctx, task.TaskID)
	if err != nil {
		return failure("unavailable")
	}
	return encode(map[string]any{"ok": true, "task": projectSubagent(cancelled)})
}

func (s *Session) handleSchedules(ctx context.Context, ap activeProject, q command) []byte {
	a := s.access
	lister, ok := a.ai.(scheduleLister)
	if !ok {
		return encode(map[string]any{"ok": true, "items": []any{}})
	}
	list, err := lister.ListSchedules(ctx, chat.ListSchedulesRequest{
		ProjectID:     ap.project.ID,
		IncludePaused: true,
	})
	if err != nil {
		return failure("unavailable")
	}
	items := make([]map[string]any, 0, len(list))
	for _, sc := range list {
		if sc.ProjectID != ap.project.ID {
			continue
		}
		if q.Thread != "" && sc.ThreadID != q.Thread {
			continue
		}
		status := "pending"
		if sc.Paused {
			status = "paused"
		}
		items = append(items, map[string]any{
			"id":         sc.ID,
			"projectId":  sc.ProjectID,
			"threadId":   sc.ThreadID,
			"documentId": sc.DocumentID,
			"targetMode": sc.TargetMode,
			"title":      phoneText(sc.Title, 1024),
			"task":       phoneText(sc.Task, 1024),
			"dueAt":      sc.DueAt,
			"status":     status,
			"paused":     sc.Paused,
		})
	}
	return encode(map[string]any{"ok": true, "items": items})
}

func (s *Session) handleCancelSchedule(ctx context.Context, ap activeProject, q command) []byte {
	a := s.access
	if q.ScheduleID == "" {
		return failure("denied")
	}
	t, err := a.chats.GetThread(ctx, q.Thread)
	if err != nil || t.ProjectID != ap.project.ID {
		return failure("denied")
	}
	cancelled, err := a.chats.CancelSchedule(ctx, t.ID, q.ScheduleID)
	if err != nil {
		return failure("unavailable")
	}
	return encode(map[string]any{"ok": true, "cancelled": cancelled})
}
