package main

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

type payRequest struct {
	OrderNo string `json:"order_no"`
	Amount  int64  `json:"amount_cents"`
	Channel string `json:"channel,omitempty"`
	Patient string `json:"patient_id,omitempty"`
}

type payResult struct {
	Status string `json:"status"`
	Trade  string `json:"trade_no,omitempty"`
}

type mode struct {
	Mode  string `json:"mode"`
	Delay int64  `json:"delay_ms"`
}
type transaction struct {
	payRequest
	payResult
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
			http.Error(w, "invalid mode", http.StatusBadRequest)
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
	var q payRequest
	if json.NewDecoder(r.Body).Decode(&q) != nil || q.OrderNo == "" {
		http.Error(w, "invalid payment", http.StatusBadRequest)
		return
	}
	reply(w, m.record(m.refunds, q, "REFUNDED").payResult)
}

func (m *mock) charge(w http.ResponseWriter, r *http.Request) {
	var q payRequest
	if json.NewDecoder(r.Body).Decode(&q) != nil || q.OrderNo == "" || q.Amount <= 0 {
		http.Error(w, "invalid payment", http.StatusBadRequest)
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
			reply(w, payResult{Status: "FAILED"})
			return
		}
	}
	t := m.record(m.charges, q, "SUCCESS")
	if q.Amount != t.Amount || q.Patient != t.Patient {
		http.Error(w, "payment conflict", http.StatusConflict)
		return
	}
	reply(w, t.payResult)
}

func (m *mock) record(records map[string]transaction, q payRequest, status string) transaction {
	m.Lock()
	t, exists := records[q.OrderNo]
	if !exists {
		t = transaction{q, payResult{Status: status, Trade: "TRADE_" + rand.Text()}}
		records[q.OrderNo] = t
	}
	m.Unlock()
	return t
}
