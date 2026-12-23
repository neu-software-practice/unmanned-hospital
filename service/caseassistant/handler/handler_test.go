package handler

import (
	"context"
	"testing"

	"github.com/bytedance/gopkg/cloud/metainfo"
	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/caseassistant/biz"
)

type handlerCaseStore struct {
	actor string
}

type patientArchiveStore struct {
	biz.ArchiveStore
	patientID string
}

func (s *patientArchiveStore) ListPatientArchives(
	_ context.Context, patientID string, _, _ int32,
) ([]*ca.ArchiveDTO, error) {
	s.patientID = patientID
	return []*ca.ArchiveDTO{{ArchiveId: "ARC_1"}}, nil
}

func (s *handlerCaseStore) CreateCase(
	_ context.Context, item *ca.InpatientCaseDTO, actor, _, _ string,
) (*ca.InpatientCaseDTO, error) {
	s.actor = actor
	out := *item
	out.CaseNo = "CASE_STORED"
	return &out, nil
}

func TestPatientArchiveHandlerUsesTrustedPatientIdentity(t *testing.T) {
	archives := &patientArchiveStore{}
	h := New(biz.NewService(biz.Dependencies{Archives: archives}))
	ctx := metainfo.WithPersistentValue(context.Background(), "x-patient-id", "P_TRUSTED")
	resp, err := h.ListPatientArchives(ctx, &ca.ListPatientArchivesReq{PatientId: "P_FORGED"})
	if err != nil || resp.Base.Code != 0 || archives.patientID != "P_TRUSTED" {
		t.Fatalf("patient archives = %+v, %v; patient=%q", resp, err, archives.patientID)
	}
}
func (*handlerCaseStore) GetCase(context.Context, string) (*ca.InpatientCaseDTO, error) {
	return nil, errno.ErrNotFound
}
func (*handlerCaseStore) GetCaseByPatient(context.Context, string) (*ca.InpatientCaseDTO, error) {
	return nil, errno.ErrNotFound
}
func (*handlerCaseStore) ListCases(context.Context, string, int32, int32) ([]*ca.InpatientCaseDTO, error) {
	return []*ca.InpatientCaseDTO{}, nil
}
func (*handlerCaseStore) UpdateCase(
	context.Context, string, int64, *ca.CaseProfile, map[string]string, []string, string, string, string,
) (*ca.InpatientCaseDTO, error) {
	return nil, errno.ErrNotFound
}
func (*handlerCaseStore) SaveImportCandidate(
	context.Context, *ca.ImportCandidateDTO, string, string,
) (*ca.ImportCandidateDTO, error) {
	return nil, errno.ErrNotFound
}
func (*handlerCaseStore) GetImportCandidate(context.Context, string) (*ca.ImportCandidateDTO, error) {
	return nil, errno.ErrNotFound
}
func (*handlerCaseStore) DiscardImportCandidate(context.Context, string, string, string, string) error {
	return errno.ErrNotFound
}
func (*handlerCaseStore) AcceptImportCandidate(
	context.Context, string, string, int64, *ca.CaseProfile, map[string]string, []string, string, string, string,
) (*ca.InpatientCaseDTO, error) {
	return nil, errno.ErrNotFound
}

func TestHandlerUsesTrustedGatewayIdentityAndMapsBusinessErrors(t *testing.T) {
	store := &handlerCaseStore{}
	h := New(biz.NewService(biz.Dependencies{Cases: store}))
	ctx := metainfo.WithPersistentValue(context.Background(), "x-doctor-id", "DOC_TRUSTED")
	resp, err := h.CreateCase(ctx, &ca.CreateCaseReq{
		PatientId: "P1",
		DoctorId:  "DOC_FORGED",
		RequestId: "REQ_1",
		Reason:    "建档",
		Profile:   &ca.CaseProfile{PatientId: "P1", DisplayName: "患者"},
	})
	if err != nil || resp.Base.Code != 0 || store.actor != "DOC_TRUSTED" {
		t.Fatalf("create case = %+v, %v; actor=%q", resp, err, store.actor)
	}
	missing, err := h.GetCase(ctx, &ca.GetCaseReq{CaseNo: "missing"})
	if err != nil || missing.Base.Code != 40401 {
		t.Fatalf("missing case = %+v, %v", missing, err)
	}
}
