package biz

import (
	"context"
	"errors"
	"testing"
	"time"

	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
)

type fakeEncounterStore struct {
	admitCalls   int
	admitted     *ca.EncounterDTO
	getCalls     int
	getEncounter *ca.EncounterDTO
}

func (s *fakeEncounterStore) AdmitPatient(
	_ context.Context, item *ca.EncounterDTO, _, _, _ string,
) (*ca.EncounterDTO, error) {
	s.admitCalls++
	out := *item
	out.EncounterNo = "ENC_STORED"
	s.admitted = &out
	return &out, nil
}
func (s *fakeEncounterStore) GetEncounter(context.Context, string) (*ca.EncounterDTO, error) {
	s.getCalls++
	return s.getEncounter, nil
}
func (s *fakeEncounterStore) ListEncounters(
	context.Context, string, string, string, int32, int32,
) ([]*ca.EncounterDTO, error) {
	return []*ca.EncounterDTO{}, nil
}
func (s *fakeEncounterStore) UpdateEncounter(
	context.Context, string, int64, string, string, string, string, string, string, string, string,
) (*ca.EncounterDTO, error) {
	return nil, nil
}
func (s *fakeEncounterStore) TransferBed(
	context.Context, string, string, string, int64, string, string,
) (*ca.EncounterDTO, error) {
	return nil, nil
}
func (s *fakeEncounterStore) DischargeEncounter(
	context.Context, string, string, int64, int64, string, string,
) (*ca.EncounterDTO, error) {
	return nil, nil
}
func (s *fakeEncounterStore) ListEncounterEvents(
	context.Context, string, string, int32, int32,
) ([]*ca.EncounterEventDTO, error) {
	return []*ca.EncounterEventDTO{}, nil
}

type fakeCareStore struct {
	created *ca.CareTaskDTO
}

func (s *fakeCareStore) CreateCareSource(
	context.Context, *ca.CareSourceDTO, string, string,
) (*ca.CareSourceDTO, error) {
	return nil, nil
}
func (s *fakeCareStore) UpdateCareSource(
	context.Context, string, string, []string, bool, string, string, string,
) (*ca.CareSourceDTO, error) {
	return nil, nil
}
func (s *fakeCareStore) ListCareSources(
	context.Context, string, bool, int32, int32,
) ([]*ca.CareSourceDTO, error) {
	return []*ca.CareSourceDTO{}, nil
}
func (s *fakeCareStore) CreateCareTask(
	_ context.Context, item *ca.CareTaskDTO, _, _ string,
) (*ca.CareTaskDTO, error) {
	out := *item
	out.TaskId = "TASK_STORED"
	out.SourceName = "护理设备 D-01"
	out.SourceType = "DEVICE"
	out.Demo = true
	s.created = &out
	return &out, nil
}
func (s *fakeCareStore) ConfirmCareTask(
	context.Context, string, string, string,
) (*ca.CareTaskDTO, error) {
	return &ca.CareTaskDTO{Status: taskCompleted}, nil
}
func (s *fakeCareStore) ListCareTasks(
	context.Context, string, string, string, int32, int32,
) ([]*ca.CareTaskDTO, error) {
	return []*ca.CareTaskDTO{}, nil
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

func TestAdmitPatientStartsInHospitalWithSeparateRecordedTime(t *testing.T) {
	store := &fakeEncounterStore{}
	s := NewService(Dependencies{Encounters: store})
	s.now = func() time.Time { return time.UnixMilli(1_700_000_000_000) }
	s.id = func(prefix string) string { return prefix + "TEST" }

	resp, err := s.AdmitPatient(t.Context(), &ca.AdmitPatientReq{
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
	if err != nil {
		t.Fatal(err)
	}
	if store.admitCalls != 1 ||
		resp.Encounter.EncounterNo != "ENC_STORED" ||
		resp.Encounter.Status != "IN_HOSPITAL" ||
		resp.Encounter.AdmittedAtMs != 1234 ||
		resp.Encounter.RecordedAtMs != 1_700_000_000_000 ||
		resp.Encounter.Version != 1 {
		t.Fatalf("unexpected admitted encounter: %+v calls=%d", resp.Encounter, store.admitCalls)
	}
}

func TestTransferAndDischargeRequireVersionAndReason(t *testing.T) {
	store := &fakeEncounterStore{}
	s := NewService(Dependencies{Encounters: store})
	if _, err := s.TransferBed(t.Context(), &ca.TransferBedReq{
		EncounterNo: "ENC_1",
		BedId:       "BED_2",
		RequestId:   "REQ",
		DoctorId:    "DOC_1",
	}); err == nil {
		t.Fatal("transfer without version/reason was accepted")
	}
	if _, err := s.DischargeEncounter(t.Context(), &ca.DischargeEncounterReq{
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
		getEncounter: &ca.EncounterDTO{EncounterNo: "ENC_1"},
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

	resp, err := s.GetEncounter(t.Context(), &ca.GetEncounterReq{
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
	encounter := &ca.EncounterDTO{EncounterNo: "ENC_1"}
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

	resp, err := s.GetEncounter(t.Context(), &ca.GetEncounterReq{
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

func TestCreateCareTaskDispatchesImmediately(t *testing.T) {
	store := &fakeCareStore{}
	s := NewService(Dependencies{Care: store})
	s.now = func() time.Time { return time.UnixMilli(1_700_000_000_000) }
	s.id = func(prefix string) string { return prefix + "TEST" }

	resp, err := s.CreateCareTask(t.Context(), &ca.CreateCareTaskReq{
		EncounterNo:  "ENC_1",
		TaskName:     "采集生命体征",
		Requirements: "体温、心率、血压",
		TaskKind:     "VITAL_SIGNS",
		Priority:     "NORMAL",
		DueAtMs:      1_700_000_100_000,
		SourceId:     "CARE_1",
		RequestId:    "REQ_TASK",
		DoctorId:     "DOC_1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Task.Status != taskDispatched ||
		resp.Task.DispatchedBy != "DOC_1" ||
		resp.Task.DispatchedAtMs != 1_700_000_000_000 ||
		!resp.Task.Demo {
		t.Fatalf("unexpected care task: %+v", resp.Task)
	}
}

func TestConfirmCompletedCareTaskRemainsCompleted(t *testing.T) {
	store := &fakeCareStore{}
	s := NewService(Dependencies{Care: store})
	resp, err := s.ConfirmCareTask(t.Context(), &ca.ConfirmCareTaskReq{
		TaskId:    "TASK_1",
		RequestId: "REQ_DONE",
		DoctorId:  "DOC_1",
	})
	if err != nil || resp.Task.Status != taskCompleted {
		t.Fatalf("confirm = %+v, %v", resp, err)
	}
}

var _ EncounterStore = (*fakeEncounterStore)(nil)
var _ CareStore = (*fakeCareStore)(nil)
