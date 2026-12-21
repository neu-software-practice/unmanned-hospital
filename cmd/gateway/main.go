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
	g := gateway.New(cfg, gateway.NewClients(cfg))
	go func() { log.Fatal(g.Admin(admin).Run()) }()
	log.Fatal(g.Public(public).Run())
}
