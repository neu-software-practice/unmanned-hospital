package dbx

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
)

func TestMySQLErrorClassifiers(t *testing.T) {
	t.Parallel()
	dup := &mysql.MySQLError{Number: 1062, Message: "Duplicate entry"}
	check := &mysql.MySQLError{Number: 3819, Message: "Check constraint"}
	deadlock := &mysql.MySQLError{Number: 1213, Message: "Deadlock"}
	lockWait := &mysql.MySQLError{Number: 1205, Message: "Lock wait timeout"}
	other := &mysql.MySQLError{Number: 1064, Message: "syntax"}

	tests := []struct {
		name  string
		err   error
		dup   bool
		check bool
	}{
		{name: "1062", err: dup, dup: true},
		{name: "1062 wrapped", err: fmt.Errorf("insert: %w", dup), dup: true},
		{name: "3819", err: check, check: true},
		{name: "3819 wrapped", err: fmt.Errorf("insert: %w", check), check: true},
		{name: "1213", err: deadlock},
		{name: "1205", err: lockWait},
		{name: "other", err: other},
		{name: "plain text", err: errors.New("Error 1062: Duplicate entry")},
		{name: "nil", err: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := IsDuplicate(tt.err); got != tt.dup {
				t.Fatalf("IsDuplicate = %v, want %v", got, tt.dup)
			}
			if got := IsCheckViolation(tt.err); got != tt.check {
				t.Fatalf("IsCheckViolation = %v, want %v", got, tt.check)
			}
		})
	}

	if !isRetryable(fmt.Errorf("tx: %w", deadlock)) {
		t.Fatal("1213 wrapped should be retryable")
	}
	if !isRetryable(lockWait) {
		t.Fatal("1205 should be retryable")
	}
	if isRetryable(dup) || isRetryable(errors.New("1213")) || isRetryable(nil) {
		t.Fatal("non lock errors must not be retryable")
	}
}

func TestMustAffectOne(t *testing.T) {
	t.Parallel()
	if err := MustAffectOne(stubResult{rows: 1}); err != nil {
		t.Fatal(err)
	}
	if err := MustAffectOne(stubResult{rows: 0}); err == nil {
		t.Fatal("0 rows should fail")
	}
	if err := MustAffectOne(stubResult{rows: 2}); err == nil {
		t.Fatal("2 rows should fail")
	}
	cause := errors.New("rows affected failed")
	if got := MustAffectOne(stubResult{err: cause}); !errors.Is(got, cause) {
		t.Fatalf("got %v, want %v", got, cause)
	}
	if err := MustAffectOne(nil); err == nil {
		t.Fatal("nil result should fail")
	}
}

func TestNormalizePool(t *testing.T) {
	t.Parallel()
	got, err := NormalizePool(PoolConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if got.MaxOpen != 50 || got.MaxIdle != 10 || got.MaxLifetime != 30*time.Minute {
		t.Fatalf("zero pool = %+v, want 50 / 10 / 30m", got)
	}
	for _, pool := range []PoolConfig{{MaxOpen: -1}, {MaxIdle: -1}, {MaxLifetime: -time.Second}} {
		if _, err := NormalizePool(pool); err == nil {
			t.Fatalf("negative pool %+v should fail", pool)
		}
	}
}

func TestNormalizeDSNOverrides(t *testing.T) {
	t.Parallel()
	in := "app:secret@tcp(127.0.0.1:3306)/hospital_billing?parseTime=false&loc=UTC&timeout=9s&readTimeout=9s&writeTimeout=9s&charset=utf8mb4&transaction_isolation='REPEATABLE-READ'&tx_isolation='REPEATABLE-READ'"
	out, err := NormalizeDSN(in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "9s") || strings.Contains(out, "REPEATABLE") || strings.Contains(out, "parseTime=false") || strings.Contains(out, "tx_isolation") {
		t.Fatalf("caller dsn params were not overridden: %s", out)
	}
	for _, token := range []string{
		"parseTime=true",
		"loc=Asia%2FShanghai",
		"timeout=1s",
		"readTimeout=3s",
		"writeTimeout=3s",
		"transaction_isolation=%27READ-COMMITTED%27",
		"charset=utf8mb4",
	} {
		if !strings.Contains(out, token) {
			t.Fatalf("missing forced param %s in %s", token, out)
		}
	}
}

func TestNormalizeDSNInvalidAndNilDB(t *testing.T) {
	t.Parallel()
	if _, err := NormalizeDSN("not-a-dsn"); err == nil {
		t.Fatal("expected invalid dsn error")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := Open(ctx, "app:secret@tcp(127.0.0.1:1)/none", PoolConfig{MaxOpen: -1}); err == nil {
		t.Fatal("expected negative pool error")
	}
	if err := WithTx(context.Background(), nil, func(*sqlx.Tx) error { return nil }); err == nil {
		t.Fatal("nil db should fail")
	}
	cctx, ccancel := context.WithCancel(context.Background())
	ccancel()
	if err := waitBackoff(cctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}

type stubResult struct {
	rows int64
	err  error
}

func (s stubResult) LastInsertId() (int64, error) { return 0, errors.New("no insert id") }
func (s stubResult) RowsAffected() (int64, error) { return s.rows, s.err }
