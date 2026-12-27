package handler

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

func (h *Handler) publish(ctx context.Context, o *order) {
	// The online record consumer only understands online consult sessions.
	// Outpatient and inpatient domains read their master-ledger orders directly.
	if o.Source != online {
		return
	}
	trace, _ := metainfo.GetPersistentValue(ctx, "traceparent")
	evt := contract.ConsultEventEnvelope{EventID: idgen.NewEventID(), SessionID: o.SessionId, PatientID: o.patient, OccurredAtMs: o.updated, TraceID: trace}
	if o.Status == paid {
		evt.EventType = contract.EventSessionClosed
		evt.Payload, _ = json.Marshal(contract.SessionClosedPayload{FinalState: "S5_PAID_DISPENSED", PrescriptionID: o.PrescriptionId, OrderNo: o.OrderNo, PickupCode: o.PickupCode})
	} else {
		evt.EventType = contract.EventOrderStatusChanged
		evt.Payload, _ = json.Marshal(contract.OrderStatusChangedPayload{OrderNo: o.OrderNo, PrescriptionID: o.PrescriptionId, OrderStatus: o.Status, PickupCode: o.PickupCode})
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 500*time.Millisecond)
	defer cancel()
	if err := h.events.PublishConsultEvent(ctx, evt); err != nil {
		log.Printf("publish %s for %s failed: %v", evt.EventID, o.OrderNo, err)
	}
}
