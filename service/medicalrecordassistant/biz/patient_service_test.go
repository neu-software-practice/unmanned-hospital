package biz

import (
	"context"
	"strings"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type patientEncounterStore struct {
	fakeEncounterStore
	encounter *mra.EncounterDTO
}

func (s *patientEncounterStore) GetEncounter(context.Context, string) (*mra.EncounterDTO, error) {
	return s.encounter, nil
}

type patientClinicalStore struct {
	record       *mra.InpatientRecordDTO
	transitioned *mra.InpatientRecordDTO
}

func (s *patientClinicalStore) CreateInpatientRecord(
	context.Context, *mra.InpatientRecordDTO, string, string, string, string,
) (*mra.InpatientRecordDTO, error) {
	return nil, nil
}
func (s *patientClinicalStore) GetInpatientRecord(
	context.Context, string,
) (*mra.InpatientRecordDTO, error) {
	return s.record, nil
}
func (s *patientClinicalStore) FindInpatientRecordByRequest(
	context.Context, string,
) (*mra.InpatientRecordDTO, error) {
	return nil, errno.ErrNotFound
}
func (s *patientClinicalStore) TransitionInpatientRecord(
	_ context.Context, recordID, action, nextStatus, reason, dataJSON, _ string,
	_ int64, _ int64, actorID, _ string,
) (*mra.InpatientRecordDTO, error) {
	s.transitioned = &mra.InpatientRecordDTO{
		RecordId: recordID, ResourceType: s.record.ResourceType, EncounterNo: s.record.EncounterNo,
		Status: nextStatus, DataJson: dataJSON, Version: s.record.Version + 1,
	}
	return s.transitioned, nil
}
func (s *patientClinicalStore) ListInpatientRecords(
	context.Context, string, string, string, string, string, int32, int32,
) ([]*mra.InpatientRecordDTO, error) {
	return nil, nil
}
func (s *patientClinicalStore) RecordInpatientObservation(
	context.Context, *mra.InpatientObservationDTO, string, string,
) (*mra.InpatientObservationDTO, error) {
	return nil, nil
}
func (s *patientClinicalStore) ListInpatientObservations(
	context.Context, string, string, string, int32, int32,
) ([]*mra.InpatientObservationDTO, error) {
	return nil, nil
}

func TestPatientRecordFilterNeverExposesClinicalOrDraftDischargeRecords(t *testing.T) {
	service := &Service{}
	records := []*mra.InpatientRecordDTO{
		{ResourceType: "ORDER", Status: "COMPLETED"},
		{ResourceType: "PATIENT_CONFIRMATION", Status: "DRAFT"},
		{ResourceType: "PATIENT_CONFIRMATION", Status: "PUBLISHED"},
		{ResourceType: "INFORMED_CONSENT", Status: "DRAFT"},
		{ResourceType: "INFORMED_CONSENT", Status: "PRESENTED"},
		{ResourceType: "INFORMED_CONSENT", Status: "CONFIRMED"},
		{ResourceType: "DISCHARGE_APPLICATION", Status: "REQUESTED"},
		{ResourceType: "DISCHARGE_APPLICATION", Status: "CONFIRMED"},
		{ResourceType: "CHARGE", Status: "ACTIVE"},
		{ResourceType: "PATIENT_SERVICE", Status: "PUBLISHED"},
	}
	filtered := service.filterPatientVisibleRecords(records)
	if len(filtered) != 6 {
		t.Fatalf("filtered records=%+v, want 6 patient-visible records", filtered)
	}
	for _, record := range filtered {
		if record.ResourceType == "ORDER" ||
			(record.ResourceType == "PATIENT_CONFIRMATION" && record.Status == "DRAFT") ||
			(record.ResourceType == "INFORMED_CONSENT" && record.Status == "DRAFT") ||
			(record.ResourceType == "DISCHARGE_APPLICATION" && record.Status == "REQUESTED") {
			t.Fatalf("patient-visible filter leaked %+v", record)
		}
	}
}

func TestObservationRiskAppliesServerRanges(t *testing.T) {
	abnormal, risk := observationRisk("HEART_RATE", 180, true, false, "NONE")
	if !abnormal || risk != "CRITICAL" {
		t.Fatalf("heart rate risk abnormal=%v risk=%q, want CRITICAL", abnormal, risk)
	}
	abnormal, risk = observationRisk("TEMPERATURE_C", 36.5, true, false, "NONE")
	if abnormal || risk != "NONE" {
		t.Fatalf("normal temperature abnormal=%v risk=%q", abnormal, risk)
	}
}

func TestPatientPortalCodecPreservesAbsentActiveEncounter(t *testing.T) {
	portal := &mra.PatientInpatientPortalDTO{PatientId: "P1"}
	encoded := make([]byte, portal.BLength())
	written := portal.FastWrite(encoded)
	decoded := mra.NewPatientInpatientPortalDTO()
	read, err := decoded.FastRead(encoded[:written])
	if err != nil {
		t.Fatalf("decode patient portal: %v", err)
	}
	if read != written {
		t.Fatalf("decoded %d bytes, want %d", read, written)
	}
	if decoded.ActiveEncounter != nil {
		t.Fatalf("absent active encounter decoded as %+v, want nil", decoded.ActiveEncounter)
	}
}

func TestHomepageCodecPreservesAbsentHomepage(t *testing.T) {
	response := &mra.GetHomepageResp{Base: errno.OkBaseResp()}
	encoded := make([]byte, response.BLength())
	written := response.FastWrite(encoded)
	decoded := mra.NewGetHomepageResp()
	read, err := decoded.FastRead(encoded[:written])
	if err != nil {
		t.Fatalf("decode homepage response: %v", err)
	}
	if read != written {
		t.Fatalf("decoded %d bytes, want %d", read, written)
	}
	if decoded.Homepage != nil {
		t.Fatalf("absent homepage decoded as %+v, want nil", decoded.Homepage)
	}
}

func TestPatientConfirmationRequiresOwnEncounter(t *testing.T) {
	records := &patientClinicalStore{
		record: &mra.InpatientRecordDTO{
			RecordId: "REC_CONFIRM", ResourceType: "PATIENT_CONFIRMATION",
			EncounterNo: "ENC_1", Status: "PUBLISHED", Version: 1,
			DataJson: `{"title":"知情确认"}`,
		},
	}
	encounters := &patientEncounterStore{
		encounter: &mra.EncounterDTO{EncounterNo: "ENC_1", PatientId: "P_OWNER"},
	}
	service := NewService(Dependencies{Clinical: records, Encounters: encounters})
	service.now = func() time.Time { return time.UnixMilli(1000) }

	_, err := service.RespondPatientRecord(t.Context(), &mra.RespondPatientRecordReq{
		PatientId: "P_OTHER", RecordId: "REC_CONFIRM", Action: "CONFIRM",
		Reason: "确认", RequestId: "REQ_OTHER",
	})
	if err == nil || records.transitioned != nil {
		t.Fatalf("cross-patient confirmation err=%v transitioned=%+v", err, records.transitioned)
	}

	response, err := service.RespondPatientRecord(t.Context(), &mra.RespondPatientRecordReq{
		PatientId: "P_OWNER", RecordId: "REC_CONFIRM", Action: "CONFIRM",
		Reason: "已阅读并确认", RequestId: "REQ_OWNER",
	})
	if err != nil || response.Record.Status != "CONFIRMED" ||
		!strings.Contains(response.Record.DataJson, `"patient_id":"P_OWNER"`) {
		t.Fatalf("confirmation response=%+v err=%v", response, err)
	}
}

func TestPatientCanConfirmOrRefusePresentedInformedConsent(t *testing.T) {
	for _, action := range []string{"CONFIRM", "REFUSE"} {
		t.Run(action, func(t *testing.T) {
			records := &patientClinicalStore{
				record: &mra.InpatientRecordDTO{
					RecordId: "CONSENT_1", ResourceType: "INFORMED_CONSENT",
					EncounterNo: "ENC_1", Status: "PRESENTED", Version: 2,
					DataJson: `{"consent_type":"SURGERY","statement":"同意手术"}`,
				},
			}
			encounters := &patientEncounterStore{
				encounter: &mra.EncounterDTO{EncounterNo: "ENC_1", PatientId: "P_OWNER"},
			}
			service := NewService(Dependencies{Clinical: records, Encounters: encounters})
			service.now = func() time.Time { return time.UnixMilli(1000) }

			response, err := service.RespondPatientRecord(t.Context(), &mra.RespondPatientRecordReq{
				PatientId: "P_OWNER", RecordId: "CONSENT_1", Action: action,
				Reason: "本人已阅读并作出选择", RequestId: "REQ_" + action,
			})
			want := "CONFIRMED"
			if action == "REFUSE" {
				want = "REFUSED"
			}
			if err != nil || response.Record.Status != want ||
				!strings.Contains(response.Record.DataJson, `"patient_id":"P_OWNER"`) ||
				!strings.Contains(response.Record.DataJson, `"action":"`+action+`"`) {
				t.Fatalf("consent response=%+v err=%v", response, err)
			}
		})
	}
}

func TestPatientCannotRespondToDraftInformedConsent(t *testing.T) {
	records := &patientClinicalStore{
		record: &mra.InpatientRecordDTO{
			RecordId: "CONSENT_DRAFT", ResourceType: "INFORMED_CONSENT",
			EncounterNo: "ENC_1", Status: "DRAFT", Version: 1,
		},
	}
	encounters := &patientEncounterStore{
		encounter: &mra.EncounterDTO{EncounterNo: "ENC_1", PatientId: "P_OWNER"},
	}
	service := NewService(Dependencies{Clinical: records, Encounters: encounters})
	_, err := service.RespondPatientRecord(t.Context(), &mra.RespondPatientRecordReq{
		PatientId: "P_OWNER", RecordId: "CONSENT_DRAFT", Action: "CONFIRM",
		Reason: "确认", RequestId: "REQ_DRAFT",
	})
	if err == nil || records.transitioned != nil {
		t.Fatalf("draft consent err=%v transitioned=%+v", err, records.transitioned)
	}
}
