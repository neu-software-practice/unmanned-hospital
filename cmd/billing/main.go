package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/internal/consultevents"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/fault"
	"github.com/neu-software-practice/unmanned-hospital/pkg/logx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"github.com/neu-software-practice/unmanned-hospital/service/billing/handler"
	"github.com/neu-software-practice/unmanned-hospital/service/billing/payment"
	billingpharmacy "github.com/neu-software-practice/unmanned-hospital/service/billing/pharmacy"
)

func main() {
	logx.SetDefault("billing", os.Stdout)
	if err := fault.Init(os.Getenv("FAULT_POINTS")); err != nil {
		log.Fatal(err)
	}
	cfg := config.LoadBilling()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	stopTrace, err := obs.Use(ctx, "billing", os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"), os.Stderr)
	if err != nil {
		log.Fatal(err)
	}
	defer stopTrace()

	dbCtx, cancelDB := context.WithTimeout(ctx, 10*time.Second)
	db, err := dbx.OpenSQL(dbCtx, cfg.MySQLDSN, dbx.PoolConfig{})
	cancelDB()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	obs.RegisterDBStats("billing", db)

	ph := pharmacyservice.MustNewClient("pharmacy", bootstrap.RPCClientOptions(cfg.PharmacyAddr, client.WithRPCTimeout(time.Second))...)
	events, err := consultevents.NewPublisher(cfg.KafkaBrokers)
	if err != nil {
		log.Fatal(err)
	}
	defer events.Close()
	h := handler.New(db, payment.Client{BaseURL: cfg.PayMockBaseURL}, billingpharmacy.NewClient(ph), events)
	addr := cfg.RPCAddr
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	srv := billingservice.NewServer(h, bootstrap.RPCServerOptionsWithService("billing", ln)...)
	bootstrap.Probes(ctx, cfg.OpsAddr, []string{addr}, db.PingContext)
	if err := bootstrap.RunRPCServer(ctx, srv); err != nil {
		log.Fatal(err)
	}
}
