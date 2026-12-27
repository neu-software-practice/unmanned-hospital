package handler

import (
	"context"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
)

// BillingLedgerClient adapts only the generic master-ledger RPCs. Inpatient
// pricing, charges, adjustments and settlement snapshots stay in medicalrecordassistant.
type BillingLedgerClient struct {
	client billingservice.Client
}

func NewBillingLedgerClient(client billingservice.Client) *BillingLedgerClient {
	return &BillingLedgerClient{client: client}
}

func (c *BillingLedgerClient) CreateAndSettleOrder(
	ctx context.Context, req *billing.CreateAndSettleOrderReq,
) (*billing.OrderResp, error) {
	return c.client.CreateAndSettleOrder(ctx, req)
}

func (c *BillingLedgerClient) RefundOrder(
	ctx context.Context, req *billing.RefundOrderReq,
) (*billing.OrderResp, error) {
	return c.client.RefundOrder(ctx, req)
}

func (c *BillingLedgerClient) CancelOrder(
	ctx context.Context, req *billing.CancelOrderReq,
) (*billing.OrderResp, error) {
	return c.client.CancelOrder(ctx, req)
}

func (c *BillingLedgerClient) ListOrders(
	ctx context.Context, req *billing.ListOrdersReq,
) (*billing.ListOrdersResp, error) {
	return c.client.ListOrders(ctx, req)
}
