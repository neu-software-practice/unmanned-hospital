package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

func TestExamRequestSyncUsesExistingSchedulingTaskContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/ai-triage/exam-tasks/sync" ||
			r.Header.Get("X-Internal-Token") != "exam-secret" ||
			r.Header.Get("X-Request-ID") != "REQ_SYNC" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		var body struct {
			SourceSystem string `json:"source_system"`
			Tasks        []struct {
				TaskID        string `json:"task_id"`
				PatientID     string `json:"patient_id"`
				SourceOrderID string `json:"source_order_id"`
				ExamItemID    string `json:"exam_item_id"`
				Status        string `json:"status"`
				OrderedAtMs   int64  `json:"ordered_at_ms"`
			} `json:"tasks"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if body.SourceSystem != "outpatient" || len(body.Tasks) != 1 ||
			body.Tasks[0].TaskID != "IREC_1" ||
			body.Tasks[0].PatientID != "P1" ||
			body.Tasks[0].SourceOrderID != "IREC_1" ||
			body.Tasks[0].ExamItemID != "CBC" ||
			body.Tasks[0].Status != "PENDING" ||
			body.Tasks[0].OrderedAtMs != 100 {
			http.Error(w, "invalid task sync body", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"synced":1}}`))
	}))
	defer server.Close()

	syncer, err := NewExamRequestSync(server.URL, "exam-secret")
	if err != nil {
		t.Fatal(err)
	}
	err = syncer.SyncClinicalRequest(
		t.Context(),
		&mra.InpatientRecordDTO{
			RecordId: "IREC_1", ResourceType: "CLINICAL_REQUEST",
			EncounterNo: "ENC_1", Status: "REQUESTED",
			EffectiveAtMs: 100,
			DataJson:      `{"request_kind":"LAB","exam_item_id":"CBC"}`,
		},
		&mra.EncounterDTO{EncounterNo: "ENC_1", PatientId: "P1"},
		"REQ_SYNC",
	)
	if err != nil {
		t.Fatalf("sync clinical request: %v", err)
	}
}
