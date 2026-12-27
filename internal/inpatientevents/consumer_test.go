package inpatientevents

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/twmb/franz-go/pkg/kgo"
)

type inpatientEventHandlerFunc func(context.Context, contract.InpatientEventEnvelope) error

func (f inpatientEventHandlerFunc) HandleInpatientEvent(
	ctx context.Context, event contract.InpatientEventEnvelope,
) error {
	return f(ctx, event)
}

type inpatientDLQSink struct {
	messages []contract.DeadLetterEnvelope
}

func (s *inpatientDLQSink) SendInpatientDeadLetter(
	_ context.Context, message contract.DeadLetterEnvelope,
) error {
	s.messages = append(s.messages, message)
	return nil
}

func TestMalformedInpatientEventGoesDirectlyToDLQAndCanCommit(t *testing.T) {
	dlq := &inpatientDLQSink{}
	processor := newBatchProcessor("agent-group", inpatientEventHandlerFunc(
		func(context.Context, contract.InpatientEventEnvelope) error {
			t.Fatal("handler was called for malformed JSON")
			return nil
		},
	), ConsumeOptions{DLQ: dlq})
	record := &kgo.Record{
		Topic: contract.InpatientEventsTopic, Partition: 0, Offset: 10,
		Value: []byte(`{`),
	}
	committed, retry := processor.processBatch(t.Context(), []*kgo.Record{record})
	if len(committed) != 1 || len(retry) != 0 || len(dlq.messages) != 1 {
		t.Fatalf("committed=%d retry=%v dlq=%+v", len(committed), retry, dlq.messages)
	}
	if dlq.messages[0].EventType != "" ||
		dlq.messages[0].SourceTopic != contract.InpatientEventsTopic ||
		dlq.messages[0].Attempts != 1 {
		t.Fatalf("DLQ message = %+v", dlq.messages[0])
	}
}

func TestTransientInpatientFailureRetriesThenMovesToDLQWithoutStallingPartition(t *testing.T) {
	dlq := &inpatientDLQSink{}
	attempts := 0
	processor := newBatchProcessor("agent-group", inpatientEventHandlerFunc(
		func(context.Context, contract.InpatientEventEnvelope) error {
			attempts++
			return errors.New("authority temporarily unavailable")
		},
	), ConsumeOptions{MaxRetries: 2, DLQ: dlq})
	value, err := json.Marshal(contract.InpatientEventEnvelope{
		EventID: "EVT-1", AggregateType: "ORDER", AggregateID: "ORD-1",
		EventType: "INPATIENT_RECORD_CREATED",
	})
	if err != nil {
		t.Fatal(err)
	}
	record := &kgo.Record{
		Topic: contract.InpatientEventsTopic, Partition: 0, Offset: 11, Value: value,
	}
	committed, retry := processor.processBatch(t.Context(), []*kgo.Record{record})
	if len(committed) != 0 || len(retry) != 1 || retry[0].Offset != 11 {
		t.Fatalf("first attempt committed=%d retry=%v", len(committed), retry)
	}
	committed, retry = processor.processBatch(t.Context(), []*kgo.Record{record})
	if attempts != 2 || len(committed) != 1 || len(retry) != 0 ||
		len(dlq.messages) != 1 {
		t.Fatalf("second attempt attempts=%d committed=%d retry=%v dlq=%+v",
			attempts, len(committed), retry, dlq.messages)
	}
	if dlq.messages[0].EventID != "EVT-1" {
		t.Fatalf("DLQ message = %+v", dlq.messages[0])
	}
}
