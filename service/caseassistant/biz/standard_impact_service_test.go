package biz

import (
	"context"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
)

type standardImpactOrganizationStub struct {
	OrganizationStore
	impact *ca.WardStandardImpactDTO
}

func (s standardImpactOrganizationStub) PreviewWardStandardImpact(
	context.Context, string,
) (*ca.WardStandardImpactDTO, error) {
	item := *s.impact
	return &item, nil
}

type standardImpactEncounterStub struct {
	EncounterStore
	encounters []*ca.EncounterDTO
}

func (s standardImpactEncounterStub) ListEncounters(
	_ context.Context, _, status, _ string, _, _ int32,
) ([]*ca.EncounterDTO, error) {
	out := []*ca.EncounterDTO{}
	for _, encounter := range s.encounters {
		if encounter.Status == status {
			out = append(out, encounter)
		}
	}
	return out, nil
}

func TestWardStandardImpactUsesBillingChargeAuthority(t *testing.T) {
	billingClient := &inpatientBillingRecorder{
		list: &ca.ListInpatientBillingResp{
			Base: &base.BaseResp{Code: 0},
			Charges: []*ca.InpatientChargeDTO{
				{ChargeId: "CHARGE_1", Status: "ACTIVE", AmountCents: 1200},
				{ChargeId: "CHARGE_2", Status: "ACTIVE", AmountCents: 1800},
			},
		},
	}
	service := NewService(Dependencies{
		Organization: standardImpactOrganizationStub{
			impact: &ca.WardStandardImpactDTO{
				StandardId: "STD_1", WardId: "WARD_1",
				ActiveEncounters: 1, ActiveNursingTasks: 4,
				ActiveCharges: 0, EstimatedImpactAmountCents: 0,
			},
		},
		Encounters: standardImpactEncounterStub{encounters: []*ca.EncounterDTO{{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
			Status: "IN_HOSPITAL",
		}}},
		InpatientBilling: billingClient,
	})

	response, err := service.PreviewWardStandardImpact(
		t.Context(), &ca.PreviewWardStandardImpactReq{
			StandardId: "STD_1", OperatorId: "TECH_ADMIN",
		},
	)
	if err != nil {
		t.Fatalf("preview impact: %v", err)
	}
	if response.Impact.ActiveCharges != 2 ||
		response.Impact.EstimatedImpactAmountCents != 3000 ||
		response.Impact.ActiveNursingTasks != 4 {
		t.Fatalf("ward impact=%+v", response.Impact)
	}
}
