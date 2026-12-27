package biz

import (
	"context"
	"encoding/json"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type AgentTreatmentContextInput struct {
	DoctorID        string
	PatientID       string
	EncounterNo     string
	ExpectedVersion int64
	Limit           int32
}

type AgentCapabilityEvidence struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Version int64  `json:"version"`
	Field   string `json:"field,omitempty"`
}

type AgentTreatmentContextResult struct {
	ResultJSON string
	Evidence   []AgentCapabilityEvidence
	Version    int64
}

type AgentTreatmentRecordInput struct {
	DoctorID        string
	EncounterNo     string
	ExpectedVersion int64
	DocType         string
	Title           string
	Sections        map[string]string
	Narrative       string
	CitationsJSON   string
	Reason          string
	OccurredAtMS    int64
	RequestID       string
}

type AgentTreatmentRecordResult struct {
	Document   *mra.DocumentDTO
	QualityRun *mra.QualityRunDTO
}

func (s *Service) ReadAgentTreatmentContext(
	ctx context.Context, input AgentTreatmentContextInput,
) (*AgentTreatmentContextResult, error) {
	if !validText(input.DoctorID, 64) || !validText(input.EncounterNo, 64) ||
		(input.PatientID != "" && !validText(input.PatientID, 64)) ||
		input.Limit < 0 || input.Limit > 100 {
		return nil, errno.ErrInvalidParam
	}
	encounterResp, err := s.GetEncounter(ctx, &mra.GetEncounterReq{
		EncounterNo: input.EncounterNo, DoctorId: input.DoctorID,
	})
	if err != nil {
		return nil, err
	}
	encounter := encounterResp.Encounter
	if encounter == nil ||
		(input.PatientID != "" && encounter.PatientId != input.PatientID) ||
		(input.ExpectedVersion > 0 && encounter.Version != input.ExpectedVersion) {
		return nil, errno.ErrSessionBusy.WithMsg(
			"treatment context encounter is stale or outside patient scope",
		)
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 100
	}
	var inpatientCase *mra.InpatientCaseDTO
	if s.cases != nil && encounter.CaseNo != "" {
		inpatientCase, err = s.cases.GetCase(ctx, encounter.CaseNo)
		if err != nil {
			return nil, err
		}
	}
	documentsResp, err := s.ListDocuments(ctx, &mra.ListDocumentsReq{
		EncounterNo: input.EncounterNo, DoctorId: input.DoctorID,
		Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	templatesResp, err := s.ListDocumentTemplates(
		ctx, &mra.ListDocumentTemplatesReq{
			DoctorId: input.DoctorID, Limit: limit,
		},
	)
	if err != nil {
		return nil, err
	}
	clinicalRecords := []*mra.InpatientRecordDTO{}
	prescriptions := []*mra.InpatientRecordDTO{}
	if s.clinical != nil {
		items, listErr := s.clinical.ListInpatientRecords(
			ctx, input.EncounterNo, encounter.PatientId, "", "", "",
			limit, 0,
		)
		if listErr != nil {
			return nil, listErr
		}
		for _, item := range items {
			if item == nil || item.EncounterNo != input.EncounterNo ||
				item.PatientId != encounter.PatientId {
				continue
			}
			if item.ResourceType == "MEDICATION_ORDER" {
				prescriptions = append(prescriptions, item)
			} else {
				clinicalRecords = append(clinicalRecords, item)
			}
		}
	}
	observationItems := []*mra.InpatientObservationDTO{}
	if s.clinical != nil {
		items, listErr := s.clinical.ListInpatientObservations(
			ctx, input.EncounterNo, "", "", limit, 0,
		)
		if listErr != nil {
			return nil, listErr
		}
		for _, item := range items {
			if item != nil && item.EncounterNo == input.EncounterNo &&
				item.PatientId == encounter.PatientId {
				observationItems = append(observationItems, item)
			}
		}
	}
	resultItems := []*mra.ClinicalResultDTO{}
	if s.results != nil {
		items, listErr := s.results.ListClinicalResults(
			ctx, input.EncounterNo, "", false, limit, 0,
		)
		if listErr != nil {
			return nil, listErr
		}
		for _, item := range items {
			if item != nil && item.EncounterNo == input.EncounterNo &&
				item.PatientId == encounter.PatientId {
				resultItems = append(resultItems, item)
			}
		}
	}
	result := map[string]any{
		"case": inpatientCase, "encounter": encounter,
		"documents":          documentsResp.Documents,
		"document_templates": templatesResp.Templates,
		"prescriptions":      prescriptions, "clinical_records": clinicalRecords,
		"observations": observationItems, "clinical_results": resultItems,
		"generated_at_ms": s.now().UnixMilli(),
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	evidence := make([]AgentCapabilityEvidence, 0,
		2+len(documentsResp.Documents)+len(prescriptions)+len(clinicalRecords)+
			len(observationItems)+len(resultItems)+len(templatesResp.Templates))
	evidence = append(evidence, AgentCapabilityEvidence{
		Type: "encounter", ID: encounter.EncounterNo, Version: encounter.Version,
		Field: "encounter",
	})
	if inpatientCase != nil {
		evidence = append(evidence, AgentCapabilityEvidence{
			Type: "case", ID: inpatientCase.CaseNo, Version: inpatientCase.Version,
			Field: "case_profile",
		})
	}
	for _, item := range documentsResp.Documents {
		evidence = append(evidence, AgentCapabilityEvidence{
			Type: "document", ID: item.DocumentId,
			Version: int64(item.CurrentVersion), Field: "current_version",
		})
	}
	for _, item := range templatesResp.Templates {
		evidence = append(evidence, AgentCapabilityEvidence{
			Type: "document_template", ID: item.TemplateId,
			Version: int64(item.Version), Field: "sections",
		})
	}
	for _, item := range prescriptions {
		evidence = append(evidence, AgentCapabilityEvidence{
			Type: "inpatient_record", ID: item.RecordId,
			Version: item.Version, Field: "prescription",
		})
	}
	for _, item := range clinicalRecords {
		evidence = append(evidence, AgentCapabilityEvidence{
			Type: "inpatient_record", ID: item.RecordId,
			Version: item.Version, Field: "clinical_record",
		})
	}
	for _, item := range observationItems {
		evidence = append(evidence, AgentCapabilityEvidence{
			Type: "observation", ID: item.ObservationId,
			Version: item.MeasuredAtMs, Field: "observation",
		})
	}
	for _, item := range resultItems {
		evidence = append(evidence, AgentCapabilityEvidence{
			Type: "clinical_result", ID: item.ResultId,
			Version: int64(item.ReportVersion), Field: "clinical_result",
		})
	}
	return &AgentTreatmentContextResult{
		ResultJSON: string(raw), Evidence: evidence, Version: encounter.Version,
	}, nil
}

func (s *Service) GenerateAgentTreatmentRecord(
	ctx context.Context, input AgentTreatmentRecordInput,
) (*AgentTreatmentRecordResult, error) {
	if s.quality == nil || !validText(input.DoctorID, 64) ||
		!validText(input.EncounterNo, 64) || input.ExpectedVersion <= 0 ||
		!validText(input.DocType, 64) || !validText(input.Title, 128) ||
		len(input.Sections) == 0 || !validText(input.Narrative, 50000) ||
		!validText(input.Reason, 500) || !validText(input.RequestID, 128) ||
		!json.Valid([]byte(input.CitationsJSON)) {
		return nil, errno.ErrInvalidParam
	}
	encounterResp, err := s.GetEncounter(ctx, &mra.GetEncounterReq{
		EncounterNo: input.EncounterNo, DoctorId: input.DoctorID,
	})
	if err != nil {
		return nil, err
	}
	if encounterResp.Encounter == nil ||
		encounterResp.Encounter.Version != input.ExpectedVersion {
		return nil, errno.ErrSessionBusy.WithMsg("encounter version conflict")
	}
	document, err := s.SaveAgentDocumentDraft(ctx, AgentDoctorDraftSaveInput{
		DoctorID: input.DoctorID, EncounterNo: input.EncounterNo,
		ExpectedVer: input.ExpectedVersion, DocType: input.DocType,
		Title: input.Title, Sections: input.Sections,
		Narrative: input.Narrative, CitationsJSON: input.CitationsJSON,
		Reason: input.Reason, RequestID: input.RequestID,
		OccurredAtMS: input.OccurredAtMS,
	})
	if err != nil {
		return nil, err
	}
	quality, err := s.CreateQualityRun(ctx, &mra.CreateQualityRunReq{
		EncounterNo: input.EncounterNo, DocumentId: document.DocumentId,
		RequestId: automaticRequestID("AGENTTREAT", input.RequestID),
		DoctorId:  input.DoctorID,
	})
	if err != nil {
		return nil, err
	}
	return &AgentTreatmentRecordResult{
		Document: document, QualityRun: quality.Run,
	}, nil
}

func (s *Service) ArchiveAgentTreatmentRecord(
	ctx context.Context, doctorID, encounterNo string, expectedVersion int64,
	reason, requestID string,
) (*mra.ArchiveDTO, error) {
	if !validText(doctorID, 64) || !validText(encounterNo, 64) ||
		expectedVersion <= 0 || !validText(reason, 500) ||
		!validText(requestID, 128) {
		return nil, errno.ErrInvalidParam
	}
	encounterResp, err := s.GetEncounter(ctx, &mra.GetEncounterReq{
		EncounterNo: encounterNo, DoctorId: doctorID,
	})
	if err != nil {
		return nil, err
	}
	if encounterResp.Encounter == nil ||
		encounterResp.Encounter.Version != expectedVersion {
		return nil, errno.ErrSessionBusy.WithMsg("encounter version conflict")
	}
	archived, err := s.CreateArchive(ctx, &mra.CreateArchiveReq{
		EncounterNo: encounterNo, Reason: strings.TrimSpace(reason),
		RequestId: requestID, DoctorId: doctorID,
	})
	if err != nil {
		return nil, err
	}
	return archived.Archive, nil
}
