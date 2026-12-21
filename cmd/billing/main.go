package main

import (
	"database/sql"
	"log"
	"net"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/server"
	"github.com/cloudwego/kitex/transport"
	_ "github.com/go-sql-driver/mysql"
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/service/billing/handler"
	"github.com/neu-software-practice/unmanned-hospital/service/billing/payment"
	"github.com/twmb/franz-go/pkg/kgo"
)

func main() {
	cfg := config.Load("billing")
	db, err := sql.Open("mysql", cfg.MySQLDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	ph := pharmacyservice.MustNewClient("pharmacy", bootstrap.TCPHostPort(cfg.PharmacyAddr), client.WithTransportProtocol(transport.TTHeader), client.WithMetaHandler(transmeta.ClientTTHeaderHandler), client.WithRPCTimeout(time.Second))
	k, err := kgo.NewClient(kgo.SeedBrokers(cfg.KafkaBrokers...), kgo.RecordRetries(2))
	if err != nil {
		log.Fatal(err)
	}
	defer k.Close()
	h := handler.New(db, payment.Client{BaseURL: cfg.PayMockBaseURL}, drugs{ph}, publisher{k})
	addr := cfg.RPCAddr
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	srv := billingservice.NewServer(h, server.WithListener(ln), server.WithMetaHandler(transmeta.ServerTTHeaderHandler))
	bootstrap.Probes(cfg.OpsAddr, addr)
	if err := srv.Run(); err != nil {
		log.Fatal(err)
	}
}
