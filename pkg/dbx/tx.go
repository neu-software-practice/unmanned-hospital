package dbx

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"
)

// WithTx executes fn inside a READ-COMMITTED local transaction with a 3s total timeout.
// MySQL deadlock (1213) and lock-wait timeout (1205) errors retry fn up to 4 total attempts.
func WithTx(ctx context.Context, db *sqlx.DB, fn func(tx *sqlx.Tx) error) error {
	return WithTxTimeout(ctx, db, txTimeout, fn)
}

// WithTxTimeout executes fn inside a READ-COMMITTED local transaction with an explicit timeout.
// Non-positive timeouts fall back to the 3s default.
func WithTxTimeout(ctx context.Context, db *sqlx.DB, timeout time.Duration, fn func(tx *sqlx.Tx) error) error {
	if db == nil {
		return errors.New("dbx: nil db")
	}
	if fn == nil {
		return errors.New("dbx: nil fn")
	}
	if timeout <= 0 {
		timeout = txTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var err error
	for attempt := 1; attempt <= maxTxAttempts; attempt++ {
		if attempt > 1 {
			if waitErr := waitBackoff(ctx, retryBackoff[attempt-2]); waitErr != nil {
				return waitErr
			}
		}
		err = runOnce(ctx, db, fn)
		if err == nil || !isRetryable(err) {
			return err
		}
	}
	return err
}

func runOnce(ctx context.Context, db *sqlx.DB, fn func(tx *sqlx.Tx) error) (err error) {
	tx, err := db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func isRetryable(err error) bool {
	n, ok := mysqlErrno(err)
	if !ok {
		return false
	}
	return n == mysqlDeadlock || n == mysqlLockWaitTimeout
}

func waitBackoff(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
