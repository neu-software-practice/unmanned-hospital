package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

type settlementTask struct {
	signedPrescription
	EncounterID string `json:"encounter_id"`
	PatientID   string `json:"patient_id"`
	LeaseID     string `json:"lease_id"`
}

type receipt struct {
	ID      string `json:"prescription_id"`
	LeaseID string `json:"lease_id"`
	Status  string `json:"status"`
	OrderNo string `json:"order_no,omitempty"`
	Message string `json:"error_message,omitempty"`
}

// RunSettlements drains committed outpatient prescriptions. Each HTTP call
// finishes its local transaction before the next service is contacted.
func (g *Gateway) RunSettlements(ctx context.Context) {
	if g.triage == nil {
		return
	}
	for ctx.Err() == nil {
		claimed, status := g.deliverPrescription(ctx)
		if status.Code != 0 && ctx.Err() == nil {
			slog.Warn("outpatient settlement unavailable", "code", status.Code)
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

func (t *triageUpstream) settlementPost(ctx context.Context, path string, body []byte) (json.RawMessage, errno.Errno) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	target := t.base.ResolveReference(&url.URL{Path: "/internal/outpatient/" + path})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, errno.ErrInternal
	}
	req.Header.Set("Content-Type", "application/json")
	return t.call(req, idgen.NewEventID())
}

func (g *Gateway) deliverPrescription(ctx context.Context) (bool, errno.Errno) {
	data, status := g.triage.settlementPost(ctx, "claim", nil)
	if status.Code != 0 {
		return false, status
	}
	var claim struct {
		Task *settlementTask `json:"task"`
	}
	if json.Unmarshal(data, &claim) != nil {
		return false, errno.ErrInternal
	}
	task := claim.Task
	if task == nil {
		return false, errno.OK
	}
	if !encounterID.MatchString(task.EncounterID) || !patientRecordID.MatchString(task.PatientID) || task.ID == "" || task.LeaseID == "" {
		return true, errno.ErrInternal
	}
	ack := g.settle(ctx, task)
	ack.ID, ack.LeaseID = task.ID, task.LeaseID
	body, err := json.Marshal(ack)
	if err != nil {
		return true, errno.ErrInternal
	}
	_, status = g.triage.settlementPost(ctx, "ack", body)
	return true, status
}

func equalLines(a, b []*billing.OrderItem) bool {
	return slices.EqualFunc(a, b, func(x, y *billing.OrderItem) bool { return x != nil && y != nil && *x == *y })
}

// Both an order summary and a freshly created order must match the same signed snapshot.
type signedOrder interface {
	GetOrderNo() string
	GetPrescriptionId() string
	GetSessionId() string
	GetTotalAmountCents() int64
	GetItems() []*billing.OrderItem
}

func (task *settlementTask) reconcile(order signedOrder) receipt {
	if order.GetOrderNo() == "" || order.GetPrescriptionId() != task.ID || order.GetSessionId() != task.EncounterID ||
		order.GetTotalAmountCents() != task.Total || !equalLines(order.GetItems(), task.Items) {
		return receipt{Status: "FAILED", Message: "订单与签署处方不符，请联系医院核对"}
	}
	return receipt{Status: "ORDERED", OrderNo: order.GetOrderNo()}
}

func (g *Gateway) settle(ctx context.Context, task *settlementTask) receipt {
	retry := receipt{Status: "RETRY"}
	// After a lost acknowledgement the order may already have consumed the
	// last box, or even been refunded. Look it up before any stock checks.
	list, err := invoke(ctx, 2*time.Second, 0, g.clients.Billing.ListOrders, &billing.ListOrdersReq{
		PatientId: task.PatientID, SessionId: task.EncounterID, PrescriptionId: task.ID, Limit: 1,
	})
	if status := rpcStatus(list, err); status.Code != 0 {
		return retry
	}
	// Pre-upgrade billing ignores the prescription filter. Its empty result
	// must never authorize a charge, and unrelated rows must not fail this task.
	if !list.PrescriptionFilterApplied {
		return retry
	}
	if len(list.Orders) > 0 {
		if list.Orders[0] == nil {
			return retry
		}
		return task.reconcile(list.Orders[0])
	}
	if list.Total != 0 {
		return retry
	}
	rx, status := g.pricePrescription(ctx, task.PatientID, task.Items)
	if status.Code != 0 {
		switch status.Code {
		case errno.ErrInsufficientStock.Code:
			return receipt{Status: "FAILED", Message: "药品库存不足或已停售，请联系医生"}
		case errno.ErrInvalidParam.Code:
			return receipt{Status: "FAILED", Message: status.Msg}
		default:
			return retry
		}
	}
	if rx.Total != task.Total || !equalLines(rx.Items, task.Items) {
		return receipt{Status: "FAILED", Message: "药品规格或金额已变更，请联系医生"}
	}
	req := &billing.CreateAndSettleOrderReq{PrescriptionId: task.ID, SessionId: task.EncounterID,
		PatientId: task.PatientID, TotalAmountCents: task.Total, ItemDetails: task.Items}
	for _, line := range task.Items {
		req.Items = append(req.Items, &pharmacy.DispenseItem{DrugId: line.DrugId, Boxes: line.Boxes})
	}
	order, err := invoke(ctx, 5*time.Second, 0, g.clients.BillingPay.CreateAndSettleOrder, req)
	if err != nil || order == nil {
		return retry
	}
	if order.OrderNo != "" {
		return task.reconcile(order)
	}
	switch rpcStatus(order, nil).Code {
	case errno.ErrInvalidParam.Code, errno.ErrInsufficientStock.Code:
		return receipt{Status: "FAILED", Message: "药品订单未能创建，请联系医院核对"}
	default:
		return retry
	}
}
