package biz

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dualcontrol"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

const (
	approvalPricePublish    = "INPATIENT_PRICE_PUBLISH"
	approvalPriceAdjust     = "INPATIENT_PRICE_ADJUSTMENT"
	approvalInpatientRefund = "INPATIENT_REFUND"
	approvalTTL             = 24 * time.Hour
)

func approvalPermission(action string) (string, bool) {
	switch action {
	case approvalPricePublish, approvalPriceAdjust:
		return "PRICE_MANAGE", true
	case approvalInpatientRefund:
		return "BILLING_MANAGE", true
	default:
		return "", false
	}
}

func (s *Service) authorizeApprovalActor(
	ctx context.Context, actorID, wardID, action string,
) error {
	permission, ok := approvalPermission(action)
	if !ok {
		return errno.ErrInvalidParam.WithMsg("unsupported dual-control action")
	}
	if isAdminActor(actorID) {
		return errno.ErrForbidden
	}
	return s.authorizeClinicalStaff(ctx, actorID, "", wardID, permission)
}

func (s *Service) CreateDualControlApproval(
	ctx context.Context, req *mra.CreateDualControlApprovalReq,
) (*mra.CreateDualControlApprovalResp, error) {
	if req == nil || !validText(req.Action, 64) ||
		!validText(req.ResourceType, 64) || !validText(req.ResourceId, 64) ||
		!validText(req.Reason, 500) || !validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) || len(req.WardId) > 64 ||
		strings.TrimSpace(req.WardId) != req.WardId {
		return nil, errno.ErrInvalidParam.WithMsg("invalid dual-control approval request")
	}
	if s.dualControl == nil {
		return nil, errno.ErrInternal.WithMsg("dual-control approval storage is unavailable")
	}
	if err := s.authorizeApprovalActor(
		ctx, req.OperatorId, req.WardId, req.Action,
	); err != nil {
		return nil, err
	}
	targetWard, err := s.dualControlTargetWard(ctx, req.Action, req.PayloadJson)
	if err != nil {
		return nil, err
	}
	if targetWard != req.WardId {
		return nil, errno.ErrInvalidParam.WithMsg(
			"ward_id does not match the target resource",
		)
	}
	hash, err := dualcontrol.Hash([]byte(req.PayloadJson))
	if err != nil {
		return nil, errno.ErrInvalidParam.WithMsg(err.Error())
	}
	now := s.now().UnixMilli()
	item, err := s.dualControl.CreateDualControlApproval(
		ctx, &mra.DualControlApprovalDTO{
			ApprovalId: s.id("APPROVAL_"), Action: req.Action,
			ResourceType: req.ResourceType, ResourceId: req.ResourceId,
			PayloadHash: hash, Status: "PENDING",
			WardId:        req.WardId,
			RequestReason: strings.TrimSpace(req.Reason),
			CreatedAtMs:   now, ExpiresAtMs: now + approvalTTL.Milliseconds(),
		}, req.OperatorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.CreateDualControlApprovalResp{
		Base: errno.OkBaseResp(), Approval: item,
	}, nil
}

// dualControlTargetWard derives the ward that owns the approved resource from
// the immutable payload. Global price rules are the only resource without a
// ward; every other dual-control request must bind its ward_id to the target.
func (s *Service) dualControlTargetWard(
	ctx context.Context, action, payloadJSON string,
) (string, error) {
	payload := map[string]any{}
	if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil || payload == nil {
		return "", errno.ErrInvalidParam.WithMsg("dual-control payload must be a JSON object")
	}
	switch action {
	case approvalPricePublish:
		raw, ok := payload["ward_id"]
		if !ok {
			return "", errno.ErrInvalidParam.WithMsg("price rule payload requires ward_id")
		}
		wardID, ok := raw.(string)
		if !ok || len(wardID) > 64 || strings.TrimSpace(wardID) != wardID {
			return "", errno.ErrInvalidParam.WithMsg("invalid price rule ward_id")
		}
		return wardID, nil
	case approvalPriceAdjust, approvalInpatientRefund:
		encounterNo, ok := payload["encounter_no"].(string)
		if !ok || !validText(encounterNo, 64) {
			return "", errno.ErrInvalidParam.WithMsg("payload encounter_no is required")
		}
		if s.encounters == nil {
			return "", errno.ErrInternal.WithMsg("encounter storage is unavailable")
		}
		encounter, err := s.encounters.GetEncounter(ctx, encounterNo)
		if err != nil {
			return "", err
		}
		if encounter == nil || encounter.WardId == "" {
			return "", errno.ErrInvalidParam.WithMsg(
				"encounter ward is unavailable for dual-control approval",
			)
		}
		return encounter.WardId, nil
	default:
		return "", errno.ErrInvalidParam.WithMsg("unsupported dual-control action")
	}
}

func (s *Service) DecideDualControlApproval(
	ctx context.Context, req *mra.DecideDualControlApprovalReq,
) (*mra.DecideDualControlApprovalResp, error) {
	if req == nil || !validText(req.ApprovalId, 64) || req.ExpectedVersion <= 0 ||
		(req.Decision != "APPROVE" && req.Decision != "REJECT") ||
		!validText(req.Reason, 500) || !validText(req.RequestId, 128) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid dual-control decision")
	}
	if s.dualControl == nil {
		return nil, errno.ErrInternal.WithMsg("dual-control approval storage is unavailable")
	}
	current, err := s.dualControl.GetDualControlApproval(ctx, req.ApprovalId)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeApprovalActor(
		ctx, req.OperatorId, current.WardId, current.Action,
	); err != nil {
		return nil, err
	}
	item, err := s.dualControl.DecideDualControlApproval(
		ctx, req.ApprovalId, req.ExpectedVersion, req.Decision,
		strings.TrimSpace(req.Reason), req.OperatorId, req.RequestId,
		s.now().UnixMilli(),
	)
	if err != nil {
		return nil, err
	}
	return &mra.DecideDualControlApprovalResp{
		Base: errno.OkBaseResp(), Approval: item,
	}, nil
}

func (s *Service) VerifyDualControlApproval(
	ctx context.Context, req *mra.VerifyDualControlApprovalReq,
) (*mra.VerifyDualControlApprovalResp, error) {
	if req == nil || !validText(req.ApprovalId, 64) || !validText(req.Action, 64) ||
		!validText(req.ResourceType, 64) || !validText(req.ResourceId, 64) ||
		!validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid dual-control verification")
	}
	item, err := s.verifyDualControlApproval(
		ctx, req.ApprovalId, req.Action, req.ResourceType, req.ResourceId,
		req.PayloadJson, req.OperatorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.VerifyDualControlApprovalResp{
		Base: errno.OkBaseResp(), Approval: item,
	}, nil
}

func (s *Service) verifyDualControlApproval(
	ctx context.Context, approvalID, action, resourceType, resourceID,
	payloadJSON, actorID, executionRequestID string,
) (*mra.DualControlApprovalDTO, error) {
	if s.dualControl == nil {
		return nil, errno.ErrInternal.WithMsg("dual-control approval storage is unavailable")
	}
	item, err := s.dualControl.GetDualControlApproval(ctx, approvalID)
	if err != nil {
		return nil, err
	}
	if (item.Status != "APPROVED" && item.Status != "APPLIED") || item.Action != action ||
		item.ResourceType != resourceType || item.ResourceId != resourceID ||
		item.ExpiresAtMs <= s.now().UnixMilli() {
		return nil, errno.ErrInvalidParam.WithMsg("dual-control approval is not valid")
	}
	if item.Status == "APPLIED" &&
		(executionRequestID == "" || item.ApplicationRequestId != executionRequestID) {
		return nil, errno.ErrInvalidParam.WithMsg(
			"applied dual-control approval cannot be reused by another request",
		)
	}
	hash, err := dualcontrol.Hash([]byte(payloadJSON))
	if err != nil || hash != item.PayloadHash {
		return nil, errno.ErrInvalidParam.WithMsg("dual-control payload does not match approval")
	}
	if item.RequestedBy != actorID &&
		!(action == approvalPricePublish && isAdminActor(actorID)) &&
		action != approvalPriceAdjust {
		return nil, errno.ErrInvalidParam.WithMsg("dual-control approval belongs to another actor")
	}
	return item, nil
}

func (s *Service) MarkDualControlApprovalApplied(
	ctx context.Context, req *mra.MarkDualControlApprovalAppliedReq,
) (*mra.MarkDualControlApprovalAppliedResp, error) {
	if req == nil || !validText(req.ApprovalId, 64) ||
		!validText(req.RequestId, 128) || !validText(req.OperatorId, 64) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid dual-control application")
	}
	if s.dualControl == nil {
		return nil, errno.ErrInternal.WithMsg("dual-control approval storage is unavailable")
	}
	item, err := s.dualControl.MarkDualControlApprovalApplied(
		ctx, req.ApprovalId, req.OperatorId, req.RequestId,
	)
	if err != nil {
		return nil, err
	}
	return &mra.MarkDualControlApprovalAppliedResp{
		Base: errno.OkBaseResp(), Approval: item,
	}, nil
}
