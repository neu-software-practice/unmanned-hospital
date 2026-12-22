package payment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type Request struct {
	OrderNo string `json:"order_no"`
	Amount  int64  `json:"amount_cents"`
	Channel string `json:"channel,omitempty"`
	Patient string `json:"patient_id,omitempty"`
}

type result struct {
	Status string `json:"status"`
	Trade  string `json:"trade_no,omitempty"`
}

type Client struct {
	BaseURL    string
	HTTPClient *http.Client
}

func (c Client) Charge(ctx context.Context, r Request) (string, error) {
	trade, err := c.call(ctx, "charge", r, "SUCCESS")
	if err == nil && trade == "" {
		return "", errno.ErrInternal
	}
	return trade, err
}

func (c Client) Refund(ctx context.Context, r Request) error {
	_, err := c.call(ctx, "refund", r, "REFUNDED")
	return err
}

func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		return true
	}
	return false
}

func (c Client) call(ctx context.Context, path string, r Request, want string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	data, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/mockpay/"+path, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	hc := c.HTTPClient
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		if isTimeout(err) {
			return "", errno.ErrUpstreamTimeout
		}
		return "", errno.ErrInternal
	}
	defer resp.Body.Close()
	var res result
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&res) != nil {
		return "", errno.ErrInternal
	}
	if res.Status == "FAILED" {
		return "", errno.ErrInvalidParam.WithMsg("payment failed")
	}
	if res.Status != want {
		return "", errno.ErrInternal
	}
	return res.Trade, nil
}
