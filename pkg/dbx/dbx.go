// Package dbx opens MySQL connection pools with enforced high-concurrency defaults
// and executes short local transactions with automatic deadlock/lock-wait retry.
//
// Never invoke RPC, HTTP, Redis, or Kafka calls inside a database transaction.
package dbx

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
)

const (
	mysqlDupEntry        uint16 = 1062
	mysqlLockWaitTimeout uint16 = 1205
	mysqlDeadlock        uint16 = 1213
	mysqlCheckConstraint uint16 = 3819

	defaultMaxOpen     = 50
	defaultMaxIdle     = 10
	defaultMaxLifetime = 30 * time.Minute

	defaultTxTimeout = 3 * time.Second
	maxTxAttempts    = 4
)

// Fixed +08:00 zone avoids depending on system tzdata inside minimal Alpine containers.
var shanghai = time.FixedZone("Asia/Shanghai", 8*60*60)

var (
	txTimeout    = defaultTxTimeout
	retryBackoff = [3]time.Duration{
		10 * time.Millisecond,
		20 * time.Millisecond,
		40 * time.Millisecond,
	}
)

// PoolConfig controls connection pool limits. Zero fields use production defaults; negatives are rejected.
type PoolConfig struct {
	MaxOpen     int
	MaxIdle     int
	MaxLifetime time.Duration
}

// NormalizePool replaces zero fields with defaults and rejects negative values.
func NormalizePool(pool PoolConfig) (PoolConfig, error) {
	if pool.MaxOpen < 0 || pool.MaxIdle < 0 || pool.MaxLifetime < 0 {
		return PoolConfig{}, errors.New("dbx: negative pool config")
	}
	if pool.MaxOpen == 0 {
		pool.MaxOpen = defaultMaxOpen
	}
	if pool.MaxIdle == 0 {
		pool.MaxIdle = defaultMaxIdle
	}
	if pool.MaxLifetime == 0 {
		pool.MaxLifetime = defaultMaxLifetime
	}
	return pool, nil
}

func normalizeConfig(dsn string) (*mysql.Config, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("dbx: parse dsn: %w", err)
	}
	cfg.ParseTime = true
	cfg.Loc = shanghai
	cfg.Timeout = time.Second
	cfg.ReadTimeout = 3 * time.Second
	cfg.WriteTimeout = 3 * time.Second
	if cfg.Params == nil {
		cfg.Params = make(map[string]string, 1)
	}
	delete(cfg.Params, "tx_isolation")
	cfg.Params["transaction_isolation"] = "'READ-COMMITTED'"
	return cfg, nil
}

// NormalizeDSN returns the normalized DSN with enforced timeouts, READ-COMMITTED isolation,
// ParseTime=true, and Asia/Shanghai timezone without connecting to MySQL.
func NormalizeDSN(dsn string) (string, error) {
	cfg, err := normalizeConfig(dsn)
	if err != nil {
		return "", err
	}
	return cfg.FormatDSN(), nil
}

// OpenSQL opens a *sql.DB MySQL pool using mysql.NewConnector (tzdata-free on Alpine),
// configures pool limits, and verifies connectivity via PingContext.
func OpenSQL(ctx context.Context, dsn string, pool PoolConfig) (*sql.DB, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	norm, err := NormalizePool(pool)
	if err != nil {
		return nil, err
	}
	cfg, err := normalizeConfig(dsn)
	if err != nil {
		return nil, err
	}
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, fmt.Errorf("dbx: connector: %w", err)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(norm.MaxOpen)
	db.SetMaxIdleConns(norm.MaxIdle)
	db.SetConnMaxLifetime(norm.MaxLifetime)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// Open opens a *sqlx.DB MySQL pool with enforced DSN parameters and pool limits.
func Open(ctx context.Context, dsn string, pool PoolConfig) (*sqlx.DB, error) {
	raw, err := OpenSQL(ctx, dsn, pool)
	if err != nil {
		return nil, err
	}
	return sqlx.NewDb(raw, "mysql"), nil
}

// IsDuplicate reports whether err wraps MySQL error 1062 (duplicate entry).
func IsDuplicate(err error) bool {
	n, ok := mysqlErrno(err)
	return ok && n == mysqlDupEntry
}

// IsCheckViolation reports whether err wraps MySQL error 3819 (check constraint violation).
func IsCheckViolation(err error) bool {
	n, ok := mysqlErrno(err)
	return ok && n == mysqlCheckConstraint
}

// MustAffectOne verifies that result affected exactly one row.
func MustAffectOne(result sql.Result) error {
	if result == nil {
		return errors.New("dbx: nil result")
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("dbx: expected 1 row affected, got %d", n)
	}
	return nil
}

func mysqlErrno(err error) (uint16, bool) {
	var me *mysql.MySQLError
	if !errors.As(err, &me) || me == nil {
		return 0, false
	}
	return me.Number, true
}
