package handler

import (
	"context"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
)

type recordImportClient struct {
	client recordservice.Client
	token  string
}

func NewRecordImportClient(client recordservice.Client, token string) *recordImportClient {
	return &recordImportClient{client: client, token: token}
}

func (c *recordImportClient) GetInpatientCaseImportSource(
	ctx context.Context, req *record.GetInpatientCaseImportSourceReq,
) (*record.GetInpatientCaseImportSourceResp, error) {
	ctx = metainfo.WithPersistentValue(ctx, "x-medicalrecordassistant-token", c.token)
	return c.client.GetInpatientCaseImportSource(ctx, req)
}
