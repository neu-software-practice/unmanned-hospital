package biz

import (
	"context"
	"errors"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

type fakeEncounterStore struct {
	getCalls     int
	getEncounter *mra.EncounterDTO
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

func TestTransferRequiresVersionAndReason(t *testing.T) {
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
