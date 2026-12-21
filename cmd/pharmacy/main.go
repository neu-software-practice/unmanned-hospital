package main

import (
	"context"
	"log"
	"net"

	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/server"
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
	wake := make(chan struct{}, 1)
	syncer := cache.NewSyncer(db, write)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go syncer.Run(ctx, wake)
	// Wave2: construct the writer with db and syncer, then inject Handler.Writer.
	h := &handler.Handler{Reader: biz.DrugReader{Cache: cache.NewMirror(read, wake)}, Warmer: syncer}
	srv := pharmacyservice.NewServer(h, server.WithListener(ln), server.WithMetaHandler(transmeta.ServerTTHeaderHandler), server.WithEnableContextTimeout(true))
	bootstrap.Probes(cfg.OpsAddr, addr)
	if err := srv.Run(); err != nil {
		log.Fatal(err)
	}
}
