package inpatientadapter

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHTTPAdapterDoesNotTreatAcceptedOrPendingResponseAsSuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/imaging/requests" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(Receipt{
			State:             ReceiptPending,
			ProviderRequestID: "PACS-REQ-1",
			AuthorityQuery:    "/v1/imaging/requests/PACS-REQ-1",
			EvidenceBoundary:  "REAL_PROVIDER",
		})
	}))
	defer server.Close()
	adapter, err := NewHTTP(HTTPConfig{
		Domain: DomainImaging, BaseURL: server.URL, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := adapter.Submit(t.Context(), Command{
		Operation: "CREATE_IMAGING_REQUEST", RequestID: "req-1",
		EncounterNo: "ENC-1", PatientID: "P1",
		Payload: json.RawMessage(`{"item":"CT"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if receipt.State != ReceiptPending || receipt.ProviderRequestID != "PACS-REQ-1" ||
		receipt.AuthorityQuery == "" {
		t.Fatalf("receipt = %+v", receipt)
	}
}

func TestHTTPAdapterRequiresVerifiableTerminalReceiptAndSupportsQuery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/blood/requests":
			_ = json.NewEncoder(w).Encode(Receipt{
				State: ReceiptPending, ProviderRequestID: "BLOOD-1",
				AuthorityQuery:   "/v1/blood/requests/BLOOD-1",
				EvidenceBoundary: "REAL_PROVIDER",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/blood/requests/BLOOD-1":
			_ = json.NewEncoder(w).Encode(Receipt{
				State: ReceiptSucceeded, ProviderRequestID: "BLOOD-1",
				AuthorityQuery:   "/v1/blood/requests/BLOOD-1",
				EvidenceBoundary: "REAL_PROVIDER",
				FinalFactID:      "CROSSMATCH-9",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter, err := NewHTTP(HTTPConfig{
		Domain: DomainBloodProduct, BaseURL: server.URL, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	submitted, err := adapter.Submit(t.Context(), Command{
		Operation: "REQUEST_BLOOD", RequestID: "blood-req",
		Payload: json.RawMessage(`{"component":"RBC"}`),
	})
	if err != nil || submitted.State != ReceiptPending {
		t.Fatalf("submitted=%+v err=%v", submitted, err)
	}
	final, err := adapter.Query(t.Context(), submitted.ProviderRequestID)
	if err != nil || final.State != ReceiptSucceeded ||
		final.FinalFactID != "CROSSMATCH-9" {
		t.Fatalf("final=%+v err=%v", final, err)
	}
}

func TestNotConnectedAdapterFailsClosedWithExplicitState(t *testing.T) {
	adapter := NotConnected{Domain: DomainSurgery}
	if adapter.Status(t.Context()).State != AdapterNotConnected {
		t.Fatalf("status = %+v", adapter.Status(t.Context()))
	}
	if _, err := adapter.Submit(t.Context(), Command{}); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("submit error = %v", err)
	}
}

func TestHTTPAdapterReportsConnectedOnlyAfterProviderHealthReceipt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/imaging/health" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(AdapterStatus{
			Domain: DomainImaging, State: AdapterConnected,
			Version: "pacs-v2", EvidenceLimit: "REAL_PROVIDER",
		})
	}))
	defer server.Close()
	adapter, err := NewHTTP(HTTPConfig{
		Domain: DomainImaging, BaseURL: server.URL, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	status := adapter.Status(t.Context())
	if status.State != AdapterConnected || status.Version != "pacs-v2" ||
		status.EvidenceLimit != "REAL_PROVIDER" {
		t.Fatalf("status = %+v", status)
	}
}
