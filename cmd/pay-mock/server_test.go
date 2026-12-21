package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/billing/payment"
)

func TestModeAndIdempotency(t *testing.T) {
	s := httptest.NewServer(newMux())
	defer s.Close()
	set := func(mode string) {
		resp, err := http.Post(s.URL+"/admin/mockpay/mode", "application/json", strings.NewReader(`{"mode":"`+mode+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatal(resp.StatusCode)
		}
	}
	c := payment.Client{BaseURL: s.URL}
	q := payment.Request{OrderNo: "order", Amount: 123}
	set("FAIL")
	if _, err := c.Charge(t.Context(), q); err == nil {
		t.Fatal("expected failure")
	}
	set("SUCCESS")
	var group sync.WaitGroup
	trades := make([]string, 16)
	for i := range trades {
		group.Go(func() {
			trade, err := c.Charge(t.Context(), q)
			if err != nil {
				t.Error(err)
			}
			trades[i] = trade
		})
	}
	group.Wait()
	for _, trade := range trades {
		if trade == "" || trade != trades[0] {
			t.Fatal(trades)
		}
	}
	set("TIMEOUT")
	if trade, err := c.Charge(t.Context(), q); err != nil || trade != trades[0] {
		t.Fatal(trade, err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
	defer cancel()
	q.OrderNo = "other"
	if _, err := c.Charge(ctx, q); !errors.Is(err, errno.ErrUpstreamTimeout) {
		t.Fatal(err)
	}
	for range 2 {
		if err := c.Refund(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
}
