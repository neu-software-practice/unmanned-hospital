package biz

import (
	"context"
	"errors"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type fakeEncounterStore struct {
	admitCalls   int
	admitted     *mra.EncounterDTO
	getCalls     int
	getEncounter *mra.EncounterDTO
}

func (s *fakeEncounterStore) AdmitPatient(
	_ context.Context, item *mra.EncounterDTO, _, _, _ string,
) (*mra.EncounterDTO, error) {
	s.admitCalls++
	out := *item
	out.EncounterNo = "ENC_STORED"
	s.admitted = &out
	return &out, nil
}
func (s *fakeEncounterStore) GetEncounter(context.Context, string) (*mra.EncounterDTO, error) {
	s.getCalls++
	return s.getEncounter, nil
}
func (s *fakeEncounterStore) ListEncounters(
	context.Context, string, string, string, int32, int32,
) ([]*mra.EncounterDTO, error) {
	return []*mra.EncounterDTO{}, nil
}
func (s *fakeEncounterStore) UpdateEncounter(
	context.Context, string, int64, string, string, string, string, string, string, string, string,
) (*mra.EncounterDTO, error) {
	return nil, nil
}
func (s *fakeEncounterStore) TransferBed(
	context.Context, string, string, string, int64, string, string,
) (*mra.EncounterDTO, error) {
	return nil, nil
}
func (s *fakeEncounterStore) DischargeEncounter(
	context.Context, string, string, int64, int64, string, string,
) (*mra.EncounterDTO, error) {
	return nil, nil
}
func (s *fakeEncounterStore) ListEncounterEvents(
	context.Context, string, string, int32, int32,
) ([]*mra.EncounterEventDTO, error) {
	return []*mra.EncounterEventDTO{}, nil
}

type fakeEncounterAccess struct {
	AccessStore
	requireEncounterAccess func(context.Context, string, string) error
	auditCalls             int
}

func (s *fakeEncounterAccess) RequireEncounterAccess(
	ctx context.Context, doctorID, encounterNo string,
) error {
	return s.requireEncounterAccess(ctx, doctorID, encounterNo)
}

func (s *fakeEncounterAccess) AuditAccess(
	context.Context, string, string, string, string, string,
) error {
	s.auditCalls++
	return nil
}

func TestLegacyAdmissionCannotBypassPreAdmissionWorkflow(t *testing.T) {
	store := &fakeEncounterStore{}
	s := NewService(Dependencies{Encounters: store})

	_, err := s.AdmitPatient(t.Context(), &mra.AdmitPatientReq{
		CaseNo:                     "CASE_1",
		WardId:                     "WARD_1",
		BedId:                      "BED_1",
		AttendingDoctorId:          "DOC_1",
		ResponsibleNursingResource: "模拟护理员 A",
		NursingLevel:               "LEVEL_2",
		ConditionLevel:             "STABLE",
		ChiefComplaint:             "胸闷",
		AdmissionDiagnosis:         "待查",
		EffectiveAdmittedAtMs:      1234,
		Reason:                     "入院登记",
		RequestId:                  "REQ_ADMIT",
		DoctorId:                   "DOC_1",
	})
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code || store.admitCalls != 0 {
		t.Fatalf("legacy admission error=%v calls=%d, want invalid parameter and no write", err, store.admitCalls)
	}
}

func TestTransferAndDischargeRequireVersionAndReason(t *testing.T) {
	store := &fakeEncounterStore{}
	s := NewService(Dependencies{Encounters: store})
	if _, err := s.TransferBed(t.Context(), &mra.TransferBedReq{
		EncounterNo: "ENC_1",
		BedId:       "BED_2",
		RequestId:   "REQ",
		DoctorId:    "DOC_1",
	}); err == nil {
		t.Fatal("transfer without version/reason was accepted")
	}
	if _, err := s.DischargeEncounter(t.Context(), &mra.DischargeEncounterReq{
		EncounterNo:     "ENC_1",
		ExpectedVersion: 1,
		RequestId:       "REQ",
		DoctorId:        "DOC_1",
	}); err == nil {
		t.Fatal("discharge without reason was accepted")
	}
}

func TestGetEncounterReturnsBeforeReadingOrAuditingWhenUnauthorized(t *testing.T) {
	accessErr := errors.New("encounter access denied")
	encounters := &fakeEncounterStore{
		getEncounter: &mra.EncounterDTO{EncounterNo: "ENC_1"},
	}
	access := &fakeEncounterAccess{
		requireEncounterAccess: func(_ context.Context, doctorID, encounterNo string) error {
			if doctorID != "DOC_1" || encounterNo != "ENC_1" {
				t.Fatalf("unexpected access check: doctor=%q encounter=%q", doctorID, encounterNo)
			}
			return accessErr
		},
	}
	s := NewService(Dependencies{Encounters: encounters, Access: access})

	resp, err := s.GetEncounter(t.Context(), &mra.GetEncounterReq{
		EncounterNo: "ENC_1",
		DoctorId:    "DOC_1",
	})

	if !errors.Is(err, accessErr) {
		t.Fatalf("GetEncounter error = %v, want %v", err, accessErr)
	}
	if resp != nil {
		t.Fatalf("GetEncounter response = %+v, want nil", resp)
	}
	if encounters.getCalls != 0 {
		t.Fatalf("GetEncounter read encounter %d times after access denial", encounters.getCalls)
	}
	if access.auditCalls != 0 {
		t.Fatalf("GetEncounter recorded %d successful reads after access denial", access.auditCalls)
	}
}

func TestGetEncounterReadsAndAuditsWhenAuthorized(t *testing.T) {
	encounter := &mra.EncounterDTO{EncounterNo: "ENC_1"}
	encounters := &fakeEncounterStore{getEncounter: encounter}
	access := &fakeEncounterAccess{
		requireEncounterAccess: func(_ context.Context, doctorID, encounterNo string) error {
			if doctorID != "DOC_1" || encounterNo != "ENC_1" {
				t.Fatalf("unexpected access check: doctor=%q encounter=%q", doctorID, encounterNo)
			}
			return nil
		},
	}
	s := NewService(Dependencies{Encounters: encounters, Access: access})

	resp, err := s.GetEncounter(t.Context(), &mra.GetEncounterReq{
		EncounterNo: "ENC_1",
		DoctorId:    "DOC_1",
	})

	if err != nil {
		t.Fatal(err)
	}
	if resp.Encounter != encounter {
		t.Fatalf("GetEncounter response = %+v, want encounter %+v", resp.Encounter, encounter)
	}
	if encounters.getCalls != 1 {
		t.Fatalf("GetEncounter read encounter %d times, want 1", encounters.getCalls)
	}
	if access.auditCalls != 1 {
		t.Fatalf("GetEncounter audited %d times, want 1", access.auditCalls)
	}
}

var _ EncounterStore = (*fakeEncounterStore)(nil)
