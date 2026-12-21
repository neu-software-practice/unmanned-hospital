package main

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/server"
	"github.com/cloudwego/kitex/transport"
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult/consultservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/engine"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/handler"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/openaicompat"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/store"
	"github.com/redis/go-redis/v9"
	"github.com/twmb/franz-go/pkg/kgo"
)

type publisher struct{ client *kgo.Client }

func (p publisher) PublishConsultEvent(ctx context.Context, e contract.ConsultEventEnvelope) error {
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return p.client.ProduceSync(ctx, &kgo.Record{Topic: contract.ConsultTopic, Key: []byte(e.SessionID), Value: data}).FirstErr()
}

func options(addr string, timeout time.Duration) []client.Option {
	return []client.Option{bootstrap.TCPHostPort(addr), client.WithRPCTimeout(timeout), client.WithTransportProtocol(transport.TTHeader), client.WithMetaHandler(transmeta.ClientTTHeaderHandler)}
}

func newHandler(cfg config.Config, infra biz.Infrastructure) *handler.Handler {
	if infra.Sessions == nil || infra.Locks == nil || infra.Queue == nil || infra.Events == nil || infra.Media == nil {
		log.Print("consult infrastructure unavailable, RPCs will report 50301")
		return &handler.Handler{}
	}
	return &handler.Handler{Service: &biz.Service{
		Infrastructure: infra,
		Record:         recordservice.MustNewClient("record", options(cfg.RecordAddr, 500*time.Millisecond)...),
		Pharmacy:       pharmacyservice.MustNewClient("pharmacy", options(cfg.PharmacyAddr, 200*time.Millisecond)...),
		Billing:        billingservice.MustNewClient("billing", options(cfg.BillingAddr, 3*time.Second)...),
		Engine:         engine.Model{Client: openaicompat.Client{BaseURL: cfg.LLMBaseURL, Key: cfg.LLMAPIKey, Model: cfg.LLMModel}, Media: infra.Media},
	}}
}

func main() {
	cfg := config.Load("consult")
	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr, ContextTimeoutEnabled: true})
	defer rdb.Close()
	k, err := kgo.NewClient(kgo.SeedBrokers(cfg.KafkaBrokers...), kgo.RecordRetries(2))
	if err != nil {
		log.Fatal(err)
	}
	defer k.Close()
	st := store.New(rdb)
	run(cfg, biz.Infrastructure{
		Sessions: st,
		Locks:    st,
		Queue:    st,
		Events:   publisher{k},
		Media:    store.Media{Dir: cfg.MediaDir},
	})
}

func run(cfg config.Config, infra biz.Infrastructure) {
	h := newHandler(cfg, infra)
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
