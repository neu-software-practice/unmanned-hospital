package store

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/redis/go-redis/v9"
)

func TestSnapshotsLockAndQueue(t *testing.T) {
	m := miniredis.RunT(t)
	r := redis.NewClient(&redis.Options{Addr: m.Addr()})
	defer r.Close()
	s, ctx := New(r), t.Context()
	for mode, ttl := range map[string]time.Duration{"AI": 30 * time.Minute, "HUMAN": 2 * time.Hour} {
		snap := &contract.SessionSnapshot{SessionID: mode, PatientID: "P", ConsultMode: mode}
		if err := s.Save(ctx, snap); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Load(ctx, mode); err != nil || got.PatientID != "P" || m.TTL(session(mode)) != ttl {
			t.Fatal(got, err)
		}
	}
	if err := s.Save(ctx, &contract.SessionSnapshot{SessionID: "AI", PatientID: "P", ConsultMode: "HUMAN"}); !errors.Is(err, errno.ErrInvalidParam) {
		t.Fatal("mode changed", err)
	}
	m.FastForward(30 * time.Minute)
	if _, err := s.Load(ctx, "AI"); !errors.Is(err, errno.ErrNotFound) {
		t.Fatal(err)
	}
	release, err := s.TryLock(ctx, "S")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.TryLock(ctx, "S"); !errors.Is(err, errno.ErrSessionBusy) {
		t.Fatal(err)
	}
	m.FastForward(contract.ConsultRPCDeadline)
	if _, err := s.TryLock(ctx, "S"); !errors.Is(err, errno.ErrSessionBusy) {
		t.Fatal("lock expired before the caller deadline", err)
	}
	m.FastForward(contract.ConsultLockTTL - contract.ConsultRPCDeadline)
	next, err := s.TryLock(ctx, "S")
	if err != nil {
		t.Fatal(err)
	}
	release()
	if _, err := s.TryLock(ctx, "S"); !errors.Is(err, errno.ErrSessionBusy) {
		t.Fatal("stale unlock", err)
	}
	next()
	if m.Exists("lock:session:S") {
		t.Fatal("not released")
	}
	now := time.Now()
	for _, doctor := range []string{"D", "empty"} {
		if err := s.AddActiveSession(ctx, doctor, "expired", now.Add(-humanTTL-time.Minute).UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	for i, id := range []string{"A", "B", "A"} {
		if err := s.AddActiveSession(ctx, "D", id, now.UnixMilli()+int64(i)); err != nil {
			t.Fatal(err)
		}
	}
	if ids, err := s.ListActiveSessionIDs(ctx, "D"); err != nil || !slices.Equal(ids, []string{"A", "B"}) {
		t.Fatal(ids, err)
	}
	if err := s.RemoveActiveSession(ctx, "D", "A"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.CountActiveByDoctors(ctx, []string{"D", "empty"}); err != nil || len(n) != 2 || n["D"] != 1 || n["empty"] != 0 {
		t.Fatal(n, err)
	}
}
