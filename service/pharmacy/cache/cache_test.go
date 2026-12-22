package cache

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alicebob/miniredis/v2"
	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/redis/go-redis/v9"
)

func fixture(t *testing.T) (*Syncer, sqlmock.Sqlmock, *miniredis.Miniredis) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	m := miniredis.RunT(t)
	r := redis.NewClient(&redis.Options{Addr: m.Addr(), MaxRetries: -1})
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		db.Close()
		r.Close()
	})
	return NewSyncer(sqlx.NewDb(db, "mysql"), r), mock, m
}

func TestColdWarmAndOrdering(t *testing.T) {
	s, mock, m := fixture(t)
	ctx := t.Context()
	client := NewReadClient(m.Addr())
	defer client.Close()
	if client.Options().MaxRetries != 0 {
		t.Fatal("read retry")
	}
	mirror := s.NewMirror(client)
	names := []string{"missing", "drug"}
	for range 2 {
		if _, err := mirror.Query(ctx, names); !errors.Is(err, errno.ErrCacheUnavailable) {
			t.Fatal(err)
		}
	}
	if len(s.wake) != 1 {
		t.Fatal("no warmup")
	}
	mock.ExpectQuery("SELECT drug_id").WithArgs(0).WillReturnError(errors.New("DB offline"))
	if _, err := s.Warmup(ctx); err == nil || m.Exists(ready) {
		t.Fatal("published failed scan")
	}
	d := DrugSnapshot{DrugID: 1, Name: "drug", Spec: "box", DataVersion: 9007199254740993}
	if err := s.apply(ctx, d); err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("SELECT drug_id").WithArgs(0).WillReturnRows(sqlmock.NewRows([]string{"drug_id", "name", "spec", "unit_price_cents", "stock", "status", "data_version"}).AddRow(1, "drug", "box", 20, 7, 1, d.DataVersion-1))
	if n, err := s.Warmup(ctx); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	stale := d
	stale.Stock = 100
	if err := s.apply(ctx, stale); err != nil {
		t.Fatal(err)
	}
	got, err := mirror.Query(ctx, names)
	if err != nil || len(got) != 1 || got[0] != d {
		t.Fatal(got, err)
	}
	if m.TTL(ready) != 0 || m.TTL(index) != 0 || m.TTL(prefix+"1") != 0 {
		t.Fatal("unexpected ttl")
	}
	if got, err := mirror.Query(ctx, []string{"absent"}); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestPartialEvictionRecovery(t *testing.T) {
	s, mock, m := fixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client := NewReadClient(m.Addr())
	defer client.Close()
	mirror := s.NewMirror(client)

	rows := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"drug_id", "name", "spec", "unit_price_cents", "stock", "status", "data_version"}).
			AddRow(1, "drug", "box", 20, 7, 1, 3)
	}
	mock.ExpectQuery("SELECT drug_id").WithArgs(0).WillReturnRows(rows())
	if _, err := s.Warmup(ctx); err != nil {
		t.Fatal(err)
	}
	// Evict a single drug hash while cache_ready remains "1".
	m.Del(prefix + "1")
	if _, err := mirror.Query(ctx, []string{"drug"}); !errors.Is(err, errno.ErrCacheUnavailable) {
		t.Fatalf("expected 50301 on evicted hash, got %v", err)
	}
	mock.ExpectQuery("SELECT drug_id").WithArgs(0).WillReturnRows(rows())
	go s.Run(ctx)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got, err := mirror.Query(ctx, []string{"drug"})
		if err == nil && len(got) == 1 && got[0].DrugID == 1 && got[0].Stock == 7 {
			cancel()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("mirror remained stuck in 50301 after partial hash eviction")
}

func TestOutbox(t *testing.T) {
	s, mock, m := fixture(t)
	ctx := t.Context()
	d := DrugSnapshot{DrugID: 1, Name: "drug", Stock: 7, DataVersion: 2}
	raw, _ := json.Marshal(d)
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO outbox_events").WithArgs("1:2", raw).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	tx, err := s.db.Beginx()
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RecordOutboxInTx(ctx, tx, d); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	m.SetError("ERR offline")
	s.SyncAfterCommit(ctx, d)
	m.SetError("")
	mock.ExpectQuery("SELECT biz_key").WillReturnRows(sqlmock.NewRows([]string{"biz_key", "payload"}).AddRow("1:2", raw))
	mock.ExpectExec("UPDATE outbox_events").WithArgs("1:2").WillReturnResult(sqlmock.NewResult(0, 1))
	if err = s.replay(ctx); err != nil || m.HGet(prefix+"1", "stock") != "7" {
		t.Fatal(err)
	}
}

func TestBreaker(t *testing.T) {
	for _, n := range []int{10, 20} {
		var b breaker
		now := time.Now()
		for i := range n {
			gen, ok := b.allow(now)
			if !ok {
				t.Fatal("early open")
			}
			b.record(gen, now, n == 10 || i < 6)
		}
		if _, ok := b.allow(now); ok {
			t.Fatal("closed")
		}
		now = now.Add(10 * time.Second)
		gen, _ := b.allow(now)
		b.record(gen, now, true)
		if _, ok := b.allow(now); ok {
			t.Fatal("failed probe")
		}
		now = now.Add(10 * time.Second)
		for range 3 {
			var ok bool
			gen, ok = b.allow(now)
			if !ok {
				t.Fatal("blocked probe")
			}
		}
		if _, ok := b.allow(now); ok {
			t.Fatal("extra probe")
		}
		for range 3 {
			b.record(gen, now, false)
		}
		for range 5 {
			if _, ok := b.allow(now); !ok {
				t.Fatal("not closed")
			}
		}
	}
}
