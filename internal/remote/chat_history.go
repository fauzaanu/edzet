package remote

import (
	"cmp"
	"context"
	"errors"
	"strconv"

	"edzet/internal/chat"
	"edzet/internal/model"
)

func (s *Session) chatHistoryAction(ctx context.Context, ap activeProject, q command) []byte {
	denied := failure("denied")
	if !s.allowed() || s.access.chats == nil {
		return denied
	}
	a := s.access
	life := a.permission()
	if life == nil || !s.chatDocument(ctx, ap.project.ID, q.DocumentID) {
		return denied
	}
	if life.Err() != nil {
		return denied
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	var result []byte
	switch q.Op {
	case "chatArchived":
		result = s.archivedChats(ctx, ap, q)
	case "chatRename", "chatArchive", "chatRestore":
		t, err := a.chats.GetThread(ctx, q.Thread)
		if err != nil || t.ProjectID != ap.project.ID || t.Relation != chat.RelationChat ||
			(t.ArchivedAt != "") != (q.Op == "chatRestore") {
			return denied
		}
		if problem := s.reserveHistoryChange(ctx, life, ap, t.ID); problem != nil {
			return problem
		}
		defer func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.life == life {
				delete(a.runs, t.ID)
			}
		}()
		if life.Err() != nil {
			return denied
		}
		if !s.stillActive(ctx, ap) {
			return s.projectMismatchReply(ctx)
		}
		if q.Op == "chatRename" {
			_, err = a.chats.RenameThread(ctx, t.ID, q.Message)
		} else {
			_, err = a.chats.ArchiveThread(ctx, t.ID, q.Op == "chatArchive")
		}
		if errors.Is(err, model.ErrValidation) {
			return failure("invalid")
		}
		if err != nil {
			return failure("unavailable")
		}
		result = encode(map[string]bool{"ok": true})
	default:
		return denied
	}
	if life.Err() != nil {
		return denied
	}
	if !s.stillActive(ctx, ap) {
		return s.projectMismatchReply(ctx)
	}
	return result
}

// Check both the grant's in-flight send and the latest persisted desktop
// turn. Reserve the same slot as send without holding the lock across I/O.
func (s *Session) reserveHistoryChange(ctx, life context.Context, ap activeProject, thread string) []byte {
	a := s.access
	a.mu.Lock()
	id, tracked := a.runs[thread]
	a.mu.Unlock()
	if tracked && id == "" {
		return failure("busy")
	}
	page, err := a.chats.ListMessages(ctx, thread, "", 1)
	if err != nil {
		return failure("unavailable")
	}
	var latest string
	if len(page.Items) != 0 && page.Items[0].Role == "user" && page.Items[0].RunID != id {
		latest = page.Items[0].RunID
	}
	for _, runID := range []string{id, latest} {
		if runID == "" {
			continue
		}
		run, err := a.ai.GetRun(runID)
		if errors.Is(err, model.ErrNotFound) && runID != id {
			continue // A previous desktop session can leave an unanswered turn.
		}
		if err != nil {
			return failure("unavailable")
		}
		if run.RunID != runID || run.Scope.ProjectID != ap.project.ID {
			return failure("denied")
		}
		if run.Status == chat.StatusQueued || run.Status == chat.StatusRunning {
			return failure("busy")
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.life != life || life.Err() != nil || ctx.Err() != nil {
		return failure("denied")
	}
	if current, exists := a.runs[thread]; exists != tracked || current != id {
		return failure("busy")
	}
	a.runs[thread] = ""
	return nil
}

// IncludeArchived also returns open chats. Look ahead to the next archived
// row so a page of open chats never creates an empty continuation.
func (s *Session) archivedChats(ctx context.Context, ap activeProject, q command) []byte {
	const limit = 40
	req := chat.ListThreadsRequest{ProjectID: ap.project.ID, DocumentID: q.DocumentID,
		AllDocuments: q.DocumentID == "", IncludeArchived: true, Cursor: q.Cursor, Limit: chat.MaxPageSize}
	items := []map[string]string{}
	var cursor string
	for {
		page, err := s.access.chats.ListThreads(ctx, req)
		if err != nil {
			return failure("unavailable")
		}
		for _, t := range page.Items {
			if t.ArchivedAt == "" || t.ProjectID != ap.project.ID || t.Relation != chat.RelationChat {
				continue
			}
			if len(items) == limit {
				return encode(map[string]any{"ok": true, "items": items, "cursor": cursor})
			}
			items = append(items, map[string]string{"id": t.ID, "title": cmp.Or(t.Title, "New chat"), "harness": t.Harness, "model": t.Model, "effort": t.Effort, "count": strconv.Itoa(t.MessageCount), "at": cmp.Or(t.LastMessageAt, t.UpdatedAt, t.CreatedAt)})
			if len(items) == limit {
				cursor = chat.EncodeCursor(t.UpdatedAt, t.ID)
			}
		}
		if page.NextCursor == "" {
			return encode(map[string]any{"ok": true, "items": items, "cursor": ""})
		}
		req.Cursor = page.NextCursor
	}
}
