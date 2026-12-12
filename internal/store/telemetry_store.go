// Call record writes and retention deletes for the telemetry package.
package store

import (
	"context"
	"fmt"
	"time"

	"signalbox/internal/store/db"
)

// InsertCallRecords inserts all rows in one write transaction, so a batch
// either lands completely or not at all.
func (s *Store) InsertCallRecords(ctx context.Context, rows []db.InsertCallRecordParams) error {
	// tx holds the write transaction for the whole batch.
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin insert call records: %w", err)
	}
	// q runs the generated insert inside the transaction.
	q := s.writes.WithTx(tx)
	// row holds one call record for insertion.
	for _, row := range rows {
		// err reports the failed insert, which rolls the batch back.
		if err := q.InsertCallRecord(ctx, row); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("insert call record: %w", err)
		}
	}
	// err reports the commit failure.
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit call records: %w", err)
	}
	return nil
}

// ListCallRecords returns call records newest first under the filters of p.
func (s *Store) ListCallRecords(ctx context.Context, p db.ListCallRecordsParams) ([]db.ListCallRecordsRow, error) {
	return s.reads.ListCallRecords(ctx, p)
}

// GetCallRecord returns one call record by ID, or sql.ErrNoRows.
func (s *Store) GetCallRecord(ctx context.Context, id string) (db.CallRecord, error) {
	return s.reads.GetCallRecord(ctx, id)
}

// ListCallStatRows returns the start, duration, and outcome of every call in
// the window of p, oldest first.
func (s *Store) ListCallStatRows(ctx context.Context, p db.ListCallStatRowsParams) ([]db.ListCallStatRowsRow, error) {
	return s.reads.ListCallStatRows(ctx, p)
}

// ListCallTotals returns counts by client, server, name, and outcome in the inclusive range.
func (s *Store) ListCallTotals(ctx context.Context, p db.ListCallTotalsParams) ([]db.ListCallTotalsRow, error) {
	return s.reads.ListCallTotals(ctx, p)
}

// ListCallSummaryRows returns the grouping fields, duration, and outcome of
// every call in the window of p.
func (s *Store) ListCallSummaryRows(ctx context.Context, p db.ListCallSummaryRowsParams) ([]db.ListCallSummaryRowsRow, error) {
	return s.reads.ListCallSummaryRows(ctx, p)
}

// ListActivityEvents returns activity events newest first under the filters of p.
func (s *Store) ListActivityEvents(ctx context.Context, p db.ListActivityEventsParams) ([]db.ActivityEvent, error) {
	return s.reads.ListActivityEvents(ctx, p)
}

// PruneCallRecords deletes call records that started before cutoff and
// returns the number of deleted rows.
func (s *Store) PruneCallRecords(ctx context.Context, cutoff time.Time) (int64, error) {
	return s.writes.DeleteCallRecordsBefore(ctx, cutoff.UnixMilli())
}

// PruneActivityEvents deletes activity events older than cutoff and returns
// the number of deleted rows.
func (s *Store) PruneActivityEvents(ctx context.Context, cutoff time.Time) (int64, error) {
	return s.writes.DeleteActivityEventsBefore(ctx, cutoff.UnixMilli())
}
