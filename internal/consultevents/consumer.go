package consultevents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync/atomic"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"github.com/twmb/franz-go/pkg/kgo"
)

const defaultMaxRetries = 5

var dlqTotal atomic.Int64

// DeadLetterTotal returns the process-wide count of Kafka records routed to DLQ.
func DeadLetterTotal() int64 { return dlqTotal.Load() }

// Metrics renders Prometheus-compatible DLQ metrics for /metrics.
func Metrics() string {
	return fmt.Sprintf("# TYPE hospital_kafka_dlq_total counter\nhospital_kafka_dlq_total %d\n", dlqTotal.Load())
}

// EventHandler processes a single consultation domain event from Kafka.
type EventHandler interface {
	HandleConsultEvent(ctx context.Context, evt contract.ConsultEventEnvelope) error
}

// DeadLetterSink publishes failed records to the dead-letter topic.
type DeadLetterSink interface {
	SendDeadLetter(ctx context.Context, msg contract.DeadLetterEnvelope) error
}

// AlertFunc is invoked whenever a record is routed to the dead-letter queue.
type AlertFunc func(contract.DeadLetterEnvelope)

// ConsumeOptions configures retry limits, DLQ publishing, and alerting.
type ConsumeOptions struct {
	MaxRetries int
	DLQ        DeadLetterSink
	OnAlert    AlertFunc
}

type kafkaDLQSink struct{ client *kgo.Client }

func (s kafkaDLQSink) SendDeadLetter(ctx context.Context, msg contract.DeadLetterEnvelope) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	key := msg.EventID
	if key == "" {
		key = fmt.Sprintf("%s:%d:%d", msg.SourceTopic, msg.Partition, msg.Offset)
	}
	return s.client.ProduceSync(ctx, &kgo.Record{
		Topic: contract.ConsultDLQTopic,
		Key:   []byte(key),
		Value: data,
	}).FirstErr()
}

func Consume(ctx context.Context, brokers []string, group string, h EventHandler) error {
	return ConsumeWithOptions(ctx, brokers, group, h, ConsumeOptions{})
}

func ConsumeWithOptions(ctx context.Context, brokers []string, group string, h EventHandler, opts ConsumeOptions) error {
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(contract.ConsultTopic),
		kgo.SessionTimeout(10*time.Second),
		kgo.HeartbeatInterval(3*time.Second),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
		kgo.RecordRetries(2),
		kgo.AllowAutoTopicCreation(),
	)
	if err != nil {
		return err
	}
	defer cl.CloseAllowingRebalance()

	if opts.DLQ == nil {
		opts.DLQ = kafkaDLQSink{client: cl}
	}
	proc := newBatchProcessor(group, h, opts)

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
		committed, retry := proc.processBatch(ctx, fetches.Records())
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

type recordPos struct {
	partition int32
	offset    int64
}

type batchProcessor struct {
	group      string
	handler    EventHandler
	maxRetries int
	dlq        DeadLetterSink
	onAlert    AlertFunc
	attempts   map[recordPos]int
}

func newBatchProcessor(group string, h EventHandler, opts ConsumeOptions) *batchProcessor {
	maxRetries := opts.MaxRetries
	if maxRetries <= 0 {
		maxRetries = defaultMaxRetries
	}
	return &batchProcessor{
		group:      group,
		handler:    h,
		maxRetries: maxRetries,
		dlq:        opts.DLQ,
		onAlert:    opts.OnAlert,
		attempts:   make(map[recordPos]int),
	}
}

func (p *batchProcessor) alert(msg contract.DeadLetterEnvelope) {
	log.Printf("ALERT [KAFKA_DLQ] dlq_topic=%s source_topic=%s partition=%d offset=%d group=%s event_id=%s event_type=%s attempts=%d err=%q",
		contract.ConsultDLQTopic, msg.SourceTopic, msg.Partition, msg.Offset, msg.Group, msg.EventID, msg.EventType, msg.Attempts, msg.Error)
	if p.onAlert != nil {
		p.onAlert(msg)
	}
}

// PollRecords advances local positions before handling. Rewind each transiently
// failed partition to its first unprocessed record. Poison-pill records or
// records exceeding maxRetries are routed to the DLQ (and alerted) before
// advancing the offset so one bad event can never stall a partition forever.
func (p *batchProcessor) processBatch(ctx context.Context, records []*kgo.Record) ([]*kgo.Record, map[int32]kgo.EpochOffset) {
	var committed []*kgo.Record
	retry := make(map[int32]kgo.EpochOffset)
	for _, rec := range records {
		if _, failed := retry[rec.Partition]; failed {
			continue
		}
		pos := recordPos{partition: rec.Partition, offset: rec.Offset}
		var evt contract.ConsultEventEnvelope
		err := json.Unmarshal(rec.Value, &evt)
		nonRetryable := err != nil
		if err == nil {
			opCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = p.handler.HandleConsultEvent(opCtx, evt)
			cancel()
			if errors.Is(err, contract.ErrNonRetryable) {
				nonRetryable = true
			}
		}
		if err == nil {
			delete(p.attempts, pos)
			committed = append(committed, rec)
			continue
		}

		count := p.attempts[pos] + 1
		p.attempts[pos] = count
		if !nonRetryable && count < p.maxRetries {
			log.Printf("consultevents handle failed partition=%d offset=%d attempt=%d/%d event=%s: %v",
				rec.Partition, rec.Offset, count, p.maxRetries, evt.EventID, err)
			retry[rec.Partition] = kgo.EpochOffset{Epoch: rec.LeaderEpoch, Offset: rec.Offset}
			continue
		}

		topic := rec.Topic
		if topic == "" {
			topic = contract.ConsultTopic
		}
		dlqMsg := contract.DeadLetterEnvelope{
			SourceTopic: topic,
			Partition:   rec.Partition,
			Offset:      rec.Offset,
			Group:       p.group,
			EventID:     evt.EventID,
			EventType:   evt.EventType,
			Error:       err.Error(),
			Attempts:    count,
			RawValue:    string(rec.Value),
			FailedAtMs:  time.Now().UnixMilli(),
		}
		if p.dlq == nil {
			retry[rec.Partition] = kgo.EpochOffset{Epoch: rec.LeaderEpoch, Offset: rec.Offset}
			continue
		}
		dlqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		dlqErr := p.dlq.SendDeadLetter(dlqCtx, dlqMsg)
		cancel()
		if dlqErr != nil {
			log.Printf("consultevents dlq publish failed partition=%d offset=%d event=%s: %v",
				rec.Partition, rec.Offset, evt.EventID, dlqErr)
			retry[rec.Partition] = kgo.EpochOffset{Epoch: rec.LeaderEpoch, Offset: rec.Offset}
			continue
		}
		dlqTotal.Add(1)
		obs.AddKafkaDLQ()
		p.alert(dlqMsg)
		delete(p.attempts, pos)
		committed = append(committed, rec)
	}
	return committed, retry
}
