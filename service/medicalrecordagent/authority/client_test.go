package authority

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientChecksCurrentResponsibilityWithHospitalAndDepartmentTrace(t *testing.T) {
	var received Check
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/internal/authority/check" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Fatalf("authorization header = %q", r.Header.Get("Authorization"))
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(Decision{
			Active:           true,
			Reason:           "responsible-administrator-active",
			AuthorityVersion: "acct-rev-17",
			CheckedAtMS:      10_000,
		})
	}))
	defer server.Close()

	client, err := New(Config{
		BaseURL: server.URL, Token: "test-token", Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	decision, err := client.CheckAuthority(context.Background(), Check{
		ActorID: "ADMIN-1", HospitalID: "H1", DepartmentID: "D1",
		ResponsibleDepartment: "NURSING", Action: "CONTINUOUS_AUTHORIZATION_ACTION",
		AtMS: 10_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Active || decision.AuthorityVersion != "acct-rev-17" ||
		decision.CheckedAtMS != 10_000 {
		t.Fatalf("decision = %+v", decision)
	}
	if received.ActorID != "ADMIN-1" || received.HospitalID != "H1" ||
		received.DepartmentID != "D1" || received.ResponsibleDepartment != "NURSING" ||
		received.Action != "CONTINUOUS_AUTHORIZATION_ACTION" {
		t.Fatalf("received check = %+v", received)
	}
}

func TestClientFailsClosedForUnavailableOrUnverifiableAuthority(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		body     string
		wantText string
	}{
		{name: "server unavailable", status: http.StatusServiceUnavailable, body: `{}`, wantText: "503"},
		{name: "malformed response", status: http.StatusOK, body: `{`, wantText: "decode"},
		{
			name: "missing authority version", status: http.StatusOK,
			body: `{"active":true,"checked_at_ms":10000}`, wantText: "version",
		},
		{
			name: "missing verification time", status: http.StatusOK,
			body: `{"active":true,"authority_version":"acct-rev-18"}`, wantText: "checked_at_ms",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()
			client, err := New(Config{
				BaseURL: server.URL, Token: "test-token", Timeout: time.Second,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.CheckAuthority(context.Background(), Check{
				ActorID: "ADMIN-1", Action: "CONTINUOUS_AUTHORIZATION_ACTION",
			}); err == nil {
				t.Fatal("expected fail-closed authority error")
			} else if !contains(err.Error(), tt.wantText) {
				t.Fatalf("error = %q, want substring %q", err, tt.wantText)
			}
		})
	}
}

func contains(value, part string) bool {
	for i := 0; i+len(part) <= len(value); i++ {
		if value[i:i+len(part)] == part {
			return true
		}
	}
	return false
}
