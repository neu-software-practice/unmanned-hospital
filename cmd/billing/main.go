package main

import (
	"context"
	"database/sql"
	"log"
	"net"
	"os/signal"
	"syscall"
	"time"

	"github.com/cloudwego/kitex/client"
	_ "github.com/go-sql-driver/mysql"
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/internal/consultevents"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/service/billing/handler"
	"github.com/neu-software-practice/unmanned-hospital/service/billing/payment"
	billingpharmacy "github.com/neu-software-practice/unmanned-hospital/service/billing/pharmacy"
)

func main() {
	cfg := config.Load("billing")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	db, err := sql.Open("mysql", cfg.MySQLDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	ph := pharmacyservice.MustNewClient("pharmacy", bootstrap.RPCClientOptions(cfg.PharmacyAddr, client.WithRPCTimeout(time.Second))...)
	events, err := consultevents.NewPublisher(cfg.KafkaBrokers)
	if err != nil {
		log.Fatal(err)
	}
	defer events.Close()
	h := handler.New(db, payment.Client{BaseURL: cfg.PayMockBaseURL}, billingpharmacy.NewClient(ph), events)
	addr := cfg.RPCAddr
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	srv := billingservice.NewServer(h, bootstrap.RPCServerOptions(ln)...)
	bootstrap.Probes(ctx, cfg.OpsAddr, []string{addr}, db.PingContext)
	if err := bootstrap.RunRPCServer(ctx, srv); err != nil {
		log.Fatal(err)
	}
}
