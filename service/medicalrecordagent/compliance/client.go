package compliance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

type Config struct {
	BaseURL string
	Token   string
	Timeout time.Duration
}

type Client struct {
	endpoint string
	token    string
	http     *http.Client
}

var _ biz.ComplianceChecker = (*Client)(nil)

func New(config Config) (*Client, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	if baseURL == "" {
		return nil, errors.New("L3 compliance adapter base URL is required")
	}
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	return &Client{
		endpoint: baseURL + "/internal/agent/l3/compliance",
		token:    strings.TrimSpace(config.Token),
		http:     &http.Client{Timeout: timeout},
	}, nil
}

func (c *Client) CheckCompliance(
	ctx context.Context, request biz.L3ComplianceRequest,
) (biz.L3ComplianceDecision, error) {
	if c == nil || c.http == nil || c.endpoint == "" {
		return biz.L3ComplianceDecision{}, errors.New(
			"L3 compliance adapter is unavailable",
		)
	}
	body, err := json.Marshal(request)
	if err != nil {
		return biz.L3ComplianceDecision{}, fmt.Errorf(
			"encode L3 compliance request: %w", err,
		)
	}
	httpReq, err := http.NewRequestWithContext(
		ctx, http.MethodPost, c.endpoint, bytes.NewReader(body),
	)
	if err != nil {
		return biz.L3ComplianceDecision{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.token)
	}
	response, err := c.http.Do(httpReq)
	if err != nil {
		return biz.L3ComplianceDecision{}, fmt.Errorf(
			"L3 compliance adapter unavailable: %w", err,
		)
	}
	defer response.Body.Close()
	limited := io.LimitReader(response.Body, 1<<20)
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, limited)
		return biz.L3ComplianceDecision{}, fmt.Errorf(
			"L3 compliance adapter returned HTTP %d", response.StatusCode,
		)
	}
	var decision biz.L3ComplianceDecision
	if err := json.NewDecoder(limited).Decode(&decision); err != nil {
		return biz.L3ComplianceDecision{}, fmt.Errorf(
			"decode L3 compliance decision: %w", err,
		)
	}
	if strings.TrimSpace(decision.ComplianceID) == "" ||
		strings.TrimSpace(decision.EvidenceHash) == "" ||
		decision.CheckedAtMS <= 0 {
		return biz.L3ComplianceDecision{}, errors.New(
			"L3 compliance decision has no verifiable receipt",
		)
	}
	return decision, nil
}
