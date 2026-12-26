package compliance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

func TestClientChecksFixedL3PlanWithExternalComplianceAdapter(t *testing.T) {
	var received biz.L3ComplianceRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost ||
			r.URL.Path != "/internal/agent/l3/compliance" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer compliance-token" {
			t.Fatalf("authorization = %q", r.Header.Get("Authorization"))
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(biz.L3ComplianceDecision{
			ComplianceID: "COMP-1", Passed: true,
			Reason: "approved", EvidenceHash: "evidence-1",
			CheckedAtMS: 10_000,
		})
	}))
	defer server.Close()
	client, err := New(Config{
		BaseURL: server.URL, Token: "compliance-token", Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	decision, err := client.CheckCompliance(
		context.Background(), biz.L3ComplianceRequest{
			TaskID: "TASK-L3", PlanHash: "plan-hash",
			PlanJSON: "{}", ApprovedVotes: "[]", AtMS: 10_000,
		},
	)
	if err != nil || !decision.Passed || decision.ComplianceID != "COMP-1" ||
		received.TaskID != "TASK-L3" || received.PlanHash != "plan-hash" {
		t.Fatalf("decision=%+v request=%+v err=%v", decision, received, err)
	}
}

func TestUnavailableComplianceAdapterFailsClosed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	client, err := New(Config{
		BaseURL: server.URL, Token: "compliance-token", Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.CheckCompliance(
		context.Background(), biz.L3ComplianceRequest{TaskID: "TASK-L3"},
	); err == nil {
		t.Fatal("compliance outage was accepted")
	}
}
