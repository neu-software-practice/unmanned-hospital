package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type signingProfile struct {
	records
	allergies []string
	reads     int
	patientID string
}

func (r *signingProfile) GetPatientProfile(_ context.Context, q *record.GetPatientProfileReq, _ ...callopt.Option) (*record.GetPatientProfileResp, error) {
	r.reads++
	if q.PatientId != "P1" {
		return nil, errno.ErrUnauthorized
	}
	return &record.GetPatientProfileResp{Base: errno.OkBaseResp(), Profile: &record.PatientProfileDTO{
		PatientId: r.patientID, Allergies: r.allergies,
	}}, nil
}

type signingPharmacy struct {
	drugs
	stock int32
	reads int
}

func (p *signingPharmacy) QueryDrugSpecs(_ context.Context, q *pharmacy.QueryDrugSpecsReq, _ ...callopt.Option) (*pharmacy.QueryDrugSpecsResp, error) {
	p.reads++
	if len(q.DrugNames) != 1 || q.DrugNames[0] != "阿莫西林胶囊" {
		return nil, errno.ErrInvalidParam
	}
	return &pharmacy.QueryDrugSpecsResp{Base: errno.OkBaseResp(), Drugs: []*pharmacy.DrugSpecInfo{{
		DrugId: 1, Name: q.DrugNames[0], Spec: "药房规格", UnitPriceCents: 1800, Status: 1, Stock: p.stock,
	}}}, nil
}

func TestOutpatientSignPrescription(t *testing.T) {
	const path = doctorOutpatient + "/encounters/ENC_A"
	const note = `"version":1,"chief_complaint":"测试","diagnosis":"示例","treatment":"说明"`
	const item = `"drug_id":1,"boxes":2,"dosage":"用量","frequency":"频次","duration":"疗程","unit_price_cents":1800`
	const body = `{` + note + `,"rx_items":[{` + item + `}]}`
	const active = `{"code":0,"msg":"ok","data":{"encounter_id":"ENC_A","doctor_id":"DOC_A","patient_id":"P1","version":1,"status":"IN_PROGRESS"}}`
	const signed = `{"code":0,"msg":"ok","data":{"encounter_id":"ENC_A","doctor_id":"DOC_A","patient_id":"P1","status":"COMPLETED","version":2,"chief_complaint":"测试","diagnosis":"示例","treatment":"说明","prescription":{"prescription_id":"RX_ORIGINAL","total_amount_cents":3600,"status":"ORDERED","order_no":"ORD_1","items":[{` + item + `,"drug_name":"阿莫西林胶囊","spec":"药房规格"}]}}}`
	for _, tc := range []struct {
		name, request, detail string
		allergies             []string
		stock                 int32
		wantHTTP              int
		wantMessage           string
		skipChecks            bool
	}{
		{"validated prescription", body, active, nil, 2, 200, "", false},
		{"foreign encounter", body, strings.Replace(active, "ENC_A", "ENC_B", 1), nil, 2, 401, "", true},
		{"foreign doctor", body, strings.Replace(active, "DOC_A", "DOC_B", 1), nil, 2, 401, "", true},
		{"forged snapshot without rx_items", `{` + note + `,"prescription":{"prescription_id":"RX_FORGED"}}`, active, nil, 2, 400, "", true},
		{"forged snapshot alongside rx_items", strings.Replace(body, `"rx_items"`, `"prescription":{},"rx_items"`, 1), active, nil, 2, 400, "", true},
		{"empty prescription cannot silently sign a note", `{` + note + `,"rx_items":[]}`, active, nil, 2, 400, "", true},
		{"allergy", body, active, []string{"青霉素"}, 2, 400, "青霉素", false},
		{"insufficient stock", body, active, nil, 1, 409, "40902", false},
		{"price changed", strings.Replace(body, "1800", "1700", 1), active, nil, 2, 400, "价格", false},
		{"signed retry ignores changed stock and profile", body, signed, []string{"青霉素"}, 0, 200, "RX_ORIGINAL", true},
		{"signed retry with changed dosage", strings.Replace(body, "用量", "篡改", 1), signed, nil, 0, 409, "40901", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Doctor-ID") != "DOC_A" || r.Header.Get("X-Triage-Token") != "internal" ||
					r.Header.Get("Authorization") != "" || r.Header.Get("X-Patient-ID") != "" {
					t.Error("unexpected identity forwarded to triage")
				}
				if r.Method == http.MethodGet && r.RequestURI == path {
					_, _ = io.WriteString(w, tc.detail)
					return
				}
				writes.Add(1)
				if r.Method != http.MethodPost || r.RequestURI != path+"/sign" {
					t.Errorf("unexpected write: %s %s", r.Method, r.RequestURI)
				}
				var sign struct {
					Version   int             `json:"version"`
					Diagnosis string          `json:"diagnosis"`
					Raw       json.RawMessage `json:"rx_items"`
					Rx        struct {
						ID    string              `json:"prescription_id"`
						Total int64               `json:"total_amount_cents"`
						Items []billing.OrderItem `json:"items"`
					} `json:"prescription"`
				}
				if err := json.NewDecoder(r.Body).Decode(&sign); err != nil || sign.Version != 1 || sign.Diagnosis != "示例" ||
					sign.Raw != nil || !strings.HasPrefix(sign.Rx.ID, "RX_") || sign.Rx.Total != 3600 || len(sign.Rx.Items) != 1 ||
					sign.Rx.Items[0] != (billing.OrderItem{DrugId: 1, DrugName: "阿莫西林胶囊", Spec: "药房规格", Boxes: 2, UnitPriceCents: 1800, Dosage: "用量", Frequency: "频次", Duration: "疗程"}) {
					t.Errorf("signature lacks verified drug snapshot: %+v (%v)", sign, err)
				}
				_, _ = io.WriteString(w, signed)
			}))
			defer server.Close()
			g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: server.URL, TriageInternalToken: "internal"})
			profile := &signingProfile{allergies: tc.allergies, patientID: "P1"}
			pharm := &signingPharmacy{stock: tc.stock}
			g.clients.Record, g.clients.Pharmacy = profile, pharm
			doctor, _ := g.sign(roleDoctor, "DOC_A")
			resp := send(h, http.MethodPost, path+"/sign", doctor, tc.request)
			if resp.Code != tc.wantHTTP || !strings.Contains(resp.Body.String(), tc.wantMessage) {
				t.Errorf("got %d %s", resp.Code, resp.Body.String())
			}
			if tc.wantHTTP != http.StatusOK && writes.Load() != 0 {
				t.Errorf("rejected request made %d signature writes", writes.Load())
			}
			if !tc.skipChecks && tc.wantHTTP == http.StatusOK && (writes.Load() != 1 || profile.reads != 1 || pharm.reads != 1) {
				t.Errorf("signature writes=%d profile reads=%d pharmacy reads=%d", writes.Load(), profile.reads, pharm.reads)
			}
			if tc.skipChecks && (profile.reads != 0 || pharm.reads != 0) {
				t.Errorf("unexpected profile or stock lookup: %d and %d", profile.reads, pharm.reads)
			}
		})
	}
}

func TestOutpatientSignRejectsMismatchedPatientProfile(t *testing.T) {
	const path = doctorOutpatient + "/encounters/ENC_A"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != path {
			t.Error("a mismatched profile must not be signed")
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"encounter_id":"ENC_A","patient_id":"P1","doctor_id":"DOC_A","status":"IN_PROGRESS"}}`)
	}))
	defer server.Close()
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: server.URL, TriageInternalToken: "internal"})
	g.clients.Record = &signingProfile{patientID: "P2", allergies: []string{"青霉素"}}
	pharm := &signingPharmacy{stock: 2}
	g.clients.Pharmacy = pharm
	doctor, _ := g.sign(roleDoctor, "DOC_A")
	const body = `{"version":1,"chief_complaint":"测试","diagnosis":"示例","treatment":"说明","rx_items":[{"drug_id":1,"boxes":2,"dosage":"用量","frequency":"频次","duration":"疗程","unit_price_cents":1800}]}`
	r := send(h, http.MethodPost, path+"/sign", doctor, body)
	if r.Code != http.StatusInternalServerError || pharm.reads != 0 || strings.Contains(r.Body.String(), "青霉素") {
		t.Fatal(r.Code, r.Body.String(), pharm.reads)
	}
}
