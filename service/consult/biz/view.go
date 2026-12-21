package biz

import (
	"context"
	"errors"
	"sort"

	c "github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/fsm"
)

func (s *Service) GetLiveSession(ctx context.Context, q *c.GetLiveSessionReq) (*c.ConsultStepResp, error) {
	if q == nil || blank(q.SessionId) || blank(q.PatientId) {
		return nil, errno.ErrInvalidParam
	}
	t, err := s.load(ctx, q.SessionId)
	if err != nil {
		return nil, err
	}
	if t.PatientID != q.PatientId {
		return nil, errno.ErrUnauthorized
	}
	if t.Last == nil {
		return nil, errno.ErrSessionBusy
	}
	return t.Last, nil
}

func (s *Service) GetDoctorSessionView(ctx context.Context, q *c.GetDoctorSessionViewReq) (*c.GetDoctorSessionViewResp, error) {
	if q == nil || blank(q.SessionId) || blank(q.DoctorId) {
		return nil, errno.ErrInvalidParam
	}
	t, err := s.load(ctx, q.SessionId)
	if err != nil {
		return nil, err
	}
	if t.ConsultMode != fsm.Human || t.DoctorID != q.DoctorId {
		return nil, errno.ErrUnauthorized
	}
	return &c.GetDoctorSessionViewResp{
		Base:              errno.OkBaseResp(),
		SessionId:         t.SessionID,
		PatientId:         t.PatientID,
		ChiefComplaint:    t.ChiefComplaint,
		FsmState:          t.FSMState,
		Messages:          t.Messages,
		PatientRecordJson: string(t.PatientRecordSummary),
	}, nil
}

func (s *Service) ListDoctorSessions(ctx context.Context, q *c.ListDoctorSessionsReq) (*c.ListDoctorSessionsResp, error) {
	if q == nil || blank(q.DoctorId) {
		return nil, errno.ErrInvalidParam
	}
	ids, err := s.Queue.ListActiveSessionIDs(ctx, q.DoctorId)
	if err != nil {
		return nil, err
	}
	out := &c.ListDoctorSessionsResp{Base: errno.OkBaseResp(), Sessions: []*c.DoctorSessionBrief{}}
	for _, id := range ids {
		t, err := s.load(ctx, id)
		if errors.Is(err, contract.ErrSessionNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if t.ConsultMode != fsm.Human || t.DoctorID != q.DoctorId || !fsm.Active(t.FSMState) {
			continue
		}
		b := &c.DoctorSessionBrief{SessionId: id, PatientId: t.PatientID, FsmState: t.FSMState, ChiefComplaint: t.ChiefComplaint, UpdatedAtMs: t.UpdatedAtMs}
		for _, m := range t.Messages {
			b.LastMessage = m.Content
			b.HasImages = b.HasImages || len(m.MediaIds) > 0
		}
		out.Sessions = append(out.Sessions, b)
	}
	sort.SliceStable(out.Sessions, func(i, j int) bool {
		a, b := out.Sessions[i], out.Sessions[j]
		if a.FsmState != b.FsmState {
			return a.FsmState == fsm.Doctor
		}
		return a.UpdatedAtMs > b.UpdatedAtMs
	})
	out.ActiveCount = int32(len(out.Sessions))
	return out, nil
}
