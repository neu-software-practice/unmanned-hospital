package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/fault"
	"github.com/neu-software-practice/unmanned-hospital/pkg/logx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"github.com/neu-software-practice/unmanned-hospital/service/gateway"
)

func main() {
	logx.SetDefault("gateway", os.Stdout)
	if err := fault.Init(os.Getenv("FAULT_POINTS")); err != nil {
		log.Fatal(err)
	}
	cfg := config.LoadGateway()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	stopTrace, err := obs.Use(ctx, "gateway", os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"), os.Stderr)
	if err != nil {
		log.Fatal(err)
	}
	defer stopTrace()

	public := cfg.HTTPAddr
	admin := cfg.AdminAddr
	bootstrap.Probes(ctx, cfg.OpsAddr, []string{public, admin})
	g := gateway.New(cfg, gateway.NewClients(cfg))
	go g.RunSettlements(ctx)
	go g.RunExamSettlements(ctx)
	pubSrv := g.Public(public)
	admSrv := g.Admin(admin)
	shutDone := make(chan struct{})
	go func() {
		defer close(shutDone)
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
	if ctx.Err() != nil {
		<-shutDone
	}
	g.WaitAsync()
}
