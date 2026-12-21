package main

import (
	"log"
	"net/http"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
)

func main() {
	cfg := config.Load("pay-mock")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok\n")) })
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "not implemented", http.StatusNotImplemented)
	})
	s := http.Server{Addr: cfg.HTTPAddr, Handler: mux, ReadHeaderTimeout: 3 * time.Second}
	log.Fatal(s.ListenAndServe())
}
