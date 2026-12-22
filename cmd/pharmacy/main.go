package main

import (
	"context"
	"log"
	"net"
	"os/signal"
	"syscall"

	_ "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/cache"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/handler"
	"github.com/redis/go-redis/v9"
)

func main() {
	cfg := config.Load("pharmacy")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	addr := cfg.RPCAddr
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	db, err := sqlx.Open("mysql", cfg.MySQLDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	read := cache.NewReadClient(cfg.RedisAddr)
	defer read.Close()
	write := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr, MaxRetries: -1, ContextTimeoutEnabled: true})
	defer write.Close()
	syncer := cache.NewSyncer(db, write)
	done := make(chan struct{})
	go func() {
		defer close(done)
		syncer.Run(ctx)
	}()
	writer := biz.NewDrugWriter(db, syncer)
	h := &handler.Handler{Reader: biz.DrugReader{Cache: syncer.NewMirror(read)}, Writer: writer, Warmer: syncer}
	srv := pharmacyservice.NewServer(h, bootstrap.RPCServerOptions(ln)...)
	bootstrap.Probes(ctx, cfg.OpsAddr, []string{addr}, db.PingContext, func(c context.Context) error { return write.Ping(c).Err() })
	if err := bootstrap.RunRPCServer(ctx, srv); err != nil {
		log.Fatal(err)
	}
	stop()
	<-done
}
