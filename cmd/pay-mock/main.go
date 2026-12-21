package main

import (
	"log"
	"net/http"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
)

func main() {
	cfg := config.Load("pay-mock")
	s := http.Server{Addr: cfg.HTTPAddr, Handler: newMux(), ReadHeaderTimeout: 3 * time.Second}
	log.Fatal(s.ListenAndServe())
}
