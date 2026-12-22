package gateway

import (
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func (g *Gateway) Public(addr string) *server.Hertz {
	h := engine(addr)
	auth := g.guard(login, jsonBodyLimit)
	patientAPI := g.guard(patient, jsonBodyLimit)
	doctorAPI := g.guard(doctor, jsonBodyLimit)
	clients := g.clients
	const sec = time.Second
	const read = 500 * time.Millisecond
	const fast = 200 * time.Millisecond
	h.POST("/v1/auth/patient/register", auth, g.authPatientRegister)
	h.POST("/v1/auth/patient/login", auth, g.authPatientLogin)
	h.POST("/v1/auth/doctor/login", auth, g.authDoctorLogin)
	h.POST("/v1/media/images", g.guard(patient, mediaBodyLimit), g.upload)
	h.GET("/v1/media/images/:id", g.guard(patientOrDoctor, jsonBodyLimit), g.image)
	h.GET("/v1/records/profile", patientAPI, route(g, read, 1, clients.Record.GetPatientProfile))
	h.PUT("/v1/records/profile", patientAPI, route(g, sec, 1, clients.Record.UpsertPatientProfile))
	h.GET("/v1/doctors", patientAPI, route(g, read, 1, clients.Record.ListDoctors))
	h.GET("/v1/records/me", patientAPI, route(g, read, 1, clients.Record.ListPatientRecords))
	h.GET("/v1/consult/sessions/:id", patientAPI, route(g, read, 1, clients.Record.GetSessionDetail))
	h.POST("/v1/consult/triage", patientAPI, g.limitConsult, route(g, 10*sec, 0, clients.Slow.TriageRecommend))
	h.POST("/v1/consult/sessions", patientAPI, g.limitConsult, route(g, 15*sec, 0, clients.Slow.StartSession))
	h.POST("/v1/consult/sessions/:id/chat", patientAPI, g.limitConsult, route(g, 15*sec, 0, clients.Slow.Chat))
	h.POST("/v1/consult/sessions/:id/exam-results", patientAPI, g.limitConsult, route(g, 15*sec, 0, clients.Slow.SubmitExamResult_))
	h.GET("/v1/consult/sessions/:id/live", patientAPI, route(g, fast, 1, clients.Consult.GetLiveSession))
	h.GET("/v1/billing/account", patientAPI, route(g, read, 1, clients.Billing.GetAccount))
	h.PUT("/v1/billing/account/settings", patientAPI, route(g, 2*sec, 0, clients.Billing.UpdateAccountSettings))
	h.POST("/v1/billing/account/recharge", patientAPI, route(g, 8*sec, 0, clients.Payments.RechargeAccount))
	h.POST("/v1/billing/account/withdraw", patientAPI, route(g, 8*sec, 0, clients.Payments.WithdrawAccount))
	h.GET("/v1/billing/orders/:no", patientAPI, route(g, read, 1, clients.Billing.GetOrder))
	h.POST("/v1/billing/orders/:no/pay", patientAPI, route(g, 8*sec, 0, clients.Payments.PayOrder))
	h.POST("/v1/billing/orders/:no/refund", patientAPI, route(g, 8*sec, 0, clients.Payments.RefundOrder))
	h.POST("/v1/billing/orders/:no/pickup", patientAPI, route(g, 2*sec, 0, clients.Billing.PickupOrder))
	h.GET("/v1/doctor/me", doctorAPI, g.me)
	h.PUT("/v1/doctor/me/status", doctorAPI, route(g, sec, 1, clients.Record.UpdateDoctorStatus))
	h.GET("/v1/doctor/sessions", doctorAPI, route(g, read, 1, clients.Consult.ListDoctorSessions))
	h.GET("/v1/doctor/sessions/:id", doctorAPI, route(g, read, 1, clients.Consult.GetDoctorSessionView))
	h.GET("/v1/doctor/patients/:pid/sessions/:id", doctorAPI, g.history)
	h.GET("/v1/doctor/drugs/specs", doctorAPI, route(g, fast, 0, clients.Pharmacy.QueryDrugSpecs))
	h.POST("/v1/doctor/sessions/:id/decide", doctorAPI, route(g, 5*sec, 0, clients.Consult.DoctorDecide))
	return h
}

func (g *Gateway) Admin(addr string) *server.Hertz {
	adminAPI := g.guard(admin, jsonBodyLimit)
	h := engine(addr)
	h.PUT("/admin/drugs/:drug_id/stock", adminAPI, route(g, 2*time.Second, 0, g.clients.Admin.UpdateDrugStock))
	h.POST("/admin/cache/warmup", adminAPI, route(g, 30*time.Second, 0, g.clients.Admin.TriggerWarmup))
	return h
}

type patientAuthData struct {
	PatientID     string `json:"patient_id"`
	Username      string `json:"username"`
	IsInitialized bool   `json:"is_initialized"`
	PatientToken  string `json:"patient_token"`
}

type doctorAuthData struct {
	Doctor      *record.DoctorInfoDTO `json:"doctor"`
	DoctorToken string                `json:"doctor_token"`
}

func (g *Gateway) finishPatientAuth(c *app.RequestContext, res *record.AuthPatientResp, err error) {
	if status := rpcStatus(res, err); status.Code != 0 {
		reply(c, status, nil)
		return
	}
	token, err := g.sign(patient, res.PatientId)
	if err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	reply(c, errno.OK, patientAuthData{
		PatientID:     res.PatientId,
		Username:      res.Username,
		IsInitialized: res.IsInitialized,
		PatientToken:  token,
	})
}

func (g *Gateway) authPatientRegister(ctx context.Context, c *app.RequestContext) {
	req := new(record.RegisterPatientReq)
	if err := g.bind(c, req); err.Code != 0 {
		reply(c, err, nil)
		return
	}
	res, err := invoke(ctx, time.Second, 0, g.clients.Record.RegisterPatient, req)
	g.finishPatientAuth(c, res, err)
}

func (g *Gateway) authPatientLogin(ctx context.Context, c *app.RequestContext) {
	req := new(record.AuthPatientReq)
	if err := g.bind(c, req); err.Code != 0 {
		reply(c, err, nil)
		return
	}
	res, err := invoke(ctx, time.Second, 0, g.clients.Record.AuthPatient, req)
	g.finishPatientAuth(c, res, err)
}

func (g *Gateway) authDoctorLogin(ctx context.Context, c *app.RequestContext) {
	req := new(record.AuthDoctorReq)
	if err := g.bind(c, req); err.Code != 0 {
		reply(c, err, nil)
		return
	}
	res, err := invoke(ctx, time.Second, 0, g.clients.Record.AuthDoctor, req)
	if status := rpcStatus(res, err); status.Code != 0 {
		reply(c, status, nil)
		return
	}
	var id string
	if res.Doctor != nil {
		id = res.Doctor.DoctorId
	}
	token, err := g.sign(doctor, id)
	if err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	reply(c, errno.OK, doctorAuthData{Doctor: res.Doctor, DoctorToken: token})
}

// The record service exposes ListDoctors but no dedicated profile lookup.
func (g *Gateway) me(ctx context.Context, c *app.RequestContext) {
	list, err := invoke(ctx, 500*time.Millisecond, 1, g.clients.Record.ListDoctors, &record.ListDoctorsReq{})
	if status := rpcStatus(list, err); status.Code != 0 {
		reply(c, status, nil)
		return
	}
	for _, d := range list.Doctors {
		if d != nil && d.DoctorId == c.GetString("sub") {
			reply(c, errno.OK, map[string]*record.DoctorInfoDTO{"doctor": d})
			return
		}
	}
	reply(c, errno.ErrNotFound, nil)
}

// Medical history and images use the same active-care relationship.
func (g *Gateway) doctorAccess(ctx context.Context, doctorID, patientID string) errno.Errno {
	list, err := invoke(ctx, 500*time.Millisecond, 1, g.clients.Consult.ListDoctorSessions, &consult.ListDoctorSessionsReq{DoctorId: doctorID})
	if status := rpcStatus(list, err); status.Code != 0 {
		return status
	}
	for _, session := range list.Sessions {
		if session != nil && session.PatientId == patientID {
			return errno.OK
		}
	}
	return errno.ErrUnauthorized
}

func (g *Gateway) history(ctx context.Context, c *app.RequestContext) {
	patientID := c.Param("pid")
	if status := g.doctorAccess(ctx, c.GetString("sub"), patientID); status.Code != 0 {
		reply(c, status, nil)
		return
	}
	res, err := invoke(ctx, 500*time.Millisecond, 1, g.clients.Record.GetSessionDetail, &record.GetSessionDetailReq{PatientId: patientID, SessionId: c.Param("id"), ByDoctor: true})
	g.respond(c, res, err)
}
