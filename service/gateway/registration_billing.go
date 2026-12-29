package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

const registrationOrderType = "REGISTRATION"

type patientAppointment struct {
	AppointmentID        string `json:"appointment_id"`
	PatientID            string `json:"patient_id"`
	SlotID               string `json:"slot_id"`
	DoctorID             string `json:"doctor_id"`
	DoctorName           string `json:"doctor_name"`
	Department           string `json:"department"`
	Date                 string `json:"date"`
	TimeSlot             string `json:"time_slot"`
	Status               string `json:"status"`
	CheckedInAtMs        *int64 `json:"checked_in_at_ms"`
	EncounterID          string `json:"encounter_id"`
	RegistrationFeeCents *int64 `json:"registration_fee_cents"`
	PaymentStatus        string `json:"registration_payment_status,omitempty"`
}

func (g *Gateway) triagePatientCall(ctx context.Context, method, path string, body []byte, patientID, requestID string) (json.RawMessage, errno.Errno) {
	if g.triage == nil {
		return nil, errno.ErrInternal
	}
	callCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := g.triage.newUpstreamRequest(callCtx, method, path, "", bytes.NewReader(body))
	if err != nil {
		return nil, errno.ErrInternal
	}
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Patient-ID", patientID)
	return g.triage.call(req, requestID)
}

func decodePatientAppointment(raw json.RawMessage) (*patientAppointment, errno.Errno) {
	appointment := new(patientAppointment)
	if json.Unmarshal(raw, appointment) != nil || !appointmentID.MatchString(appointment.AppointmentID) ||
		appointment.PatientID == "" || appointment.RegistrationFeeCents == nil || *appointment.RegistrationFeeCents <= 0 {
		return nil, errno.ErrInternal.WithMsg("预约费用信息暂不可用")
	}
	return appointment, errno.OK
}

func (g *Gateway) createPatientAppointment(ctx context.Context, c *app.RequestContext) {
	var input struct {
		SlotID string `json:"slot_id"`
	}
	if err := bindJSON(c, &input, "slot_id"); err.Code != 0 || input.SlotID == "" {
		reply(c, errno.ErrInvalidParam, nil)
		return
	}
	patientID := c.GetString("sub")
	requestID := string(c.GetHeader("X-Request-ID"))
	body, _ := json.Marshal(input)
	raw, status := g.triagePatientCall(ctx, http.MethodPost, "/v1/ai-triage/appointments", body, patientID, requestID)
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	appointment, status := decodePatientAppointment(raw)
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	if appointment.Status != "BOOKED" {
		reply(c, errno.ErrSessionBusy.WithMsg("预约已取消，请重新选择号源"), nil)
		return
	}

	order, status := g.createRegistrationOrder(ctx, patientID, appointment)
	if status.Code != 0 || order == nil {
		g.cancelAppointmentWithoutRefund(ctx, patientID, appointment.AppointmentID)
		reply(c, status, nil)
		return
	}
	if order.Status != "PAID" {
		paid, payStatus := g.payRegistrationOrder(ctx, patientID, order)
		if payStatus.Code != 0 || paid == nil || paid.Status != "PAID" {
			if paid == nil || paid.Status == "UNPAID" || paid.Status == "FAILED" || paid.Status == "CANCELLED" {
				g.cancelRegistrationOrder(ctx, patientID, order.OrderNo)
				g.cancelAppointmentWithoutRefund(ctx, patientID, appointment.AppointmentID)
			}
			if payStatus.Code == 0 {
				payStatus = errno.ErrUpstreamTimeout.WithMsg("挂号缴费仍在处理中，请刷新挂号记录确认结果")
			}
			reply(c, payStatus, nil)
			return
		}
		order = paid
	}
	appointment.PaymentStatus = order.Status
	reply(c, errno.OK, appointment)
}

func (g *Gateway) createRegistrationOrder(ctx context.Context, patientID string, appointment *patientAppointment) (*billing.OrderResp, errno.Errno) {
	order, err := invoke(ctx, 5*time.Second, 0, g.clients.BillingPay.CreateAndSettleOrder,
		&billing.CreateAndSettleOrderReq{
			PatientId: patientID, SessionId: appointment.AppointmentID,
			Items: []*pharmacy.DispenseItem{}, TotalAmountCents: *appointment.RegistrationFeeCents,
			OrderType: registrationOrderType, DisableAutoDeduct: true,
		})
	status := rpcStatus(order, err)
	if status.Code != 0 || order == nil || order.OrderNo == "" || order.OrderType != registrationOrderType ||
		order.SessionId != appointment.AppointmentID || order.TotalAmountCents != *appointment.RegistrationFeeCents {
		if status.Code == 0 {
			status = errno.ErrInternal
		}
		return order, status
	}
	return order, errno.OK
}

func (g *Gateway) registrationOrder(ctx context.Context, patientID, orderNo string) (*billing.OrderResp, errno.Errno) {
	order, err := invoke(ctx, 2*time.Second, 0, g.clients.Billing.GetOrder,
		&billing.GetOrderReq{PatientId: patientID, OrderNo: orderNo})
	status := rpcStatus(order, err)
	if status.Code != 0 || order == nil || order.OrderType != registrationOrderType {
		return order, status
	}
	return order, errno.OK
}

func (g *Gateway) payRegistrationOrder(ctx context.Context, patientID string, order *billing.OrderResp) (*billing.OrderResp, errno.Errno) {
	if order.Status == "PAID" {
		return order, errno.OK
	}
	paid, err := invoke(ctx, 8*time.Second, 0, g.clients.BillingPay.PayOrder,
		&billing.PayOrderReq{PatientId: patientID, OrderNo: order.OrderNo, Channel: "mockpay", UseBalance: true})
	status := rpcStatus(paid, err)
	if paid != nil && paid.Status == "PAID" && paid.OrderType == registrationOrderType {
		return paid, errno.OK
	}
	if fresh, freshStatus := g.registrationOrder(ctx, patientID, order.OrderNo); freshStatus.Code == 0 && fresh != nil && fresh.Status == "PAID" {
		return fresh, errno.OK
	}
	if status.Code == 0 || status.Code == errno.ErrInternal.Code {
		return paid, errno.ErrUpstreamTimeout.WithMsg("挂号缴费结果暂未确认")
	}
	return paid, status
}

func (g *Gateway) cancelRegistrationOrder(ctx context.Context, patientID, orderNo string) {
	_, _ = invoke(ctx, 2*time.Second, 0, g.clients.Billing.CancelOrder,
		&billing.CancelOrderReq{PatientId: patientID, OrderNo: orderNo})
}

func (g *Gateway) cancelAppointmentWithoutRefund(ctx context.Context, patientID, appointmentID string) {
	path := "/v1/ai-triage/appointments/" + appointmentID + "/cancel"
	_, _ = g.triagePatientCall(context.WithoutCancel(ctx), http.MethodPost, path, nil, patientID, idgen.NewEventID())
}

func (g *Gateway) cancelPatientAppointment(ctx context.Context, c *app.RequestContext) {
	appointmentID := c.Param("id")
	if !appointmentIDPattern(appointmentID) {
		reply(c, errno.ErrInvalidParam, nil)
		return
	}
	patientID := c.GetString("sub")
	path := "/v1/ai-triage/appointments/" + appointmentID + "/cancel"
	raw, status := g.triagePatientCall(ctx, http.MethodPost, path, nil, patientID, idgen.NewEventID())
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}
	appointment, status := decodePatientAppointment(raw)
	if status.Code != 0 {
		reply(c, status, nil)
		return
	}

	orders, err := invoke(ctx, 2*time.Second, 0, g.clients.Billing.ListOrders,
		&billing.ListOrdersReq{PatientId: patientID, SessionId: appointmentID, Limit: 20})
	if status = rpcStatus(orders, err); status.Code != 0 {
		reply(c, status, nil)
		return
	}
	appointment.PaymentStatus = "NO_CHARGE"
	for _, summary := range orders.Orders {
		if summary == nil || summary.OrderType != registrationOrderType || summary.SessionId != appointmentID {
			continue
		}
		order, orderStatus := g.registrationOrder(ctx, patientID, summary.OrderNo)
		if orderStatus.Code != 0 || order == nil {
			reply(c, orderStatus, nil)
			return
		}
		switch order.Status {
		case "PAID", "REFUNDING":
			refunded, refundErr := invoke(ctx, 8*time.Second, 0, g.clients.BillingPay.RefundOrder,
				&billing.RefundOrderReq{PatientId: patientID, OrderNo: order.OrderNo, Reason: "取消门诊预约"})
			if refundErrStatus := rpcStatus(refunded, refundErr); refundErrStatus.Code != 0 {
				reply(c, refundErrStatus, nil)
				return
			}
			if refunded == nil || refunded.Status != "REFUNDED" {
				reply(c, errno.ErrSessionBusy.WithMsg("退款正在处理中，请稍后刷新钱包"), nil)
				return
			}
			appointment.PaymentStatus = refunded.Status
		case "UNPAID", "FAILED":
			cancelled, cancelErr := invoke(ctx, 2*time.Second, 0, g.clients.Billing.CancelOrder,
				&billing.CancelOrderReq{PatientId: patientID, OrderNo: order.OrderNo})
			if cancelStatus := rpcStatus(cancelled, cancelErr); cancelStatus.Code != 0 {
				reply(c, cancelStatus, nil)
				return
			}
			appointment.PaymentStatus = "CANCELLED"
		case "REFUNDED", "CANCELLED":
			appointment.PaymentStatus = order.Status
		case "PAYING":
			paid, payStatus := g.payRegistrationOrder(ctx, patientID, order)
			if payStatus.Code != 0 || paid == nil || paid.Status != "PAID" {
				reply(c, errno.ErrSessionBusy.WithMsg("支付正在处理中，请稍后重试取消预约"), nil)
				return
			}
			refunded, refundErr := invoke(ctx, 8*time.Second, 0, g.clients.BillingPay.RefundOrder,
				&billing.RefundOrderReq{PatientId: patientID, OrderNo: paid.OrderNo, Reason: "取消门诊预约"})
			if refundStatus := rpcStatus(refunded, refundErr); refundStatus.Code != 0 || refunded == nil || refunded.Status != "REFUNDED" {
				if refundStatus.Code == 0 {
					refundStatus = errno.ErrSessionBusy.WithMsg("退款正在处理中，请稍后刷新钱包")
				}
				reply(c, refundStatus, nil)
				return
			}
			appointment.PaymentStatus = refunded.Status
		default:
			reply(c, errno.ErrInternal.WithMsg("挂号订单状态无法确认"), nil)
			return
		}
		break
	}
	reply(c, errno.OK, appointment)
}

func appointmentIDPattern(value string) bool { return appointmentID.MatchString(value) }
