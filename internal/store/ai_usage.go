package store

import (
	"context"
	"database/sql"
	"time"
)

const (
	AIUsageFiveHours = 5 * time.Hour
	AIUsageWeek      = 7 * 24 * time.Hour
)

type AIUsageTotals struct {
	Harness                      string
	FiveHourRuns, FiveHourTokens int64
	WeeklyRuns, WeeklyTokens     int64
}

func (s *Store) StartAIUsage(ctx context.Context, id, harness, model string, promptChars int, createdAt time.Time) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO ai_usage (id, harness, model, prompt_chars, status, created_at)
			VALUES (?, ?, ?, ?, 'queued', ?)`, id, harness, model, promptChars, createdAt.UTC().Format(timestampFormat))
		return err
	})
}

func (s *Store) FinishAIUsage(ctx context.Context, id, status string, outputChars int) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE ai_usage SET status = ?, output_chars = ? WHERE id = ?", status, outputChars, id)
		return err
	})
}

// Estimate one token per four Unicode characters, rounded up per run.
func (s *Store) AIUsage(ctx context.Context, now time.Time) ([]AIUsageTotals, error) {
	now = now.UTC()
	return list(ctx, s.reader(), func(row scanner) (AIUsageTotals, error) {
		var totals AIUsageTotals
		err := row.Scan(&totals.Harness, &totals.FiveHourRuns, &totals.FiveHourTokens, &totals.WeeklyRuns, &totals.WeeklyTokens)
		return totals, err
	}, `SELECT harness,
		COUNT(*) FILTER (WHERE created_at >= ?1),
		COALESCE(SUM((prompt_chars + output_chars + 3) / 4) FILTER (WHERE created_at >= ?1), 0),
		COUNT(*), SUM((prompt_chars + output_chars + 3) / 4)
		FROM ai_usage WHERE created_at >= ?2 AND created_at <= ?3 GROUP BY harness`,
		now.Add(-AIUsageFiveHours).Format(timestampFormat), now.Add(-AIUsageWeek).Format(timestampFormat), now.Format(timestampFormat))
}
