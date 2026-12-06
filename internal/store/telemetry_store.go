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
