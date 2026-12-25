package outbox

import (
	"context"
	"encoding/json"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/twmb/franz-go/pkg/kgo"
)

type KafkaPublisher struct {
	client *kgo.Client
}

func NewKafkaPublisher(brokers []string) (*KafkaPublisher, error) {
	client, err := kgo.NewClient(kgo.SeedBrokers(brokers...), kgo.RecordRetries(2))
	if err != nil {
		return nil, err
	}
	return &KafkaPublisher{client: client}, nil
}

func (p *KafkaPublisher) Close() {
	if p != nil && p.client != nil {
		p.client.Close()
	}
}

func (p *KafkaPublisher) PublishInpatientOutboxEvent(
	ctx context.Context, event contract.InpatientOutboxEvent,
) error {
	payload, err := json.Marshal(contract.InpatientEventEnvelope{
		EventID: event.OutboxID, AggregateType: event.AggregateType,
		AggregateID: event.AggregateID, EventType: event.EventType,
		OccurredAtMs: event.CreatedAtMs, PublishedAtMs: time.Now().UnixMilli(),
		Payload: json.RawMessage(event.PayloadJSON),
	})
	if err != nil {
		return err
	}
	return p.client.ProduceSync(ctx, &kgo.Record{
		Topic: contract.InpatientEventsTopic,
		Key:   []byte(event.AggregateID),
		Value: payload,
	}).FirstErr()
}
