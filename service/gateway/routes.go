package gateway

import (
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (g *Gateway) Public(addr string) *server.Hertz {
	h := engine(addr)
	r, c, s, b, p := g.clients.Record, g.clients.Consult, g.clients.Slow, g.clients.Billing, g.clients.Payments
	const sec = time.Second
	const read = 500 * time.Millisecond
	const fast = 200 * time.Millisecond
	h.POST("/v1/auth/patient/register", route(g, "", sec, 0, r.RegisterPatient))
	h.POST("/v1/auth/patient/login", route(g, "", sec, 0, r.AuthPatient))
	h.POST("/v1/auth/doctor/login", route(g, "", sec, 0, r.AuthDoctor))
	h.POST("/v1/media/images", g.guard(patient, false, true, g.upload))
	h.GET("/v1/media/images/:id", g.guard(patientOrDoctor, false, true, g.image))
	h.GET("/v1/records/profile", route(g, patient, read, 1, r.GetPatientProfile))
	h.PUT("/v1/records/profile", route(g, patient, sec, 1, r.UpsertPatientProfile))
	h.GET("/v1/doctors", route(g, patient, read, 1, r.ListDoctors))
	h.GET("/v1/records/me", route(g, patient, read, 1, r.ListPatientRecords))
	h.GET("/v1/consult/sessions/:id", route(g, patient, read, 1, r.GetSessionDetail))
	h.POST("/v1/consult/triage", route(g, patient, 10*sec, 0, s.TriageRecommend))
	h.POST("/v1/consult/sessions", route(g, patient, 15*sec, 0, s.StartSession))
	h.POST("/v1/consult/sessions/:id/chat", route(g, patient, 15*sec, 0, s.Chat))
	h.POST("/v1/consult/sessions/:id/exam-results", route(g, patient, 15*sec, 0, s.SubmitExamResult_))
	h.GET("/v1/consult/sessions/:id/live", route(g, patient, fast, 1, c.GetLiveSession))
	h.GET("/v1/billing/account", route(g, patient, read, 1, b.GetAccount))
	h.PUT("/v1/billing/account/settings", route(g, patient, 2*sec, 0, b.UpdateAccountSettings))
	h.POST("/v1/billing/account/recharge", route(g, patient, 8*sec, 0, p.RechargeAccount))
	h.POST("/v1/billing/account/withdraw", route(g, patient, 8*sec, 0, p.WithdrawAccount))
	h.GET("/v1/billing/orders/:no", route(g, patient, read, 1, b.GetOrder))
	h.POST("/v1/billing/orders/:no/pay", route(g, patient, 8*sec, 0, p.PayOrder))
	h.POST("/v1/billing/orders/:no/refund", route(g, patient, 8*sec, 0, p.RefundOrder))
	h.POST("/v1/billing/orders/:no/pickup", route(g, patient, 2*sec, 0, b.PickupOrder))
	h.GET("/v1/doctor/me", route(g, doctor, read, 1, g.me))
	h.PUT("/v1/doctor/me/status", route(g, doctor, sec, 1, r.UpdateDoctorStatus))
	h.GET("/v1/doctor/sessions", route(g, doctor, read, 1, c.ListDoctorSessions))
	h.GET("/v1/doctor/sessions/:id", route(g, doctor, read, 1, c.GetDoctorSessionView))
	h.GET("/v1/doctor/patients/:pid/sessions/:id", g.guard(doctor, false, false, g.history))
	h.GET("/v1/doctor/drugs/specs", route(g, doctor, fast, 0, g.clients.Pharmacy.QueryDrugSpecs))
	h.POST("/v1/doctor/sessions/:id/decide", route(g, doctor, 5*sec, 0, c.DoctorDecide))
	return h
}
func (g *Gateway) Admin(addr string) *server.Hertz {
	h := engine(addr)
	h.PUT("/admin/drugs/:drug_id/stock", route(g, admin, 2*time.Second, 0, g.clients.Admin.UpdateDrugStock))
	h.POST("/admin/cache/warmup", route(g, admin, 30*time.Second, 0, g.clients.Admin.TriggerWarmup))
	return h
}

// The frozen IDL has no GetDoctor RPC. Reading /me must never mutate status.
func (g *Gateway) me(ctx context.Context, req *record.UpdateDoctorStatusReq, opts ...callopt.Option) (*record.UpdateDoctorStatusResp, error) {
	list, err := g.clients.Record.ListDoctors(ctx, &record.ListDoctorsReq{}, opts...)
	if err != nil {
		return nil, err
	}
	if list.Base == nil || list.Base.Code != 0 {
		return &record.UpdateDoctorStatusResp{Base: list.Base}, nil
	}
	for _, d := range list.Doctors {
		if d != nil && d.DoctorId == req.DoctorId {
			return &record.UpdateDoctorStatusResp{Base: list.Base, Doctor: d}, nil
		}
	}
	return &record.UpdateDoctorStatusResp{Base: errno.ToBaseResp(errno.ErrNotFound)}, nil
}

func (g *Gateway) history(ctx context.Context, c *app.RequestContext) {
	const timeout = 500 * time.Millisecond
	list, err := invoke(ctx, timeout, 1, g.clients.Consult.ListDoctorSessions, &consult.ListDoctorSessionsReq{DoctorId: c.GetString("sub")})
	if err != nil || list.Base == nil || list.Base.Code != 0 {
		g.respond(c, list, err)
		return
	}
	for _, s := range list.Sessions {
		if s != nil && s.PatientId == c.Param("pid") {
			res, err := invoke(ctx, timeout, 1, g.clients.Record.GetSessionDetail, &record.GetSessionDetailReq{PatientId: s.PatientId, SessionId: c.Param("id"), ByDoctor: true})
			g.respond(c, res, err)
			return
		}
	}
	reply(c, errno.ErrUnauthorized, nil)
}
