// Package bootstrap configures RPC transport and process-level probes.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"
)

// ReadyCheck verifies an upstream or backing-store dependency for /readyz.
type ReadyCheck func(context.Context) error

// Probes serves /livez, /readyz, and /metrics and shuts down cleanly when ctx cancels.
func Probes(ctx context.Context, addr string, listeners []string, checks ...ReadyCheck) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprintln(w, "ok") })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		for _, laddr := range listeners {
			c, err := net.DialTimeout("tcp", laddr, 300*time.Millisecond)
			if err != nil {
				http.Error(w, "starting", http.StatusServiceUnavailable)
				return
			}
			c.Close()
		}
		for _, check := range checks {
			if check == nil {
				continue
			}
			cctx, cancel := context.WithTimeout(r.Context(), 500*time.Millisecond)
			err := check(cctx)
			cancel()
			if err != nil {
				http.Error(w, "dependency not ready", http.StatusServiceUnavailable)
				return
			}
		}
		_, _ = fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = fmt.Fprintln(w, "# TYPE hospital_process_up gauge\nhospital_process_up 1")
	})
	s := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 3 * time.Second}
	go func() {
		<-ctx.Done()
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Shutdown(stopCtx)
	}()
	go func() {
		if err := s.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
}
