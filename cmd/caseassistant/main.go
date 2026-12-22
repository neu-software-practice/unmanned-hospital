package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant/caseassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/fault"
	"github.com/neu-software-practice/unmanned-hospital/pkg/logx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"github.com/neu-software-practice/unmanned-hospital/service/caseassistant/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/caseassistant/dal"
	"github.com/neu-software-practice/unmanned-hospital/service/caseassistant/handler"
)

func main() {
	logx.SetDefault("caseassistant", os.Stdout)
	if err := fault.Init(os.Getenv("FAULT_POINTS")); err != nil {
		log.Fatal(err)
	}
	cfg := config.LoadCaseAssistant()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	stopTrace, err := obs.Use(ctx, "caseassistant", os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"), os.Stderr)
	if err != nil {
		log.Fatal(err)
	}
	defer stopTrace()

	dbCtx, cancelDB := context.WithTimeout(ctx, 10*time.Second)
	db, err := dbx.Open(dbCtx, cfg.MySQLDSN, dbx.PoolConfig{})
	cancelDB()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	obs.RegisterDBStats("caseassistant", db.DB)

	recordClient := recordservice.MustNewClient(
		"record", bootstrap.RPCClientOptions(cfg.RecordAddr)...,
	)
	store := dal.New(db)
	service := biz.NewService(biz.Dependencies{
		Cases:        store,
		Facilities:   store,
		Encounters:   store,
		Care:         store,
		ImportSource: handler.NewRecordImportClient(recordClient, cfg.RecordImportToken),
	})
	h := handler.New(service)

	addr := cfg.RPCAddr
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	srv := caseassistantservice.NewServer(
		h, bootstrap.RPCServerOptionsWithService("caseassistant", ln)...,
	)
	bootstrap.Probes(ctx, cfg.OpsAddr, []string{addr}, db.PingContext)
	if err := bootstrap.RunRPCServer(ctx, srv); err != nil {
		log.Fatal(err)
	}
}
