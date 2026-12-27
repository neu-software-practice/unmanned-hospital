package biz

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
)

func TestHandleInpatientEventMarksMalformedPayloadNonRetryable(t *testing.T) {
	service := &Service{
		store: &memoryStore{},
		core:  &fakeCapabilityGateway{},
	}
	err := service.HandleInpatientEvent(t.Context(), contract.InpatientEventEnvelope{
		EventID: "EVENT-BAD-PAYLOAD", AggregateType: "ORDER", AggregateID: "ORDER-1",
		EventType: "INPATIENT_RECORD_CREATED", Payload: json.RawMessage(`{`),
	})
	if !errors.Is(err, contract.ErrNonRetryable) {
		t.Fatalf("malformed payload error=%v, want contract.ErrNonRetryable", err)
	}
}
