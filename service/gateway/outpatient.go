package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/neu-software-practice/unmanned-hospital/internal/prescription"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

type signedPrescription struct {
	ID    string               `json:"prescription_id"`
	Total int64                `json:"total_amount_cents"`
	Items []*billing.OrderItem `json:"items"`
}

// order and settlement fields are read-only. Keep them out of the internal signing payload.
type visitPrescription struct {
	signedPrescription
	Status  string `json:"status"`
	OrderNo string `json:"order_no"`
}

type withdrawnPrescription struct {
	Prescription visitPrescription `json:"prescription"`
	Reason       string            `json:"reason"`
}

type visitDetail struct {
	EncounterID  string                  `json:"encounter_id"`
	DoctorID     string                  `json:"doctor_id"`
	PatientID    string                  `json:"patient_id"`
	Status       string                  `json:"status"`
	Version      int64                   `json:"version"`
	Prescription *visitPrescription      `json:"prescription"`
	History      []withdrawnPrescription `json:"prescription_history"`
}

func (g *Gateway) doctorEncounter(ctx context.Context, c *app.RequestContext) (visitDetail, errno.Errno) {
	return g.doctorEncounterByID(
		ctx, c.GetString("sub"), c.Param("id"), c.GetString("request_id"),
	)
}

func (g *Gateway) doctorEncounterByID(
	ctx context.Context, doctor, id, requestID string,
) (visitDetail, errno.Errno) {
	var visit visitDetail
	if g.triage == nil || !encounterID.MatchString(id) || strings.TrimSpace(doctor) == "" {
		return visit, errno.ErrInvalidParam
	}
	target := g.triage.base.ResolveReference(&url.URL{Path: "/v1/ai-triage/doctor/encounters/" + id})
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return visit, errno.ErrInternal
	}
	req.Header.Set("X-Doctor-ID", doctor)
	data, status := g.triage.call(req, requestID)
	if status.Code != 0 {
		return visit, status
	}
	if json.Unmarshal(data, &visit) != nil || visit.EncounterID != id || visit.DoctorID != doctor || !patientRecordID.MatchString(visit.PatientID) {
		return visit, errno.ErrUnauthorized
	}
	return visit, errno.OK
}

// Only signed, server-priced items may reach the settlement outbox.
func (g *Gateway) signEncounter(ctx context.Context, c *app.RequestContext) {
	g.signOrReissue(ctx, c, false)
}

func (g *Gateway) reissuePrescription(ctx context.Context, c *app.RequestContext) {
	g.signOrReissue(ctx, c, true)
}

func (g *Gateway) signOrReissue(ctx context.Context, c *app.RequestContext, reissue bool) {
	var fields map[string]json.RawMessage
	status := bindJSON(c, &fields, "version")
	if fields["prescription"] != nil || reissue && (len(fields) != 2 || fields["rx_items"] == nil) {
		status = errno.ErrInvalidParam
	}
	if status.Code == 0 && fields["rx_items"] != nil {
		status = g.preparePrescription(ctx, c, fields, reissue)
	}
	if status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
		return
	}
	c.Next(ctx)
}

func (g *Gateway) preparePrescription(ctx context.Context, c *app.RequestContext, fields map[string]json.RawMessage, reissue bool) errno.Errno {
	var version int64
	if json.Unmarshal(fields["version"], &version) != nil || version < 0 {
		return errno.ErrInvalidParam
	}
	var rows []map[string]json.RawMessage
	if json.Unmarshal(fields["rx_items"], &rows) != nil || len(rows) == 0 || len(rows) > 20 {
		return errno.ErrInvalidParam
	}
	for _, row := range rows {
		if len(row) != 6 || row["drug_id"] == nil || row["boxes"] == nil || row["dosage"] == nil || row["frequency"] == nil || row["duration"] == nil || row["unit_price_cents"] == nil {
			return errno.ErrInvalidParam
		}
	}
	var requested []*billing.OrderItem
	if json.Unmarshal(fields["rx_items"], &requested) != nil {
		return errno.ErrInvalidParam
	}
	visit, status := g.doctorEncounter(ctx, c)
	if status.Code != 0 {
		return status
	}
	if reissue && (visit.Status != "COMPLETED" || len(visit.History) == 0) {
		return errno.ErrSessionBusy.WithMsg("撤销原处方后才能重新开方")
	}
	var rx *signedPrescription
	switch {
	case reissue && visit.Prescription == nil && visit.Version != version:
		return errno.ErrSessionBusy.WithMsg("病历已更新，请刷新后核对")
	case visit.Status == "IN_PROGRESS" || reissue && visit.Prescription == nil:
		rx, status = g.pricePrescription(ctx, visit.PatientID, requested)
		if status.Code != 0 {
			return status
		}
		rx.ID = idgen.NewPrescriptionID()
	case visit.Status == "COMPLETED":
		// The first response may have been lost after the stock changed. Java
		// independently checks version and the entire note before replaying it.
		if visit.Prescription == nil || visit.Version != version+1 ||
			!sameRequest(requested, visit.Prescription.Items) {
			return errno.ErrSessionBusy.WithMsg("病历已签署，请刷新")
		}
		rx = &visit.Prescription.signedPrescription
	default:
		return errno.ErrUnauthorized
	}
	body, err := json.Marshal(rx)
	if err != nil {
		return errno.ErrInternal
	}
	delete(fields, "rx_items")
	fields["prescription"] = body
	payload, err := json.Marshal(fields)
	if err != nil {
		return errno.ErrInternal
	}
	c.Request.SetBody(payload)
	return errno.OK
}

func sameRequest(requested, signed []*billing.OrderItem) bool {
	if len(requested) == 0 || len(requested) != len(signed) {
		return false
	}
	for i, a := range requested {
		b := signed[i]
		if a == nil || b == nil || a.DrugId != b.DrugId || a.UnitPriceCents != b.UnitPriceCents || a.Boxes != b.Boxes ||
			strings.TrimSpace(a.Dosage) != b.Dosage || strings.TrimSpace(a.Duration) != b.Duration || strings.TrimSpace(a.Frequency) != b.Frequency {
			return false
		}
	}
	return true
}

func (g *Gateway) pricePrescription(ctx context.Context, patient string, items []*billing.OrderItem) (*signedPrescription, errno.Errno) {
	names, err := prescription.Names(items)
	if err != nil {
		return nil, rxError(err)
	}
	profile, err := invoke(ctx, 500*time.Millisecond, 0, g.clients.Record.GetPatientProfile, &record.GetPatientProfileReq{PatientId: patient})
	if status := rpcStatus(profile, err); status.Code != 0 {
		return nil, status
	}
	if profile.Profile == nil || profile.Profile.PatientId != patient {
		return nil, errno.ErrInternal
	}
	drugs, err := invoke(ctx, 500*time.Millisecond, 0, g.clients.Pharmacy.QueryDrugSpecs, &pharmacy.QueryDrugSpecsReq{DrugNames: names})
	if status := rpcStatus(drugs, err); status.Code != 0 {
		return nil, status
	}
	verified, total, err := prescription.Validate(items, drugs.Drugs, profile.Profile.Allergies)
	if err != nil {
		return nil, rxError(err)
	}
	return &signedPrescription{Items: verified, Total: total}, errno.OK
}

func rxError(err error) errno.Errno {
	if e, ok := errors.AsType[errno.Errno](err); ok {
		return e
	}
	return errno.ErrInternal
}

// Never expose pickup credentials, wallet balances or transaction references to doctors.
type doctorBillingStatus struct {
	PrescriptionID string `json:"prescription_id"`
	OrderNo        string `json:"order_no"`
	OrderStatus    string `json:"order_status"`
	Total          int64  `json:"total_amount_cents"`
}

func (g *Gateway) doctorOrderStatus(ctx context.Context, c *app.RequestContext) {
	visit, status := g.doctorEncounter(ctx, c)
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	rx := visit.Prescription
	if visit.Status != "COMPLETED" || rx == nil {
		reply(c, errno.ErrNotFound.WithMsg("当前没有有效处方"), nil)
		return
	}
	orderStatus, status := g.prescriptionStatus(ctx, visit)
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	reply(c, errno.OK, doctorBillingStatus{rx.ID, rx.OrderNo, orderStatus, rx.Total})
}

// The patient and order are both resolved from the authenticated encounter.
func (g *Gateway) prescriptionStatus(ctx context.Context, visit visitDetail) (string, errno.Errno) {
	rx := visit.Prescription
	if rx.OrderNo == "" && (rx.Status == "FAILED" || rx.Status == "PENDING") {
		return rx.Status, errno.OK
	}
	if rx.Status != "ORDERED" || rx.OrderNo == "" {
		return "", errno.ErrInternal
	}
	order, err := invoke(ctx, 2*time.Second, 0, g.clients.Billing.GetOrder, &billing.GetOrderReq{PatientId: visit.PatientID, OrderNo: rx.OrderNo})
	return visit.checkOrder(order, err)
}

func (visit visitDetail) checkOrder(order *billing.OrderResp, err error) (string, errno.Errno) {
	if status := rpcStatus(order, err); status.Code != 0 {
		return "", status
	}
	rx := visit.Prescription
	if order.OrderNo != rx.OrderNo || order.SessionId != visit.EncounterID || order.PrescriptionId != rx.ID || order.TotalAmountCents != rx.Total || !equalLines(order.Items, rx.Items) {
		return "", errno.ErrInternal.WithMsg("订单与处方不一致，请联系医院核对")
	}
	return order.Status, errno.OK
}

type withdrawal struct {
	Version     int64  `json:"version"`
	ID          string `json:"prescription_id"`
	Reason      string `json:"reason"`
	OrderNo     string `json:"order_no"`
	OrderStatus string `json:"order_status"`
}

func (g *Gateway) withdrawPrescription(ctx context.Context, c *app.RequestContext) {
	var fields map[string]json.RawMessage
	var w withdrawal
	if bindJSON(c, &fields, "version", "prescription_id", "reason").Code != 0 || len(fields) != 3 ||
		bindJSON(c, &w).Code != 0 || w.ID == "" || w.Version < 0 || strings.TrimSpace(w.Reason) == "" || utf8.RuneCountInString(w.Reason) > 200 {
		c.Abort()
		reply(c, errno.ErrInvalidParam.WithMsg("请核对处方编号、版本和撤方原因（1 至 200 字）"), nil)
		return
	}
	w.Reason = strings.TrimSpace(w.Reason)
	visit, status := g.doctorEncounter(ctx, c)
	if status.Code == 0 {
		status = g.prepareWithdrawal(ctx, visit, &w)
	}
	if status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
		return
	}
	body, err := json.Marshal(w)
	if err != nil {
		c.Abort()
		reply(c, errno.ErrInternal, nil)
		return
	}
	c.Request.SetBody(body)
	c.Next(ctx)
}

// Close the exact order first. On a transport timeout retrying the request
// reads the current state, so a committed refund need not be sent twice.
func (g *Gateway) prepareWithdrawal(ctx context.Context, visit visitDetail, w *withdrawal) errno.Errno {
	rx := visit.Prescription
	if visit.Status != "COMPLETED" {
		return errno.ErrSessionBusy.WithMsg("尚未签署门诊病历")
	}
	if rx == nil && len(visit.History) > 0 && visit.Version == w.Version+1 &&
		visit.History[0].Prescription.ID == w.ID && visit.History[0].Reason == w.Reason {
		// The Java service verifies the committed withdrawal and returns its receipt.
		return errno.OK
	}
	if rx == nil || rx.ID != w.ID || visit.Version != w.Version {
		return errno.ErrSessionBusy.WithMsg("处方已更新，请刷新后核对")
	}
	orderStatus, status := g.prescriptionStatus(ctx, visit)
	if status.Code != 0 {
		return status
	}
	w.OrderNo = rx.OrderNo
	if orderStatus == "FAILED" && rx.OrderNo == "" {
		w.OrderStatus = "FAILED"
		return errno.OK
	}
	switch orderStatus {
	case "UNPAID", "FAILED":
		order, err := invoke(ctx, 2*time.Second, 0, g.clients.Billing.CancelOrder, &billing.CancelOrderReq{PatientId: visit.PatientID, OrderNo: rx.OrderNo})
		orderStatus, status = visit.checkOrder(order, err)
	case "PAID", "REFUNDING":
		order, err := invoke(ctx, 8*time.Second, 0, g.clients.BillingPay.RefundOrder, &billing.RefundOrderReq{PatientId: visit.PatientID, OrderNo: rx.OrderNo, Reason: w.Reason})
		orderStatus, status = visit.checkOrder(order, err)
	case "PICKED_UP":
		return errno.ErrInvalidParam.WithMsg("已取药，不能直接撤方，请联系药房")
	}
	if status.Code != 0 {
		return status
	}
	if orderStatus != "CANCELLED" && orderStatus != "REFUNDED" {
		return errno.ErrSessionBusy.WithMsg("订单仍在处理中，请稍后刷新再撤方")
	}
	w.OrderStatus = orderStatus
	return errno.OK
}
