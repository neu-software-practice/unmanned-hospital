// Package consultevents implements the consult.events Kafka transport.
package consultevents

import (
	"context"
	"encoding/json"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/twmb/franz-go/pkg/kgo"
)

type Publisher struct{ client *kgo.Client }

func NewPublisher(brokers []string) (*Publisher, error) {
	client, err := kgo.NewClient(kgo.SeedBrokers(brokers...), kgo.RecordRetries(2))
	if err != nil {
		return nil, err
	}
	return &Publisher{client: client}, nil
}

func (p *Publisher) Close() { p.client.Close() }

func (p *Publisher) PublishConsultEvent(ctx context.Context, e contract.ConsultEventEnvelope) error {
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return p.client.ProduceSync(ctx, &kgo.Record{Topic: contract.ConsultTopic, Key: []byte(e.SessionID), Value: data}).FirstErr()
}
