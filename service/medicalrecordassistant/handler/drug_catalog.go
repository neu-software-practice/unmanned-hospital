package handler

import (
	"context"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
)

type drugCatalogClient struct {
	client pharmacyservice.Client
}

func NewDrugCatalogClient(client pharmacyservice.Client) *drugCatalogClient {
	return &drugCatalogClient{client: client}
}

func (c *drugCatalogClient) QueryDrugSpecs(
	ctx context.Context, req *pharmacy.QueryDrugSpecsReq,
) (*pharmacy.QueryDrugSpecsResp, error) {
	return c.client.QueryDrugSpecs(ctx, req)
}

func (c *drugCatalogClient) DispenseDrugs(
	ctx context.Context, req *pharmacy.DispenseDrugsReq,
) (*pharmacy.DispenseDrugsResp, error) {
	return c.client.DispenseDrugs(ctx, req)
}

func (c *drugCatalogClient) CancelDispense(
	ctx context.Context, req *pharmacy.CancelDispenseReq,
) (*pharmacy.CancelDispenseResp, error) {
	return c.client.CancelDispense(ctx, req)
}
