package biz

import (
	"context"
	"encoding/json"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type AgentPatientRecordResponseInput struct {
	PatientID       string
	RecordID        string
	ExpectedVersion int64
	Action          string
	Reason          string
	RequestID       string
}

type AgentPatientRequestSubmitInput struct {
	PatientID   string
	EncounterNo string
	RequestType string
	Title       string
	DataJSON    string
	RequestID   string
}

type AgentDoctorDraftSaveInput struct {
	DoctorID      string
	EncounterNo   string
	ExpectedVer   int64
	DocType       string
	Title         string
	Sections      map[string]string
	Narrative     string
	CitationsJSON string
	Reason        string
	RequestID     string
	OccurredAtMS  int64
}

type agentDocumentVersionStore interface {
	SaveAgentDocumentVersion(
		context.Context, string, int64, map[string]string, string,
		string, string, string, string, []*mra.DocumentCitationDTO,
		string, string,
	) (*mra.DocumentDTO, error)
}

func (s *Service) RespondAgentPatientRecord(
	ctx context.Context, input AgentPatientRecordResponseInput,
) (*mra.InpatientRecordDTO, error) {
	if s.clinical == nil ||
		!validText(input.PatientID, 64) ||
		!validText(input.RecordID, 64) ||
		input.ExpectedVersion <= 0 ||
		(input.Action != "CONFIRM" && input.Action != "REFUSE") ||
		!validText(input.Reason, 500) ||
		!validText(input.RequestID, 128) {
		return nil, errno.ErrInvalidParam
	}
	record, err := s.clinical.GetInpatientRecord(ctx, input.RecordID)
	if err != nil {
		return nil, err
	}
	if record == nil || record.Version != input.ExpectedVersion ||
		record.PatientId != input.PatientID ||
		!(record.ResourceType == "PATIENT_CONFIRMATION" &&
			record.Status == "PUBLISHED") &&
			!(record.ResourceType == "INFORMED_CONSENT" &&
				record.Status == "PRESENTED") {
		return nil, errno.ErrSessionBusy.WithMsg(
			"patient record is stale or not awaiting this response",
		)
	}
	if _, err := s.encounterBelongsToPatient(
		ctx, input.PatientID, record.EncounterNo,
	); err != nil {
		return nil, err
	}
	data := map[string]any{}
	if strings.TrimSpace(record.DataJson) != "" {
		if err := json.Unmarshal([]byte(record.DataJson), &data); err != nil {
			return nil, err
		}
	}
	data["patient_response"] = map[string]any{
		"action": input.Action, "patient_id": input.PatientID,
		"reason":          strings.TrimSpace(input.Reason),
		"responded_at_ms": s.now().UnixMilli(),
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	next := "CONFIRMED"
	if input.Action == "REFUSE" {
		next = "REFUSED"
	}
	return s.clinical.TransitionInpatientRecord(
		ctx, record.RecordId, input.Action, next,
		strings.TrimSpace(input.Reason), string(raw), "",
		0, record.Version, input.PatientID, input.RequestID,
	)
}

func (s *Service) SubmitAgentPatientRequest(
	ctx context.Context, input AgentPatientRequestSubmitInput,
) (*mra.InpatientRecordDTO, error) {
	response, err := s.SubmitPatientRequest(ctx, &mra.SubmitPatientRequestReq{
		PatientId: input.PatientID, EncounterNo: input.EncounterNo,
		RequestType: input.RequestType, Title: input.Title,
		DataJson: input.DataJSON, RequestId: input.RequestID,
	})
	if err != nil {
		return nil, err
	}
	return response.Record, nil
}

func (s *Service) SaveAgentDocumentDraft(
	ctx context.Context, input AgentDoctorDraftSaveInput,
) (*mra.DocumentDTO, error) {
	if s.documents == nil ||
		!validText(input.DoctorID, 64) ||
		!validText(input.EncounterNo, 64) ||
		input.ExpectedVer <= 0 ||
		!validText(input.DocType, 64) ||
		len(input.Sections) == 0 ||
		!validText(input.Narrative, 50000) ||
		!validText(input.Reason, 500) ||
		!validText(input.RequestID, 128) ||
		!json.Valid([]byte(input.CitationsJSON)) {
		return nil, errno.ErrInvalidParam
	}
	encounter, err := s.encounters.GetEncounter(ctx, input.EncounterNo)
	if err != nil {
		return nil, err
	}
	if encounter == nil || encounter.Version != input.ExpectedVer {
		return nil, errno.ErrSessionBusy.WithMsg("encounter version conflict")
	}
	versions, ok := s.documents.(agentDocumentVersionStore)
	if !ok {
		return nil, errno.ErrInternal.WithMsg(
			"agent document draft storage is unavailable",
		)
	}
	var citations []*mra.DocumentCitationDTO
	if err := json.Unmarshal(
		[]byte(input.CitationsJSON), &citations,
	); err != nil || len(citations) == 0 {
		return nil, errno.ErrInvalidParam.WithMsg(
			"explicit source citations are required",
		)
	}
	created, err := s.CreateDocumentDraft(ctx, &mra.CreateDocumentDraftReq{
		EncounterNo: input.EncounterNo, DocType: input.DocType,
		Title: input.Title, Reason: input.Reason,
		RequestId: input.RequestID, DoctorId: input.DoctorID,
		OccurredAtMs: input.OccurredAtMS,
	})
	if err != nil {
		return nil, err
	}
	if created.Document == nil || created.Document.DocumentId == "" {
		return nil, errno.ErrInternal.WithMsg(
			"document draft was not returned by the authoritative store",
		)
	}
	expectedVersion := int64(created.Document.CurrentVersion)
	if expectedVersion <= 0 {
		expectedVersion = 1
	}
	saved, err := versions.SaveAgentDocumentVersion(
		ctx, created.Document.DocumentId, expectedVersion,
		input.Sections, strings.TrimSpace(input.Narrative),
		"medicalrecordagent", "agent-capability", "r5.document.draft.v1",
		"", citations, input.DoctorID, input.RequestID,
	)
	if err != nil {
		return nil, err
	}
	if saved == nil || saved.Status != "DRAFT" ||
		saved.CurrentVersion <= created.Document.CurrentVersion {
		return nil, errno.ErrSessionBusy.WithMsg(
			"agent draft readback did not remain an unconfirmed draft",
		)
	}
	return saved, nil
}
