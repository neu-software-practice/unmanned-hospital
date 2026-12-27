package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

// Patient billing proxies keep the full billing order response so callers can
// see order_type, exam_id and exam_name, and actively wake the matching exam
// task after payment or cancellation. The background worker remains the fallback.
func (g *Gateway) payBillingOrder(ctx context.Context, c *app.RequestContext) {
	req := new(billing.PayOrderReq)
	if err := bindJSON(c, req); err.Code != 0 {
		reply(c, err, nil)
		return
	}
	req.PatientId, req.OrderNo = c.GetString("sub"), c.Param("no")
	res, err := invoke(ctx, 8*time.Second, 0, g.clients.BillingPay.PayOrder, req)
	g.respondOrder(c, res, err)
	if res != nil && examOrderID.MatchString(res.ExamId) {
		body := map[string]string{"exam_id": res.ExamId, "patient_id": req.PatientId}
		g.enqueueAsync("exam_sync", func(bg context.Context) {
			g.triggerExamSync(bg, body)
		})
	}
}

func (g *Gateway) cancelBillingOrder(ctx context.Context, c *app.RequestContext) {
	req := &billing.CancelOrderReq{PatientId: c.GetString("sub"), OrderNo: c.Param("no")}
	res, err := invoke(ctx, 2*time.Second, 0, g.clients.Billing.CancelOrder, req)
	g.respondOrder(c, res, err)
	if res != nil && examOrderID.MatchString(res.ExamId) {
		body := map[string]string{"exam_id": res.ExamId, "patient_id": req.PatientId}
		g.enqueueAsync("exam_sync", func(bg context.Context) {
			g.triggerExamSync(bg, body)
		})
	}
}

func (g *Gateway) refundBillingOrder(ctx context.Context, c *app.RequestContext) {
	req := new(billing.RefundOrderReq)
	if err := bindOptionalJSON(c, req); err.Code != 0 {
		reply(c, err, nil)
		return
	}
	if utf8.RuneCountInString(req.Reason) > 255 {
		reply(c, errno.ErrInvalidParam.WithMsg("退款原因不能超过 255 字"), nil)
		return
	}
	// Authorization is never accepted from the caller, regardless of JSON spelling.
	req.ExamRefundAuthorized = false
	req.InpatientRefundAuthorized = false
	req.PatientId, req.OrderNo = c.GetString("sub"), c.Param("no")

	order, err := invoke(ctx, 2*time.Second, 0, g.clients.Billing.GetOrder, &billing.GetOrderReq{
		PatientId: req.PatientId, OrderNo: req.OrderNo,
	})
	if status := rpcStatus(order, err); status.Code != 0 {
		reply(c, status, nil)
		return
	}
	if order == nil || order.OrderNo != req.OrderNo {
		reply(c, errno.ErrInternal, nil)
		return
	}

	examID := order.ExamId
	isExam := order.OrderType == examOrderType || examID != ""
	if isExam {
		if !examOrderID.MatchString(examID) || g.triage == nil {
			reply(c, errno.ErrInternal, nil)
			return
		}
		body, err := json.Marshal(map[string]string{
			"exam_id": examID, "patient_id": req.PatientId, "order_no": req.OrderNo,
		})
		if err != nil {
			reply(c, errno.ErrInternal, nil)
			return
		}
		// Only an accepted Java refund reservation may authorize billing to refund
		// an examination order. Repeating it is idempotent.
		if _, status := g.triage.settlementPost(ctx, "exams/refund", body); status.Code != 0 {
			reply(c, status, nil)
			return
		}
		req.ExamRefundAuthorized = true
	}

	res, err := invoke(ctx, 8*time.Second, 0, g.clients.BillingPay.RefundOrder, req)
	g.respondOrder(c, res, err)
	if isExam {
		body := map[string]string{"exam_id": examID, "patient_id": req.PatientId}
		g.enqueueAsync("exam_sync", func(bg context.Context) {
			g.triggerExamSync(bg, body)
		})
	}
}

func (g *Gateway) respondOrder(c *app.RequestContext, res *billing.OrderResp, err error) {
	if res == nil {
		if err != nil {
			reply(c, rpcStatus(&billing.OrderResp{}, err), nil)
		} else {
			reply(c, errno.ErrInternal, nil)
		}
		return
	}
	g.respond(c, res, err, err == nil && res.GetBase() != nil && keepOrderOnError(res))
}

// payExamOrder preserves the legacy patient URL while routing payment through
// the real billing service. It returns the Java examination order on success
// and leaves historical SIM_ payments untouched.
func (g *Gateway) payExamOrder(ctx context.Context, c *app.RequestContext) {
	examID := c.Param("id")
	if !examOrderID.MatchString(examID) {
		reply(c, errno.ErrInvalidParam, nil)
		return
	}
	patient := c.GetString("sub")
	var pay struct {
		Channel    string `json:"channel"`
		UseBalance bool   `json:"use_balance"`
	}
	if err := bindOptionalJSON(c, &pay); err.Code != 0 {
		reply(c, err, nil)
		return
	}
	if pay.Channel == "" {
		pay.Channel = "mockpay"
	}
	if pay.Channel != "mockpay" && pay.Channel != "wxpay" && pay.Channel != "alipay" {
		reply(c, errno.ErrInvalidParam, nil)
		return
	}

	task, status := g.claimExam(ctx, map[string]string{"exam_id": examID, "patient_id": patient})
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	if task == nil {
		g.replyLegacyExamOrder(ctx, c, examID, patient)
		return
	}
	if !validExamTask(task) {
		reply(c, errno.ErrInternal, nil)
		return
	}
	if task.Action != examActionSync {
		// REFUND and CANCEL are durable intents already owned by this lease. Finish
		// or release it before returning, and never route these tasks through the
		// payment path again.
		_ = g.ackExam(ctx, g.runExamTask(ctx, task))
		reply(c, errno.ErrSessionBusy.WithMsg("检查订单正在撤销或退款，请稍后刷新"), nil)
		return
	}
	if strings.HasPrefix(task.OrderNo, "SIM_") {
		_ = g.ackExam(ctx, examRetryAck(task))
		g.replyLegacyExamOrder(ctx, c, examID, patient)
		return
	}

	order, status := g.ensureExamOrder(ctx, task)
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	switch order.Status {
	case "UNPAID", "FAILED":
		paid, err := invoke(ctx, 8*time.Second, 0, g.clients.BillingPay.PayOrder, &billing.PayOrderReq{
			OrderNo: order.OrderNo, PatientId: patient, Channel: pay.Channel, UseBalance: pay.UseBalance,
		})
		payStatus := rpcStatus(paid, err)
		if paid != nil && paid.Status != "" {
			order = paid
			_ = g.ackExam(ctx, examAckForOrder(task, order))
		} else {
			_ = g.ackExam(ctx, examRetryAck(task))
		}
		if payStatus.Code != 0 {
			reply(c, payStatus, nil)
			return
		}
	case "PAYING":
		if recovered := g.recoverExamPayment(ctx, task); recovered != nil {
			order = recovered
		}
		_ = g.ackExam(ctx, examAckForOrder(task, order))
		if order.Status != "PAID" {
			reply(c, errno.ErrSessionBusy.WithMsg("支付处理中，请稍后刷新"), nil)
			return
		}
	default:
		_ = g.ackExam(ctx, examAckForOrder(task, order))
	}
	if order.Status != "PAID" && order.Status != "PICKED_UP" {
		reply(c, errno.ErrSessionBusy.WithMsg("检查订单当前状态不可支付"), nil)
		return
	}
	g.replyLegacyExamOrder(ctx, c, examID, patient)
}

func (g *Gateway) ensureExamOrder(ctx context.Context, task *examTask) (*billing.OrderResp, errno.Errno) {
	var (
		order  *billing.OrderResp
		status errno.Errno
	)
	if task.OrderNo == "" {
		order, status = g.createExamOrder(ctx, task)
	} else {
		order, status = g.loadExamOrder(ctx, task)
	}
	if status.Code != 0 || order == nil || order.Status == "" {
		if status.Code == 0 {
			status = errno.ErrInternal
		}
		return nil, status
	}
	if !examOrderMatches(order, task) {
		return nil, errno.ErrInternal.WithMsg("检查订单与申请不一致")
	}
	return order, errno.OK
}

// replyLegacyExamOrder returns the Java examination order as-is. Historical
// SIM_ orders that are already paid are returned without any new charge.
func (g *Gateway) replyLegacyExamOrder(ctx context.Context, c *app.RequestContext, examID, patient string) {
	data, status := g.examOrderDetail(ctx, examID, patient, c.GetString("request_id"))
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	view := parseExamOrder(data)
	if view.billingStatus == "PAID" || view.billingStatus == "PICKED_UP" || isLegacySimPaid(view.receiptNo, view.status) {
		reply(c, errno.OK, data)
		return
	}
	reply(c, errno.ErrSessionBusy.WithMsg("检查订单尚未支付或已失效，请稍后重试"), nil)
}

func (g *Gateway) examOrderDetail(ctx context.Context, examID, patient, requestID string) (json.RawMessage, errno.Errno) {
	if g.triage == nil {
		return nil, errno.ErrInternal
	}
	callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := g.triage.newUpstreamRequest(callCtx, http.MethodGet, "/v1/ai-triage/exam-orders/"+examID, "", nil)
	if err != nil {
		return nil, errno.ErrInternal
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Patient-ID", patient)
	return g.triage.call(req, requestID)
}

type examOrderView struct {
	billingStatus string
	receiptNo     string
	status        string
	patientID     string
}

func parseExamOrder(data json.RawMessage) examOrderView {
	var view struct {
		BillingStatus *string `json:"billing_status"`
		ReceiptNo     *string `json:"receipt_no"`
		Status        *string `json:"status"`
		PatientID     *string `json:"patient_id"`
	}
	if json.Unmarshal(data, &view) != nil {
		return examOrderView{}
	}
	var parsed examOrderView
	if view.BillingStatus != nil {
		parsed.billingStatus = *view.BillingStatus
	}
	if view.ReceiptNo != nil {
		parsed.receiptNo = *view.ReceiptNo
	}
	if view.Status != nil {
		parsed.status = *view.Status
	}
	if view.PatientID != nil {
		parsed.patientID = *view.PatientID
	}
	return parsed
}

// Doctor cancellation keeps the Java state machine authoritative. After Java
// records the intent, wake the matching task so billing is cancelled promptly.
func (g *Gateway) cancelExamOrder(ctx context.Context, c *app.RequestContext) {
	examID := c.Param("id")
	if !examOrderID.MatchString(examID) || g.triage == nil {
		reply(c, errno.ErrInvalidParam, nil)
		return
	}
	doctor := c.GetString("sub")
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := g.triage.newUpstreamRequest(callCtx, http.MethodPost, "/v1/ai-triage/doctor/exam-orders/"+examID+"/cancel", "", bytes.NewReader(c.Request.Body()))
	if err != nil {
		reply(c, errno.ErrInternal, nil)
		return
	}
	req.Header.Set("Accept", "application/json")
	if len(c.Request.Body()) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Doctor-ID", doctor)
	result, status := g.triage.call(req, c.GetString("request_id"))
	if status.Code != 0 {
		reply(c, status, result)
		return
	}
	view := parseExamOrder(result)
	switch view.status {
	case "CANCELLED":
		reply(c, errno.OK, result)
		return
	case "PAID":
		reply(c, errno.ErrSessionBusy.WithMsg("检查已缴费，无法撤销"), nil)
		return
	case "UNPAID":
		// Java persists a durable cancellation intent and returns the still-UNPAID
		// clinical row. Drain the matching task, then only report success after the
		// Java state machine has actually reached CANCELLED.
		g.triggerExamSync(ctx, map[string]string{"exam_id": examID, "doctor_id": doctor})
		if !patientRecordID.MatchString(view.patientID) {
			reply(c, errno.ErrSessionBusy.WithMsg("检查撤销尚未完成，请稍后刷新"), nil)
			return
		}
		data, detailStatus := g.examOrderDetail(ctx, examID, view.patientID, c.GetString("request_id"))
		if detailStatus.Code != 0 {
			reply(c, detailStatus, nil)
			return
		}
		if parseExamOrder(data).status == "CANCELLED" {
			reply(c, errno.OK, data)
			return
		}
		reply(c, errno.ErrSessionBusy.WithMsg("检查撤销尚未完成，请稍后刷新"), nil)
		return
	default:
		reply(c, errno.ErrSessionBusy.WithMsg("检查订单当前状态无法撤销"), nil)
		return
	}
}

func isLegacySimPaid(receiptNo, status string) bool {
	if !strings.HasPrefix(receiptNo, "SIM_") {
		return false
	}
	switch status {
	case "PAID", "ACCEPTED", "PERFORMED", "PUBLISHED", "REVIEWED":
		return true
	default:
		return false
	}
}
