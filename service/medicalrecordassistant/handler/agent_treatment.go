package handler

import (
	"context"
	"encoding/json"
	"strings"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/agentcapability"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
)

func (h *Handler) invokeAgentTreatmentContext(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	if grant.CapabilityVer != 1 || grant.ActorRole != "DOCTOR" ||
		grant.ActorID == "" || grant.ObjectType != "encounter" ||
		grant.ObjectID == "" {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	var input struct {
		PatientID   string `json:"patient_id"`
		EncounterNo string `json:"encounter_no"`
		Limit       int32  `json:"limit"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		input.EncounterNo != grant.ObjectID {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	result, err := h.service.ReadAgentTreatmentContext(
		ctx, biz.AgentTreatmentContextInput{
			DoctorID: grant.ActorID, PatientID: input.PatientID,
			EncounterNo: input.EncounterNo, ExpectedVersion: grant.ExpectedVersion,
			Limit: input.Limit,
		},
	)
	if err != nil {
		outcome := "FAILED"
		if errno.IsBusiness(err) && errno.CodeOf(err) == errno.ErrSessionBusy.Code {
			outcome = "STATE_CONFLICT"
		}
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: outcome,
		}
	}
	evidenceJSON, err := json.Marshal(result.Evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: result.ResultJSON, EvidenceJson: string(evidenceJSON),
		ObjectType: "encounter", ObjectId: input.EncounterNo,
		ObjectVersion: result.Version,
	}
}

func (h *Handler) invokeAgentTreatmentRecord(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		EncounterNo     string            `json:"encounter_no"`
		ExpectedVersion int64             `json:"expected_version"`
		DocType         string            `json:"doc_type"`
		Title           string            `json:"title"`
		Sections        map[string]string `json:"sections"`
		Narrative       string            `json:"narrative"`
		CitationsJSON   string            `json:"citations_json"`
		Reason          string            `json:"reason"`
		OccurredAtMS    int64             `json:"occurred_at_ms"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		grant.CapabilityVer != 1 || grant.ActorRole != "DOCTOR" ||
		grant.ActorID == "" || grant.ObjectType != "encounter" ||
		grant.ObjectID != input.EncounterNo ||
		grant.ExpectedVersion != input.ExpectedVersion {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	result, err := h.service.GenerateAgentTreatmentRecord(
		ctx, biz.AgentTreatmentRecordInput{
			DoctorID: grant.ActorID, EncounterNo: input.EncounterNo,
			ExpectedVersion: input.ExpectedVersion, DocType: input.DocType,
			Title: input.Title, Sections: input.Sections,
			Narrative: input.Narrative, CitationsJSON: input.CitationsJSON,
			Reason: input.Reason, OccurredAtMS: input.OccurredAtMS,
			RequestID: grant.IdempotencyKey,
		},
	)
	if err != nil {
		outcome := "FAILED"
		retryable := false
		if errno.IsBusiness(err) && errno.CodeOf(err) == errno.ErrSessionBusy.Code {
			outcome, retryable = "STATE_CONFLICT", true
		}
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: outcome, Retryable: retryable,
		}
	}
	raw, err := json.Marshal(map[string]any{
		"document": result.Document, "quality_run": result.QualityRun,
		"draft": true, "unconfirmed": true,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidenceJSON, _ := json.Marshal([]capabilityEvidence{{
		Type: "document", ID: result.Document.DocumentId,
		Version: int64(result.Document.CurrentVersion),
		Field:   "agent_generated_unconfirmed_draft",
	}})
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(raw), EvidenceJson: string(evidenceJSON),
		ObjectType: "document", ObjectId: result.Document.DocumentId,
		ObjectVersion: int64(result.Document.CurrentVersion),
	}
}

func (h *Handler) invokeAgentTreatmentArchive(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		EncounterNo           string `json:"encounter_no"`
		PatientID             string `json:"patient_id"`
		ExpectedVersion       int64  `json:"expected_version"`
		Reason                string `json:"reason"`
		ExplicitDoctorRequest bool   `json:"explicit_doctor_request"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		grant.CapabilityVer != 1 || grant.ActorRole != "DOCTOR" ||
		grant.ActorID == "" || grant.ObjectType != "encounter" ||
		grant.ObjectID != input.EncounterNo ||
		grant.ExpectedVersion != input.ExpectedVersion ||
		strings.TrimSpace(input.Reason) == "" || !input.ExplicitDoctorRequest {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	archive, err := h.service.ArchiveAgentTreatmentRecord(
		ctx, grant.ActorID, input.EncounterNo, input.ExpectedVersion,
		input.Reason, grant.IdempotencyKey,
	)
	if err != nil {
		if errno.IsBusiness(err) {
			raw, _ := json.Marshal(map[string]any{
				"archive_blocked": true, "reason": err.Error(),
				"encounter_no": input.EncounterNo,
			})
			return &mra.AgentCapabilityResp{
				Base: errno.ToBaseResp(err), Outcome: "PRECONDITION_FAILED",
				Authoritative: true, Retryable: false, ResultJson: string(raw),
				ObjectType: "encounter", ObjectId: input.EncounterNo,
			}
		}
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	raw, err := json.Marshal(map[string]any{"archive": archive, "archived": true})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidenceJSON, _ := json.Marshal([]capabilityEvidence{{
		Type: "archive", ID: archive.ArchiveId,
		Version: int64(archive.SnapshotVersion), Field: "manifest",
	}})
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(raw), EvidenceJson: string(evidenceJSON),
		ObjectType: "archive", ObjectId: archive.ArchiveId,
		ObjectVersion: int64(archive.SnapshotVersion),
	}
}
