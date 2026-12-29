package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
)

func newLabContractGateway(t *testing.T, upstreamURL string, calls *labMRA) *Gateway {
	t.Helper()
	return New(config.GatewayConfig{
		JWTSecret: "test", TriageHTTPURL: upstreamURL,
		TriageInternalToken: "triage-secret", LabToken: "lab-secret",
	}, Clients{
		Consult: consultations{t: t}, ConsultSlow: consultations{t: t},
		Billing: &bills{}, BillingPay: &bills{},
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{},
		MedicalRecordAssistant: calls,
	})
}

func TestLabStationCallPersistsCalledAtWithoutChangingInpatientStatus(t *testing.T) {
	var upstreamCalls int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls++
		http.Error(w, "call must stay on inpatient bridge", http.StatusBadGateway)
	}))
	defer upstream.Close()
	calls := &labMRA{records: []*mra.InpatientRecordDTO{{
		RecordId: "IREC_1", ResourceType: "CLINICAL_REQUEST",
		EncounterNo: "ENC_1", PatientId: "P1", Status: "REQUESTED",
		Version: 1, DataJson: `{"request_kind":"LAB","exam_item_id":"CBC","exam_name":"血常规"}`,
	}}}
	h := newLabContractGateway(t, upstream.URL, calls).Public(":8080")
	response := send(h, http.MethodPost,
		"/v1/ai-triage/lab/exam-orders/IREC_1/call", "lab-secret", "")
	if response.Code != http.StatusOK {
		t.Fatalf("call response=%s", response.Body.String())
	}
	if calls.transition == nil || calls.transition.Action != "CALL" ||
		calls.transition.DoctorId != "LAB_001" {
		t.Fatalf("call transition=%+v", calls.transition)
	}
	var transitionData map[string]any
	if err := json.Unmarshal([]byte(calls.transition.DataJson), &transitionData); err != nil {
		t.Fatalf("call data json=%q err=%v", calls.transition.DataJson, err)
	}
	calledAt, ok := transitionData["called_at_ms"].(float64)
	if !ok || calledAt <= 0 {
		t.Fatalf("call data missing called_at_ms: %s", calls.transition.DataJson)
	}
	var body struct {
		Data struct {
			Status     string  `json:"status"`
			CalledAtMs float64 `json:"called_at_ms"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Status != "PAID" || body.Data.CalledAtMs != calledAt {
		t.Fatalf("call response=%s", response.Body.String())
	}
	if upstreamCalls != 0 {
		t.Fatalf("call forwarded to outpatient upstream %d times", upstreamCalls)
	}
}

func TestLabStationFiltersInpatientReportsIntoHistoryWithResultFields(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"items":[],"total":0}}`))
	}))
	defer upstream.Close()
	calls := &labMRA{
		records: []*mra.InpatientRecordDTO{{
			RecordId: "IREC_1", ResourceType: "CLINICAL_REQUEST",
			EncounterNo: "ENC_1", PatientId: "P1", Status: "REPORTED",
			Version: 3, CreatedAtMs: 1000,
			DataJson: `{"request_kind":"LAB","exam_item_id":"CBC","exam_name":"血常规","called_at_ms":900,"performed_at_ms":950}`,
		}},
		results: []*mra.ClinicalResultDTO{{
			ResultId: "RESULT_1", RequestRecordId: "IREC_1",
			Summary: "结果正常", ContentJson: `{"report_text":"血红蛋白正常"}`,
			PublishedAtMs: 1234,
		}},
	}
	h := newLabContractGateway(t, upstream.URL, calls).Public(":8080")
	history := send(h, http.MethodGet,
		"/v1/ai-triage/lab/exam-orders?status=HISTORY&limit=20", "lab-secret", "")
	if history.Code != http.StatusOK {
		t.Fatalf("history response=%s", history.Body.String())
	}
	var body struct {
		Data struct {
			Items []map[string]any `json:"items"`
			Total int64            `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(history.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 1 || len(body.Data.Items) != 1 {
		t.Fatalf("history body=%s", history.Body.String())
	}
	item := body.Data.Items[0]
	if item["exam_id"] != "IREC_1" || item["status"] != "PUBLISHED" ||
		item["summary"] != "结果正常" || item["report_text"] != "血红蛋白正常" ||
		item["patient_id"] != "P1" || item["encounter_id"] != "ENC_1" ||
		item["name"] != "血常规" || item["source"] != "INPATIENT" {
		t.Fatalf("history item=%v", item)
	}
	if item["published_at_ms"] != float64(1234) ||
		item["called_at_ms"] != float64(900) || item["performed_at_ms"] != float64(950) {
		t.Fatalf("history timing fields=%v", item)
	}
	if calls.listClinical == nil || calls.listClinical.DoctorId != "LAB_001" ||
		calls.listClinical.EncounterNo != "ENC_1" {
		t.Fatalf("clinical results query=%+v", calls.listClinical)
	}
	paid := send(h, http.MethodGet,
		"/v1/ai-triage/lab/exam-orders?status=PAID", "lab-secret", "")
	if paid.Code != http.StatusOK || !strings.Contains(paid.Body.String(), `"total":0`) {
		t.Fatalf("published report leaked into paid queue: %s", paid.Body.String())
	}
}

func TestLabStationPaginatesMergedOutpatientAndInpatientQueues(t *testing.T) {
	outpatient := []string{
		`{"exam_id":"EXAM_1","patient_id":"P_OUT","status":"PAID"}`,
		`{"exam_id":"EXAM_2","patient_id":"P_OUT","status":"PAID"}`,
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		items := []string{}
		if offset >= 0 && offset < len(outpatient) {
			items = append(items, outpatient[offset])
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"items":[` + strings.Join(items, ",") + `],"total":2}}`))
	}))
	defer upstream.Close()
	calls := &labMRA{records: []*mra.InpatientRecordDTO{
		{
			RecordId: "IREC_A", ResourceType: "CLINICAL_REQUEST",
			EncounterNo: "ENC_1", PatientId: "P1", Status: "REQUESTED",
			Version: 1, DataJson: `{"request_kind":"LAB","exam_item_id":"CBC","exam_name":"血常规"}`,
		},
		{
			RecordId: "IREC_B", ResourceType: "CLINICAL_REQUEST",
			EncounterNo: "ENC_1", PatientId: "P2", Status: "REQUESTED",
			Version: 1, DataJson: `{"request_kind":"LAB","exam_item_id":"CRP","exam_name":"C反应蛋白"}`,
		},
	}}
	h := newLabContractGateway(t, upstream.URL, calls).Public(":8080")
	seen := map[string]bool{}
	for offset := 0; offset < 4; offset++ {
		response := send(h, http.MethodGet,
			fmt.Sprintf("/v1/ai-triage/lab/exam-orders?status=PAID&limit=1&offset=%d", offset), "lab-secret", "")
		if response.Code != http.StatusOK {
			t.Fatalf("offset=%d response=%s", offset, response.Body.String())
		}
		var body struct {
			Data struct {
				Items []map[string]any `json:"items"`
				Total int64            `json:"total"`
			} `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Data.Total != 4 || len(body.Data.Items) != 1 {
			t.Fatalf("offset=%d body=%s", offset, response.Body.String())
		}
		seen[fmt.Sprint(body.Data.Items[0]["exam_id"])] = true
	}
	for _, id := range []string{"EXAM_1", "EXAM_2", "IREC_A", "IREC_B"} {
		if !seen[id] {
			t.Fatalf("merged pagination skipped %s; seen=%v", id, seen)
		}
	}
}
