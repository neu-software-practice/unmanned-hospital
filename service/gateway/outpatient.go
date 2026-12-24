package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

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

type visitDetail struct {
	EncounterID  string              `json:"encounter_id"`
	DoctorID     string              `json:"doctor_id"`
	PatientID    string              `json:"patient_id"`
	Status       string              `json:"status"`
	Prescription *signedPrescription `json:"prescription"`
}

func (g *Gateway) doctorEncounter(ctx context.Context, c *app.RequestContext) (visitDetail, errno.Errno) {
	var visit visitDetail
	id := c.Param("id")
	if !encounterID.MatchString(id) {
		return visit, errno.ErrInvalidParam
	}
	doctor := c.GetString("sub")
	target := g.triage.base.ResolveReference(&url.URL{Path: "/v1/ai-triage/doctor/encounters/" + id})
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return visit, errno.ErrInternal
	}
	req.Header.Set("X-Doctor-ID", doctor)
	data, status := g.triage.call(req, c.GetString("request_id"))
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
	var fields map[string]json.RawMessage
	status := bindJSON(c, &fields, "version")
	if status.Code == 0 && fields["prescription"] != nil {
		status = errno.ErrInvalidParam
	}
	if status.Code == 0 && fields["rx_items"] != nil {
		status = g.preparePrescription(ctx, c, fields)
	}
	if status.Code != 0 {
		c.Abort()
		reply(c, status, nil)
		return
	}
	c.Next(ctx)
}

func (g *Gateway) preparePrescription(ctx context.Context, c *app.RequestContext, fields map[string]json.RawMessage) errno.Errno {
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
	var rx *signedPrescription
	switch visit.Status {
	case "IN_PROGRESS":
		rx, status = g.pricePrescription(ctx, visit.PatientID, requested)
		if status.Code != 0 {
			return status
		}
		rx.ID = idgen.NewPrescriptionID()
	case "COMPLETED":
		// The first response may have been lost after the stock changed. Java
		// independently checks version and the entire note before replaying it.
		rx = visit.Prescription
		if rx == nil || !sameRequest(requested, rx.Items) {
			return errno.ErrSessionBusy.WithMsg("病历已签署，请刷新")
		}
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
