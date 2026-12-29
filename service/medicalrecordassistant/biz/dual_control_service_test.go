package biz

import (
	"context"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type recordingDualControlStore struct {
	created     *mra.DualControlApprovalDTO
	actorID     string
	requestID   string
	createCalls int
}

func (s *recordingDualControlStore) CreateDualControlApproval(
	_ context.Context, item *mra.DualControlApprovalDTO, actorID, requestID string,
) (*mra.DualControlApprovalDTO, error) {
	s.createCalls++
	s.created = item
	s.actorID, s.requestID = actorID, requestID
	return item, nil
}

func (s *recordingDualControlStore) GetDualControlApproval(
	context.Context, string,
) (*mra.DualControlApprovalDTO, error) {
	return nil, errno.ErrNotFound
}

func (s *recordingDualControlStore) DecideDualControlApproval(
	context.Context, string, int64, string, string, string, string, int64,
) (*mra.DualControlApprovalDTO, error) {
	return nil, errno.ErrNotFound
}

func (s *recordingDualControlStore) MarkDualControlApprovalApplied(
	context.Context, string, string, string,
) (*mra.DualControlApprovalDTO, error) {
	return nil, errno.ErrNotFound
}

func TestCreateDualControlApprovalBindsWardToTargetResource(t *testing.T) {
	encounters := &patientEncounterStore{encounter: &mra.EncounterDTO{
		EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_A",
	}}
	tests := []struct {
		name    string
		action  string
		wardID  string
		payload string
		wantErr bool
	}{
		{
			name:    "global price rule allows empty ward",
			action:  approvalPricePublish,
			wardID:  "",
			payload: `{"item_code":"BED_FEE","ward_id":""}`,
		},
		{
			name:    "ward price rule accepts matching ward",
			action:  approvalPricePublish,
			wardID:  "WARD_A",
			payload: `{"item_code":"BED_FEE","ward_id":"WARD_A"}`,
		},
		{
			name:    "price rule rejects mismatched ward",
			action:  approvalPricePublish,
			wardID:  "WARD_A",
			payload: `{"item_code":"BED_FEE","ward_id":"WARD_B"}`,
			wantErr: true,
		},
		{
			name:    "price rule rejects empty payload ward with ward scope",
			action:  approvalPricePublish,
			wardID:  "WARD_A",
			payload: `{"item_code":"BED_FEE","ward_id":""}`,
			wantErr: true,
		},
		{
			name:    "price rule requires payload ward",
			action:  approvalPricePublish,
			wardID:  "",
			payload: `{"item_code":"BED_FEE"}`,
			wantErr: true,
		},
		{
			name:    "non-object payload is rejected",
			action:  approvalPricePublish,
			wardID:  "",
			payload: `[]`,
			wantErr: true,
		},
		{
			name:    "refund approval requires non-empty ward",
			action:  approvalInpatientRefund,
			wardID:  "",
			payload: `{"billing_order_no":"ORDER_1","encounter_no":"ENC_1"}`,
			wantErr: true,
		},
		{
			name:    "refund approval rejects mismatched ward",
			action:  approvalInpatientRefund,
			wardID:  "WARD_B",
			payload: `{"billing_order_no":"ORDER_1","encounter_no":"ENC_1"}`,
			wantErr: true,
		},
		{
			name:    "charge adjustment rejects missing encounter",
			action:  approvalPriceAdjust,
			wardID:  "WARD_A",
			payload: `{"charge_id":"CHARGE_1"}`,
			wantErr: true,
		},
		{
			name:    "charge adjustment binds ward to encounter",
			action:  approvalPriceAdjust,
			wardID:  "WARD_A",
			payload: `{"charge_id":"CHARGE_1","encounter_no":"ENC_1"}`,
		},
		{
			name:    "refund binds ward to encounter",
			action:  approvalInpatientRefund,
			wardID:  "WARD_A",
			payload: `{"billing_order_no":"ORDER_1","encounter_no":"ENC_1"}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &recordingDualControlStore{}
			permission := "PRICE_MANAGE"
			resourceType := "inpatient_price_rule"
			switch tc.action {
			case approvalPriceAdjust:
				resourceType = "inpatient_charge"
			case approvalInpatientRefund:
				permission = "BILLING_MANAGE"
				resourceType = "billing_order"
			}
			service := NewService(Dependencies{
				Encounters: encounters,
				Organization: staffAuthorizationStub{
					kind: "CASHIER", permission: permission,
				},
				DualControl: store,
			})
			resp, err := service.CreateDualControlApproval(
				t.Context(), &mra.CreateDualControlApprovalReq{
					Action: tc.action, ResourceType: resourceType, ResourceId: "RES_1",
					PayloadJson: tc.payload, Reason: "测试双人审批",
					RequestId: "REQ_DUAL_CONTROL", OperatorId: "CASHIER_1", WardId: tc.wardID,
				},
			)
			if tc.wantErr {
				if errno.CodeOf(err) != errno.ErrInvalidParam.Code || store.createCalls != 0 {
					t.Fatalf("error=%v storeCalls=%d, want invalid param without creation",
						err, store.createCalls)
				}
				return
			}
			if err != nil || resp == nil || resp.Approval == nil {
				t.Fatalf("response=%+v err=%v", resp, err)
			}
			if store.created == nil || store.created.WardId != tc.wardID ||
				store.created.PayloadHash == "" || store.actorID != "CASHIER_1" ||
				store.requestID != "REQ_DUAL_CONTROL" {
				t.Fatalf("created=%+v actor=%q request=%q",
					store.created, store.actorID, store.requestID)
			}
		})
	}
}
