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
		kgo.BlockRebalanceOnPoll(),
	)
	if err != nil {
		log.Fatalf("record kafka consumer init: %v", err)
	}
	defer cl.CloseAllowingRebalance()

	for ctx.Err() == nil {
		fetches := cl.PollRecords(ctx, 64)
		if ctx.Err() != nil {
			return
		}
		// A fetch can contain both errors and valid records from other partitions.
		errs := fetches.Errors()
		for _, fe := range errs {
			log.Printf("record kafka fetch error topic=%s partition=%d: %v", fe.Topic, fe.Partition, fe.Err)
		}
		committed, retry := archiveBatch(ctx, h, fetches.Records())
		if len(retry) > 0 {
			cl.SetOffsets(map[string]map[int32]kgo.EpochOffset{contract.ConsultTopic: retry})
		}
		var commitErr error
		if len(committed) > 0 {
			commitErr = cl.CommitRecords(ctx, committed...)
			if commitErr != nil {
				log.Printf("record kafka commit error: %v", commitErr)
			}
		}
		cl.AllowRebalance()
		if len(errs) > 0 || len(retry) > 0 || commitErr != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}
}

// PollRecords advances local positions before archival. Rewind each failed
// partition to its first unprocessed record and commit only successful prefixes.
// The consumer subscribes to a single topic. Duplicate delivery is safe by event_id.
func archiveBatch(ctx context.Context, h contract.ConsultEventHandler, records []*kgo.Record) ([]*kgo.Record, map[int32]kgo.EpochOffset) {
	var committed []*kgo.Record
	retry := make(map[int32]kgo.EpochOffset)
	for _, rec := range records {
		if _, failed := retry[rec.Partition]; failed {
			continue
		}
		var evt contract.ConsultEventEnvelope
		err := json.Unmarshal(rec.Value, &evt)
		if err == nil {
			opCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = h.HandleConsultEvent(opCtx, evt)
			cancel()
		}
		if err != nil {
			log.Printf("record archive failed partition=%d offset=%d event=%s: %v", rec.Partition, rec.Offset, evt.EventID, err)
			retry[rec.Partition] = kgo.EpochOffset{Epoch: rec.LeaderEpoch, Offset: rec.Offset}
			continue
		}
		committed = append(committed, rec)
	}
	return committed, retry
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
