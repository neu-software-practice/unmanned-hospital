package cache

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"github.com/redis/go-redis/v9"
)

type Syncer struct {
	db           *sqlx.DB
	r            redis.UniversalClient
	wake         chan struct{}
	repairNeeded atomic.Bool
}

var _ DrugCacheSyncer = (*Syncer)(nil)

func NewSyncer(db *sqlx.DB, r redis.UniversalClient) *Syncer {
	return &Syncer{db: db, r: r, wake: make(chan struct{}, 1)}
}

// NewMirror returns a read-only Mirror wired to this Syncer's internal warmup signal
// without exposing the database handle or channel plumbing to callers.
func (s *Syncer) NewMirror(r redis.UniversalClient) *Mirror {
	return &Mirror{
		r: r,
		notify: func(repair bool) {
			if repair {
				s.repairNeeded.Store(true)
			}
			select {
			case s.wake <- struct{}{}:
			default:
			}
		},
	}
}

// Compare decimal strings to avoid rounding int64 versions in Lua doubles.
// When a drug's name changes at a newer version, atomically remove the stale
// name_idx entry only if it still points to this drug_id.
var cas = redis.NewScript(`
local v=redis.call('HGET',KEYS[1],'data_version')
local n=ARGV[1]
if v and (#v>#n or (#v==#n and v>=n)) then return 0 end
local old=redis.call('HGET',KEYS[1],'name')
if old and old~=ARGV[3] and redis.call('HGET',KEYS[2],old)==ARGV[2] then
 redis.call('HDEL',KEYS[2],old)
end
if old~=ARGV[3] or redis.call('HGET',KEYS[2],ARGV[3])~=ARGV[2] then
 redis.call('SET',KEYS[3],ARGV[8])
end
redis.call('HSET',KEYS[2],ARGV[3],ARGV[2])
redis.call('HSET',KEYS[1],'data_version',n,'drug_id',ARGV[2],'name',ARGV[3],
 'spec',ARGV[4],'unit_price_cents',ARGV[5],'stock',ARGV[6],'status',ARGV[7])
return 1`)

func (s *Syncer) apply(ctx context.Context, d DrugSnapshot) error {
	if d.DrugID <= 0 || d.DataVersion < 0 || d.Name == "" {
		return errno.ErrInvalidParam
	}
	return cas.Run(ctx, s.r, []string{prefix + strconv.FormatInt(d.DrugID, 10), index, nameRevision}, d.DataVersion, d.DrugID, d.Name, d.Spec, d.UnitPriceCents, d.Stock, d.Status, rand.Text()).Err()
}

func key(d DrugSnapshot) string { return fmt.Sprintf("%d:%d", d.DrugID, d.DataVersion) }

func (s *Syncer) RecordOutboxInTx(ctx context.Context, tx *sqlx.Tx, d DrugSnapshot) error {
	payload, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO outbox_events (biz_key,payload,status) VALUES (?,?,'PENDING')", key(d), payload)
	return err
}

func (s *Syncer) deliver(ctx context.Context, d DrugSnapshot) error {
	if err := s.apply(ctx, d); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "UPDATE outbox_events SET status='SENT' WHERE biz_key=? AND status='PENDING'", key(d))
	return err
}

func (s *Syncer) SyncAfterCommit(ctx context.Context, d DrugSnapshot) {
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	if err := s.deliver(ctx, d); err != nil {
		log.Printf("drug %s pending replay", key(d))
	}
}

func (s *Syncer) replay(ctx context.Context) error {
	var events []struct {
		BizKey  string `db:"biz_key"`
		Payload []byte
	}
	if err := s.db.SelectContext(ctx, &events, "SELECT biz_key,payload FROM outbox_events WHERE status='PENDING' ORDER BY id LIMIT 200"); err != nil {
		return err
	}
	var last error
	for _, evt := range events {
		if err := ctx.Err(); err != nil {
			return err
		}
		var d DrugSnapshot
		if json.Unmarshal(evt.Payload, &d) != nil || evt.BizKey != key(d) {
			last = errors.New("invalid drug outbox payload")
			continue
		}
		if err := s.deliver(ctx, d); err != nil {
			last = err
		}
	}
	return last
}

const warmLock = "lock:pharmacy:warmup"

var unlock = redis.NewScript(`if redis.call("GET",KEYS[1])==ARGV[1] then return redis.call("DEL",KEYS[1]) end return 0`)
var publish = redis.NewScript(`if redis.call("GET",KEYS[1])~=ARGV[1] then return 0 end redis.call("SET",KEYS[3],ARGV[1]) redis.call("SET",KEYS[2],"1") return 1`)

func (s *Syncer) Warmup(ctx context.Context) (count int32, err error) {
	defer func() {
		switch {
		case err == nil:
			obs.AddPharmacyWarmup("ok")
		case errors.Is(err, errno.ErrSessionBusy):
			obs.AddPharmacyWarmup("busy")
		default:
			obs.AddPharmacyWarmup("error")
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	token := rand.Text()
	locked, err := s.r.SetNX(ctx, warmLock, token, time.Minute).Result()
	if err != nil {
		return 0, err
	}
	if !locked {
		return 0, errno.ErrSessionBusy
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer stop()
		unlock.Run(cleanup, s.r, []string{warmLock}, token)
	}()
	var cursor int64
	seenNames := make(map[string]string)
	for {
		rows, err := s.db.QueryContext(ctx, "SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id > ? ORDER BY drug_id ASC LIMIT 200", cursor)
		if err != nil {
			return 0, err
		}
		var batch []DrugSnapshot
		for rows.Next() {
			var d DrugSnapshot
			if err := rows.Scan(&d.DrugID, &d.Name, &d.Spec, &d.UnitPriceCents, &d.Stock, &d.Status, &d.DataVersion); err != nil {
				rows.Close()
				return 0, err
			}
			batch = append(batch, d)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return 0, err
		}
		for _, d := range batch {
			if err := s.apply(ctx, d); err != nil {
				return 0, err
			}
			seenNames[d.Name] = strconv.FormatInt(d.DrugID, 10)
			cursor = d.DrugID
			count++
		}
		if len(batch) < 200 {
			break
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(budget):
		}
	}
	if err := s.pruneStaleIndex(ctx, seenNames); err != nil {
		return 0, err
	}
	ok, err := publish.Run(ctx, s.r, []string{warmLock, ready, nameRevision}, token).Int()
	if err != nil {
		return 0, err
	}
	if ok != 1 {
		return 0, errno.ErrCacheUnavailable
	}
	return count, nil
}

// pruneStaleIndex removes orphaned name_idx fields whose target drug hash no longer
// exists or has moved to a different name (e.g. after rename while Redis was down).
func (s *Syncer) pruneStaleIndex(ctx context.Context, seen map[string]string) error {
	all, err := s.r.HGetAll(ctx, index).Result()
	if err != nil {
		return err
	}
	var stale []string
	for name, id := range all {
		if seen[name] == id {
			continue
		}
		cur, err := s.r.HGet(ctx, prefix+id, "name").Result()
		if errors.Is(err, redis.Nil) || (err == nil && cur != name) {
			stale = append(stale, name)
		} else if err != nil {
			return err
		}
	}
	if len(stale) > 0 {
		return s.r.HDel(ctx, index, stale...).Err()
	}
	return nil
}

// Run separates outbox replay from potentially long warmups. A coalesced wake
// signal repairs both cold starts (cache_ready != "1") and partial hash loss.
func (s *Syncer) Run(ctx context.Context) {
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				attempt, stop := context.WithTimeout(ctx, time.Second)
				if err := s.replay(attempt); err != nil {
					log.Printf("drug replay: %v", err)
				}
				stop()
			}
		}
	}()
	for {
		needRepair := s.repairNeeded.Swap(false)
		var err error
		if needRepair {
			if _, err = s.Warmup(ctx); err != nil {
				log.Printf("drug warmup repair: %v", err)
				s.repairNeeded.Store(true)
			}
		} else {
			var flag string
			flag, err = s.r.Get(ctx, ready).Result()
			if errors.Is(err, redis.Nil) || (err == nil && flag != "1") {
				if _, err = s.Warmup(ctx); err != nil {
					log.Printf("drug warmup: %v", err)
				}
			}
		}
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		}
	}
}
