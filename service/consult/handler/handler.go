package handler

import (
	"context"
	"encoding/json"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/biz"
)

type Handler struct{ Service *biz.Service }

var _ consult.ConsultService = (*Handler)(nil)

func metaValue(ctx context.Context, key string) string {
	v, _ := metainfo.GetPersistentValue(ctx, key)
	if v == "" {
		v, _ = metainfo.GetValue(ctx, key)
	}
	return v
}

func dispatch[Q, T any, P interface {
	*T
	SetBase(*base.BaseResp)
}](ctx context.Context, service *biz.Service, q Q, fn func(*biz.Service, context.Context, Q) (P, error)) (P, error) {
	timeout := 14 * time.Second
	switch any(q).(type) {
	case *consult.TriageRecommendReq, *consult.StartSessionReq, *consult.ChatReq, *consult.SubmitExamResultReq:
		timeout = contract.ConsultTurnTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var items []contract.ConsultExamItem
	if raw := metaValue(ctx, contract.ExamCatalogHeader); raw != "" && json.Unmarshal([]byte(raw), &items) != nil {
		items = nil
	}
	ctx = biz.WithRequestMeta(ctx, biz.RequestMeta{
		ExamCatalog: items,
		RequestID:   metaValue(ctx, "x-request-id"),
		TraceID:     metaValue(ctx, "traceparent"),
	})
	r, err := fn(service, ctx, q)
	if err == nil {
		return r, nil
	}
	if !errno.IsBusiness(err) {
		return nil, err
	}
	if r == nil {
		r = new(T)
	}
	r.SetBase(errno.ToBaseResp(err))
	return r, nil
}

func (h *Handler) TriageRecommend(ctx context.Context, q *consult.TriageRecommendReq) (*consult.TriageRecommendResp, error) {
	return dispatch(ctx, h.Service, q, (*biz.Service).TriageRecommend)
}

func (h *Handler) StartSession(ctx context.Context, q *consult.StartSessionReq) (*consult.ConsultStepResp, error) {
	return dispatch(ctx, h.Service, q, (*biz.Service).StartSession)
}

func (h *Handler) Chat(ctx context.Context, q *consult.ChatReq) (*consult.ConsultStepResp, error) {
	return dispatch(ctx, h.Service, q, (*biz.Service).Chat)
}

func (h *Handler) SubmitExamResult_(ctx context.Context, q *consult.SubmitExamResultReq) (*consult.ConsultStepResp, error) {
	return dispatch(ctx, h.Service, q, (*biz.Service).SubmitExamResult)
}

func (h *Handler) GetLiveSession(ctx context.Context, q *consult.GetLiveSessionReq) (*consult.ConsultStepResp, error) {
	return dispatch(ctx, h.Service, q, (*biz.Service).GetLiveSession)
}

func (h *Handler) ListDoctorSessions(ctx context.Context, q *consult.ListDoctorSessionsReq) (*consult.ListDoctorSessionsResp, error) {
	return dispatch(ctx, h.Service, q, (*biz.Service).ListDoctorSessions)
}

func (h *Handler) GetDoctorSessionView(ctx context.Context, q *consult.GetDoctorSessionViewReq) (*consult.GetDoctorSessionViewResp, error) {
	return dispatch(ctx, h.Service, q, (*biz.Service).GetDoctorSessionView)
}

func (h *Handler) DoctorDecide(ctx context.Context, q *consult.DoctorDecideReq) (*consult.ConsultStepResp, error) {
	return dispatch(ctx, h.Service, q, (*biz.Service).DoctorDecide)
}
