package biz

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

var patientVisibleRecordTypes = []string{
	"PATIENT_SERVICE", "PATIENT_CONFIRMATION", "FOLLOW_UP", "CHARGE", "SETTLEMENT",
	"PAYMENT", "REFUND", "DISCHARGE_APPLICATION", "COMPLAINT", "INFORMED_CONSENT",
}

func (s *Service) patientEncounters(
	ctx context.Context, patientID string,
) ([]*mra.EncounterDTO, error) {
	patientCase, err := s.cases.GetCaseByPatient(ctx, patientID)
	if err != nil {
		if errno.CodeOf(err) == errno.ErrNotFound.Code {
			return []*mra.EncounterDTO{}, nil
		}
		return nil, err
	}
	return s.encounters.ListEncounters(ctx, patientCase.CaseNo, "", "", 100, 0)
}

func (s *Service) encounterBelongsToPatient(
	ctx context.Context, patientID, encounterNo string,
) (*mra.EncounterDTO, error) {
	encounter, err := s.encounters.GetEncounter(ctx, encounterNo)
	if err != nil {
		return nil, err
	}
	if encounter.PatientId != patientID {
		return nil, errno.ErrNotFound
	}
	return encounter, nil
}

func (s *Service) GetPatientInpatientPortal(
	ctx context.Context, req *mra.GetPatientInpatientPortalReq,
) (*mra.GetPatientInpatientPortalResp, error) {
	if req == nil || !validText(req.PatientId, 64) {
		return nil, errno.ErrUnauthorized
	}
	encounters, err := s.patientEncounters(ctx, req.PatientId)
	if err != nil {
		return nil, err
	}
	preAdmissions, err := s.inpatient.ListPreAdmissions(ctx, req.PatientId, "", "", 100, 0)
	if err != nil {
		return nil, err
	}
	portal := &mra.PatientInpatientPortalDTO{
		PatientId: req.PatientId, Encounters: encounters,
		PreAdmissions: preAdmissions, GeneratedAtMs: s.now().UnixMilli(),
	}
	for _, encounter := range encounters {
		if encounter.Status == "ADMITTED" || encounter.Status == "IN_HOSPITAL" ||
			encounter.Status == "DISCHARGE_PENDING" {
			portal.ActiveEncounter = encounter
			levels, err := s.organization.ListPatientNursingLevels(
				ctx, encounter.EncounterNo, false, 10, 0)
			if err != nil {
				return nil, err
			}
			portal.NursingLevels = append(portal.NursingLevels, levels...)
			observations, err := s.clinical.ListInpatientObservations(
				ctx, encounter.EncounterNo, "", "", 50, 0)
			if err != nil {
				return nil, err
			}
			for _, observation := range observations {
				if observation.Category == "VITAL_SIGNS" || observation.Category == "OBSERVATION" {
					portal.Observations = append(portal.Observations, observation)
				}
			}
			break
		}
	}
	for _, encounter := range encounters {
		results, err := s.results.ListClinicalResults(ctx, encounter.EncounterNo,
			"", false, 50, 0)
		if err != nil {
			return nil, err
		}
		portal.ClinicalResults = append(portal.ClinicalResults, results...)
	}
	records, err := s.clinical.ListInpatientRecords(
		ctx, "", req.PatientId, "", "", "", 100, 0)
	if err != nil {
		return nil, err
	}
	portal.Records = s.filterPatientVisibleRecords(records)
	if err := s.auditRead(ctx, req.PatientId, "PATIENT_INPATIENT_PORTAL_READ",
		"patient", req.PatientId); err != nil {
		return nil, err
	}
	return &mra.GetPatientInpatientPortalResp{Base: errno.OkBaseResp(), Portal: portal}, nil
}

func (s *Service) filterPatientVisibleRecords(
	records []*mra.InpatientRecordDTO,
) []*mra.InpatientRecordDTO {
	out := make([]*mra.InpatientRecordDTO, 0, len(records))
	for _, record := range records {
		if !slices.Contains(patientVisibleRecordTypes, record.ResourceType) {
			continue
		}
		if record.ResourceType == "PATIENT_CONFIRMATION" && record.Status == "DRAFT" {
			continue
		}
		if record.ResourceType == "INFORMED_CONSENT" && record.Status == "DRAFT" {
			continue
		}
		if record.ResourceType == "DISCHARGE_APPLICATION" &&
			record.Status != "CONFIRMED" && record.Status != "CANCELLED" {
			continue
		}
		out = append(out, record)
	}
	return out
}

func (s *Service) ListPatientInpatientRecords(
	ctx context.Context, req *mra.ListPatientInpatientRecordsReq,
) (*mra.ListPatientInpatientRecordsResp, error) {
	if req == nil || !validText(req.PatientId, 64) || req.Offset < 0 ||
		(req.EncounterNo != "" && !validText(req.EncounterNo, 64)) ||
		(req.ResourceType != "" && (!slices.Contains(patientVisibleRecordTypes, req.ResourceType) ||
			!slices.Contains(inpatientRecordTypes, req.ResourceType))) {
		return nil, errno.ErrInvalidParam
	}
	if req.EncounterNo != "" {
		if _, err := s.encounterBelongsToPatient(ctx, req.PatientId, req.EncounterNo); err != nil {
			return nil, err
		}
	}
	records, err := s.clinical.ListInpatientRecords(ctx, req.EncounterNo, req.PatientId,
		"", req.ResourceType, "", normalizedLimit(req.Limit), req.Offset)
	if err != nil {
		return nil, err
	}
	records = s.filterPatientVisibleRecords(records)
	return &mra.ListPatientInpatientRecordsResp{
		Base: errno.OkBaseResp(), Records: records,
	}, nil
}

func (s *Service) RespondPatientRecord(
	ctx context.Context, req *mra.RespondPatientRecordReq,
) (*mra.RespondPatientRecordResp, error) {
	if req == nil ||
		!validText(req.PatientId, 64) ||
		!validText(req.RecordId, 64) ||
		!slices.Contains([]string{"CONFIRM", "REFUSE"}, req.Action) ||
		!validText(req.Reason, 500) ||
		!validText(req.RequestId, 128) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid patient response")
	}
	record, err := s.clinical.GetInpatientRecord(ctx, req.RecordId)
	if err != nil {
		return nil, err
	}
	if !(record.ResourceType == "PATIENT_CONFIRMATION" && record.Status == "PUBLISHED") &&
		!(record.ResourceType == "INFORMED_CONSENT" && record.Status == "PRESENTED") {
		return nil, errno.ErrNotFound
	}
	if _, err := s.encounterBelongsToPatient(ctx, req.PatientId, record.EncounterNo); err != nil {
		return nil, err
	}
	data := map[string]any{}
	if record.DataJson != "" {
		if err := json.Unmarshal([]byte(record.DataJson), &data); err != nil {
			return nil, err
		}
	}
	data["patient_response"] = map[string]any{
		"action": req.Action, "patient_id": req.PatientId, "reason": strings.TrimSpace(req.Reason),
		"responded_at_ms": s.now().UnixMilli(),
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	next := "CONFIRMED"
	if req.Action == "REFUSE" {
		next = "REFUSED"
	}
	updated, err := s.clinical.TransitionInpatientRecord(ctx, record.RecordId,
		req.Action, next, strings.TrimSpace(req.Reason), string(raw), "",
		0, record.Version, req.PatientId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.RespondPatientRecordResp{Base: errno.OkBaseResp(), Record: updated}, nil
}

func (s *Service) SubmitPatientRequest(
	ctx context.Context, req *mra.SubmitPatientRequestReq,
) (*mra.SubmitPatientRequestResp, error) {
	if req == nil ||
		!validText(req.PatientId, 64) ||
		!slices.Contains([]string{"ADMISSION_INFO", "CARE_COMPLAINT", "SATISFACTION"}, req.RequestType) ||
		!validText(req.Title, 128) ||
		!json.Valid([]byte(req.DataJson)) ||
		!validText(req.RequestId, 128) {
		return nil, errno.ErrInvalidParam.WithMsg("invalid patient request")
	}
	if req.EncounterNo != "" {
		if _, err := s.encounterBelongsToPatient(ctx, req.PatientId, req.EncounterNo); err != nil {
			return nil, err
		}
	}
	if req.RequestType == "ADMISSION_INFO" {
		preAdmissions, err := s.inpatient.ListPreAdmissions(ctx, req.PatientId, "", "", 100, 0)
		if err != nil {
			return nil, err
		}
		if len(preAdmissions) == 0 {
			return nil, errno.ErrNotFound
		}
	}
	data := map[string]any{}
	if err := json.Unmarshal([]byte(req.DataJson), &data); err != nil {
		return nil, errno.ErrInvalidParam.WithMsg("patient request data must be a JSON object")
	}
	data["submitted_by"] = "PATIENT"
	data["patient_id"] = req.PatientId
	data["title"] = strings.TrimSpace(req.Title)
	data["request_type"] = req.RequestType
	data["submitted_at_ms"] = s.now().UnixMilli()
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	resourceType := "COMPLAINT"
	status := "OPEN"
	if req.RequestType == "ADMISSION_INFO" {
		resourceType = "PATIENT_CONFIRMATION"
		status = "SUBMITTED"
	}
	item, err := s.clinical.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: s.id("IREC_"), ResourceType: resourceType,
		BusinessNo: "PAT_" + s.id(""), EncounterNo: req.EncounterNo,
		PatientId: req.PatientId, Priority: "NORMAL", EffectiveAtMs: s.now().UnixMilli(),
		DataJson: string(raw),
	}, status, "", req.PatientId, req.RequestId)
	if err != nil {
		return nil, err
	}
	return &mra.SubmitPatientRequestResp{Base: errno.OkBaseResp(), Record: item}, nil
}
