// Package store implements the consult contracts. Callers must hold the session
// lock across load/decision/save and bound that operation to 14s at RPC entry.
package store

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/redis/go-redis/v9"
)

const humanTTL = 2 * time.Hour

type Store struct{ r redis.UniversalClient }

var (
	_ contract.SessionStore     = (*Store)(nil)
	_ contract.SessionLocker    = (*Store)(nil)
	_ contract.DoctorQueueStore = (*Store)(nil)
)

func New(r redis.UniversalClient) *Store { return &Store{r} }
func session(id string) string           { return "hospital:session:" + id }
func queue(id string) string             { return "hospital:doctor:active:" + id }

func (s *Store) Load(ctx context.Context, id string) (*contract.SessionSnapshot, error) {
	b, err := s.r.Get(ctx, session(id)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, contract.ErrSessionNotFound
	}
	if err != nil {
		return nil, err
	}
	var snap contract.SessionSnapshot
	if err = json.Unmarshal(b, &snap); err != nil {
		return nil, err
	}
	if snap.SessionID != id || id == "" {
		return nil, errors.New("invalid session snapshot")
	}
	return &snap, nil
}

// Check immutable fields and replace the snapshot in the same Redis operation.
var save = redis.NewScript(`local old=redis.call("GET",KEYS[1])
if old then
 local prev=cjson.decode(old)
 if prev.patient_id~=ARGV[2] or prev.consult_mode~=ARGV[3] then return 0 end
end
redis.call("SET",KEYS[1],ARGV[1],"EX",ARGV[4])
return 1`)

func (s *Store) Save(ctx context.Context, snap *contract.SessionSnapshot) error {
	if snap == nil || snap.SessionID == "" || snap.PatientID == "" {
		return errno.ErrInvalidParam
	}
	ttl := 30 * time.Minute
	switch snap.ConsultMode {
	case "AI":
	case "HUMAN":
		ttl = humanTTL
	default:
		return errno.ErrInvalidParam
	}
	b, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	ok, err := save.Run(ctx, s.r, []string{session(snap.SessionID)}, b, snap.PatientID, snap.ConsultMode, int(ttl/time.Second)).Int()
	if err != nil {
		return err
	}
	if ok != 1 {
		return errno.ErrInvalidParam
	}
	return nil
}

var release = redis.NewScript(`if redis.call('GET',KEYS[1]) == ARGV[1] then return redis.call('DEL',KEYS[1]) end return 0`)

func (s *Store) TryLock(ctx context.Context, id string) (func(), error) {
	if id == "" {
		return nil, errno.ErrInvalidParam
	}
	key, token := "lock:session:"+id, rand.Text()
	err := s.r.Do(ctx, "SET", key, token, "NX", "PX", 25000).Err()
	if errors.Is(err, redis.Nil) {
		return nil, errno.ErrSessionBusy
	}
	if err != nil {
		return nil, err
	}
	return func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		release.Run(cleanup, s.r, []string{key}, token)
	}, nil
}

func (s *Store) AddActiveSession(ctx context.Context, doctor, id string, ms int64) error {
	return s.r.ZAdd(ctx, queue(doctor), redis.Z{Score: float64(ms), Member: id}).Err()
}
func (s *Store) RemoveActiveSession(ctx context.Context, doctor, id string) error {
	return s.r.ZRem(ctx, queue(doctor), id).Err()
}
func (s *Store) ListActiveSessionIDs(ctx context.Context, doctor string) ([]string, error) {
	p := s.r.Pipeline()
	pruneQueue(ctx, p, doctor, time.Now())
	ids := p.ZRevRange(ctx, queue(doctor), 0, -1)
	if _, err := p.Exec(ctx); err != nil {
		return nil, err
	}
	return ids.Result()
}

// Snapshot TTLs do not expire individual sorted-set members. Use the same
// activity timestamp as the snapshot so abandoned sessions stop affecting triage.
func pruneQueue(ctx context.Context, p redis.Pipeliner, doctor string, now time.Time) {
	p.ZRemRangeByScore(ctx, queue(doctor), "-inf", strconv.FormatInt(now.Add(-humanTTL).UnixMilli(), 10))
}

func (s *Store) CountActiveByDoctors(ctx context.Context, doctors []string) (map[string]int32, error) {
	p := s.r.Pipeline()
	cmds := make(map[string]*redis.IntCmd, len(doctors))
	now := time.Now()
	for _, id := range doctors {
		pruneQueue(ctx, p, id, now)
		cmds[id] = p.ZCard(ctx, queue(id))
	}
	if _, err := p.Exec(ctx); err != nil {
		return nil, err
	}
	counts := make(map[string]int32, len(cmds))
	for id, c := range cmds {
		counts[id] = int32(c.Val())
	}
	return counts, nil
}
