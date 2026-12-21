package main

import (
	"log"

	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/service/gateway"
)

func main() {
	cfg := config.Load("gateway")
	public := cfg.HTTPAddr
	admin := cfg.AdminAddr
	bootstrap.Probes(cfg.OpsAddr, public, admin)
	go func() { log.Fatal(gateway.New(admin).Run()) }()
	log.Fatal(gateway.New(public).Run())
}
