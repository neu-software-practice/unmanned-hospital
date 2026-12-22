package main

import (
	"context"
	"database/sql"
	"log"
	"net"
	"os/signal"
	"syscall"

	_ "github.com/go-sql-driver/mysql"
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/internal/consultevents"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/service/record/handler"
)

func main() {
	cfg := config.Load("record")
	db, err := sql.Open("mysql", cfg.MySQLDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	h := handler.New(db)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := consultevents.Consume(ctx, cfg.KafkaBrokers, cfg.KafkaGroupID, h); err != nil {
			log.Fatalf("record kafka consumer: %v", err)
		}
	}()

	addr := cfg.RPCAddr
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	srv := recordservice.NewServer(h, bootstrap.RPCServerOptions(ln)...)
	bootstrap.RegisterMetrics(consultevents.Metrics)
	bootstrap.Probes(ctx, cfg.OpsAddr, []string{addr}, db.PingContext)
	if err := bootstrap.RunRPCServer(ctx, srv); err != nil {
		log.Fatal(err)
	}
	stop()
	<-done
}
