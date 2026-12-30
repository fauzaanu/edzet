package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"

	"edzet/internal/chat"
	"edzet/internal/model"
	"github.com/google/uuid"
)

const chatThreadQuery = `t.id, COALESCE(t.project_id, ''), t.document_id, COALESCE(t.parent_thread_id, ''), t.relation, t.root_thread_id, t.depth,
	t.title, t.skill_mode, t.skill_names, t.subagents_enabled, t.harness, t.model, t.effort,
	(SELECT COUNT(*) FROM chat_messages m WHERE m.thread_id = t.id),
	t.created_at, t.updated_at, COALESCE(t.last_message_at, ''), COALESCE(t.archived_at, ''), t.scheduled_chain_depth,
	COALESCE(s.id, ''), COALESCE(s.project_id, ''), COALESCE(s.thread_id, ''), COALESCE(s.target_mode, ''),
	COALESCE(s.document_id, ''), COALESCE(s.title, ''), COALESCE(s.due_at, ''), COALESCE(s.task, ''),
	COALESCE(s.paused, 0), COALESCE(s.harness, ''), COALESCE(s.model, ''), COALESCE(s.effort, ''),
	COALESCE(s.skill_mode, ''), COALESCE(s.subagents_enabled, 1), COALESCE(s.created_at, ''), COALESCE(s.updated_at, '')
	FROM chat_threads t LEFT JOIN chat_schedules s ON s.id = (
		SELECT s2.id FROM chat_schedules s2
		WHERE s2.thread_id = t.id AND s2.paused = 0 AND s2.target_mode = 'existing_thread'
		ORDER BY s2.due_at ASC, s2.id ASC LIMIT 1
	)`

func scanChatThread(row scanner) (chat.Thread, error) {
	var t chat.Thread
	var skills sql.NullString
	var schedule chat.Schedule
	if err := row.Scan(&t.ID, &t.ProjectID, &t.DocumentID, &t.ParentThreadID, &t.Relation, &t.RootThreadID, &t.Depth,
		&t.Title, &t.SkillMode, &skills, &t.SubagentsOn, &t.Harness, &t.Model, &t.Effort, &t.MessageCount,
		&t.CreatedAt, &t.UpdatedAt, &t.LastMessageAt, &t.ArchivedAt, &t.ChainDepth,
		&schedule.ID, &schedule.ProjectID, &schedule.ThreadID, &schedule.TargetMode,
		&schedule.DocumentID, &schedule.Title, &schedule.DueAt, &schedule.Task,
		&schedule.Paused, &schedule.Harness, &schedule.Model, &schedule.Effort,
		&schedule.SkillMode, &schedule.SubagentsEnabled, &schedule.CreatedAt, &schedule.UpdatedAt); err != nil {
		return t, classify(err)
	}
	if schedule.ID != "" {
		t.Schedule = &schedule
	}
	if skills.Valid {
		names := []string{}
		if err := json.Unmarshal([]byte(skills.String), &names); err != nil {
			return t, err
		}
		t.SkillNames = &names
	}
	return t, nil
}

func skillNamesValue(names *[]string) (any, error) {
	if names == nil {
		return nil, nil
	}
	data, err := json.Marshal(append([]string{}, *names...))
	return string(data), err
}

// CreateChatThread stores a new thread. A thread with a parent is a sub-agent
// thread of that parent's root.
func (s *Store) CreateChatThread(ctx context.Context, t chat.Thread) (chat.Thread, error) {
	now := timestamp()
	t.ID = uuid.NewString()
	t.Relation, t.RootThreadID, t.Depth = chat.RelationChat, t.ID, 0
	var parent any
	if t.ParentThreadID != "" {
		t.Relation, t.Depth, parent = chat.RelationSubagent, 1, t.ParentThreadID
	}
	t.SkillMode = chat.SkillMode(t.SkillMode)
	skills, err := skillNamesValue(t.SkillNames)
	if err != nil {
		return t, err
	}
	var projectID any
	if t.ProjectID != "" {
		projectID = t.ProjectID
	}
	err = s.write(ctx, func(tx *sql.Tx) error {
		if parent != nil {
			if err := tx.QueryRowContext(ctx, "SELECT root_thread_id FROM chat_threads WHERE id = ?", t.ParentThreadID).Scan(&t.RootThreadID); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO chat_threads
			(id, project_id, document_id, parent_thread_id, relation, root_thread_id, depth, title, skill_mode, skill_names,
			 subagents_enabled, harness, model, effort, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			t.ID, projectID, t.DocumentID, parent, t.Relation, t.RootThreadID, t.Depth, t.Title, t.SkillMode, skills,
			t.SubagentsOn, t.Harness, t.Model, t.Effort, now, now)
		return err
	})
	if err != nil {
		return t, err
	}
	return s.GetChatThread(ctx, t.ID)
}

func (s *Store) GetChatThread(ctx context.Context, id string) (chat.Thread, error) {
	t, err := scanChatThread(s.reader().QueryRowContext(ctx, "SELECT "+chatThreadQuery+" WHERE t.id = ?", id))
	if err != nil {
		if model.ErrNotFound == errorCode(err) {
			return t, failure(model.ErrNotFound, "chat thread not found")
		}
		return t, err
	}
	rows, err := s.reader().QueryContext(ctx, "SELECT harness, session_id FROM chat_thread_sessions WHERE thread_id = ?", id)
	if err != nil {
		return t, classify(err)
	}
	defer rows.Close()
	for rows.Next() {
		var harness, session string
		if err := rows.Scan(&harness, &session); err != nil {
			return t, err
		}
		if t.Sessions == nil {
			t.Sessions = map[string]string{}
		}
		t.Sessions[harness] = session
	}
	return t, classify(rows.Err())
}

func errorCode(err error) model.ErrorCode {
	if domain, ok := err.(*model.Error); ok {
		return domain.Code
	}
	return ""
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// ListChatThreads pages threads of a project (or unlinked standalone threads
// when req.Unlinked is true and req.ProjectID is empty), most recently updated
// first. The request is already validated: Limit is set.
func (s *Store) ListChatThreads(ctx context.Context, req chat.ListThreadsRequest) (chat.ThreadPage, error) {
	var where []string
	var args []any
	if req.Unlinked && req.ProjectID == "" {
		where = []string{"t.project_id IS NULL"}
	} else {
		where, args = []string{"t.project_id = ?"}, []any{req.ProjectID}
	}
	if !req.AllDocuments && !(req.Unlinked && req.ProjectID == "") {
		where, args = append(where, "t.document_id = ?"), append(args, req.DocumentID)
	}
	if !req.IncludeSubagents {
		where = append(where, "t.relation = 'chat'")
	}
	if !req.IncludeArchived {
		where = append(where, "t.archived_at IS NULL")
	}
	if req.Query != "" {
		pattern := "%" + likeEscaper.Replace(req.Query) + "%"
		where = append(where, `(t.title LIKE ? ESCAPE '\' OR EXISTS (SELECT 1 FROM chat_messages m WHERE m.thread_id = t.id AND m.text LIKE ? ESCAPE '\'))`)
		args = append(args, pattern, pattern)
	}
	if req.Cursor != "" {
		parts, err := chat.DecodeCursor(req.Cursor, 2)
		if err != nil {
			return chat.ThreadPage{}, err
		}
		where, args = append(where, "(t.updated_at < ? OR (t.updated_at = ? AND t.id < ?))"), append(args, parts[0], parts[0], parts[1])
	}
	items, err := list(ctx, s.reader(), scanChatThread, "SELECT "+chatThreadQuery+" WHERE "+
		strings.Join(where, " AND ")+" ORDER BY t.updated_at DESC, t.id DESC LIMIT ?", append(args, req.Limit+1)...)
	if err != nil {
		return chat.ThreadPage{}, err
	}
	page := chat.ThreadPage{Items: items}
	if len(items) > req.Limit {
		page.Items = items[:req.Limit]
		last := page.Items[req.Limit-1]
		page.NextCursor = chat.EncodeCursor(last.UpdatedAt, last.ID)
	}
	return page, nil
}

// UpdateChatThread saves the latest file context, title, settings and archive state.
func (s *Store) UpdateChatThread(ctx context.Context, t chat.Thread) (chat.Thread, error) {
	skills, err := skillNamesValue(t.SkillNames)
	if err != nil {
		return t, err
	}
	var archived any
	if t.ArchivedAt != "" {
		archived = t.ArchivedAt
	}
	err = s.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE chat_threads SET document_id = ?, title = ?, skill_mode = ?, skill_names = ?, subagents_enabled = ?,
			harness = ?, model = ?, effort = ?, archived_at = ?, updated_at = ? WHERE id = ?`,
			t.DocumentID, t.Title, chat.SkillMode(t.SkillMode), skills, t.SubagentsOn, t.Harness, t.Model, t.Effort, archived, timestamp(), t.ID)
		return oneRow(result, err, "chat thread not found")
	})
	if err != nil {
		return t, err
	}
	return s.GetChatThread(ctx, t.ID)
}

func oneRow(result sql.Result, err error, missing string) error {
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		if err != nil {
			return err
		}
		return failure(model.ErrNotFound, "%s", missing)
	}
	return nil
}

// ArchiveTimestamp is the value stored for a thread archived now.
func ArchiveTimestamp() string { return timestamp() }

// DeleteChatThread removes a thread with its messages, sessions, sub-agent
// tasks and sub-agent threads.
func (s *Store) DeleteChatThread(ctx context.Context, id string) (chat.DeleteResult, error) {
	result := chat.DeleteResult{ThreadID: id}
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT
			(SELECT COUNT(*) FROM chat_threads WHERE parent_thread_id = ?1),
			(SELECT COUNT(*) FROM chat_messages WHERE thread_id = ?1 OR thread_id IN (SELECT id FROM chat_threads WHERE parent_thread_id = ?1))`,
			id).Scan(&result.SubagentThreads, &result.Messages); err != nil {
			return err
		}
		deleted, err := tx.ExecContext(ctx, "DELETE FROM chat_threads WHERE id = ?", id)
		return oneRow(deleted, err, "chat thread not found")
	})
	return result, err
}

const chatMessageColumns = `id, thread_id, seq, role, text, harness, model, effort, run_id, status, origin, error,
	attachments_json, activity_json, thoughts_json, created_at`

func scanChatMessage(row scanner) (chat.Message, error) {
	var m chat.Message
	var attachments, activity, thoughts string
	if err := row.Scan(&m.ID, &m.ThreadID, &m.Seq, &m.Role, &m.Text, &m.Harness, &m.Model, &m.Effort, &m.RunID, &m.Status, &m.Origin, &m.Error,
		&attachments, &activity, &thoughts, &m.CreatedAt); err != nil {
		return m, classify(err)
	}
	m.Attachments = []chat.AttachmentRef{}
	if err := json.Unmarshal([]byte(attachments), &m.Attachments); err != nil {
		return m, err
	}
	m.Activity, m.Thoughts = json.RawMessage(activity), json.RawMessage(thoughts)
	return m, nil
}

func jsonArray(raw json.RawMessage) string {
	var items []json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &items) != nil {
		return "[]"
	}
	return string(raw)
}

// AppendChatMessages adds messages to the end of a thread and returns the ones
// it stored. A message whose run already has one of the same role is skipped,
// so recording a run twice is harmless. An empty CreatedAt means now.
func (s *Store) AppendChatMessages(ctx context.Context, threadID string, messages []chat.Message) ([]chat.Message, error) {
	stored := []chat.Message{}
	err := s.write(ctx, func(tx *sql.Tx) error {
		var seq int
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq), 0) FROM chat_messages WHERE thread_id = ?", threadID).Scan(&seq); err != nil {
			return err
		}
		now := timestamp()
		last := ""
		hasUser := false
		for _, m := range messages {
			if m.RunID != "" {
				var exists int
				if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM chat_messages WHERE thread_id = ? AND run_id = ? AND role = ?",
					threadID, m.RunID, m.Role).Scan(&exists); err != nil {
					return err
				}
				if exists != 0 {
					continue
				}
			}
			seq++
			m.ID, m.ThreadID, m.Seq = uuid.NewString(), threadID, seq
			if m.CreatedAt == "" {
				m.CreatedAt = now
			}
			if m.Attachments == nil {
				m.Attachments = []chat.AttachmentRef{}
			}
			attachments, err := json.Marshal(m.Attachments)
			if err != nil {
				return err
			}
			m.Activity, m.Thoughts = json.RawMessage(jsonArray(m.Activity)), json.RawMessage(jsonArray(m.Thoughts))
			if _, err := tx.ExecContext(ctx, `INSERT INTO chat_messages
				(id, thread_id, seq, role, text, harness, model, effort, run_id, status, origin, error,
				 attachments_json, activity_json, thoughts_json, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				m.ID, m.ThreadID, m.Seq, m.Role, m.Text, m.Harness, m.Model, m.Effort, m.RunID, m.Status, m.Origin, m.Error,
				string(attachments), string(m.Activity), string(m.Thoughts), m.CreatedAt); err != nil {
				return err
			}
			last = max(last, m.CreatedAt)
			if m.Role == "user" {
				hasUser = true
			}
			stored = append(stored, m)
		}
		if len(stored) == 0 {
			return nil
		}
		var (
			result sql.Result
			err    error
		)
		if hasUser {
			result, err = tx.ExecContext(ctx, "UPDATE chat_threads SET last_message_at = ?, updated_at = ?, scheduled_chain_depth = 0 WHERE id = ?", last, now, threadID)
			if err == nil {
				_, err = tx.ExecContext(ctx, "UPDATE chat_schedules SET chain_depth = 0 WHERE thread_id = ? OR source_thread_id = ?", threadID, threadID)
			}
		} else {
			result, err = tx.ExecContext(ctx, "UPDATE chat_threads SET last_message_at = ?, updated_at = ? WHERE id = ?", last, now, threadID)
		}
		return oneRow(result, err, "chat thread not found")
	})
	return stored, err
}

// ListChatMessages pages a thread newest first. A cursor continues with the
// messages older than the page before it.
func (s *Store) ListChatMessages(ctx context.Context, threadID, cursor string, limit int) (chat.MessagePage, error) {
	before := int64(1) << 62
	if cursor != "" {
		parts, err := chat.DecodeCursor(cursor, 1)
		if err != nil {
			return chat.MessagePage{}, err
		}
		if before, err = strconv.ParseInt(parts[0], 10, 64); err != nil {
			return chat.MessagePage{}, failure(model.ErrValidation, "invalid cursor")
		}
	}
	items, err := list(ctx, s.reader(), scanChatMessage, "SELECT "+chatMessageColumns+
		" FROM chat_messages WHERE thread_id = ? AND seq < ? ORDER BY seq DESC LIMIT ?", threadID, before, limit+1)
	if err != nil {
		return chat.MessagePage{}, err
	}
	page := chat.MessagePage{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		page.NextCursor = chat.EncodeCursor(strconv.Itoa(page.Items[limit-1].Seq))
	}
	return page, nil
}

func (s *Store) SetChatSession(ctx context.Context, threadID, harness, sessionID string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO chat_thread_sessions (thread_id, harness, session_id, updated_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (thread_id, harness) DO UPDATE SET session_id = excluded.session_id, updated_at = excluded.updated_at`,
			threadID, harness, sessionID, timestamp())
		return err
	})
}

// ReplaceChatHistory replaces all messages of a chat thread inside a single
// transaction and clears every cached provider session for the thread so the
// next turn transmits the edited history on a fresh provider session.
func (s *Store) ReplaceChatHistory(ctx context.Context, threadID string, messages []chat.EditableMessage) ([]chat.Message, error) {
	cleaned, err := chat.CleanEditableMessages(messages)
	if err != nil {
		return nil, err
	}
	stored := make([]chat.Message, 0, len(cleaned))
	err = s.write(ctx, func(tx *sql.Tx) error {
		var (
			title    string
			relation chat.Relation
		)
		if err := tx.QueryRowContext(ctx, "SELECT title, relation FROM chat_threads WHERE id = ?", threadID).Scan(&title, &relation); err != nil {
			err = classify(err)
			if errorCode(err) == model.ErrNotFound {
				return failure(model.ErrNotFound, "chat thread not found")
			}
			return err
		}
		if relation != chat.RelationChat {
			return failure(model.ErrValidation, "a sub-agent thread's history cannot be edited")
		}

		existingRows, err := tx.QueryContext(ctx, "SELECT "+chatMessageColumns+" FROM chat_messages WHERE thread_id = ? ORDER BY seq ASC", threadID)
		if err != nil {
			return classify(err)
		}
		existingByID := map[string]chat.Message{}
		for existingRows.Next() {
			m, err := scanChatMessage(existingRows)
			if err != nil {
				_ = existingRows.Close()
				return err
			}
			existingByID[m.ID] = m
		}
		if err := existingRows.Err(); err != nil {
			_ = existingRows.Close()
			return classify(err)
		}
		_ = existingRows.Close()

		if _, err := tx.ExecContext(ctx, "DELETE FROM chat_messages WHERE thread_id = ?", threadID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM chat_thread_sessions WHERE thread_id = ?", threadID); err != nil {
			return err
		}

		now := timestamp()
		usedIDs := map[string]bool{}
		var lastAt any
		for i, item := range cleaned {
			seq := i + 1
			var m chat.Message
			if item.ID != "" && !usedIDs[item.ID] {
				if prev, ok := existingByID[item.ID]; ok && prev.Role == item.Role && prev.Text == item.Text {
					usedIDs[item.ID] = true
					m = prev
					m.Seq = seq
				}
			}
			if m.ID == "" {
				m = chat.Message{
					ID:          uuid.NewString(),
					ThreadID:    threadID,
					Seq:         seq,
					Role:        item.Role,
					Text:        item.Text,
					Status:      chat.StatusDone,
					Origin:      chat.OriginSynthetic,
					Attachments: []chat.AttachmentRef{},
					Activity:    json.RawMessage("[]"),
					Thoughts:    json.RawMessage("[]"),
					CreatedAt:   now,
				}
			}
			if m.Attachments == nil {
				m.Attachments = []chat.AttachmentRef{}
			}
			attachments, err := json.Marshal(m.Attachments)
			if err != nil {
				return err
			}
			m.Activity, m.Thoughts = json.RawMessage(jsonArray(m.Activity)), json.RawMessage(jsonArray(m.Thoughts))
			if _, err := tx.ExecContext(ctx, `INSERT INTO chat_messages
				(id, thread_id, seq, role, text, harness, model, effort, run_id, status, origin, error,
				 attachments_json, activity_json, thoughts_json, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				m.ID, m.ThreadID, m.Seq, m.Role, m.Text, m.Harness, m.Model, m.Effort, m.RunID, m.Status, m.Origin, m.Error,
				string(attachments), string(m.Activity), string(m.Thoughts), m.CreatedAt); err != nil {
				return err
			}
			if lastStr, ok := lastAt.(string); !ok || m.CreatedAt > lastStr {
				lastAt = m.CreatedAt
			}
			stored = append(stored, m)
		}

		nextTitle := title
		if (nextTitle == "" || nextTitle == "New chat") && len(stored) > 0 {
			for _, m := range stored {
				if m.Role == "user" {
					nextTitle = chat.TitleFromMessage(m.Text)
					break
				}
			}
			if nextTitle == "" || nextTitle == "New chat" {
				nextTitle = chat.TitleFromMessage(stored[0].Text)
			}
		}
		result, err := tx.ExecContext(ctx,
			"UPDATE chat_threads SET title = ?, last_message_at = ?, updated_at = ?, scheduled_chain_depth = 0 WHERE id = ?",
			nextTitle, lastAt, now, threadID)
		return oneRow(result, err, "chat thread not found")
	})
	return stored, err
}

func (s *Store) GetThreadChainDepth(ctx context.Context, threadID string) (int, error) {
	var depth int
	err := s.reader().QueryRowContext(ctx, "SELECT scheduled_chain_depth FROM chat_threads WHERE id = ?", threadID).Scan(&depth)
	return depth, classify(err)
}

func (s *Store) SetThreadChainDepth(ctx context.Context, threadID string, depth int) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, "UPDATE chat_threads SET scheduled_chain_depth = ? WHERE id = ?", depth, threadID)
		return oneRow(result, err, "chat thread not found")
	})
}

const chatSubagentColumns = `id, parent_thread_id, child_thread_id, parent_run_id, child_run_id, client_request_id, role, mode, title, task,
	harness, model, effort, status, result, result_truncated, error, cancelled_by, delivered_at IS NOT NULL,
	created_at, COALESCE(started_at, ''), COALESCE(finished_at, '')`

func scanChatSubagent(row scanner) (chat.Subagent, error) {
	var a chat.Subagent
	if err := row.Scan(&a.TaskID, &a.ParentThreadID, &a.ChildThreadID, &a.ParentRunID, &a.ChildRunID, &a.ClientRequestID, &a.Role, &a.Mode,
		&a.Title, &a.Task, &a.Harness, &a.Model, &a.Effort, &a.Status, &a.Result, &a.ResultTruncated, &a.Error, &a.CancelledBy,
		&a.Delivered, &a.CreatedAt, &a.StartedAt, &a.FinishedAt); err != nil {
		return a, classify(err)
	}
	a.WorkState, a.Summary = chat.WorkState(a.Status), chat.Summary(a.Result)
	return a, nil
}

// CreateChatSubagent stores a queued task for an existing child thread.
func (s *Store) CreateChatSubagent(ctx context.Context, a chat.Subagent) (chat.Subagent, error) {
	if a.TaskID == "" {
		a.TaskID = uuid.NewString()
	}
	err := s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO chat_subagents
			(id, parent_thread_id, child_thread_id, parent_run_id, client_request_id, role, mode, title, task, harness, model, effort, status, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'queued', ?)`,
			a.TaskID, a.ParentThreadID, a.ChildThreadID, a.ParentRunID, a.ClientRequestID, a.Role, a.Mode, a.Title, a.Task,
			a.Harness, a.Model, a.Effort, timestamp())
		return err
	})
	if err != nil {
		return a, err
	}
	return s.GetChatSubagent(ctx, a.TaskID)
}

func (s *Store) GetChatSubagent(ctx context.Context, id string) (chat.Subagent, error) {
	a, err := scanChatSubagent(s.reader().QueryRowContext(ctx, "SELECT "+chatSubagentColumns+" FROM chat_subagents WHERE id = ?", id))
	if errorCode(err) == model.ErrNotFound {
		return a, failure(model.ErrNotFound, "sub-agent task not found")
	}
	return a, err
}

// ChatSubagentByRequest finds the task a parent already started for a client
// request id. The second result is false when there is none.
func (s *Store) ChatSubagentByRequest(ctx context.Context, parentThreadID, clientRequestID string) (chat.Subagent, bool, error) {
	a, err := scanChatSubagent(s.reader().QueryRowContext(ctx, "SELECT "+chatSubagentColumns+
		" FROM chat_subagents WHERE parent_thread_id = ? AND client_request_id = ?", parentThreadID, clientRequestID))
	if errorCode(err) == model.ErrNotFound {
		return a, false, nil
	}
	return a, err == nil, err
}

// ListChatSubagents lists a parent thread's tasks, oldest first.
func (s *Store) ListChatSubagents(ctx context.Context, parentThreadID string) ([]chat.Subagent, error) {
	return list(ctx, s.reader(), scanChatSubagent, "SELECT "+chatSubagentColumns+
		" FROM chat_subagents WHERE parent_thread_id = ? ORDER BY created_at, id", parentThreadID)
}

// PendingChatSubagents lists the settled tasks a parent has not been given.
func (s *Store) PendingChatSubagents(ctx context.Context, parentThreadID string) ([]chat.Subagent, error) {
	return list(ctx, s.reader(), scanChatSubagent, "SELECT "+chatSubagentColumns+` FROM chat_subagents
		WHERE parent_thread_id = ? AND delivered_at IS NULL AND status IN ('done', 'failed', 'cancelled')
		ORDER BY finished_at, id`, parentThreadID)
}

// CountChatSubagents returns a parent's live tasks and the tasks its root
// thread has started in total.
func (s *Store) CountChatSubagents(ctx context.Context, parentThreadID string) (live, total int, err error) {
	err = s.reader().QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM chat_subagents WHERE parent_thread_id = ?1 AND status IN ('queued', 'running')),
		(SELECT COUNT(*) FROM chat_subagents a JOIN chat_threads p ON p.id = a.parent_thread_id
			WHERE p.root_thread_id = (SELECT root_thread_id FROM chat_threads WHERE id = ?1))`, parentThreadID).Scan(&live, &total)
	return live, total, classify(err)
}

// StartChatSubagent records the child run of a queued task.
func (s *Store) StartChatSubagent(ctx context.Context, id, childRunID string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE chat_subagents SET status = 'running', child_run_id = ?, started_at = ?
			WHERE id = ? AND status = 'queued'`, childRunID, timestamp(), id)
		return oneRow(result, err, "sub-agent task not found")
	})
}

// FinishChatSubagent settles a live task. It reports false when the task had
// already settled or is gone. A delivered result is not handed over again.
func (s *Store) FinishChatSubagent(ctx context.Context, id, status, result string, truncated bool, failure string, delivered bool) (bool, error) {
	settled := false
	err := s.write(ctx, func(tx *sql.Tx) error {
		now := timestamp()
		var deliveredAt any
		if delivered {
			deliveredAt = now
		}
		updated, err := tx.ExecContext(ctx, `UPDATE chat_subagents SET status = ?, result = ?, result_truncated = ?, error = ?, finished_at = ?,
			delivered_at = COALESCE(delivered_at, ?) WHERE id = ? AND status IN ('queued', 'running')`,
			status, result, truncated, failure, now, deliveredAt, id)
		if err != nil {
			return err
		}
		n, err := updated.RowsAffected()
		settled = n == 1
		return err
	})
	return settled, err
}

// MarkChatSubagentsDelivered records that the parent has the results. It
// returns how many tasks were newly marked.
func (s *Store) MarkChatSubagentsDelivered(ctx context.Context, ids ...string) (int, error) {
	marked := 0
	err := s.write(ctx, func(tx *sql.Tx) error {
		now := timestamp()
		for _, id := range ids {
			result, err := tx.ExecContext(ctx, "UPDATE chat_subagents SET delivered_at = ? WHERE id = ? AND delivered_at IS NULL", now, id)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			marked += int(n)
		}
		return nil
	})
	return marked, err
}

// SetChatSubagentCancelledBy records who asked to cancel a live task.
func (s *Store) SetChatSubagentCancelledBy(ctx context.Context, id, by string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE chat_subagents SET cancelled_by = ? WHERE id = ? AND status IN ('queued', 'running') AND cancelled_by = ''", by, id)
		return err
	})
}

// FailLiveChatSubagents settles every live task as failed. No run survives a
// restart, so this runs once at startup.
func (s *Store) FailLiveChatSubagents(ctx context.Context, message string) (int, error) {
	failed := 0
	err := s.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE chat_subagents SET status = 'failed', error = ?, finished_at = ?
			WHERE status IN ('queued', 'running')`, message, timestamp())
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		failed = int(n)
		return err
	})
	return failed, err
}

// ChatImported reports whether a legacy transcript was handled before.
func (s *Store) ChatImported(ctx context.Context, sourceKey string) (bool, error) {
	var count int
	err := s.reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM chat_imports WHERE source_key = ?", sourceKey).Scan(&count)
	return count != 0, classify(err)
}

// RecordChatImport marks a legacy transcript as handled. An empty thread id
// records a transcript that was skipped.
func (s *Store) RecordChatImport(ctx context.Context, sourceKey, threadID string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var thread any
		if threadID != "" {
			thread = threadID
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO chat_imports (source_key, thread_id, imported_at) VALUES (?, ?, ?)", sourceKey, thread, timestamp())
		return err
	})
}
