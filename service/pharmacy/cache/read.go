// Package cache maintains a versioned, non-expiring Redis mirror of drugs.
// Wave2 MySQL schema: drugs(drug_id PRIMARY KEY, name UNIQUE immutable, spec,
// unit_price_cents, stock, status, data_version). outbox_events requires id
// BIGINT AUTO_INCREMENT PRIMARY KEY, biz_key VARCHAR(64) UNIQUE, payload JSON,
// status ('PENDING','SENT'), INDEX(status,id). Other columns must have defaults.
package cache

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/redis/go-redis/v9"
)

const (
	ready  = "hospital:pharmacy:cache_ready"
	index  = "hospital:drug:name_idx"
	prefix = "hospital:drug:"
	budget = 50 * time.Millisecond
)

type DrugCache interface {
	Query(context.Context, []string) ([]contract.DrugSnapshot, error)
}

type Mirror struct {
	r    redis.UniversalClient
	wake chan<- struct{}
	cb   breaker
}

func NewReadClient(addr string) *redis.Client {
	// go-redis uses -1 to disable command retries (0 selects its default).
	return redis.NewClient(&redis.Options{Addr: addr, MaxRetries: -1, DialerRetries: 1, DialTimeout: 100 * time.Millisecond, ReadTimeout: budget, WriteTimeout: budget, PoolTimeout: budget, ContextTimeoutEnabled: true})
}

func NewMirror(r redis.UniversalClient, wake chan<- struct{}) *Mirror {
	return &Mirror{r: r, wake: wake}
}

func (m *Mirror) Query(ctx context.Context, names []string) ([]contract.DrugSnapshot, error) {
	gen, ok := m.cb.allow(time.Now())
	if !ok {
		return nil, errno.ErrCacheUnavailable
	}
	rows, err := m.read(ctx, names)
	m.cb.record(gen, time.Now(), err != nil && !errors.Is(err, redis.Nil))
	if err != nil {
		if errors.Is(err, redis.Nil) {
			select {
			case m.wake <- struct{}{}:
			default:
			}
		}
		return nil, errno.ErrCacheUnavailable
	}
	return rows, nil
}

func (m *Mirror) read(ctx context.Context, names []string) ([]contract.DrugSnapshot, error) {
	first, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	p := m.r.Pipeline()
	flag := p.Get(first, ready)
	ids := p.HMGet(first, index, names...)
	if _, err := p.Exec(first); err != nil {
		return nil, err
	}
	if flag.Val() != "1" {
		return nil, redis.Nil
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
	result := make([]contract.DrugSnapshot, 0, len(cmds))
	for i, name := range names {
		if cmds[i] == nil {
			continue
		}
		row := cmds[i].Val()
		d, ok := decode(row)
		if !ok || d.Name != name || row["drug_id"] != ids.Val()[i] {
			return nil, redis.Nil
		}
		result = append(result, d)
	}
	return result, nil
}

func decode(row map[string]string) (contract.DrugSnapshot, bool) {
	id, a := strconv.ParseInt(row["drug_id"], 10, 64)
	price, b := strconv.ParseInt(row["unit_price_cents"], 10, 64)
	stock, c := strconv.ParseInt(row["stock"], 10, 32)
	status, d := strconv.ParseInt(row["status"], 10, 32)
	version, e := strconv.ParseInt(row["data_version"], 10, 64)
	_, spec := row["spec"]
	return contract.DrugSnapshot{DrugID: id, Name: row["name"], Spec: row["spec"], UnitPriceCents: price, Stock: int32(stock), Status: int32(status), DataVersion: version}, a == nil && b == nil && c == nil && d == nil && e == nil && spec
}
