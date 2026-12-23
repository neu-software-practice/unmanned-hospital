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
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/fault"
	"github.com/neu-software-practice/unmanned-hospital/pkg/logx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/cache"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/handler"
	"github.com/redis/go-redis/v9"
)

func main() {
	logx.SetDefault("pharmacy", os.Stdout)
	if err := fault.Init(os.Getenv("FAULT_POINTS")); err != nil {
		log.Fatal(err)
	}
	cfg := config.LoadPharmacy()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	stopTrace, err := obs.Use(ctx, "pharmacy", os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"), os.Stderr)
	if err != nil {
		log.Fatal(err)
	}
	defer stopTrace()

	addr := cfg.RPCAddr
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	dbCtx, cancelDB := context.WithTimeout(ctx, 10*time.Second)
	db, err := dbx.Open(dbCtx, cfg.MySQLDSN, dbx.PoolConfig{})
	cancelDB()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	obs.RegisterDBStats("pharmacy", db.DB)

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
	h := &handler.Handler{
		Reader: biz.DrugReader{Cache: syncer.NewMirror(read)}, Writer: writer, Syncer: syncer,
		Inventory: biz.NewDrugInventoryReader(db),
	}
	srv := pharmacyservice.NewServer(h, bootstrap.RPCServerOptionsWithService("pharmacy", ln)...)
	bootstrap.Probes(ctx, cfg.OpsAddr, []string{addr}, db.PingContext, func(c context.Context) error { return write.Ping(c).Err() })
	if err := bootstrap.RunRPCServer(ctx, srv); err != nil {
		log.Fatal(err)
	}
	stop()
	<-done
}
