package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOutpatientImportClientReadsSignedClinicalRecords(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/ai-triage/outpatient-records" ||
			r.URL.Query().Get("limit") != "100" ||
			r.Header.Get("X-Triage-Token") != "triage-secret" ||
			r.Header.Get("X-Patient-ID") != "P1" ||
			r.Header.Get("X-Request-ID") != "REQ_IMPORT" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"items":[
			{"id":"ENC_VISIT_1","status":"COMPLETED","created_at_ms":100,"demo":false,"doctor_name":"医生甲","chief_complaint":"胸痛","diagnosis":"冠心病","treatment":"收入院","present_illness":"活动后胸痛"},
			{"id":"ENC_DEMO","status":"COMPLETED","created_at_ms":90,"demo":true,"doctor_name":"演示医生","chief_complaint":"演示","diagnosis":"演示","treatment":"演示"}
		],"total":2}}`))
	}))
	defer server.Close()

	client, err := NewOutpatientImportClient(server.URL, "triage-secret")
	if err != nil {
		t.Fatal(err)
	}
	data, err := client.GetOutpatientImportSource(
		t.Context(), "P1", "REQ_IMPORT",
	)
	if err != nil {
		t.Fatal(err)
	}
	if data.SourceSnapshotID != "TRIAGE_RECORD_ENC_VISIT_1_100" ||
		data.SourceVersion != "ENC_VISIT_1:100" ||
		len(data.PastVisits) != 1 {
		t.Fatalf("import data=%+v", data)
	}
	visit := data.PastVisits[0]
	if visit.SessionId != "ENC_VISIT_1" ||
		visit.ConsultMode != "OUTPATIENT" ||
		visit.DoctorName != "医生甲" ||
		visit.ChiefComplaint != "胸痛" ||
		visit.Diagnosis != "冠心病" ||
		visit.Advice != "收入院" ||
		visit.CreatedAtMs != 100 {
		t.Fatalf("visit=%+v", visit)
	}
}

func TestOutpatientImportSnapshotIgnoresNewerDemoRecord(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"items":[
			{"id":"ENC_DEMO","status":"COMPLETED","created_at_ms":200,"demo":true,"doctor_name":"演示医生","chief_complaint":"演示","diagnosis":"演示","treatment":"演示"},
			{"id":"ENC_FORMAL","status":"COMPLETED","created_at_ms":100,"demo":false,"doctor_name":"医生甲","chief_complaint":"胸痛","diagnosis":"冠心病","treatment":"收入院"}
		],"total":2}}`))
	}))
	defer server.Close()
	client, err := NewOutpatientImportClient(server.URL, "triage-secret")
	if err != nil {
		t.Fatal(err)
	}
	data, err := client.GetOutpatientImportSource(
		t.Context(), "P1", "REQ_IMPORT",
	)
	if err != nil {
		t.Fatal(err)
	}
	if data.SourceSnapshotID != "TRIAGE_RECORD_ENC_FORMAL_100" ||
		data.SourceVersion != "ENC_FORMAL:100" {
		t.Fatalf("snapshot=%q version=%q, want formal record only",
			data.SourceSnapshotID, data.SourceVersion)
	}
}
