package consultevents

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/twmb/franz-go/pkg/kgo"
)

type archiveMock struct {
	seen []string
	fail string
}

func (m *archiveMock) HandleConsultEvent(_ context.Context, e contract.ConsultEventEnvelope) error {
	m.seen = append(m.seen, e.EventID)
	if e.EventID == m.fail {
		return errors.New("temporary database failure")
	}
	return nil
}

func TestArchiveBatchRetry(t *testing.T) {
	records := []*kgo.Record{
		{Partition: 0, Offset: 10, Value: []byte(`{"event_id":"a"}`)},
		{Partition: 0, Offset: 11, LeaderEpoch: 7, Value: []byte(`{"event_id":"b"}`)},
		{Partition: 0, Offset: 12, Value: []byte(`{"event_id":"c"}`)},
		{Partition: 1, Offset: 4, Value: []byte(`{"event_id":"d"}`)},
		{Partition: 2, Offset: 6, Value: []byte("not-json")},
	}
	m := &archiveMock{fail: "b"}
	done, retry := archiveBatch(t.Context(), m, records)
	if !reflect.DeepEqual(m.seen, []string{"a", "b", "d"}) || !reflect.DeepEqual(done, []*kgo.Record{records[0], records[3]}) {
		t.Fatalf("processed %v, commit %v", m.seen, done)
	}
	if !reflect.DeepEqual(retry, map[int32]kgo.EpochOffset{0: {Epoch: 7, Offset: 11}, 2: {Offset: 6}}) {
		t.Fatal(retry)
	}
	m.fail = ""
	done, retry = archiveBatch(t.Context(), m, records[1:3])
	if len(retry) != 0 || !reflect.DeepEqual(done, records[1:3]) {
		t.Fatal("replay failed")
	}
}
