package authority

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

const checkPath = "/internal/authority/check"

type Check = biz.AuthorityRequest
type Decision = biz.AuthorityDecision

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

var _ biz.ScopedAuthority = (*Client)(nil)

func New(config Config) (*Client, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	if baseURL == "" {
		// A missing deployment endpoint is fail-closed: the agent process can
		// still serve health checks and manual inpatient workflows, while every
		// continuous-authorization check fails before any core action.
		return &Client{}, nil
	}
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return &Client{
		endpoint: baseURL + checkPath,
		token:    strings.TrimSpace(config.Token),
		http: &http.Client{
			Timeout: timeout,
		},
	}, nil
}

func (c *Client) CheckAuthority(
	ctx context.Context, check Check,
) (Decision, error) {
	if c == nil || c.http == nil || c.endpoint == "" {
		return Decision{}, errors.New("institutional authority client is unavailable")
	}
	if strings.TrimSpace(check.ActorID) == "" || strings.TrimSpace(check.Action) == "" {
		return Decision{}, errors.New("institutional authority check requires actor and action")
	}
	body, err := json.Marshal(check)
	if err != nil {
		return Decision{}, fmt.Errorf("encode institutional authority check: %w", err)
	}
	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, c.endpoint, bytes.NewReader(body),
	)
	if err != nil {
		return Decision{}, fmt.Errorf("build institutional authority request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return Decision{}, fmt.Errorf("institutional authority unavailable: %w", err)
	}
	defer resp.Body.Close()
	limited := io.LimitReader(resp.Body, 1<<20)
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, limited)
		return Decision{}, fmt.Errorf(
			"institutional authority returned HTTP %d", resp.StatusCode,
		)
	}
	var decision Decision
	if err := json.NewDecoder(limited).Decode(&decision); err != nil {
		return Decision{}, fmt.Errorf("decode institutional authority decision: %w", err)
	}
	if strings.TrimSpace(decision.AuthorityVersion) == "" {
		return Decision{}, errors.New("institutional authority response has no authority version")
	}
	if decision.CheckedAtMS <= 0 {
		return Decision{}, errors.New("institutional authority response has no checked_at_ms")
	}
	return decision, nil
}

func (c *Client) IsActive(
	ctx context.Context, actorID, responsibleDepartment string,
) (bool, error) {
	decision, err := c.CheckAuthority(ctx, Check{
		ActorID: actorID, ResponsibleDepartment: responsibleDepartment,
		Action: "LEGACY_AUTHORITY_CHECK", AtMS: time.Now().UnixMilli(),
	})
	return decision.Active, err
}
