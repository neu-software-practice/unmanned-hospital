package gateway

import (
	"context"
	"encoding/json"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

var examOrderID = regexp.MustCompile(`^EXAM_[A-Za-z0-9_-]{1,59}$`)

const (
	examActionSync   = "SYNC"
	examActionRefund = "REFUND"
	examActionCancel = "CANCEL"
	examStatusRetry  = "RETRY"
	examOrderType    = "EXAMINATION"
)

type examTask struct {
	ExamID          string `json:"exam_id"`
	PatientID       string `json:"patient_id"`
	EncounterID     string `json:"encounter_id"`
	LeaseID         string `json:"lease_id"`
	OrderNo         string `json:"order_no"`
	Name            string `json:"name"`
	PriceCents      int64  `json:"price_cents"`
	Action          string `json:"action"`
	AutoPayEligible bool   `json:"auto_pay_eligible"`
}

type examAck struct {
	ExamID   string `json:"exam_id"`
	LeaseID  string `json:"lease_id"`
	OrderNo  string `json:"order_no"`
	Status   string `json:"status"`
	PaidAtMs int64  `json:"paid_at_ms"`
}

// RunExamSettlements drains examination payment tasks. It runs independently
// from the prescription outbox worker and finishes each local transaction
// before contacting billing.
func (g *Gateway) RunExamSettlements(ctx context.Context) {
	if g.triage == nil {
		return
	}
	for ctx.Err() == nil {
		claimed, status := g.deliverExam(ctx)
		if status.Code != 0 && ctx.Err() == nil {
			slog.Warn("outpatient exam settlement unavailable", "code", status.Code)
		}
		if !claimed || status.Code != 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
		}
	}
}

func (g *Gateway) deliverExam(ctx context.Context) (bool, errno.Errno) {
	task, status := g.claimExam(ctx, nil)
	if status.Code != 0 {
		return false, status
	}
	if task == nil {
		return false, errno.OK
	}
	if !validExamTask(task) {
		return true, errno.ErrInternal
	}
	ack := g.runExamTask(ctx, task)
	return true, g.ackExam(ctx, ack)
}

func validExamTask(task *examTask) bool {
	if task == nil || !examOrderID.MatchString(task.ExamID) || !encounterID.MatchString(task.EncounterID) ||
		!patientRecordID.MatchString(task.PatientID) || task.LeaseID == "" || strings.TrimSpace(task.LeaseID) != task.LeaseID ||
		len(task.LeaseID) > 128 || task.Name == "" || strings.TrimSpace(task.Name) != task.Name ||
		utf8.RuneCountInString(task.Name) > 255 || task.PriceCents <= 0 || !validExamOrderNo(task.OrderNo) {
		return false
	}
	switch task.Action {
	case examActionSync, examActionRefund, examActionCancel:
		return true
	default:
		return false
	}
}

func validExamOrderNo(orderNo string) bool {
	return orderNo == "" || len(orderNo) <= 64 && strings.TrimSpace(orderNo) == orderNo
}

func (g *Gateway) claimExam(ctx context.Context, body any) (*examTask, errno.Errno) {
	if g.triage == nil {
		return nil, errno.ErrInternal
	}
	if body == nil {
		body = struct{}{}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, errno.ErrInternal
	}
	data, status := g.triage.settlementPost(ctx, "exams/claim", raw)
	if status.Code != 0 {
		return nil, status
	}
	var claim struct {
		Task *examTask `json:"task"`
	}
	if json.Unmarshal(data, &claim) != nil {
		return nil, errno.ErrInternal
	}
	return claim.Task, errno.OK
}

func (g *Gateway) ackExam(ctx context.Context, ack examAck) errno.Errno {
	if g.triage == nil {
		return errno.ErrInternal
	}
	body, err := json.Marshal(ack)
	if err != nil {
		return errno.ErrInternal
	}
	_, status := g.triage.settlementPost(ctx, "exams/ack", body)
	return status
}

// triggerExamSync asks Java for one specific task and drains it immediately.
// The background worker remains the fallback when this best-effort call fails.
func (g *Gateway) triggerExamSync(ctx context.Context, body map[string]string) {
	if g.triage == nil {
		return
	}
	syncCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	task, status := g.claimExam(syncCtx, body)
	if status.Code != 0 || task == nil || !validExamTask(task) {
		return
	}
	_ = g.ackExam(syncCtx, g.runExamTask(syncCtx, task))
}

func (g *Gateway) runExamTask(ctx context.Context, task *examTask) examAck {
	switch task.Action {
	case examActionSync:
		return g.runExamSync(ctx, task)
	case examActionRefund:
		return g.runExamRefund(ctx, task)
	case examActionCancel:
		return g.runExamCancel(ctx, task)
	default:
		return examRetryAck(task)
	}
}

func examRetryAck(task *examTask) examAck {
	return examAck{ExamID: task.ExamID, LeaseID: task.LeaseID, OrderNo: task.OrderNo, Status: examStatusRetry}
}

func examFailedAck(task *examTask) examAck {
	return examAck{ExamID: task.ExamID, LeaseID: task.LeaseID, Status: "FAILED"}
}

func (g *Gateway) runExamSync(ctx context.Context, task *examTask) examAck {
	// Legacy simulated payments are read-only and must never be charged again.
	if strings.HasPrefix(task.OrderNo, "SIM_") {
		return examAck{ExamID: task.ExamID, LeaseID: task.LeaseID, OrderNo: task.OrderNo, Status: "PAID"}
	}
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
		if status.Code == errno.ErrInvalidParam.Code && task.OrderNo == "" {
			return examFailedAck(task)
		}
		return examRetryAck(task)
	}
	if !examOrderMatches(order, task) {
		return examFailedAck(task)
	}
	if order.Status == "PAYING" {
		if recovered := g.recoverExamPayment(ctx, task); recovered != nil {
			order = recovered
		}
	}
	return examAckForOrder(task, order)
}

func (g *Gateway) createExamOrder(ctx context.Context, task *examTask) (*billing.OrderResp, errno.Errno) {
	req := &billing.CreateAndSettleOrderReq{
		PrescriptionId:    "",
		SessionId:         task.EncounterID,
		PatientId:         task.PatientID,
		Items:             []*pharmacy.DispenseItem{},
		TotalAmountCents:  task.PriceCents,
		ItemDetails:       nil,
		OrderType:         examOrderType,
		ExamId:            task.ExamID,
		ExamName:          task.Name,
		// Examination orders require an explicit patient confirmation. Keep the
		// order UNPAID here even when the upstream task marks it auto-pay eligible;
		// the patient-facing /exam-orders/:id/pay endpoint is the only payment path.
		DisableAutoDeduct: true,
	}
	order, err := invoke(ctx, 5*time.Second, 0, g.clients.BillingPay.CreateAndSettleOrder, req)
	status := rpcStatus(order, err)
	if status.Code != 0 && (order == nil || order.Status == "") {
		return order, status
	}
	return order, errno.OK
}

func (g *Gateway) loadExamOrder(ctx context.Context, task *examTask) (*billing.OrderResp, errno.Errno) {
	order, err := invoke(ctx, 2*time.Second, 0, g.clients.Billing.GetOrder, &billing.GetOrderReq{
		PatientId: task.PatientID, OrderNo: task.OrderNo,
	})
	status := rpcStatus(order, err)
	if status.Code != 0 && (order == nil || order.Status == "") {
		return order, status
	}
	return order, errno.OK
}

func examOrderMatches(order *billing.OrderResp, task *examTask) bool {
	return order != nil && order.OrderNo != "" && order.OrderType == examOrderType &&
		order.PrescriptionId == "" && order.SessionId == task.EncounterID &&
		order.ExamId == task.ExamID && order.ExamName == task.Name &&
		order.TotalAmountCents == task.PriceCents && len(order.Items) == 0 && order.PickupCode == ""
}

// recoverExamPayment asks billing to fence an expired PAYING lease. Billing
// rejects the request while another owner still holds the lease, in which case
// the freshly read PAYING state is reported back to Java for a later retry.
func (g *Gateway) recoverExamPayment(ctx context.Context, task *examTask) *billing.OrderResp {
	order, err := invoke(ctx, 8*time.Second, 0, g.clients.BillingPay.PayOrder, &billing.PayOrderReq{
		OrderNo: task.OrderNo, PatientId: task.PatientID, Channel: "mockpay",
	})
	if order != nil && order.Status != "" && examOrderMatches(order, task) {
		return order
	}
	if err == nil && order != nil && rpcStatus(order, err).Code == 0 {
		return nil
	}
	fresh, status := g.loadExamOrder(ctx, task)
	if status.Code == 0 && examOrderMatches(fresh, task) {
		return fresh
	}
	return nil
}

func (g *Gateway) runExamRefund(ctx context.Context, task *examTask) examAck {
	order, status := g.loadExamOrder(ctx, task)
	if status.Code != 0 || order == nil || order.Status == "" {
		return examRetryAck(task)
	}
	if !examOrderMatches(order, task) {
		return examFailedAck(task)
	}
	switch order.Status {
	case "REFUNDED", "CANCELLED", "UNPAID", "FAILED":
		return examAckForOrder(task, order)
	case "PAID", "REFUNDING":
		res, err := invoke(ctx, 8*time.Second, 0, g.clients.BillingPay.RefundOrder, &billing.RefundOrderReq{
			OrderNo: task.OrderNo, PatientId: task.PatientID, Reason: "检查预约退款", ExamRefundAuthorized: true,
		})
		if res != nil && res.Status != "" {
			return examAckForOrder(task, res)
		}
		if rpcStatus(res, err).Code == errno.ErrSessionBusy.Code && order.Status == "REFUNDING" {
			return examAckForOrder(task, order)
		}
		return examRetryAck(task)
	default:
		return examRetryAck(task)
	}
}

func (g *Gateway) runExamCancel(ctx context.Context, task *examTask) examAck {
	order, status := g.loadExamOrder(ctx, task)
	if status.Code != 0 || order == nil || order.Status == "" {
		return examRetryAck(task)
	}
	if !examOrderMatches(order, task) {
		return examFailedAck(task)
	}
	switch order.Status {
	case "CANCELLED", "PAID", "PAYING", "REFUNDING", "REFUNDED", "PICKED_UP", "DISPENSE_PENDING":
		return examAckForOrder(task, order)
	case "UNPAID", "FAILED":
		res, err := invoke(ctx, 2*time.Second, 0, g.clients.Billing.CancelOrder, &billing.CancelOrderReq{
			OrderNo: task.OrderNo, PatientId: task.PatientID,
		})
		if res != nil && res.Status != "" {
			return examAckForOrder(task, res)
		}
		if rpcStatus(res, err).Code != 0 {
			// A patient payment may have won the race; report its terminal state.
			if fresh, freshStatus := g.loadExamOrder(ctx, task); freshStatus.Code == 0 && examOrderMatches(fresh, task) {
				return examAckForOrder(task, fresh)
			}
		}
		return examRetryAck(task)
	default:
		return examRetryAck(task)
	}
}

func examAckForOrder(task *examTask, order *billing.OrderResp) examAck {
	ack := examAck{ExamID: task.ExamID, LeaseID: task.LeaseID, OrderNo: task.OrderNo, Status: examStatusRetry}
	if order == nil {
		return ack
	}
	if order.OrderNo != "" {
		ack.OrderNo = order.OrderNo
	}
	ack.PaidAtMs = order.PaidAtMs
	switch order.Status {
	case "UNPAID", "FAILED", "PAYING", "PAID", "REFUNDING", "REFUNDED", "CANCELLED":
		ack.Status = order.Status
	case "PICKED_UP", "DISPENSE_PENDING":
		ack.Status = "PAID"
	default:
		ack.Status = examStatusRetry
	}
	return ack
}
