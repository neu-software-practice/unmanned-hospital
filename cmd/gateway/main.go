package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/service/gateway"
)

func main() {
	cfg := config.Load("gateway")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	public := cfg.HTTPAddr
	admin := cfg.AdminAddr
	bootstrap.Probes(ctx, cfg.OpsAddr, []string{public, admin})
	g := gateway.New(cfg, gateway.NewClients(cfg))
	pubSrv := g.Public(public)
	admSrv := g.Admin(admin)
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = admSrv.Shutdown(shut)
		_ = pubSrv.Shutdown(shut)
	}()
	go func() {
		if err := admSrv.Run(); err != nil && ctx.Err() == nil {
			log.Fatal(err)
		}
	}()
	if err := pubSrv.Run(); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}
