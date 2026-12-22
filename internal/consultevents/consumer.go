package consultevents

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/twmb/franz-go/pkg/kgo"
)

// EventHandler processes a single consultation domain event from Kafka.
type EventHandler interface {
	HandleConsultEvent(ctx context.Context, evt contract.ConsultEventEnvelope) error
}

func Consume(ctx context.Context, brokers []string, group string, h EventHandler) error {
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(contract.ConsultTopic),
		kgo.SessionTimeout(10*time.Second),
		kgo.HeartbeatInterval(3*time.Second),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
	)
	if err != nil {
		return err
	}
	defer cl.CloseAllowingRebalance()

	for ctx.Err() == nil {
		fetches := cl.PollRecords(ctx, 64)
		if ctx.Err() != nil {
			return nil
		}
		// A fetch can contain both errors and valid records from other partitions.
		errs := fetches.Errors()
		for _, fe := range errs {
			log.Printf("consultevents kafka fetch error group=%s topic=%s partition=%d: %v", group, fe.Topic, fe.Partition, fe.Err)
		}
		committed, retry := processBatch(ctx, h, fetches.Records())
		if len(retry) > 0 {
			cl.SetOffsets(map[string]map[int32]kgo.EpochOffset{contract.ConsultTopic: retry})
		}
		var commitErr error
		if len(committed) > 0 {
			commitErr = cl.CommitRecords(ctx, committed...)
			if commitErr != nil {
				log.Printf("consultevents kafka commit error group=%s: %v", group, commitErr)
			}
		}
		cl.AllowRebalance()
		if len(errs) > 0 || len(retry) > 0 || commitErr != nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Second):
			}
		}
	}
	return nil
}

// PollRecords advances local positions before handling. Rewind each failed
// partition to its first unprocessed record and commit only successful prefixes.
// The consumer subscribes to a single topic. Duplicate delivery is safe by event_id.
func processBatch(ctx context.Context, h EventHandler, records []*kgo.Record) ([]*kgo.Record, map[int32]kgo.EpochOffset) {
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
			log.Printf("consultevents handle failed partition=%d offset=%d event=%s: %v", rec.Partition, rec.Offset, evt.EventID, err)
			retry[rec.Partition] = kgo.EpochOffset{Epoch: rec.LeaderEpoch, Offset: rec.Offset}
			continue
		}
		committed = append(committed, rec)
	}
	return committed, retry
}
