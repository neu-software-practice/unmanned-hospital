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

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

const doctorOutpatient = "/v1/ai-triage/doctor"

func TestEncounterRoutesUseOnlyDoctorIdentity(t *testing.T) {
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/appointments?scope=history&limit=20&offset=10", ""},
		{"POST", "/appointments/APPT_A/start", ""},
		{"GET", "/encounters/ENC_A", ""},
		{"PUT", "/encounters/ENC_A/draft", `{"version":1,"chief_complaint":"咳嗽"}`},
		{"POST", "/encounters/ENC_A/sign", `{"version":2,"diagnosis":"测试","treatment":"测试"}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			var calls atomic.Int32
			path := doctorOutpatient + tc.path
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				body, err := io.ReadAll(r.Body)
				if err != nil || string(body) != tc.body || r.Method != tc.method || r.RequestURI != path ||
					r.Header.Get("X-Doctor-ID") != "DOC_A" || r.Header.Get("X-Patient-ID") != "" || r.Header.Get("Authorization") != "" {
					t.Error("wrong request, body or identity sent to triage")
				}
				_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{}}`)
			}))
			defer server.Close()
			g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: server.URL, TriageInternalToken: "internal"})
			patient, _ := g.sign(rolePatient, "P1")
			doctor, _ := g.sign(roleDoctor, "DOC_A")
			if r := send(h, tc.method, path, patient, tc.body); r.Code != 401 || calls.Load() != 0 {
				t.Fatal("patient should be rejected before forwarding")
			}
			if r := send(h, tc.method, path, doctor, tc.body); r.Code != 200 || calls.Load() != 1 {
				t.Fatal(r.Code, r.Body.String())
			}
		})
	}
}

type chartRecords struct {
	records
	reads     int
	patientID string
}

func (r *chartRecords) GetPatientMedicalRecord(ctx context.Context, req *record.GetPatientMedicalRecordReq, _ ...callopt.Option) (*record.GetPatientMedicalRecordResp, error) {
	r.reads++
	id, _ := metainfo.GetPersistentValue(ctx, "x-doctor-id")
	if id != "DOC_A" || req.PatientId != "P1" {
		return nil, errno.ErrInternal
	}
	return &record.GetPatientMedicalRecordResp{Base: errno.OkBaseResp(), Record: &record.MedicalRecordSummary{
		PatientId: r.patientID, Allergies: []string{"青霉素"},
	}}, nil
}

func TestChartRequiresCurrentEncounterAndResolvesPatientServerSide(t *testing.T) {
	const detail = doctorOutpatient + "/encounters/"
	const active = `{"code":0,"msg":"ok","data":{"encounter_id":"ENC_A","doctor_id":"DOC_A","patient_id":"P1","status":"IN_PROGRESS"}}`
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.RawQuery != "" || r.ContentLength != 0 || r.Header.Get("X-Doctor-ID") != "DOC_A" ||
			r.Header.Get("X-Patient-ID") != "" || r.Header.Get("X-Triage-Token") != "internal" ||
			r.Header.Get("X-Request-ID") != "req1" || r.Header.Get("traceparent") == "" {
			t.Error("invalid chart authorization request")
		}
		switch r.URL.Path {
		case detail + "ENC_A":
			_, _ = io.WriteString(w, active)
		case detail + "ENC_other":
			_, _ = io.WriteString(w, strings.NewReplacer("ENC_A", "ENC_other", "DOC_A", "DOC_B").Replace(active))
		case detail + "ENC_signed":
			_, _ = io.WriteString(w, strings.NewReplacer("ENC_A", "ENC_signed", "IN_PROGRESS", "COMPLETED").Replace(active))
		case detail + "ENC_wrong":
			_, _ = io.WriteString(w, active)
		case detail + "ENC_missing":
			_, _ = io.WriteString(w, `{"code":40401,"msg":"not found","data":null}`)
		case detail + "ENC_error":
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, strings.Replace(active, "ENC_A", "ENC_error", 1))
		default:
			t.Errorf("unexpected authorization URL %s", r.URL.Path)
		}
	}))
	defer server.Close()
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: server.URL, TriageInternalToken: "internal"})
	charts := &chartRecords{patientID: "P1"}
	g.clients.Record = charts
	doctor, _ := g.sign(roleDoctor, "DOC_A")
	patient, _ := g.sign(rolePatient, "P1")
	if r := send(h, "GET", detail+"ENC_A/chart", patient, ""); r.Code != 401 || calls.Load() != 0 {
		t.Fatal("patient reached doctor chart endpoint")
	}
	for _, tc := range []struct {
		id     string
		status int
	}{
		{"APPT_A", 400}, {"ENC_A%2Fother", 404}, {"ENC_other", 401},
		{"ENC_signed", 401}, {"ENC_wrong", 401}, {"ENC_missing", 404}, {"ENC_error", 503},
	} {
		r := send(h, "GET", detail+tc.id+"/chart", doctor, "")
		if r.Code != tc.status || charts.reads != 0 {
			t.Errorf("%s: got %d, chart reads %d", tc.id, r.Code, charts.reads)
		}
	}
	r := ut.PerformRequest(h.Engine, "GET", detail+"ENC_A/chart?patient_id=P2", nil,
		ut.Header{Key: "Authorization", Value: "Bearer " + doctor},
		ut.Header{Key: "X-Patient-ID", Value: "P2"}, ut.Header{Key: "X-Doctor-ID", Value: "DOC_B"},
		ut.Header{Key: "X-Request-ID", Value: "req1"})
	var result struct {
		Data struct{ Record record.MedicalRecordSummary }
	}
	if r.Code != 200 || charts.reads != 1 || json.Unmarshal(r.Body.Bytes(), &result) != nil ||
		result.Data.Record.PatientId != "P1" || len(result.Data.Record.Allergies) != 1 {
		t.Fatal(r.Code, r.Body.String())
	}
	charts.patientID = "P2"
	if r := send(h, "GET", detail+"ENC_A/chart", doctor, ""); r.Code != 500 || strings.Contains(r.Body.String(), "青霉素") {
		t.Fatal("record returned a different patient's chart", r.Code, r.Body.String())
	}
}

func TestEncounterCompletionsUseTrustedChart(t *testing.T) {
	const path = doctorOutpatient + "/encounters/ENC_A"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Doctor-ID") != "DOC_A" || r.Header.Get("X-Triage-Token") != "internal" || r.Header.Get("Authorization") != "" {
			t.Error("wrong identity")
		}
		if r.URL.Path == path {
			_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{"encounter_id":"ENC_A","doctor_id":"DOC_A","patient_id":"P1","status":"IN_PROGRESS"}}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != path+"/completions" || strings.Contains(string(b), "forged") || !strings.Contains(string(b), "青霉素") {
			t.Error("untrusted input")
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = io.WriteString(w, "{\"done\":true}\n")
	}))
	defer server.Close()
	g, h, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", TriageHTTPURL: server.URL, TriageInternalToken: "internal"})
	charts := &chartRecords{patientID: "P1"}
	g.clients.Record = charts
	doctor, _ := g.sign(roleDoctor, "DOC_A")
	patient, _ := g.sign(rolePatient, "P1")
	const body = `{"version":0,"fields":{},"patient":"forged","allergies":["forged"]}`
	if r := send(h, "POST", path+"/completions", patient, body); r.Code != 401 || charts.reads != 0 {
		t.Fatal(r.Code)
	}
	if r := send(h, "POST", path+"/completions", doctor, body); r.Code != 200 || r.Body.String() != "{\"done\":true}\n" || len(g.triage.slow) != 0 {
		t.Fatal(r.Code, r.Body.String(), len(g.triage.slow))
	}
}
