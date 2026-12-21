package handler

import (
	"context"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

// Handler implements the frozen RPC surface. Replace each stub as its business logic lands.
type Handler struct{}

func (*Handler) TriageRecommend(context.Context, *consult.TriageRecommendReq) (*consult.TriageRecommendResp, error) {
	return &consult.TriageRecommendResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) StartSession(context.Context, *consult.StartSessionReq) (*consult.ConsultStepResp, error) {
	return &consult.ConsultStepResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) Chat(context.Context, *consult.ChatReq) (*consult.ConsultStepResp, error) {
	return &consult.ConsultStepResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) SubmitExamResult_(context.Context, *consult.SubmitExamResultReq) (*consult.ConsultStepResp, error) {
	return &consult.ConsultStepResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) GetLiveSession(context.Context, *consult.GetLiveSessionReq) (*consult.ConsultStepResp, error) {
	return &consult.ConsultStepResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) ListDoctorSessions(context.Context, *consult.ListDoctorSessionsReq) (*consult.ListDoctorSessionsResp, error) {
	return &consult.ListDoctorSessionsResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) GetDoctorSessionView(context.Context, *consult.GetDoctorSessionViewReq) (*consult.GetDoctorSessionViewResp, error) {
	return &consult.GetDoctorSessionViewResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}

func (*Handler) DoctorDecide(context.Context, *consult.DoctorDecideReq) (*consult.ConsultStepResp, error) {
	return &consult.ConsultStepResp{Base: errno.ToBaseResp(errno.ErrInternal.WithMsg("not implemented"))}, nil
}
