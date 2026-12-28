// Package cache maintains a versioned, non-expiring Redis mirror of drugs.
package cache

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"github.com/redis/go-redis/v9"
)

const (
	ready  = "hospital:pharmacy:cache_ready"
	index  = "hospital:drug:name_idx"
	prefix = "hospital:drug:"
	budget = 50 * time.Millisecond
)

// DrugSnapshot is the versioned drug projection stored in the Redis mirror and outbox.
type DrugSnapshot struct {
	DrugID         int64  `json:"drug_id"`
	Name           string `json:"name"`
	Spec           string `json:"spec"`
	UnitPriceCents int64  `json:"unit_price_cents"`
	Stock          int32  `json:"stock"`
	Status         int32  `json:"status"`
	DataVersion    int64  `json:"data_version"`
}

// DrugCacheSyncer persists drug updates into the MySQL outbox and projects them into Redis.
type DrugCacheSyncer interface {
	RecordOutboxInTx(ctx context.Context, tx *sqlx.Tx, d DrugSnapshot) error
	SyncAfterCommit(ctx context.Context, d DrugSnapshot)
}

// An incomplete mirror requires warmup, not a transport failure on the breaker.
var (
	errMirrorNotReady = errors.New("drug mirror not ready")
	errMirrorCorrupt  = errors.New("drug mirror hash missing or corrupt")
)

type DrugCache interface {
	Query(context.Context, []string) ([]DrugSnapshot, error)
	Search(context.Context, []string) ([]DrugSnapshot, error)
}

type Mirror struct {
	r      redis.UniversalClient
	notify func(repair bool)
	cb     breaker
	names  atomic.Pointer[nameCatalog]
}

func NewReadClient(addr string) *redis.Client {
	// go-redis uses -1 to disable command retries (0 selects its default).
	return redis.NewClient(&redis.Options{Addr: addr, MaxRetries: -1, DialerRetries: 1, DialTimeout: 100 * time.Millisecond, ReadTimeout: budget, WriteTimeout: budget, PoolTimeout: budget, ContextTimeoutEnabled: true})
}

func (m *Mirror) Query(ctx context.Context, names []string) ([]DrugSnapshot, error) {
	return m.query(ctx, names, false)
}

func (m *Mirror) Search(ctx context.Context, terms []string) ([]DrugSnapshot, error) {
	return m.query(ctx, terms, true)
}

func (m *Mirror) query(ctx context.Context, names []string, fuzzy bool) ([]DrugSnapshot, error) {
	gen, ok := m.cb.allow(time.Now())
	if !ok {
		obs.AddPharmacyCacheQuery("breaker_open")
		return nil, errno.ErrCacheUnavailable
	}
	rows, err := m.read(ctx, names, fuzzy)
	notReady := errors.Is(err, errMirrorNotReady)
	corrupt := errors.Is(err, errMirrorCorrupt)
	incomplete := notReady || corrupt
	m.cb.record(gen, time.Now(), err != nil && !incomplete)
	if err != nil {
		switch {
		case notReady:
			obs.AddPharmacyCacheQuery("not_ready")
		case corrupt:
			obs.AddPharmacyCacheQuery("corrupt")
		default:
			obs.AddPharmacyCacheQuery("error")
		}
		if incomplete && m.notify != nil {
			m.notify(corrupt)
		}
		return nil, errno.ErrCacheUnavailable
	}
	obs.AddPharmacyCacheQuery("hit")
	return rows, nil
}

func (m *Mirror) read(ctx context.Context, names []string, fuzzy bool) ([]DrugSnapshot, error) {
	first, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	if fuzzy {
		catalog, err := m.catalog(first)
		if err != nil {
			return nil, err
		}
		names = catalog.match(names)
	}
	p := m.r.Pipeline()
	flag := p.Get(first, ready)
	var ids *redis.SliceCmd
	if len(names) > 0 {
		ids = p.HMGet(first, index, names...)
	}
	if _, err := p.Exec(first); err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, errMirrorNotReady
		}
		return nil, err
	}
	if flag.Val() != "1" {
		return nil, errMirrorNotReady
	}
	if ids == nil {
		return []DrugSnapshot{}, nil
	}
	second, stop := context.WithTimeout(ctx, budget)
	defer stop()
	cmds := make(map[int]*redis.MapStringStringCmd)
	for i, v := range ids.Val() {
		if id, ok := v.(string); ok {
			cmds[i] = p.HGetAll(second, prefix+id)
		}
	}
	if _, err := p.Exec(second); err != nil {
		return nil, err
	}
	result := make([]DrugSnapshot, 0, len(cmds))
	for i, name := range names {
		if cmds[i] == nil {
			continue
		}
		row := cmds[i].Val()
		d, ok := decode(row)
		if !ok || d.Name != name || row["drug_id"] != ids.Val()[i] {
			return nil, errMirrorCorrupt
		}
		result = append(result, d)
	}
	return result, nil
}

func decode(row map[string]string) (DrugSnapshot, bool) {
	id, a := strconv.ParseInt(row["drug_id"], 10, 64)
	price, b := strconv.ParseInt(row["unit_price_cents"], 10, 64)
	stock, c := strconv.ParseInt(row["stock"], 10, 32)
	status, d := strconv.ParseInt(row["status"], 10, 32)
	version, e := strconv.ParseInt(row["data_version"], 10, 64)
	_, spec := row["spec"]
	return DrugSnapshot{DrugID: id, Name: row["name"], Spec: row["spec"], UnitPriceCents: price, Stock: int32(stock), Status: int32(status), DataVersion: version}, a == nil && b == nil && c == nil && d == nil && e == nil && spec
}
