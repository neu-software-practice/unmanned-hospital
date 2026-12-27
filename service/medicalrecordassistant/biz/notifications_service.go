package biz

import (
	"context"
	"slices"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (s *Service) ListInpatientNotifications(
	ctx context.Context, req *mra.ListInpatientNotificationsReq,
) (*mra.ListInpatientNotificationsResp, error) {
	if req == nil || !validText(req.ActorId, 64) || req.Offset < 0 ||
		(req.WardId != "" && !validText(req.WardId, 64)) ||
		(req.Status != "" && !slices.Contains([]string{"OPEN", "ACKNOWLEDGED", "CLOSED"}, req.Status)) {
		return nil, errno.ErrInvalidParam
	}
	items, err := s.notifications.ListInpatientNotifications(ctx, req.ActorId,
		req.WardId, req.Status, normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	if err := s.auditRead(ctx, req.ActorId, "INPATIENT_NOTIFICATION_LIST",
		"notification", req.ActorId); err != nil {
		return nil, err
	}
	return &mra.ListInpatientNotificationsResp{
		Base: errno.OkBaseResp(), Notifications: items,
	}, nil
}

func (s *Service) AcknowledgeInpatientNotification(
	ctx context.Context, req *mra.AcknowledgeInpatientNotificationReq,
) (*mra.AcknowledgeInpatientNotificationResp, error) {
	if req == nil || !validText(req.NotificationId, 64) ||
		req.ExpectedVersion <= 0 || !validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) || !validText(req.ActorId, 64) {
		return nil, errno.ErrInvalidParam
	}
	item, err := s.notifications.AcknowledgeInpatientNotification(ctx,
		req.NotificationId, req.ExpectedVersion, strings.TrimSpace(req.Reason),
		req.ActorId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.AcknowledgeInpatientNotificationResp{
		Base: errno.OkBaseResp(), Notification: item,
	}, nil
}
