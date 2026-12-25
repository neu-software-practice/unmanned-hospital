package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/internal/consultevents"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult/consultservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/fault"
	"github.com/neu-software-practice/unmanned-hospital/pkg/logx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/engine"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/handler"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/openaicompat"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/store"
	"github.com/redis/go-redis/v9"
)

func main() {
	logx.SetDefault("consult", os.Stdout)
	if err := fault.Init(os.Getenv("FAULT_POINTS")); err != nil {
		log.Fatal(err)
	}
	cfg := config.LoadConsult()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	stopTrace, err := obs.Use(ctx, "consult", os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"), os.Stderr)
	if err != nil {
		log.Fatal(err)
	}
	defer stopTrace()

	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr, ContextTimeoutEnabled: true})
	defer rdb.Close()
	events, err := consultevents.NewPublisher(cfg.KafkaBrokers)
	if err != nil {
		log.Fatal(err)
	}
	defer events.Close()
	st := store.New(rdb)
	llmClient := openaicompat.New(cfg.LLMBaseURL, cfg.LLMAPIKey, cfg.LLMModel)
	if auditDir := strings.TrimSpace(os.Getenv("LLM_AUDIT_DIR")); auditDir != "" {
		llmClient.Audit = openaicompat.NewFileAuditSink(auditDir)
	}
	h := &handler.Handler{Service: &biz.Service{
		Sessions:     st,
		Locks:        st,
		Queue:        st,
		Events:       events,
		Record:       recordservice.MustNewClient("record", bootstrap.RPCClientOptions(cfg.RecordAddr, client.WithRPCTimeout(500*time.Millisecond))...),
		Pharmacy:     pharmacyservice.MustNewClient("pharmacy", bootstrap.RPCClientOptions(cfg.PharmacyAddr, client.WithRPCTimeout(200*time.Millisecond))...),
		Billing:      billingservice.MustNewClient("billing", bootstrap.RPCClientOptions(cfg.BillingAddr, client.WithRPCTimeout(3*time.Second))...),
		Engine:       engine.Model{Client: llmClient, Media: store.Media{Dir: cfg.MediaDir}},
		SelfFixLimit: 2,
	}}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.RPCAddr)
	if err != nil {
		log.Fatal(err)
	}
	srv := consultservice.NewServer(h, bootstrap.RPCServerOptionsWithService("consult", ln)...)
	bootstrap.Probes(ctx, cfg.OpsAddr, []string{cfg.RPCAddr}, func(c context.Context) error { return rdb.Ping(c).Err() })
	if err := bootstrap.RunRPCServer(ctx, srv); err != nil {
		log.Fatal(err)
	}
}
