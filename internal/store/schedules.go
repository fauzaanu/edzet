package store

import (
	"context"
	"database/sql"
	"time"

	"edzet/internal/chat"
	"github.com/google/uuid"
)

// One pending continuation per chat. A duplicate call cannot move its deadline.
func (s *Store) ScheduleChat(ctx context.Context, threadID, task string, due time.Time) (chat.Schedule, error) {
	item := chat.Schedule{ID: uuid.NewString(), Task: task, DueAt: due.UTC().Format(timestampFormat)}
	err := s.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `INSERT INTO chat_schedules(thread_id,id,due_at,task,document_id)
			SELECT id, ?, ?, ?, document_id FROM chat_threads WHERE id = ? AND archived_at IS NULL AND relation = 'chat'
			ON CONFLICT(thread_id) DO NOTHING`, item.ID, item.DueAt, item.Task, threadID)
		return oneRow(result, err, "chat unavailable or already scheduled")
	})
	return item, err
}

func (s *Store) DueChats(ctx context.Context, now time.Time) ([]string, error) {
	return list(ctx, s.reader(), func(row scanner) (string, error) {
		var id string
		err := row.Scan(&id)
		return id, err
	}, `SELECT thread_id FROM chat_schedules WHERE due_at<=? ORDER BY due_at`, now.UTC().Format(timestampFormat))
}

func (s *Store) RemoveSchedule(ctx context.Context, threadID, id string) (bool, error) {
	_, removed, err := s.ClaimSchedule(ctx, threadID, id)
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
	if err := s.reader().QueryRowContext(ctx, "SELECT MIN(due_at) FROM chat_schedules").Scan(&due); err != nil || !due.Valid {
		return time.Time{}, err
	}
	return time.Parse(timestampFormat, due.String)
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
