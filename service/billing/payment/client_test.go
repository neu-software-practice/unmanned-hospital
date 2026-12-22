package payment

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func TestTradeNumberRequiredOnlyOnCharge(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /mockpay/charge", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"status":"SUCCESS"}`)) })
	mux.HandleFunc("POST /mockpay/refund", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"status":"REFUNDED"}`)) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := Client{BaseURL: srv.URL}
	req := Request{OrderNo: "O", Amount: 100}
	if _, err := c.Charge(t.Context(), req); !errors.Is(err, errno.ErrInternal) {
		t.Fatalf("missing trade number returned %v", err)
	}
	if err := c.Refund(t.Context(), req); err != nil {
		t.Fatal(err)
	}
}

func TestTransportErrorDistinguishesTimeoutFromRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(200 * time.Millisecond):
		}
	}))
	c := Client{BaseURL: srv.URL}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := c.Charge(ctx, Request{OrderNo: "O1", Amount: 100}); !errors.Is(err, errno.ErrUpstreamTimeout) {
		t.Fatalf("timeout returned %v", err)
	}
	srv.Close()
	if _, err := c.Charge(t.Context(), Request{OrderNo: "O2", Amount: 100}); !errors.Is(err, errno.ErrInternal) {
		t.Fatalf("connection refused returned %v, want ErrInternal", err)
	}
}
