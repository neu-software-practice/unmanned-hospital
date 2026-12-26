package biz

import (
	"context"
	"strings"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

func (s *Service) RunOutboxOnce(ctx context.Context) (bool, error) {
	if s.outbox == nil {
		return false, nil
	}
	if s.publisher == nil {
		if err := s.observeOutboxCounts(ctx); err != nil {
			return false, err
		}
		return false, nil
	}
	owner := "medicalrecordassistant-" + idgen.NewEventID()
	events, err := s.outbox.ClaimInpatientOutboxEvents(ctx, owner, 20, 30*time.Second)
	if err != nil {
		return false, err
	}
	if len(events) == 0 {
		return false, s.observeOutboxCounts(ctx)
	}
	var firstErr error
	for _, event := range events {
		publishCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		publishErr := s.publisher.PublishInpatientOutboxEvent(publishCtx, event)
		cancel()
		if publishErr == nil {
			if err := s.outbox.MarkInpatientOutboxPublished(ctx, event.OutboxID, owner); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			obs.AddInpatientOutboxDelivery("published")
			continue
		}
		message := truncateOutboxError(publishErr.Error(), 900)
		dead, markErr := s.outbox.MarkInpatientOutboxFailed(ctx, event, owner, message)
		if markErr != nil {
			if firstErr == nil {
				firstErr = markErr
			}
			continue
		}
		if dead {
			obs.AddInpatientOutboxDelivery("dead")
		} else {
			obs.AddInpatientOutboxDelivery("retry")
		}
	}
	if err := s.observeOutboxCounts(ctx); firstErr == nil {
		firstErr = err
	}
	return true, firstErr
}

func (s *Service) observeOutboxCounts(ctx context.Context) error {
	counts, err := s.outbox.InpatientOutboxCounts(ctx)
	if err != nil {
		return err
	}
	for status, count := range counts {
		obs.SetInpatientOutboxBacklog(status, count)
	}
	return nil
}

func truncateOutboxError(message string, max int) string {
	message = strings.ReplaceAll(strings.ReplaceAll(message, "\r", " "), "\n", " ")
	if len(message) <= max {
		return message
	}
	return message[:max]
}
