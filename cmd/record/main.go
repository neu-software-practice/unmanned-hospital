package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net"
	"os/signal"
	"syscall"
	"time"

	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/server"
	_ "github.com/go-sql-driver/mysql"
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/service/record/handler"
	"github.com/twmb/franz-go/pkg/kgo"
)

func consumeEvents(ctx context.Context, cfg config.Config, h contract.ConsultEventHandler) {
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.KafkaBrokers...),
		kgo.ConsumerGroup(cfg.KafkaGroupID),
		kgo.ConsumeTopics(contract.ConsultTopic),
		kgo.SessionTimeout(10*time.Second),
		kgo.HeartbeatInterval(3*time.Second),
		kgo.DisableAutoCommit(),
	)
	if err != nil {
		log.Fatalf("record kafka consumer init: %v", err)
	}
	defer cl.Close()

	for {
		fetches := cl.PollFetches(ctx)
		if ctx.Err() != nil {
			return
		}
		if errs := fetches.Errors(); len(errs) > 0 {
			for _, fe := range errs {
				log.Printf("record kafka fetch error topic=%s partition=%d: %v", fe.Topic, fe.Partition, fe.Err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}
		var failed bool
		fetches.EachRecord(func(rec *kgo.Record) {
			if failed || ctx.Err() != nil {
				return
			}
			var evt contract.ConsultEventEnvelope
			if err := json.Unmarshal(rec.Value, &evt); err != nil {
				log.Printf("record kafka skip malformed event offset=%d: %v", rec.Offset, err)
				return
			}
			for attempt := range 3 {
				opCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				err := h.HandleConsultEvent(opCtx, evt)
				cancel()
				if err == nil {
					return
				}
				log.Printf("record handle event %s (%s) attempt %d: %v", evt.EventID, evt.EventType, attempt+1, err)
				if attempt < 2 {
					select {
					case <-ctx.Done():
						failed = true
						return
					case <-time.After(time.Duration(attempt+1) * 200 * time.Millisecond):
					}
				} else {
					failed = true
				}
			}
		})
		if failed {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}
		if err := cl.CommitUncommittedOffsets(ctx); err != nil {
			log.Printf("record kafka commit error: %v", err)
		}
	}
}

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
		consumeEvents(ctx, cfg, h)
	}()

	addr := cfg.RPCAddr
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	srv := recordservice.NewServer(h, server.WithListener(ln), server.WithMetaHandler(transmeta.ServerTTHeaderHandler))
	bootstrap.Probes(cfg.OpsAddr, addr)
	go func() {
		<-ctx.Done()
		_ = srv.Stop()
	}()
	if err := srv.Run(); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
	stop()
	<-done
}
