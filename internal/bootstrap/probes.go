// Package bootstrap hosts process-level probes for the M0 service shells.
package bootstrap

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"time"
)

// Probes checks local listeners only. Add dependency checks as services acquire state.
func Probes(addr string, listeners ...string) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "ok") })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		for _, addr := range listeners {
			c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond)
			if err != nil {
				http.Error(w, "starting", http.StatusServiceUnavailable)
				return
			}
			c.Close()
		}
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		fmt.Fprintln(w, "# TYPE hospital_process_up gauge\nhospital_process_up 1")
	})
	s := http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 3 * time.Second}
	go func() { log.Fatal(s.ListenAndServe()) }()
}
