package cache

import (
	"sync"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

type outcome struct {
	at     time.Time
	failed bool
}

// A generation change invalidates late results from the preceding state.
type breaker struct {
	mu                    sync.Mutex
	generation            uint64
	until                 time.Time
	probes, passed        int
	window                []outcome
	failures, consecutive int
}

func (b *breaker) allow(now time.Time) (uint64, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.until.IsZero() {
		if now.Before(b.until) || b.probes >= 3 {
			return 0, false
		}
		b.probes++
	}
	return b.generation, true
}

func (b *breaker) record(gen uint64, now time.Time, failed bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if gen != b.generation {
		return
	}
	if !b.until.IsZero() {
		if !failed {
			b.passed++
			if b.passed < 3 {
				return
			}
		}
	} else {
		for len(b.window) > 0 && now.Sub(b.window[0].at) >= 5*time.Second {
			if b.window[0].failed {
				b.failures--
			}
			b.window = b.window[1:]
		}
		b.window = append(b.window, outcome{now, failed})
		if failed {
			b.failures++
			b.consecutive++
		} else {
			b.consecutive = 0
		}
		if b.consecutive < 10 && (len(b.window) < 20 || b.failures*10 < len(b.window)*3) {
			return
		}
		failed = true
	}
	b.generation++
	b.window = nil
	b.failures, b.consecutive, b.probes, b.passed = 0, 0, 0, 0
	b.until = time.Time{}
	if failed {
		b.until = now.Add(10 * time.Second)
	}
	obs.SetPharmacyBreakerOpen(failed)
}
