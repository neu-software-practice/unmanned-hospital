package inpatientevents

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"github.com/twmb/franz-go/pkg/kgo"
)

const defaultMaxRetries = 5

type Handler interface {
	HandleInpatientEvent(context.Context, contract.InpatientEventEnvelope) error
}

type DeadLetterSink interface {
	SendInpatientDeadLetter(context.Context, contract.DeadLetterEnvelope) error
}

type AlertFunc func(contract.DeadLetterEnvelope)

type ConsumeOptions struct {
	MaxRetries int
	DLQ        DeadLetterSink
	OnAlert    AlertFunc
}

type kafkaDLQSink struct {
	client *kgo.Client
}

func (s kafkaDLQSink) SendInpatientDeadLetter(
	ctx context.Context, message contract.DeadLetterEnvelope,
) error {
	raw, err := json.Marshal(message)
	if err != nil {
		return err
	}
	key := message.EventID
	if key == "" {
		key = message.SourceTopic + ":" + time.UnixMilli(message.FailedAtMs).String()
	}
	return s.client.ProduceSync(ctx, &kgo.Record{
		Topic: contract.InpatientDLQTopic, Key: []byte(key), Value: raw,
	}).FirstErr()
}

func Consume(
	ctx context.Context, brokers []string, group string, handler Handler,
) error {
	return ConsumeWithOptions(
		ctx, brokers, group, handler, ConsumeOptions{},
	)
}

func ConsumeWithOptions(
	ctx context.Context, brokers []string, group string, handler Handler,
	options ConsumeOptions,
) error {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(contract.InpatientEventsTopic),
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
	defer client.CloseAllowingRebalance()
	if options.DLQ == nil {
		options.DLQ = kafkaDLQSink{client: client}
	}
	processor := newBatchProcessor(group, handler, options)
	for ctx.Err() == nil {
		fetches := client.PollRecords(ctx, 64)
		if ctx.Err() != nil {
			return nil
		}
		for _, fetchErr := range fetches.Errors() {
			log.Printf(
				"inpatientevents kafka fetch error group=%s topic=%s partition=%d: %v",
				group, fetchErr.Topic, fetchErr.Partition, fetchErr.Err,
			)
		}
		committed, retry := processor.processBatch(ctx, fetches.Records())
		if len(retry) > 0 {
			client.SetOffsets(map[string]map[int32]kgo.EpochOffset{
				contract.InpatientEventsTopic: retry,
			})
		}
		var commitErr error
		if len(committed) > 0 {
			commitErr = client.CommitRecords(ctx, committed...)
			if commitErr != nil {
				log.Printf(
					"inpatientevents kafka commit error group=%s: %v",
					group, commitErr,
				)
			}
		}
		client.AllowRebalance()
		if len(fetches.Errors()) > 0 || len(retry) > 0 || commitErr != nil {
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
	handler    Handler
	maxRetries int
	dlq        DeadLetterSink
	onAlert    AlertFunc
	attempts   map[recordPos]int
}

func newBatchProcessor(
	group string, handler Handler, options ConsumeOptions,
) *batchProcessor {
	maxRetries := options.MaxRetries
	if maxRetries <= 0 {
		maxRetries = defaultMaxRetries
	}
	return &batchProcessor{
		group: group, handler: handler, maxRetries: maxRetries,
		dlq: options.DLQ, onAlert: options.OnAlert,
		attempts: map[recordPos]int{},
	}
}

func (p *batchProcessor) processBatch(
	ctx context.Context, records []*kgo.Record,
) ([]*kgo.Record, map[int32]kgo.EpochOffset) {
	committed := make([]*kgo.Record, 0, len(records))
	retry := map[int32]kgo.EpochOffset{}
	for _, record := range records {
		if _, blocked := retry[record.Partition]; blocked {
			continue
		}
		position := recordPos{partition: record.Partition, offset: record.Offset}
		var event contract.InpatientEventEnvelope
		err := json.Unmarshal(record.Value, &event)
		nonRetryable := err != nil
		if err == nil {
			handlerCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err = p.handler.HandleInpatientEvent(handlerCtx, event)
			cancel()
			nonRetryable = errors.Is(err, contract.ErrNonRetryable)
		}
		if err == nil {
			delete(p.attempts, position)
			committed = append(committed, record)
			continue
		}
		attempt := p.attempts[position] + 1
		p.attempts[position] = attempt
		if !nonRetryable && attempt < p.maxRetries {
			log.Printf(
				"inpatientevents handle failed partition=%d offset=%d attempt=%d/%d event=%s: %v",
				record.Partition, record.Offset, attempt, p.maxRetries,
				event.EventID, err,
			)
			retry[record.Partition] = kgo.EpochOffset{
				Epoch: record.LeaderEpoch, Offset: record.Offset,
			}
			continue
		}
		topic := record.Topic
		if topic == "" {
			topic = contract.InpatientEventsTopic
		}
		message := contract.DeadLetterEnvelope{
			SourceTopic: topic, Partition: record.Partition,
			Offset: record.Offset, Group: p.group,
			EventID: event.EventID, EventType: event.EventType,
			Error: err.Error(), Attempts: attempt,
			RawValue: string(record.Value), FailedAtMs: time.Now().UnixMilli(),
		}
		if p.dlq == nil {
			retry[record.Partition] = kgo.EpochOffset{
				Epoch: record.LeaderEpoch, Offset: record.Offset,
			}
			continue
		}
		dlqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		dlqErr := p.dlq.SendInpatientDeadLetter(dlqCtx, message)
		cancel()
		if dlqErr != nil {
			log.Printf(
				"inpatientevents DLQ publish failed partition=%d offset=%d event=%s: %v",
				record.Partition, record.Offset, event.EventID, dlqErr,
			)
			retry[record.Partition] = kgo.EpochOffset{
				Epoch: record.LeaderEpoch, Offset: record.Offset,
			}
			continue
		}
		obs.AddKafkaDLQ()
		p.alert(message)
		delete(p.attempts, position)
		committed = append(committed, record)
	}
	return committed, retry
}

func (p *batchProcessor) alert(message contract.DeadLetterEnvelope) {
	log.Printf(
		"ALERT [KAFKA_DLQ] dlq_topic=%s source_topic=%s partition=%d offset=%d group=%s event_id=%s event_type=%s attempts=%d err=%q",
		contract.InpatientDLQTopic, message.SourceTopic, message.Partition,
		message.Offset, message.Group, message.EventID, message.EventType,
		message.Attempts, message.Error,
	)
	if p.onAlert != nil {
		p.onAlert(message)
	}
}
