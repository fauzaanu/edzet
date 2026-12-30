package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"edzet/internal/chat"
	"edzet/internal/model"
	"github.com/google/uuid"
)

const scheduleSelectColumns = `s.id, s.project_id, COALESCE(s.thread_id, ''), s.target_mode, s.document_id,
	s.title, s.task, s.due_at, s.paused, s.harness, s.model, s.effort, s.skill_mode, s.skill_names,
	s.subagents_enabled, s.chain_depth, s.source_thread_id, s.created_at, s.updated_at`

const scheduleReturningColumns = `id, project_id, COALESCE(thread_id, ''), target_mode, document_id,
	title, task, due_at, paused, harness, model, effort, skill_mode, skill_names,
	subagents_enabled, chain_depth, source_thread_id, created_at, updated_at`

const scheduleJoinedQuery = scheduleSelectColumns + `, COALESCE(t.title, ''), COALESCE(p.name, '')
	FROM chat_schedules s
	LEFT JOIN chat_threads t ON t.id = s.thread_id
	LEFT JOIN projects p ON p.id = s.project_id`

func normalizeScheduleDueAt(raw string) (string, error) {
	if parsed, err := time.Parse(timestampFormat, raw); err == nil {
		return parsed.UTC().Format(timestampFormat), nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return "", failure(model.ErrValidation, "invalid schedule due timestamp")
	}
	return parsed.UTC().Format(timestampFormat), nil
}

func scanScheduleCore(row scanner) (chat.Schedule, error) {
	var item chat.Schedule
	var skills sql.NullString
	if err := row.Scan(&item.ID, &item.ProjectID, &item.ThreadID, &item.TargetMode, &item.DocumentID,
		&item.Title, &item.Task, &item.DueAt, &item.Paused, &item.Harness, &item.Model, &item.Effort,
		&item.SkillMode, &skills, &item.SubagentsEnabled, &item.ChainDepth, &item.SourceThreadID,
		&item.CreatedAt, &item.UpdatedAt); err != nil {
		return item, classify(err)
	}
	if skills.Valid {
		names := []string{}
		if err := json.Unmarshal([]byte(skills.String), &names); err != nil {
			return item, err
		}
		item.SkillNames = &names
	}
	return item, nil
}

func scanScheduleJoined(row scanner) (chat.Schedule, error) {
	var item chat.Schedule
	var skills sql.NullString
	if err := row.Scan(&item.ID, &item.ProjectID, &item.ThreadID, &item.TargetMode, &item.DocumentID,
		&item.Title, &item.Task, &item.DueAt, &item.Paused, &item.Harness, &item.Model, &item.Effort,
		&item.SkillMode, &skills, &item.SubagentsEnabled, &item.ChainDepth, &item.SourceThreadID,
		&item.CreatedAt, &item.UpdatedAt, &item.ThreadTitle, &item.ProjectName); err != nil {
		return item, classify(err)
	}
	if skills.Valid {
		names := []string{}
		if err := json.Unmarshal([]byte(skills.String), &names); err != nil {
			return item, err
		}
		item.SkillNames = &names
	}
	return item, nil
}

// ScheduleChat creates one pending continuation for a chat thread.
func (s *Store) ScheduleChat(ctx context.Context, threadID, task string, due time.Time) (chat.Schedule, error) {
	id := uuid.NewString()
	now := timestamp()
	dueAt := due.UTC().Format(timestampFormat)
	err := s.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `INSERT INTO chat_schedules
			(id, project_id, thread_id, target_mode, document_id, title, task, due_at, paused,
			 harness, model, effort, skill_mode, skill_names, subagents_enabled, created_at, updated_at)
			SELECT ?, COALESCE(project_id, ''), id, ?, document_id, title, ?, ?, 0,
			       '', '', '', skill_mode, skill_names, subagents_enabled, ?, ?
			FROM chat_threads
			WHERE id = ? AND project_id IS NOT NULL AND archived_at IS NULL AND relation = 'chat'
			  AND NOT EXISTS (
			      SELECT 1 FROM chat_schedules
			      WHERE thread_id = chat_threads.id AND paused = 0 AND target_mode = 'existing_thread'
			  )`,
			id, chat.ScheduleTargetExisting, task, dueAt, now, now, threadID)
		return oneRow(result, err, "chat unavailable or already scheduled")
	})
	if err != nil {
		return chat.Schedule{}, err
	}
	return scanScheduleCore(s.reader().QueryRowContext(ctx, "SELECT "+scheduleSelectColumns+" FROM chat_schedules s WHERE s.id = ?", id))
}

func (s *Store) CreateSchedule(ctx context.Context, item chat.Schedule) (chat.Schedule, error) {
	if item.ID == "" {
		item.ID = uuid.NewString()
	}
	if item.TargetMode == "" {
		if item.ThreadID != "" {
			item.TargetMode = chat.ScheduleTargetExisting
		} else {
			item.TargetMode = chat.ScheduleTargetNewThread
		}
	}
	dueAt, err := normalizeScheduleDueAt(item.DueAt)
	if err != nil {
		return chat.Schedule{}, err
	}
	item.DueAt = dueAt
	now := timestamp()
	item.CreatedAt, item.UpdatedAt = now, now
	skills, err := skillNamesValue(item.SkillNames)
	if err != nil {
		return chat.Schedule{}, err
	}
	var threadID any
	if item.ThreadID != "" {
		threadID = item.ThreadID
	}
	err = s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO chat_schedules
			(id, project_id, thread_id, target_mode, document_id, title, task, due_at, paused,
			 harness, model, effort, skill_mode, skill_names, subagents_enabled, chain_depth, source_thread_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			item.ID, item.ProjectID, threadID, item.TargetMode, item.DocumentID, item.Title, item.Task, item.DueAt, item.Paused,
			item.Harness, item.Model, item.Effort, item.SkillMode, skills, item.SubagentsEnabled, item.ChainDepth, item.SourceThreadID, item.CreatedAt, item.UpdatedAt)
		return err
	})
	if err != nil {
		return chat.Schedule{}, err
	}
	return s.GetSchedule(ctx, item.ID)
}

func (s *Store) PendingScheduleForThread(ctx context.Context, threadID string) (*chat.Schedule, error) {
	if threadID == "" {
		return nil, nil
	}
	item, err := scanScheduleJoined(s.reader().QueryRowContext(ctx,
		"SELECT "+scheduleJoinedQuery+" WHERE (s.thread_id = ? OR s.source_thread_id = ?) AND s.paused = 0 ORDER BY s.due_at ASC, s.id ASC LIMIT 1",
		threadID, threadID))
	if errorCode(err) == model.ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *Store) PendingScheduleBySourceThread(ctx context.Context, sourceThreadID string) (*chat.Schedule, error) {
	if sourceThreadID == "" {
		return nil, nil
	}
	item, err := scanScheduleJoined(s.reader().QueryRowContext(ctx,
		"SELECT "+scheduleJoinedQuery+" WHERE s.source_thread_id = ? AND s.paused = 0 AND s.target_mode = ? ORDER BY s.due_at ASC, s.id ASC LIMIT 1",
		sourceThreadID, chat.ScheduleTargetNewThread))
	if errorCode(err) == model.ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *Store) GetSchedule(ctx context.Context, id string) (chat.Schedule, error) {
	item, err := scanScheduleJoined(s.reader().QueryRowContext(ctx, "SELECT "+scheduleJoinedQuery+" WHERE s.id = ?", id))
	if errorCode(err) == model.ErrNotFound {
		return item, failure(model.ErrNotFound, "scheduled task not found")
	}
	return item, err
}

func (s *Store) ListSchedules(ctx context.Context, req chat.ListSchedulesRequest) ([]chat.Schedule, error) {
	where := []string{"1=1"}
	args := []any{}
	if req.ProjectID != "" {
		where = append(where, "s.project_id = ?")
		args = append(args, req.ProjectID)
	}
	if !req.IncludePaused {
		where = append(where, "s.paused = 0")
	}
	return list(ctx, s.reader(), scanScheduleJoined,
		"SELECT "+scheduleJoinedQuery+" WHERE "+strings.Join(where, " AND ")+" ORDER BY s.paused ASC, s.due_at ASC, s.id ASC", args...)
}

func (s *Store) UpdateSchedule(ctx context.Context, item chat.Schedule) (chat.Schedule, error) {
	dueAt, err := normalizeScheduleDueAt(item.DueAt)
	if err != nil {
		return chat.Schedule{}, err
	}
	item.DueAt = dueAt
	err = s.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE chat_schedules
			SET title = ?, task = ?, due_at = ?, paused = ?, target_mode = ?, harness = ?, model = ?, effort = ?, updated_at = ?
			WHERE id = ?`,
			item.Title, item.Task, item.DueAt, item.Paused, item.TargetMode, item.Harness, item.Model, item.Effort, timestamp(), item.ID)
		return oneRow(result, err, "scheduled task not found")
	})
	if err != nil {
		return chat.Schedule{}, err
	}
	return s.GetSchedule(ctx, item.ID)
}

func (s *Store) SetSchedulePaused(ctx context.Context, id string, paused bool) (chat.Schedule, error) {
	err := s.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, "UPDATE chat_schedules SET paused = ?, updated_at = ? WHERE id = ?", paused, timestamp(), id)
		return oneRow(result, err, "scheduled task not found")
	})
	if err != nil {
		return chat.Schedule{}, err
	}
	return s.GetSchedule(ctx, id)
}

func (s *Store) DueSchedules(ctx context.Context, now time.Time) ([]chat.Schedule, error) {
	return list(ctx, s.reader(), scanScheduleCore,
		"SELECT "+scheduleSelectColumns+" FROM chat_schedules s WHERE s.paused = 0 AND s.due_at <= ? ORDER BY s.due_at ASC, s.id ASC",
		now.UTC().Format(timestampFormat))
}

func (s *Store) DueChats(ctx context.Context, now time.Time) ([]string, error) {
	return list(ctx, s.reader(), func(row scanner) (string, error) {
		var id string
		err := row.Scan(&id)
		return id, err
	}, `SELECT thread_id FROM chat_schedules WHERE paused = 0 AND thread_id IS NOT NULL AND due_at <= ? ORDER BY due_at`, now.UTC().Format(timestampFormat))
}

func (s *Store) RemoveScheduleByID(ctx context.Context, id string) (chat.Schedule, bool, error) {
	return s.ClaimScheduleByID(ctx, id)
}

func (s *Store) ClaimScheduleByID(ctx context.Context, id string) (chat.Schedule, bool, error) {
	var item chat.Schedule
	var removed bool
	err := s.write(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, `DELETE FROM chat_schedules WHERE id = ?
			RETURNING `+scheduleReturningColumns, id)
		scanned, err := scanScheduleCore(row)
		if errorCode(err) == model.ErrNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		item, removed = scanned, true
		return nil
	})
	return item, removed, err
}

func (s *Store) ClaimDueSchedule(ctx context.Context, id, expectedDueAt string, now time.Time) (chat.Schedule, bool, error) {
	var item chat.Schedule
	var removed bool
	nowStr := now.UTC().Format(timestampFormat)
	err := s.write(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, `DELETE FROM chat_schedules
			WHERE id = ? AND paused = 0 AND due_at = ? AND due_at <= ?
			RETURNING `+scheduleReturningColumns, id, expectedDueAt, nowStr)
		scanned, err := scanScheduleCore(row)
		if errorCode(err) == model.ErrNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		item, removed = scanned, true
		return nil
	})
	return item, removed, err
}

func (s *Store) RemoveSchedule(ctx context.Context, threadID, id string) (bool, error) {
	_, removed, err := s.ClaimSchedule(ctx, threadID, id)
	return removed, err
}

func (s *Store) RemoveScheduleForThread(ctx context.Context, threadID, id string) (bool, error) {
	if threadID == "" || id == "" {
		return false, nil
	}
	var removed bool
	err := s.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, "DELETE FROM chat_schedules WHERE (thread_id = ? OR source_thread_id = ?) AND id = ?", threadID, threadID, id)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		removed = n > 0
		return err
	})
	return removed, err
}

func (s *Store) RemoveSchedulesForSource(ctx context.Context, threadID string) (bool, error) {
	if threadID == "" {
		return false, nil
	}
	var removed bool
	err := s.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, "DELETE FROM chat_schedules WHERE (thread_id = ? OR source_thread_id = ?) AND paused = 0", threadID, threadID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		removed = n > 0
		return err
	})
	return removed, err
}

// ClaimSchedule consumes only the matching task and returns its original file.
// Cancellation or replacement can win this race, in which case nothing runs.
func (s *Store) ClaimSchedule(ctx context.Context, threadID, id string) (string, bool, error) {
	var documentID string
	var removed bool
	err := s.write(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "DELETE FROM chat_schedules WHERE thread_id=? AND id=? RETURNING document_id", threadID, id).Scan(&documentID)
		if err == sql.ErrNoRows {
			return nil
		}
		removed = err == nil
		return err
	})
	return documentID, removed, err
}

func (s *Store) NextSchedule(ctx context.Context) (time.Time, error) {
	var due sql.NullString
	if err := s.reader().QueryRowContext(ctx, "SELECT MIN(due_at) FROM chat_schedules WHERE paused = 0").Scan(&due); err != nil || !due.Valid {
		return time.Time{}, err
	}
	if parsed, err := time.Parse(timestampFormat, due.String); err == nil {
		return parsed, nil
	}
	return time.Parse(time.RFC3339Nano, due.String)
}

// ScheduledRepliesSinceUser counts autonomous turns without loading message text or activity.
func (s *Store) ScheduledRepliesSinceUser(ctx context.Context, threadID string) (int, error) {
	var count int
	err := s.reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM chat_messages
  WHERE thread_id = ? AND origin = ? AND seq > (
   SELECT COALESCE(MAX(seq), 0) FROM chat_messages WHERE thread_id = ? AND role = 'user'
  )`, threadID, chat.OriginScheduled, threadID).Scan(&count)
	return count, err
}
