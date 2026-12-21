package payment

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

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
