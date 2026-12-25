package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
)

func TestLabOnlyForwardsStationIdentity(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("X-Lab-ID") != "LAB_001" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Doctor-ID") != "" ||
			r.Header.Get("X-Patient-ID") != "" || r.Header.Get("X-Triage-Token") != "internal" {
			t.Error("unexpected identity")
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"ok","data":{}}`)
	}))
	defer server.Close()
	cfg := config.GatewayConfig{JWTSecret: "jwt", AdminToken: "admin", TriageHTTPURL: server.URL, TriageInternalToken: "internal", DispenserToken: "dispenser"}
	const path = "/v1/ai-triage/lab/exam-orders"
	_, disabled, _ := setupWithConfig(t, cfg)
	if r := send(disabled, "GET", path, "lab", ""); r.Code != 404 {
		t.Fatal(r.Code)
	}
	cfg.LabToken = "lab"
	g, h, _ := setupWithConfig(t, cfg)
	patient, _ := g.sign(rolePatient, "P1")
	doctor, _ := g.sign(roleDoctor, "DOC_001")
	for _, token := range []string{patient, doctor, "admin", "dispenser", "internal", ""} {
		if r := send(h, "GET", path, token, ""); r.Code != 401 {
			t.Fatal(r.Code)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("unauthorized call forwarded")
	}
	r := ut.PerformRequest(h.Engine, "GET", path+"?status=PAID", nil, ut.Header{Key: "Authorization", Value: "Bearer lab"}, ut.Header{Key: "X-Lab-ID", Value: "LAB_B"}, ut.Header{Key: "X-Patient-ID", Value: "P1"})
	if r.Code != 200 || calls.Load() != 1 {
		t.Fatal(r.Code)
	}
}

func TestStationTokensAreIsolated(t *testing.T) {
	for _, cfg := range []config.GatewayConfig{
		{LabToken: "x", DispenserToken: "x"},
		{AdminToken: "x", PharmacyToken: "x"},
		{JWTSecret: "x", DispenserToken: "x"},
		{TriageHTTPURL: "http://127.0.0.1", TriageInternalToken: "x", LabToken: "x"},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("shared station credential accepted")
				}
			}()
			New(cfg, Clients{})
		}()
	}
}
