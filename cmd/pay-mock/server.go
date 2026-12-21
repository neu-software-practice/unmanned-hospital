package main

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/service/billing/payment"
)

type mode struct {
	Mode  string `json:"mode"`
	Delay int64  `json:"delay_ms"`
}
type transaction struct {
	payment.Request
	payment.Result
}
type mock struct {
	sync.RWMutex
	mode             mode
	charges, refunds map[string]transaction
}

func newMux() *http.ServeMux {
	m := &mock{mode: mode{Mode: "SUCCESS"}, charges: make(map[string]transaction), refunds: make(map[string]transaction)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok\n")) })
	mux.HandleFunc("POST /admin/mockpay/mode", func(w http.ResponseWriter, r *http.Request) {
		var v mode
		if json.NewDecoder(r.Body).Decode(&v) != nil || (v.Mode != "SUCCESS" && v.Mode != "FAIL" && v.Mode != "TIMEOUT") || v.Delay < 0 || v.Delay > 86400000 {
			http.Error(w, "invalid mode", 400)
			return
		}
		m.Lock()
		m.mode = v
		m.Unlock()
		reply(w, v)
	})
	mux.HandleFunc("POST /mockpay/charge", m.charge)
	mux.HandleFunc("POST /mockpay/refund", m.refund)
	return mux
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func (m *mock) refund(w http.ResponseWriter, r *http.Request) {
	var q payment.Request
	if json.NewDecoder(r.Body).Decode(&q) != nil || q.OrderNo == "" {
		http.Error(w, "invalid payment", 400)
		return
	}
	reply(w, m.record(m.refunds, q, "REFUNDED").Result)
}

func (m *mock) charge(w http.ResponseWriter, r *http.Request) {
	var q payment.Request
	if json.NewDecoder(r.Body).Decode(&q) != nil || q.OrderNo == "" || q.Amount <= 0 {
		http.Error(w, "invalid payment", 400)
		return
	}
	m.RLock()
	v := m.mode
	_, done := m.charges[q.OrderNo]
	m.RUnlock()
	if !done {
		delay := time.Duration(v.Delay) * time.Millisecond
		if v.Mode == "TIMEOUT" {
			delay = max(delay, 3*time.Second)
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(delay):
		}
		if v.Mode != "SUCCESS" {
			reply(w, payment.Result{Status: "FAILED"})
			return
		}
	}
	t := m.record(m.charges, q, "SUCCESS")
	if q.Amount != t.Amount || q.Patient != t.Patient {
		http.Error(w, "payment conflict", 409)
		return
	}
	reply(w, t.Result)
}

func (m *mock) record(records map[string]transaction, q payment.Request, status string) transaction {
	m.Lock()
	t, exists := records[q.OrderNo]
	if !exists {
		t = transaction{q, payment.Result{Status: status, Trade: "TRADE_" + rand.Text()}}
		records[q.OrderNo] = t
	}
	m.Unlock()
	return t
}
