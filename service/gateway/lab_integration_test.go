package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/kitex/client/callopt"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant/medicalrecordassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type labMRA struct {
	medicalrecordassistantservice.Client
	transition     *mra.TransitionInpatientRecordReq
	result         *mra.PublishClinicalResultReq
	records        []*mra.InpatientRecordDTO
	results        []*mra.ClinicalResultDTO
	listClinical   *mra.ListClinicalResultsReq
	transitionMeta string
	publishMeta    string
	listMeta       string
}

func labStaffMeta(ctx context.Context) string {
	value, _ := metainfo.GetPersistentValue(ctx, "x-staff-id")
	return value
}

func (c *labMRA) TransitionInpatientRecord(
	ctx context.Context, req *mra.TransitionInpatientRecordReq, _ ...callopt.Option,
) (*mra.TransitionInpatientRecordResp, error) {
	c.transitionMeta = labStaffMeta(ctx)
	c.transition = req
	status := "ACCEPTED"
	switch req.Action {
	case "CALL":
		status = "REQUESTED"
	case "START":
		status = "IN_PROGRESS"
	}
	return &mra.TransitionInpatientRecordResp{
		Base: errno.OkBaseResp(),
		Record: &mra.InpatientRecordDTO{
			RecordId: req.RecordId, ResourceType: "CLINICAL_REQUEST",
			Status: status, Version: 2, DataJson: req.DataJson,
		},
	}, nil
}

func (c *labMRA) ListClinicalResults(
	ctx context.Context, req *mra.ListClinicalResultsReq, _ ...callopt.Option,
) (*mra.ListClinicalResultsResp, error) {
	c.listClinical = req
	return &mra.ListClinicalResultsResp{
		Base: errno.OkBaseResp(), Results: c.results,
	}, nil
}

func (c *labMRA) PublishClinicalResultVersion(
	ctx context.Context, req *mra.PublishClinicalResultReq, _ ...callopt.Option,
) (*mra.PublishClinicalResultResp, error) {
	c.publishMeta = labStaffMeta(ctx)
	c.result = req
	return &mra.PublishClinicalResultResp{
		Base: errno.OkBaseResp(),
		ClinicalResult_: &mra.ClinicalResultDTO{
			ResultId: "RESULT_1", RequestRecordId: req.RequestRecordId,
		},
	}, nil
}

func (c *labMRA) ListInpatientRecords(
	ctx context.Context, _ *mra.ListInpatientRecordsReq, _ ...callopt.Option,
) (*mra.ListInpatientRecordsResp, error) {
	c.listMeta = labStaffMeta(ctx)
	records := c.records
	if records == nil {
		records = []*mra.InpatientRecordDTO{{
			RecordId: "IREC_1", ResourceType: "CLINICAL_REQUEST",
			EncounterNo: "ENC_1", PatientId: "P1", Status: "REQUESTED",
			Version: 1, DataJson: `{"request_kind":"LAB","exam_item_id":"CBC","exam_name":"血常规"}`,
		}}
	}
	return &mra.ListInpatientRecordsResp{
		Base: errno.OkBaseResp(), Records: records,
	}, nil
}

func TestLabStationRoutesInpatientMutationsToMedicalRecordAssistant(t *testing.T) {
	var upstreamCalls int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls++
		http.Error(w, "inpatient mutation must not reach outpatient lab", http.StatusBadGateway)
	}))
	defer upstream.Close()

	calls := &labMRA{}
	cfg := config.GatewayConfig{
		JWTSecret: "test", TriageHTTPURL: upstream.URL,
		TriageInternalToken: "triage-secret", LabToken: "lab-secret",
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult: consult, ConsultSlow: consult, Billing: billing, BillingPay: billing,
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{},
		MedicalRecordAssistant: calls,
	})
	h := g.Public(":8080")

	accept := send(h, http.MethodPost,
		"/v1/ai-triage/lab/exam-orders/IREC_1/accept", "lab-secret", "")
	if accept.Code != http.StatusOK || calls.transition == nil ||
		calls.transition.RecordId != "IREC_1" ||
		calls.transition.Action != "ACCEPT" ||
		calls.transition.DoctorId != "LAB_001" {
		t.Fatalf("accept response=%s transition=%+v", accept.Body.String(), calls.transition)
	}

	publish := send(h, http.MethodPost,
		"/v1/ai-triage/lab/exam-orders/IREC_1/publish", "lab-secret",
		`{"summary":"结果正常","report_text":"血红蛋白正常"}`)
	if publish.Code != http.StatusOK || calls.result == nil ||
		calls.result.RequestRecordId != "IREC_1" ||
		calls.result.ResultKind != "LAB" ||
		calls.result.Summary != "结果正常" ||
		calls.result.OperatorId != "LAB_001" {
		t.Fatalf("publish response=%s result=%+v", publish.Body.String(), calls.result)
	}
	var published struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(publish.Body.Bytes(), &published); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]any{
		"exam_id": "IREC_1", "encounter_id": "ENC_1", "patient_id": "P1",
		"code": "CBC", "name": "血常规", "status": "PUBLISHED", "source": "INPATIENT",
		"summary": "结果正常", "report_text": "血红蛋白正常",
	} {
		if got := published.Data[key]; got != want {
			t.Fatalf("publish data[%s]=%v, want %v; body=%s", key, got, want, publish.Body.String())
		}
	}
	if publishedAt, ok := published.Data["published_at_ms"].(float64); !ok || publishedAt <= 0 {
		t.Fatalf("publish data missing published_at_ms: %s", publish.Body.String())
	}
	if calls.transitionMeta != "LAB_001" || calls.publishMeta != "LAB_001" ||
		calls.listMeta != "LAB_001" {
		t.Fatalf("lab bridge metainfo transition=%q publish=%q list=%q",
			calls.transitionMeta, calls.publishMeta, calls.listMeta)
	}
	if upstreamCalls != 0 {
		t.Fatalf("outpatient upstream calls=%d, want 0", upstreamCalls)
	}
}

func TestLabStationMergesInpatientRequestsIntoExistingWorklist(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/ai-triage/lab/exam-orders" ||
			r.Header.Get("X-Lab-ID") != "LAB_001" {
			http.Error(w, "unexpected outpatient request", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"items":[{"exam_id":"EXAM_OUT","patient_id":"P_OUT","status":"PAID"}],"total":1}}`))
	}))
	defer upstream.Close()
	calls := &labMRA{}
	cfg := config.GatewayConfig{
		JWTSecret: "test", TriageHTTPURL: upstream.URL,
		TriageInternalToken: "triage-secret", LabToken: "lab-secret",
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult: consult, ConsultSlow: consult, Billing: billing, BillingPay: billing,
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{},
		MedicalRecordAssistant: calls,
	})
	h := g.Public(":8080")
	response := send(h, http.MethodGet,
		"/v1/ai-triage/lab/exam-orders?status=ALL", "lab-secret", "")
	if response.Code != http.StatusOK {
		t.Fatalf("lab list response=%s", response.Body.String())
	}
	var body struct {
		Data struct {
			Items []struct {
				ExamID    string `json:"exam_id"`
				Source    string `json:"source"`
				PatientID string `json:"patient_id"`
			} `json:"items"`
			Total int64 `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 2 || len(body.Data.Items) != 2 ||
		body.Data.Items[0].ExamID != "EXAM_OUT" ||
		body.Data.Items[1].ExamID != "IREC_1" ||
		body.Data.Items[1].PatientID != "P1" ||
		body.Data.Items[1].Source != "INPATIENT" {
		t.Fatalf("lab list=%+v", body.Data)
	}
}

func TestLabStationMergedWorklistHonorsRequestedPageLimit(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"items":[{"exam_id":"EXAM_OUT","patient_id":"P_OUT","status":"PAID"}],"total":1}}`))
	}))
	defer upstream.Close()
	calls := &labMRA{}
	cfg := config.GatewayConfig{
		JWTSecret: "test", TriageHTTPURL: upstream.URL,
		TriageInternalToken: "triage-secret", LabToken: "lab-secret",
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult: consult, ConsultSlow: consult, Billing: billing, BillingPay: billing,
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{},
		MedicalRecordAssistant: calls,
	})
	h := g.Public(":8080")
	response := send(h, http.MethodGet,
		"/v1/ai-triage/lab/exam-orders?status=ALL&limit=1", "lab-secret", "")
	var body struct {
		Data struct {
			Items []json.RawMessage `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusOK || len(body.Data.Items) != 1 {
		t.Fatalf("lab list response=%s items=%d, want one page item",
			response.Body.String(), len(body.Data.Items))
	}
}

func TestLabStationRejectsNonLaboratoryInpatientRecord(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "must not call outpatient upstream", http.StatusBadGateway)
	}))
	defer upstream.Close()
	calls := &labMRA{records: []*mra.InpatientRecordDTO{{
		RecordId: "IREC_SURGERY", ResourceType: "CLINICAL_REQUEST",
		EncounterNo: "ENC_1", PatientId: "P1", Status: "REQUESTED", Version: 1,
		DataJson: `{"request_kind":"SURGERY","procedure_name":"阑尾切除"}`,
	}}}
	cfg := config.GatewayConfig{
		JWTSecret: "test", TriageHTTPURL: upstream.URL,
		TriageInternalToken: "triage-secret", LabToken: "lab-secret",
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult: consult, ConsultSlow: consult, Billing: billing, BillingPay: billing,
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{},
		MedicalRecordAssistant: calls,
	})
	h := g.Public(":8080")
	response := send(h, http.MethodPost,
		"/v1/ai-triage/lab/exam-orders/IREC_SURGERY/accept", "lab-secret", "")
	if response.Code == http.StatusOK || calls.transition != nil {
		t.Fatalf("surgery request was accepted by laboratory: response=%s transition=%+v",
			response.Body.String(), calls.transition)
	}
}

func TestLabStationDoesNotAcknowledgeUnknownInpatientCall(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "must not call outpatient upstream", http.StatusBadGateway)
	}))
	defer upstream.Close()
	calls := &labMRA{records: []*mra.InpatientRecordDTO{}}
	cfg := config.GatewayConfig{
		JWTSecret: "test", TriageHTTPURL: upstream.URL,
		TriageInternalToken: "triage-secret", LabToken: "lab-secret",
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult: consult, ConsultSlow: consult, Billing: billing, BillingPay: billing,
		Record: records{}, Pharmacy: drugs{}, PharmacyAdmin: drugs{},
		MedicalRecordAssistant: calls,
	})
	h := g.Public(":8080")
	response := send(h, http.MethodPost,
		"/v1/ai-triage/lab/exam-orders/IREC_MISSING/call", "lab-secret", "")
	if response.Code == http.StatusOK {
		t.Fatalf("unknown inpatient call was acknowledged: %s", response.Body.String())
	}
}
