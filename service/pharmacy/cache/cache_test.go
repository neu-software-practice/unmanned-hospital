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

func TestRenameAtomicIndexAndStaleVersion(t *testing.T) {
	s, _, m := fixture(t)
	ctx := t.Context()
	client := NewReadClient(m.Addr())
	defer client.Close()
	mirror := s.NewMirror(client)
	m.Set(ready, "1")

	v1 := DrugSnapshot{DrugID: 1, Name: "旧阿莫西林", Spec: "0.25g*12粒", UnitPriceCents: 1000, Stock: 10, Status: 1, DataVersion: 1}
	if err := s.apply(ctx, v1); err != nil {
		t.Fatal(err)
	}
	if got := m.HGet(index, "旧阿莫西林"); got != "1" {
		t.Fatalf("expected initial name_idx=1, got %q", got)
	}

	// Newer version rename atomically deletes old name_idx and sets new name_idx.
	v2 := DrugSnapshot{DrugID: 1, Name: "新阿莫西林", Spec: "0.25g*24粒", UnitPriceCents: 1280, Stock: 8, Status: 1, DataVersion: 2}
	if err := s.apply(ctx, v2); err != nil {
		t.Fatal(err)
	}
	if m.HGet(index, "旧阿莫西林") != "" {
		t.Fatalf("stale old name_idx entry was not removed: %q", m.HGet(index, "旧阿莫西林"))
	}
	if got := m.HGet(index, "新阿莫西林"); got != "1" {
		t.Fatalf("expected new name_idx=1, got %q", got)
	}
	got, err := mirror.Query(ctx, []string{"旧阿莫西林", "新阿莫西林"})
	if err != nil || len(got) != 1 || got[0] != v2 {
		t.Fatalf("mirror query after rename mismatch: got=%+v err=%v", got, err)
	}

	// Lower and equal versions must be ignored without polluting name_idx or hash.
	for _, stale := range []DrugSnapshot{
		{DrugID: 1, Name: "过期旧名", Spec: "old", UnitPriceCents: 500, Stock: 1, Status: 0, DataVersion: 1},
		{DrugID: 1, Name: "同版本名", Spec: "same", UnitPriceCents: 600, Stock: 2, Status: 0, DataVersion: 2},
	} {
		if err := s.apply(ctx, stale); err != nil {
			t.Fatal(err)
		}
		if m.HGet(index, stale.Name) != "" {
			t.Fatalf("stale rename %q polluted name_idx", stale.Name)
		}
	}
	if got := m.HGet(index, "新阿莫西林"); got != "1" {
		t.Fatalf("active name_idx lost after stale apply: %q", got)
	}
	if got, err := mirror.Query(ctx, []string{"新阿莫西林"}); err != nil || len(got) != 1 || got[0] != v2 {
		t.Fatalf("drug hash altered by stale rename: got=%+v err=%v", got, err)
	}

	// If another drug already owns the old name, renaming drug 1 must not delete drug 2's entry.
	m.HSet(index, "新阿莫西林", "2")
	v10 := DrugSnapshot{DrugID: 1, Name: "阿莫西林旗舰版", Spec: "0.5g*24粒", UnitPriceCents: 1880, Stock: 20, Status: 1, DataVersion: 10}
	if err := s.apply(ctx, v10); err != nil {
		t.Fatal(err)
	}
	if got := m.HGet(index, "新阿莫西林"); got != "2" {
		t.Fatalf("other drug's name_idx entry was removed: %q", got)
	}
	if got := m.HGet(index, "阿莫西林旗舰版"); got != "1" {
		t.Fatalf("expected v10 name_idx=1, got %q", got)
	}
}

func TestWarmupPrunesOrphanedNameIndex(t *testing.T) {
	s, mock, m := fixture(t)
	ctx := t.Context()
	client := NewReadClient(m.Addr())
	defer client.Close()
	mirror := s.NewMirror(client)

	// Seed stale/orphaned name_idx entries and a valid concurrent drug hash.
	m.HSet(index, "已删除药", "999")
	m.HSet(index, "旧商品名", "1")
	concurrent := DrugSnapshot{DrugID: 2, Name: "并发新药", Spec: "10ml*6支", UnitPriceCents: 990, Stock: 5, Status: 1, DataVersion: 1}
	if err := s.apply(ctx, concurrent); err != nil {
		t.Fatal(err)
	}

	mock.ExpectQuery("SELECT drug_id").WithArgs(0).WillReturnRows(
		sqlmock.NewRows([]string{"drug_id", "name", "spec", "unit_price_cents", "stock", "status", "data_version"}).
			AddRow(1, "新商品名", "0.25g*24粒/盒", 1280, 15, 1, 2),
	)
	n, err := s.Warmup(ctx)
	if err != nil || n != 1 {
		t.Fatalf("warmup failed: n=%d err=%v", n, err)
	}
	if m.HGet(index, "已删除药") != "" {
		t.Fatalf("orphaned missing-hash name_idx entry remained: %q", m.HGet(index, "已删除药"))
	}
	if m.HGet(index, "旧商品名") != "" {
		t.Fatalf("stale renamed name_idx entry remained: %q", m.HGet(index, "旧商品名"))
	}
	if m.HGet(index, "新商品名") != "1" || m.HGet(index, "并发新药") != "2" {
		t.Fatalf("valid name_idx entries missing: new=%q concurrent=%q", m.HGet(index, "新商品名"), m.HGet(index, "并发新药"))
	}
	got, err := mirror.Query(ctx, []string{"已删除药", "旧商品名", "新商品名", "并发新药"})
	if err != nil || len(got) != 2 || got[0].Name != "新商品名" || got[1].Name != "并发新药" {
		t.Fatalf("mirror query after prune mismatch: got=%+v err=%v", got, err)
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
