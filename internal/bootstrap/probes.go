// Package bootstrap configures RPC transport and process-level probes.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/pprof"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

// ReadyCheck verifies an upstream or backing-store dependency for /readyz.
type ReadyCheck func(context.Context) error

// Probes serves /livez, /readyz, /metrics (Prometheus), and /debug/pprof/* on addr,
// marks /readyz draining when ctx cancels, and shuts down cleanly.
func Probes(ctx context.Context, addr string, listeners []string, checks ...ReadyCheck) {
	var draining atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if draining.Load() {
			http.Error(w, "draining", http.StatusServiceUnavailable)
			return
		}
		dialer := &net.Dialer{Timeout: 300 * time.Millisecond}
		for _, laddr := range listeners {
			c, err := dialer.DialContext(r.Context(), "tcp", laddr)
			if err != nil {
				http.Error(w, "starting", http.StatusServiceUnavailable)
				return
			}
			_ = c.Close()
		}
		if err := runReadyChecks(r.Context(), checks); err != nil {
			http.Error(w, "dependency not ready", http.StatusServiceUnavailable)
			return
		}
		_, _ = fmt.Fprintln(w, "ok")
	})
	mux.Handle("GET /metrics", obs.Handler())
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	s := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 3 * time.Second,
		// Allow 30s CPU/trace pprof captures to finish writing responses.
		WriteTimeout: 45 * time.Second,
	}
	go func() {
		<-ctx.Done()
		draining.Store(true)
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_ = s.Shutdown(stopCtx)
	}()
	go func() {
		if err := s.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
}

func runReadyChecks(parent context.Context, checks []ReadyCheck) error {
	if len(checks) == 0 {
		return nil
	}
	cctx, cancel := context.WithTimeout(parent, 500*time.Millisecond)
	defer cancel()

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	for _, check := range checks {
		if check == nil {
			continue
		}
		wg.Add(1)
		go func(fn ReadyCheck) {
			defer wg.Done()
			if err := fn(cctx); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				cancel()
			}
		}(check)
	}
	wg.Wait()
	return firstErr
}
