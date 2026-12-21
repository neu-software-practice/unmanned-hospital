package main

import (
	"log"
	"net"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/server"
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/internal/consultevents"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult/consultservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/engine"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/handler"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/openaicompat"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/store"
	"github.com/redis/go-redis/v9"
)

func main() {
	cfg := config.Load("consult")
	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr, ContextTimeoutEnabled: true})
	defer rdb.Close()
	events, err := consultevents.NewPublisher(cfg.KafkaBrokers)
	if err != nil {
		log.Fatal(err)
	}
	defer events.Close()
	st := store.New(rdb)
	h := &handler.Handler{Service: &biz.Service{
		Infrastructure: biz.Infrastructure{Sessions: st, Locks: st, Queue: st, Events: events},
		Record:         recordservice.MustNewClient("record", bootstrap.RPCClientOptions(cfg.RecordAddr, client.WithRPCTimeout(500*time.Millisecond))...),
		Pharmacy:       pharmacyservice.MustNewClient("pharmacy", bootstrap.RPCClientOptions(cfg.PharmacyAddr, client.WithRPCTimeout(200*time.Millisecond))...),
		Billing:        billingservice.MustNewClient("billing", bootstrap.RPCClientOptions(cfg.BillingAddr, client.WithRPCTimeout(3*time.Second))...),
		Engine:         engine.Model{Client: openaicompat.Client{BaseURL: cfg.LLMBaseURL, Key: cfg.LLMAPIKey, Model: cfg.LLMModel}, Media: store.Media{Dir: cfg.MediaDir}},
	}}
	ln, err := net.Listen("tcp", cfg.RPCAddr)
	if err != nil {
		log.Fatal(err)
	}
	srv := consultservice.NewServer(h, server.WithListener(ln), server.WithMetaHandler(transmeta.ServerTTHeaderHandler), server.WithEnableContextTimeout(true))
	bootstrap.Probes(cfg.OpsAddr, cfg.RPCAddr)
	if err := srv.Run(); err != nil {
		log.Fatal(err)
	}
}
