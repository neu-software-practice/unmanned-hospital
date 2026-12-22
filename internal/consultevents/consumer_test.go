package consultevents

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/twmb/franz-go/pkg/kgo"
)

type handlerMock struct {
	seen  []string
	fail  string
	fatal string
}

func (m *handlerMock) HandleConsultEvent(_ context.Context, e contract.ConsultEventEnvelope) error {
	m.seen = append(m.seen, e.EventID)
	if e.EventID == m.fatal {
		return fmt.Errorf("bad schema: %w", contract.ErrNonRetryable)
	}
	if e.EventID == m.fail {
		return errors.New("temporary database failure")
	}
	return nil
}

type dlqMock struct {
	sent []contract.DeadLetterEnvelope
	err  error
}

func (d *dlqMock) SendDeadLetter(_ context.Context, msg contract.DeadLetterEnvelope) error {
	if d.err != nil {
		return d.err
	}
	d.sent = append(d.sent, msg)
	return nil
}

func TestProcessBatchTransientRetryAndImmediatePoisonDLQ(t *testing.T) {
	before := DeadLetterTotal()
	records := []*kgo.Record{
		{Partition: 0, Offset: 10, Value: []byte(`{"event_id":"a"}`)},
		{Partition: 0, Offset: 11, LeaderEpoch: 7, Value: []byte(`{"event_id":"b"}`)},
		{Partition: 0, Offset: 12, Value: []byte(`{"event_id":"c"}`)},
		{Partition: 1, Offset: 4, Value: []byte(`{"event_id":"d"}`)},
		{Partition: 2, Offset: 6, Value: []byte("not-json")},
		{Partition: 2, Offset: 7, Value: []byte(`{"event_id":"e"}`)},
	}
	m := &handlerMock{fail: "b"}
	dlq := &dlqMock{}
	var alerts []contract.DeadLetterEnvelope
	proc := newBatchProcessor("hospital-record", m, ConsumeOptions{
		MaxRetries: 3,
		DLQ:        dlq,
		OnAlert:    func(e contract.DeadLetterEnvelope) { alerts = append(alerts, e) },
	})

	done, retry := proc.processBatch(t.Context(), records)
	// Partition 0 stops at transient error "b"; Partition 2 sends "not-json" immediately to DLQ and proceeds to "e".
	if !reflect.DeepEqual(m.seen, []string{"a", "b", "d", "e"}) {
		t.Fatalf("unexpected seen: %v", m.seen)
	}
	if !reflect.DeepEqual(done, []*kgo.Record{records[0], records[3], records[4], records[5]}) {
		t.Fatalf("unexpected committed: %v", done)
	}
	if !reflect.DeepEqual(retry, map[int32]kgo.EpochOffset{0: {Epoch: 7, Offset: 11}}) {
		t.Fatalf("unexpected retry: %v", retry)
	}
	if len(dlq.sent) != 1 || dlq.sent[0].RawValue != "not-json" || dlq.sent[0].Attempts != 1 || len(alerts) != 1 {
		t.Fatalf("expected 1 DLQ + 1 alert for poison pill, got dlq=%+v alerts=%+v", dlq.sent, alerts)
	}
	if DeadLetterTotal() != before+1 || !strings.Contains(Metrics(), "hospital_kafka_dlq_total") {
		t.Fatalf("metric not incremented: %s", Metrics())
	}

	// Transient failure recovers on retry without hitting DLQ.
	m.fail = ""
	done, retry = proc.processBatch(t.Context(), records[1:3])
	if len(retry) != 0 || !reflect.DeepEqual(done, records[1:3]) || len(dlq.sent) != 1 {
		t.Fatalf("replay failed: done=%v retry=%v dlq=%v", done, retry, dlq.sent)
	}
}

func TestProcessBatchExhaustedRetriesAndNonRetryableRouteToDLQ(t *testing.T) {
	rec := &kgo.Record{Partition: 0, Offset: 20, Value: []byte(`{"event_id":"stuck","event_type":"SESSION_TURN"}`)}
	next := &kgo.Record{Partition: 0, Offset: 21, Value: []byte(`{"event_id":"ok"}`)}
	m := &handlerMock{fail: "stuck"}
	dlq := &dlqMock{}
	var alerts []contract.DeadLetterEnvelope
	proc := newBatchProcessor("hospital-record", m, ConsumeOptions{
		MaxRetries: 3,
		DLQ:        dlq,
		OnAlert:    func(e contract.DeadLetterEnvelope) { alerts = append(alerts, e) },
	})

	// Attempts 1 and 2 rewind without DLQ.
	for attempt := 1; attempt <= 2; attempt++ {
		done, retry := proc.processBatch(t.Context(), []*kgo.Record{rec, next})
		if len(done) != 0 || len(retry) != 1 || len(dlq.sent) != 0 {
			t.Fatalf("attempt %d should retry without DLQ: done=%v retry=%v dlq=%v", attempt, done, retry, dlq.sent)
		}
	}
	// Attempt 3 exhausts retries -> DLQ + alert + partition unblocks to process next.
	done, retry := proc.processBatch(t.Context(), []*kgo.Record{rec, next})
	if len(retry) != 0 || len(done) != 2 || len(dlq.sent) != 1 || dlq.sent[0].Attempts != 3 || len(alerts) != 1 {
		t.Fatalf("exhausted retry did not route to DLQ: done=%v retry=%v dlq=%+v alerts=%+v", done, retry, dlq.sent, alerts)
	}

	// ErrNonRetryable goes to DLQ on attempt 1.
	fatalRec := &kgo.Record{Partition: 1, Offset: 1, Value: []byte(`{"event_id":"bad"}`)}
	m.fatal = "bad"
	done, retry = proc.processBatch(t.Context(), []*kgo.Record{fatalRec})
	if len(retry) != 0 || len(done) != 1 || len(dlq.sent) != 2 || dlq.sent[1].Attempts != 1 || len(alerts) != 2 {
		t.Fatalf("non-retryable did not go straight to DLQ: done=%v retry=%v dlq=%+v", done, retry, dlq.sent)
	}
}

func TestProcessBatchDLQPublishFailureDoesNotCommitOffset(t *testing.T) {
	poison := &kgo.Record{Partition: 3, Offset: 9, LeaderEpoch: 2, Value: []byte("corrupt")}
	dlq := &dlqMock{err: errors.New("kafka broker down")}
	var alerted bool
	proc := newBatchProcessor("hospital-record", &handlerMock{}, ConsumeOptions{
		DLQ:     dlq,
		OnAlert: func(contract.DeadLetterEnvelope) { alerted = true },
	})

	done, retry := proc.processBatch(t.Context(), []*kgo.Record{poison})
	if len(done) != 0 || alerted || !reflect.DeepEqual(retry, map[int32]kgo.EpochOffset{3: {Epoch: 2, Offset: 9}}) {
		t.Fatalf("must rewind offset when DLQ publish fails: done=%v retry=%v alerted=%v", done, retry, alerted)
	}
}
