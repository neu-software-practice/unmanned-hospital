package gateway

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	hertzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func keepOrderOnError(r *billing.OrderResp) bool      { return r.Status != "" }
func keepStepOnError(r *consult.ConsultStepResp) bool { return r.FsmState != "" }

func (g *Gateway) Public(addr string, extra ...hertzconfig.Option) *server.Hertz {
	h := g.engine(addr, extra...)
	jsonLimit := maxBody(jsonBodyLimit)
	patientRole := g.requireRoles(rolePatient)
	doctorRole := g.requireRoles(roleDoctor)
	g.registerInventory(h, doctorRole)
	g.registerOnlineAssist(h, doctorRole)
	g.registerDispenser(h)
	g.registerPharmacyDesk(h)
	staffRole := g.requireRoles(roleDoctor, roleStaff)
	limitConsult := limitModelCalls(g.slow)
	clients := g.clients
	const sec = time.Second
	const read = 500 * time.Millisecond
	const fast = 200 * time.Millisecond

	// Auth (public)
	h.POST("/v1/auth/patient/register", jsonLimit, g.requireLoginReady, g.authPatientRegister)
	h.POST("/v1/auth/patient/login", jsonLimit, g.requireLoginReady, g.authPatientLogin)
	h.POST("/v1/auth/doctor/login", jsonLimit, g.requireLoginReady, g.authDoctorLogin)

	// Media
	h.POST("/v1/media/images", maxBody(mediaBodyLimit), patientRole, g.upload)
	h.GET("/v1/media/images/:id", g.requireRoles(rolePatient, roleDoctor), g.image)

	// Patient records & directory
	h.GET("/v1/records/profile", patientRole, route(g, read, 1, func(c *app.RequestContext, q *record.GetPatientProfileReq) errno.Errno {
		q.PatientId = c.GetString("sub")
		return errno.OK
	}, clients.Record.GetPatientProfile))
	h.PUT("/v1/records/profile", jsonLimit, patientRole, route(g, sec, 1, func(c *app.RequestContext, q *record.UpsertPatientProfileReq) errno.Errno {
		if err := bindJSON(c, q); err.Code != 0 {
			return err
		}
		q.PatientId = c.GetString("sub")
		return errno.OK
	}, clients.Record.UpsertPatientProfile))
	h.GET("/v1/doctors", patientRole, route(g, read, 1, func(c *app.RequestContext, q *record.ListDoctorsReq) errno.Errno {
		if v := c.Query("online_only"); v != "" {
			online, err := strconv.ParseBool(v)
			if err != nil {
				return errno.ErrInvalidParam
			}
			q.OnlineOnly = online
		}
		return errno.OK
	}, clients.Record.ListDoctors))
	h.GET("/v1/records/me", patientRole, route(g, read, 1, func(c *app.RequestContext, q *record.ListPatientRecordsReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.PatientId, q.Limit, q.Offset = c.GetString("sub"), limit, offset
		return errno.OK
	}, clients.Record.ListPatientRecords))
	h.GET("/v1/consult/sessions/:id", patientRole, route(g, read, 1, func(c *app.RequestContext, q *record.GetSessionDetailReq) errno.Errno {
		q.PatientId, q.SessionId = c.GetString("sub"), c.Param("id")
		return errno.OK
	}, clients.Record.GetSessionDetail))

	// Patient consultations
	h.POST("/v1/consult/triage", jsonLimit, patientRole, limitConsult, route(g, contract.ConsultRPCDeadline, 0, func(c *app.RequestContext, q *consult.TriageRecommendReq) errno.Errno {
		if err := bindJSON(c, q); err.Code != 0 {
			return err
		}
		q.PatientId = c.GetString("sub")
		return g.verifyMedia(c, q.MediaIds)
	}, clients.ConsultSlow.TriageRecommend))
	h.POST("/v1/consult/sessions", jsonLimit, patientRole, limitConsult, g.withExamCatalog, routeWithPolicy(g, contract.ConsultRPCDeadline, 0, func(c *app.RequestContext, q *consult.StartSessionReq) errno.Errno {
		if err := bindJSON(c, q); err.Code != 0 {
			return err
		}
		q.PatientId = c.GetString("sub")
		if q.ConsultMode == "" {
			q.ConsultMode = "AI"
		}
		return g.verifyMedia(c, q.MediaIds)
	}, clients.ConsultSlow.StartSession, keepStepOnError))
	h.POST("/v1/consult/sessions/:id/chat", jsonLimit, patientRole, limitConsult, g.withExamCatalog, routeWithPolicy(g, contract.ConsultRPCDeadline, 0, func(c *app.RequestContext, q *consult.ChatReq) errno.Errno {
		if err := bindJSON(c, q); err.Code != 0 {
			return err
		}
		q.PatientId, q.SessionId = c.GetString("sub"), c.Param("id")
		return g.verifyMedia(c, q.MediaIds)
	}, clients.ConsultSlow.Chat, keepStepOnError))
	h.POST("/v1/consult/sessions/:id/exam-results", jsonLimit, patientRole, limitConsult, g.withExamCatalog, routeWithPolicy(g, contract.ConsultRPCDeadline, 0, func(c *app.RequestContext, q *consult.SubmitExamResultReq) errno.Errno {
		if err := bindJSON(c, q); err.Code != 0 {
			return err
		}
		q.PatientId, q.SessionId = c.GetString("sub"), c.Param("id")
		return g.verifyMedia(c, q.MediaIds)
	}, clients.ConsultSlow.SubmitExamResult_, keepStepOnError))
	h.GET("/v1/consult/sessions/:id/live", patientRole, routeWithPolicy(g, fast, 1, func(c *app.RequestContext, q *consult.GetLiveSessionReq) errno.Errno {
		q.PatientId, q.SessionId = c.GetString("sub"), c.Param("id")
		return errno.OK
	}, clients.Consult.GetLiveSession, keepStepOnError))
	if g.triage != nil {
		h.GET("/v1/consult/sessions/:id/exams", patientRole, g.consultExams)
		h.POST("/v1/consult/sessions/:id/exams", jsonLimit, patientRole, g.consultExams)
	}
	examJourneyEnabled := g.registerExamJourney(h)
	g.registerPatientTriage(h, examJourneyEnabled)
	g.registerScheduleAdmin(h)
	g.registerMedicalRecordAssistant(h, doctorRole, staffRole, patientRole)
	g.registerMedicalRecordAgentPublic(h, doctorRole, patientRole)
	g.registerInpatientOrganization(h, false, true, doctorRole, staffRole)
	g.registerInpatientClinical(h, doctorRole, staffRole, patientRole)

	// Patient billing & wallet
	h.GET("/v1/billing/account", patientRole, route(g, read, 1, func(c *app.RequestContext, q *billing.GetAccountReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("ledger_limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.PatientId, q.LedgerLimit = c.GetString("sub"), limit
		return errno.OK
	}, clients.Billing.GetAccount))
	h.PUT("/v1/billing/account/settings", jsonLimit, patientRole, route(g, 2*sec, 0, func(c *app.RequestContext, q *billing.UpdateAccountSettingsReq) errno.Errno {
		if err := bindJSON(c, q, "auto_deduct"); err.Code != 0 {
			return err
		}
		q.PatientId = c.GetString("sub")
		return errno.OK
	}, clients.Billing.UpdateAccountSettings))
	h.POST("/v1/billing/account/recharge", jsonLimit, patientRole, route(g, 8*sec, 0, func(c *app.RequestContext, q *billing.RechargeAccountReq) errno.Errno {
		if err := bindJSON(c, q, "amount_cents"); err.Code != 0 {
			return err
		}
		q.PatientId = c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
	}, clients.BillingPay.RechargeAccount))
	h.POST("/v1/billing/account/withdraw", jsonLimit, patientRole, route(g, 8*sec, 0, func(c *app.RequestContext, q *billing.WithdrawAccountReq) errno.Errno {
		if err := bindJSON(c, q, "amount_cents"); err.Code != 0 {
			return err
		}
		q.PatientId = c.GetString("sub")
		return fillRequestID(c, &q.RequestId)
	}, clients.BillingPay.WithdrawAccount))
	h.GET("/v1/billing/orders", patientRole, g.listOrders)
	h.GET("/v1/billing/orders/:no", patientRole, routeWithPolicy(g, read, 1, func(c *app.RequestContext, q *billing.GetOrderReq) errno.Errno {
		q.PatientId, q.OrderNo = c.GetString("sub"), c.Param("no")
		return errno.OK
	}, clients.Billing.GetOrder, keepOrderOnError))
	h.POST("/v1/billing/orders/:no/cancel", jsonLimit, patientRole, g.cancelBillingOrder)
	h.POST("/v1/billing/orders/:no/pay", jsonLimit, patientRole, g.payBillingOrder)
	h.POST("/v1/billing/orders/:no/refund", jsonLimit, patientRole, g.refundBillingOrder)
	h.POST("/v1/billing/orders/:no/pickup", jsonLimit, patientRole, routeWithPolicy(g, 2*sec, 0, func(c *app.RequestContext, q *billing.PickupOrderReq) errno.Errno {
		if err := bindJSON(c, q); err.Code != 0 {
			return err
		}
		q.PatientId, q.OrderNo = c.GetString("sub"), c.Param("no")
		return errno.OK
	}, clients.Billing.PickupOrder, keepOrderOnError))

	// Doctor workstation
	h.GET("/v1/doctor/me", doctorRole, g.me)
	h.PUT("/v1/doctor/me/status", jsonLimit, doctorRole, route(g, sec, 1, func(c *app.RequestContext, q *record.UpdateDoctorStatusReq) errno.Errno {
		if err := bindJSON(c, q, "online_status"); err.Code != 0 {
			return err
		}
		q.DoctorId = c.GetString("sub")
		return errno.OK
	}, clients.Record.UpdateDoctorStatus))
	h.GET("/v1/doctor/sessions", doctorRole, route(g, read, 1, func(c *app.RequestContext, q *consult.ListDoctorSessionsReq) errno.Errno {
		q.DoctorId = c.GetString("sub")
		return errno.OK
	}, clients.Consult.ListDoctorSessions))
	h.GET("/v1/doctor/sessions/:id", doctorRole, route(g, read, 1, func(c *app.RequestContext, q *consult.GetDoctorSessionViewReq) errno.Errno {
		q.DoctorId, q.SessionId = c.GetString("sub"), c.Param("id")
		return errno.OK
	}, clients.Consult.GetDoctorSessionView))
	h.GET("/v1/doctor/patients/:pid/sessions/:id", doctorRole, g.history)
	h.GET("/v1/doctor/drugs/specs", doctorRole, route(g, fast, 0, func(c *app.RequestContext, q *pharmacy.QueryDrugSpecsReq) errno.Errno {
		switch c.Query("match") {
		case "", "exact":
		case "fuzzy":
			enabled := true
			q.Fuzzy = &enabled
		default:
			return errno.ErrInvalidParam
		}
		q.DrugNames = strings.Split(c.Query("names"), ",")
		if len(q.DrugNames) > 20 {
			return errno.ErrInvalidParam
		}
		for i, n := range q.DrugNames {
			q.DrugNames[i] = strings.TrimSpace(n)
			if q.DrugNames[i] == "" {
				return errno.ErrInvalidParam
			}
		}
		return errno.OK
	}, clients.Pharmacy.QueryDrugSpecs))
	h.POST("/v1/doctor/sessions/:id/decide", jsonLimit, doctorRole, routeWithPolicy(g, 5*sec, 0, func(c *app.RequestContext, q *consult.DoctorDecideReq) errno.Errno {
		if err := bindJSON(c, q); err.Code != 0 {
			return err
		}
		q.DoctorId, q.SessionId = c.GetString("sub"), c.Param("id")
		return errno.OK
	}, clients.Consult.DoctorDecide, keepStepOnError))

	return h
}

func (g *Gateway) Admin(addr string, extra ...hertzconfig.Option) *server.Hertz {
	h := g.engine(addr, extra...)
	jsonLimit := maxBody(jsonBodyLimit)
	doctorRole := g.requireRoles(roleDoctor)
	staffRole := g.requireRoles(roleDoctor, roleStaff)
	g.registerInpatientOrganization(h, true, false, doctorRole, staffRole)
	g.registerMedicalRecordAgentAdmin(h)
	h.GET("/admin/drugs", g.requireAdmin, route(g, time.Second, 1, func(c *app.RequestContext, q *pharmacy.ListDrugsReq) errno.Errno {
		limit, err := parseQueryInt(c.Query("limit"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		offset, err := parseQueryInt(c.Query("offset"))
		if err != nil {
			return errno.ErrInvalidParam
		}
		q.Limit, q.Offset = limit, offset
		return errno.OK
	}, g.clients.PharmacyAdmin.ListDrugs))
	h.POST("/admin/drugs", jsonLimit, g.requireAdmin, route(g, 2*time.Second, 0, func(c *app.RequestContext, q *pharmacy.CreateDrugReq) errno.Errno {
		return bindJSON(c, q, "name", "spec", "unit_price_cents", "stock", "status")
	}, g.clients.PharmacyAdmin.CreateDrug))
	h.PUT("/admin/drugs/:drug_id", jsonLimit, g.requireAdmin, route(g, 2*time.Second, 0, func(c *app.RequestContext, q *pharmacy.UpdateDrugReq) errno.Errno {
		if err := bindJSON(c, q); err.Code != 0 {
			return err
		}
		id, err := strconv.ParseInt(c.Param("drug_id"), 10, 64)
		if err != nil || id <= 0 {
			return errno.ErrInvalidParam
		}
		q.DrugId = id
		return errno.OK
	}, g.clients.PharmacyAdmin.UpdateDrug))
	h.PUT("/admin/drugs/:drug_id/stock", jsonLimit, g.requireAdmin, route(g, 2*time.Second, 0, func(c *app.RequestContext, q *pharmacy.UpdateDrugStockReq) errno.Errno {
		if err := bindJSON(c, q, "stock", "status"); err.Code != 0 {
			return err
		}
		id, err := strconv.ParseInt(c.Param("drug_id"), 10, 64)
		if err != nil || id <= 0 {
			return errno.ErrInvalidParam
		}
		q.DrugId = id
		return errno.OK
	}, g.clients.PharmacyAdmin.UpdateDrugStock))
	h.POST("/admin/doctors", jsonLimit, g.requireAdmin, route(g, 2*time.Second, 0, func(c *app.RequestContext, q *record.CreateDoctorReq) errno.Errno {
		return bindJSON(c, q, "username", "password", "name", "department", "title")
	}, g.clients.Record.CreateDoctor))
	h.PUT("/admin/doctors/:doctor_id", jsonLimit, g.requireAdmin, route(g, 2*time.Second, 0, func(c *app.RequestContext, q *record.UpdateDoctorReq) errno.Errno {
		if err := bindJSON(c, q); err.Code != 0 {
			return err
		}
		q.DoctorId = c.Param("doctor_id")
		return errno.OK
	}, g.clients.Record.UpdateDoctor))
	h.POST("/admin/cache/warmup", jsonLimit, g.requireAdmin, route(g, 30*time.Second, 0, func(c *app.RequestContext, q *pharmacy.TriggerWarmupReq) errno.Errno {
		return bindOptionalJSON(c, q)
	}, g.clients.PharmacyAdmin.TriggerWarmup))
	return h
}

var orderRxID = regexp.MustCompile(`^RX_[A-Za-z0-9_-]{1,61}$`)
var orderSessionID = regexp.MustCompile(`^(SES|ENC)_[A-Za-z0-9_-]{1,60}$`)

func (g *Gateway) listOrders(ctx context.Context, c *app.RequestContext) {
	limit, limitErr := parseQueryInt(c.Query("limit"))
	offset, offsetErr := parseQueryInt(c.Query("offset"))
	session := c.Query("session_id")
	category := c.Query("category")
	validCategory := true
	switch category {
	case "", "unpaid", "paid", "pickup", "refunded":
	default:
		validCategory = false
	}
	if limitErr != nil || offsetErr != nil || limit > 100 || !validCategory || (c.Query("prescription_id") != "" && !orderRxID.MatchString(c.Query("prescription_id"))) || (session != "" && !orderSessionID.MatchString(session)) {
		reply(c, errno.ErrInvalidParam, nil)
		return
	}
	res, err := invoke(ctx, 500*time.Millisecond, 1, g.clients.Billing.ListOrders, &billing.ListOrdersReq{
		PatientId: c.GetString("sub"), Limit: limit, Offset: offset, SessionId: session, Status: c.Query("status"), PrescriptionId: c.Query("prescription_id"), Category: category,
	})
	if status := rpcStatus(res, err); status.Code != 0 {
		reply(c, status, nil)
		return
	}
	if res.Orders == nil {
		res.Orders = []*billing.OrderSummary{}
	}
	reply(c, errno.OK, map[string]any{"orders": res.Orders, "total": res.Total, "current_balance_cents": res.CurrentBalanceCents})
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
	token, err := g.sign(rolePatient, res.PatientId)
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
	if err := bindJSON(c, req); err.Code != 0 {
		reply(c, err, nil)
		return
	}
	res, err := invoke(ctx, time.Second, 0, g.clients.Record.RegisterPatient, req)
	g.finishPatientAuth(c, res, err)
}

func (g *Gateway) authPatientLogin(ctx context.Context, c *app.RequestContext) {
	req := new(record.AuthPatientReq)
	if err := bindJSON(c, req); err.Code != 0 {
		reply(c, err, nil)
		return
	}
	res, err := invoke(ctx, time.Second, 0, g.clients.Record.AuthPatient, req)
	g.finishPatientAuth(c, res, err)
}

func (g *Gateway) authDoctorLogin(ctx context.Context, c *app.RequestContext) {
	req := new(record.AuthDoctorReq)
	if err := bindJSON(c, req); err.Code != 0 {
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
	token, err := g.sign(roleDoctor, id)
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
	g.respond(c, res, err, false)
}
