package inpatientadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var ErrNotConnected = errors.New("inpatient external adapter is not connected")

type Domain string

const (
	DomainLaboratory    Domain = "laboratory"
	DomainImaging       Domain = "imaging"
	DomainSurgery       Domain = "surgery"
	DomainAnesthesia    Domain = "anesthesia"
	DomainBloodProduct  Domain = "blood"
	DomainInfection     Domain = "infection"
	DomainNutrition     Domain = "nutrition"
	DomainSupply        Domain = "supply"
	DomainNursingDevice Domain = "nursing_device"
	DomainCompliance    Domain = "compliance"
	DomainInstitution   Domain = "institution"
)

func (d Domain) Valid() bool {
	switch d {
	case DomainLaboratory, DomainImaging, DomainSurgery, DomainAnesthesia,
		DomainBloodProduct, DomainInfection, DomainNutrition, DomainSupply,
		DomainNursingDevice, DomainCompliance, DomainInstitution:
		return true
	default:
		return false
	}
}

const (
	AdapterNotConnected = "NOT_CONNECTED"
	AdapterDemo         = "DEMO_ADAPTER"
	AdapterConnected    = "CONNECTED"
	AdapterDegraded     = "DEGRADED"
)

const (
	ReceiptPending   = "PENDING"
	ReceiptSucceeded = "SUCCEEDED"
	ReceiptFailed    = "FAILED"
	ReceiptReconcile = "RECONCILE"
)

type AdapterStatus struct {
	Domain        Domain `json:"domain"`
	State         string `json:"state"`
	Version       string `json:"version,omitempty"`
	EvidenceLimit string `json:"evidence_boundary,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

type Command struct {
	Domain      Domain          `json:"domain"`
	Operation   string          `json:"operation"`
	RequestID   string          `json:"request_id"`
	EncounterNo string          `json:"encounter_no,omitempty"`
	PatientID   string          `json:"patient_id,omitempty"`
	Payload     json.RawMessage `json:"payload"`
}

type Receipt struct {
	State             string `json:"state"`
	ProviderRequestID string `json:"provider_request_id"`
	AuthorityQuery    string `json:"authority_query"`
	FinalFactID       string `json:"final_fact_id,omitempty"`
	EvidenceBoundary  string `json:"evidence_boundary"`
	Reason            string `json:"reason,omitempty"`
	ReceivedAtMS      int64  `json:"received_at_ms"`
}

type Adapter interface {
	AdapterDomain() Domain
	Status(context.Context) AdapterStatus
	Submit(context.Context, Command) (Receipt, error)
	Query(context.Context, string) (Receipt, error)
}

type NotConnected struct {
	Domain Domain
}

func (a NotConnected) Status(context.Context) AdapterStatus {
	return AdapterStatus{
		Domain: a.Domain, State: AdapterNotConnected,
		Reason: "formal hospital adapter has not been injected",
	}
}

func (a NotConnected) AdapterDomain() Domain {
	return a.Domain
}

func (a NotConnected) Submit(context.Context, Command) (Receipt, error) {
	return Receipt{}, ErrNotConnected
}

func (a NotConnected) Query(context.Context, string) (Receipt, error) {
	return Receipt{}, ErrNotConnected
}

type HTTPConfig struct {
	Domain  Domain
	BaseURL string
	Token   string
	Version string
	Timeout time.Duration
}

type HTTPAdapter struct {
	domain  Domain
	baseURL *url.URL
	token   string
	version string
	client  *http.Client
}

func NewHTTP(config HTTPConfig) (*HTTPAdapter, error) {
	if !config.Domain.Valid() {
		return nil, errors.New("adapter domain is unsupported")
	}
	base, err := url.Parse(strings.TrimRight(
		strings.TrimSpace(config.BaseURL), "/",
	))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, errors.New("adapter base URL is invalid")
	}
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &HTTPAdapter{
		domain: config.Domain, baseURL: base, token: config.Token,
		version: config.Version, client: &http.Client{Timeout: timeout},
	}, nil
}

func (a *HTTPAdapter) AdapterDomain() Domain {
	return a.domain
}

func (a *HTTPAdapter) Status(ctx context.Context) AdapterStatus {
	request, err := http.NewRequestWithContext(
		ctx, http.MethodGet,
		a.baseURL.String()+"/v1/"+string(a.domain)+"/health", nil,
	)
	if err != nil {
		return a.degraded("invalid health check request")
	}
	a.authorize(request)
	response, err := a.client.Do(request)
	if err != nil {
		return a.degraded("provider health check unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return a.degraded(fmt.Sprintf(
			"provider health check returned HTTP %d", response.StatusCode,
		))
	}
	var status AdapterStatus
	if err := json.NewDecoder(
		io.LimitReader(response.Body, 1<<20),
	).Decode(&status); err != nil {
		return a.degraded("provider health response is malformed")
	}
	if status.Domain != a.domain ||
		status.State != AdapterConnected ||
		status.EvidenceLimit != "REAL_PROVIDER" {
		return a.degraded("provider health response is not verifiable")
	}
	if status.Version == "" {
		status.Version = a.version
	}
	return status
}

func (a *HTTPAdapter) degraded(reason string) AdapterStatus {
	return AdapterStatus{
		Domain: a.domain, State: AdapterDegraded,
		Version: a.version, Reason: reason,
	}
}

func (a *HTTPAdapter) Submit(
	ctx context.Context, command Command,
) (Receipt, error) {
	if command.Operation == "" || command.RequestID == "" {
		return Receipt{}, errors.New("adapter command operation and request ID are required")
	}
	command.Domain = a.domain
	body, err := json.Marshal(command)
	if err != nil {
		return Receipt{}, err
	}
	request, err := http.NewRequestWithContext(
		ctx, http.MethodPost,
		a.baseURL.String()+"/v1/"+string(a.domain)+"/requests",
		bytes.NewReader(body),
	)
	if err != nil {
		return Receipt{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Request-ID", command.RequestID)
	request.Header.Set("X-Idempotency-Key", command.RequestID)
	a.authorize(request)
	receipt, err := a.do(request, http.StatusOK, http.StatusAccepted)
	if err != nil {
		return Receipt{}, err
	}
	if err := ValidateReceipt(receipt); err != nil {
		return Receipt{}, err
	}
	return receipt, nil
}

func (a *HTTPAdapter) Query(
	ctx context.Context, providerRequestID string,
) (Receipt, error) {
	if strings.TrimSpace(providerRequestID) == "" {
		return Receipt{}, errors.New("provider request ID is required")
	}
	target := a.baseURL.String() + "/v1/" + string(a.domain) +
		"/requests/" + url.PathEscape(providerRequestID)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return Receipt{}, err
	}
	a.authorize(request)
	receipt, err := a.do(request, http.StatusOK)
	if err != nil {
		return Receipt{}, err
	}
	if err := ValidateReceipt(receipt); err != nil {
		return Receipt{}, err
	}
	return receipt, nil
}

func (a *HTTPAdapter) authorize(request *http.Request) {
	if a.token != "" {
		request.Header.Set("Authorization", "Bearer "+a.token)
	}
}

func (a *HTTPAdapter) do(
	request *http.Request, statuses ...int,
) (Receipt, error) {
	response, err := a.client.Do(request)
	if err != nil {
		return Receipt{}, fmt.Errorf("external adapter unavailable: %w", err)
	}
	defer response.Body.Close()
	allowed := false
	for _, status := range statuses {
		if response.StatusCode == status {
			allowed = true
			break
		}
	}
	limited := io.LimitReader(response.Body, 2<<20)
	if !allowed {
		_, _ = io.Copy(io.Discard, limited)
		return Receipt{}, fmt.Errorf(
			"external adapter returned HTTP %d", response.StatusCode,
		)
	}
	var receipt Receipt
	if err := json.NewDecoder(limited).Decode(&receipt); err != nil {
		return Receipt{}, fmt.Errorf("decode external adapter receipt: %w", err)
	}
	if receipt.ReceivedAtMS <= 0 {
		receipt.ReceivedAtMS = time.Now().UnixMilli()
	}
	return receipt, nil
}

func ValidateReceipt(receipt Receipt) error {
	switch receipt.State {
	case ReceiptPending, ReceiptSucceeded, ReceiptFailed, ReceiptReconcile:
	default:
		return errors.New("external adapter receipt has an unknown state")
	}
	if strings.TrimSpace(receipt.ProviderRequestID) == "" {
		return errors.New("external adapter receipt has no provider request ID")
	}
	if strings.TrimSpace(receipt.AuthorityQuery) == "" {
		return errors.New("external adapter receipt has no authoritative query")
	}
	if strings.TrimSpace(receipt.EvidenceBoundary) == "" {
		return errors.New("external adapter receipt has no evidence boundary")
	}
	if receipt.State == ReceiptSucceeded &&
		strings.TrimSpace(receipt.FinalFactID) == "" {
		return errors.New("succeeded external fact has no final fact ID")
	}
	return nil
}
