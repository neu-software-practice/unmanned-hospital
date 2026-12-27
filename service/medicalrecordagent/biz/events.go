package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
)

const (
	AgentEventProcessing = "PROCESSING"
	AgentEventProcessed  = "PROCESSED"
)

func (s *Service) HandleInpatientEvent(
	ctx context.Context, event contract.InpatientEventEnvelope,
) error {
	if s.store == nil || s.core == nil {
		return ErrCapabilityUnavailable
	}
	if strings.TrimSpace(event.EventID) == "" ||
		strings.TrimSpace(event.AggregateType) == "" ||
		strings.TrimSpace(event.EventType) == "" {
		return errors.New("invalid inpatient event envelope")
	}
	if event.AggregateType != "ORDER" &&
		event.AggregateType != "MEDICATION_ORDER" {
		return nil
	}
	var payload struct {
		ResourceType string `json:"resource_type"`
		WardID       string `json:"ward_id"`
	}
	if len(event.Payload) > 0 {
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			return fmt.Errorf(
				"%w: inpatient event payload: %w", contract.ErrNonRetryable, err,
			)
		}
	}
	if payload.WardID == "" {
		return nil
	}
	nowMS := s.now().UnixMilli()
	claimed, err := s.store.ClaimAgentEvent(ctx, &AgentEventReceipt{
		EventID: event.EventID, Topic: contract.InpatientEventsTopic,
		AggregateType: event.AggregateType, AggregateID: event.AggregateID,
		EventType: event.EventType, State: AgentEventProcessing,
		Attempts: 1, ReceivedAtMS: nowMS,
	})
	if err != nil {
		return err
	}
	if !claimed {
		return nil
	}
	authorizations, err := s.store.ListAuthorizations(
		ctx, AuthorizationFilter{State: AuthorizationActive},
	)
	if err != nil {
		return err
	}
	matched := 0
	for _, auth := range authorizations {
		if auth == nil || auth.WardID != payload.WardID ||
			auth.FunctionKind != FunctionNursingDispatch ||
			auth.ValidFromMS > nowMS ||
			(auth.ValidUntilMS > 0 && auth.ValidUntilMS <= nowMS) {
			continue
		}
		matched++
		if _, err := s.scheduleAuthorization(ctx, auth, nowMS, false); err != nil {
			return err
		}
	}
	return s.store.CompleteAgentEvent(
		ctx, event.EventID, matched, s.now().UnixMilli(),
	)
}
