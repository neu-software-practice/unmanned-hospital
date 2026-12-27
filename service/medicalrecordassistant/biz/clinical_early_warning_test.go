package biz

import (
	"context"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

type earlyWarningClinicalStore struct {
	ClinicalWorkflowStore
	observations []*mra.InpatientObservationDTO
	recorded     []*mra.InpatientObservationDTO
}

func (s *earlyWarningClinicalStore) ListInpatientObservations(
	_ context.Context, _, _, _ string, limit, offset int32,
) ([]*mra.InpatientObservationDTO, error) {
	start := int(offset)
	if start >= len(s.observations) {
		return []*mra.InpatientObservationDTO{}, nil
	}
	end := min(start+int(limit), len(s.observations))
	return s.observations[start:end], nil
}

func TestEarlyWarningScorePaginatesPastUnrelatedRecentObservations(t *testing.T) {
	at := int64(100_003)
	observations := make([]*mra.InpatientObservationDTO, 0, 105)
	unrelatedCodes := []string{
		"PAIN_SCORE", "WEIGHT_KG", "HEIGHT_CM", "BMI", "BLOOD_GLUCOSE_OTHER",
	}
	for index := range 100 {
		observations = append(observations, &mra.InpatientObservationDTO{
			Code:         unrelatedCodes[index%len(unrelatedCodes)],
			NumericValue: 0, HasNumericValue: true,
			MeasuredAtMs: at - int64(index),
		})
	}
	observations = append(observations,
		&mra.InpatientObservationDTO{Code: "TEMPERATURE_C", NumericValue: 39.2, HasNumericValue: true, MeasuredAtMs: at - 200},
		&mra.InpatientObservationDTO{Code: "HEART_RATE", NumericValue: 135, HasNumericValue: true, MeasuredAtMs: at - 200},
		&mra.InpatientObservationDTO{Code: "RESPIRATORY_RATE", NumericValue: 26, HasNumericValue: true, MeasuredAtMs: at - 200},
		&mra.InpatientObservationDTO{Code: "SPO2", NumericValue: 90, HasNumericValue: true, MeasuredAtMs: at - 200},
		&mra.InpatientObservationDTO{Code: "SBP", NumericValue: 85, HasNumericValue: true, MeasuredAtMs: at - 200},
	)
	service := NewService(Dependencies{
		Clinical: &earlyWarningClinicalStore{observations: observations},
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		Organization: earlyWarningOrganizationStore{
			task: &mra.NursingTaskDTO{TaskId: "TASK_EWS_2"},
		},
	})

	response, err := service.CalculateInpatientEarlyWarningScore(
		t.Context(), &mra.CalculateInpatientEarlyWarningScoreReq{
			EncounterNo: "ENC_1", AtMs: at, RequestId: "REQ_EWS_PAGED",
			DoctorId: "DOC_1",
		},
	)
	if err != nil || response.TotalScore != 15 || response.RiskLevel != "CRITICAL" {
		t.Fatalf("early warning response=%+v err=%v", response, err)
	}
}

func TestFluidBalanceSumsEveryObservationInRequestedInterval(t *testing.T) {
	observations := make([]*mra.InpatientObservationDTO, 0, 101)
	for index := range 100 {
		observations = append(observations, &mra.InpatientObservationDTO{
			Category: "OUTPUT", Code: "URINE_ML", NumericValue: 10,
			HasNumericValue: true, MeasuredAtMs: int64(190 - index),
		})
	}
	observations = append(observations, &mra.InpatientObservationDTO{
		Category: "INTAKE", Code: "ORAL_ML", NumericValue: 500,
		HasNumericValue: true, MeasuredAtMs: 100,
	})
	service := NewService(Dependencies{
		Clinical: &earlyWarningClinicalStore{observations: observations},
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		Organization: earlyWarningOrganizationStore{
			task: &mra.NursingTaskDTO{TaskId: "TASK_UNUSED"},
		},
	})

	response, err := service.GetInpatientFluidBalance(
		t.Context(), &mra.GetInpatientFluidBalanceReq{
			EncounterNo: "ENC_1", FromMs: 1, ToMs: 200, DoctorId: "DOC_1",
		},
	)
	if err != nil || response.IntakeMl != 500 || response.OutputMl != 1000 ||
		response.BalanceMl != -500 || response.EntryCount != 101 ||
		response.Truncated {
		t.Fatalf("fluid balance response=%+v err=%v", response, err)
	}
}

func (s *earlyWarningClinicalStore) RecordInpatientObservation(
	_ context.Context, item *mra.InpatientObservationDTO, _, _ string,
) (*mra.InpatientObservationDTO, error) {
	copyItem := *item
	s.recorded = append(s.recorded, &copyItem)
	return &copyItem, nil
}

type earlyWarningOrganizationStore struct {
	OrganizationStore
	task      *mra.NursingTaskDTO
	requestID *string
}

func (earlyWarningOrganizationStore) GetStaffAuthorization(
	context.Context, string, string, string, string, int64,
) (bool, []string, *mra.StaffCredentialDTO, error) {
	return true, []string{"test"}, &mra.StaffCredentialDTO{}, nil
}

func (s earlyWarningOrganizationStore) FindNursingTaskByRequest(
	_ context.Context, requestID string,
) (*mra.NursingTaskDTO, error) {
	if s.requestID != nil {
		*s.requestID = requestID
	}
	item := *s.task
	return &item, nil
}

func TestEarlyWarningScoreReturnsGeneratedNursingTaskID(t *testing.T) {
	at := int64(10_003)
	lookupRequestID := ""
	clinical := &earlyWarningClinicalStore{
		observations: []*mra.InpatientObservationDTO{
			{Code: "TEMPERATURE_C", NumericValue: 39.2, HasNumericValue: true, MeasuredAtMs: at},
			{Code: "HEART_RATE", NumericValue: 135, HasNumericValue: true, MeasuredAtMs: at},
			{Code: "RESPIRATORY_RATE", NumericValue: 26, HasNumericValue: true, MeasuredAtMs: at},
			{Code: "SPO2", NumericValue: 90, HasNumericValue: true, MeasuredAtMs: at},
			{Code: "SBP", NumericValue: 85, HasNumericValue: true, MeasuredAtMs: at},
		},
	}
	service := NewService(Dependencies{
		Clinical: clinical,
		Encounters: &patientEncounterStore{encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", PatientId: "P1", WardId: "WARD_1",
		}},
		Organization: earlyWarningOrganizationStore{
			task:      &mra.NursingTaskDTO{TaskId: "TASK_EWS_1"},
			requestID: &lookupRequestID,
		},
	})

	response, err := service.CalculateInpatientEarlyWarningScore(
		t.Context(), &mra.CalculateInpatientEarlyWarningScoreReq{
			EncounterNo: "ENC_1", AtMs: at, RequestId: "REQ_EWS_1",
			DoctorId: "DOC_1",
		},
	)
	if err != nil {
		t.Fatalf("calculate early warning score: %v", err)
	}
	if response.TaskId != "TASK_EWS_1" || len(clinical.recorded) != 1 ||
		lookupRequestID != "REQ_EWS_1:ews:observation" {
		t.Fatalf("early warning response=%+v recorded=%+v", response, clinical.recorded)
	}
}
