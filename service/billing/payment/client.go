package payment

import (
	"bytes"
	"context"
	"encoding/json"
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
type Result struct {
	Status string `json:"status"`
	Trade  string `json:"trade_no,omitempty"`
}
type Client struct{ BaseURL string }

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
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", errno.ErrUpstreamTimeout
	}
	defer resp.Body.Close()
	var result Result
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&result) != nil {
		return "", errno.ErrInternal
	}
	if result.Status == "FAILED" {
		return "", errno.ErrInvalidParam.WithMsg("payment failed")
	}
	if result.Status != want {
		return "", errno.ErrInternal
	}
	return result.Trade, nil
}
