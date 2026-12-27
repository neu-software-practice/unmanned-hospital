package handler

import (
	"context"
	"encoding/json"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/agentcapability"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
)

func (h *Handler) InvokeAgentCapability(
	ctx context.Context, req *mra.AgentCapabilityReq,
) (*mra.AgentCapabilityResp, error) {
	if req == nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrInvalidParam), Outcome: "DENIED",
		}, nil
	}
	grant := agentcapability.Grant{
		GrantID: req.GrantId, TaskID: req.TaskId,
		DelegationID: req.DelegationId, AuthorizationID: req.AuthorizationId,
		AuthorizationVer: req.AuthorizationVersion,
		CapabilityID:     req.CapabilityId, CapabilityVer: req.CapabilityVersion,
		ActorID: req.ActorId, ActorRole: req.ActorRole,
		HospitalID:      req.ActorHospitalId,
		DepartmentID:    req.ActorDepartmentId,
		WardID:          req.ActorWardId,
		NurseStationID:  req.NurseStationId,
		AssignedStaffID: req.AssignedStaffId,
		ResponsibleDept: req.ResponsibleDepartment,
		CampusID:        req.CampusId,
		ShiftID:         req.ShiftId,
		GovernanceID:    req.GovernanceId,
		GovernanceVer:   req.GovernanceVersion,
		ModelName:       req.ModelName,
		PromptVersion:   req.PromptVersion,
		CatalogVersion:  req.CatalogVersion,
		PolicyVersion:   req.PolicyVersion,
		ObjectType:      req.ObjectType, ObjectID: req.ObjectId,
		ExpectedVersion: req.ExpectedVersion, PlanHash: req.PlanHash,
		IdempotencyKey: req.IdempotencyKey, IssuedAtMS: req.IssuedAtMs,
		ExpiresAtMS: req.ExpiresAtMs, Signature: req.Signature,
	}
	if !validAgentGrant(grant, h.agentCredentialSecret, time.Now().UnixMilli()) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}, nil
	}
	definition, err := h.service.ResolveAgentCapability(
		ctx, grant.CapabilityID, grant.ActorRole,
	)
	if governedHighRiskCapability(grant.CapabilityID) &&
		grant.GovernanceID != "" {
		governed, governance, governanceErr :=
			h.service.ResolveAgentGovernedCapability(
				ctx, biz.AgentGovernedCapabilityQuery{
					AgentGovernanceResolutionQuery: biz.AgentGovernanceResolutionQuery{
						CapabilityID:      grant.CapabilityID,
						CapabilityVersion: int64(grant.CapabilityVer),
						HospitalID:        grant.HospitalID,
						CampusID:          grant.CampusID, DepartmentID: grant.DepartmentID,
						WardID: grant.WardID, NurseStationID: grant.NurseStationID,
						ShiftID: grant.ShiftID, ModelName: grant.ModelName,
						PromptVersion:  grant.PromptVersion,
						CatalogVersion: grant.CatalogVersion,
						PolicyVersion:  grant.PolicyVersion,
						AtMS:           h.nowMS(),
					},
					ActorRole: grant.ActorRole,
				},
			)
		if governanceErr != nil || //nolint:nilerr // protocol errors are encoded in BaseResp
			governance == nil ||
			governance.GovernanceID != grant.GovernanceID ||
			governance.Version != grant.GovernanceVer {
			// This RPC encodes dependency and policy failures in BaseResp.
			//nolint:nilerr
			return &mra.AgentCapabilityResp{
				Base: errno.ToBaseResp(errno.ErrSessionBusy.WithMsg(
					"capability governance is unavailable or changed",
				)),
				Outcome: "STATE_CONFLICT", Retryable: true,
			}, nil
		}
		definition = governed
		err = nil
	}
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "CAPABILITY_NOT_OPEN",
		}, nil
	}
	if definition.CapabilityVersion != int64(grant.CapabilityVer) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrSessionBusy.WithMsg(
				"agent capability version is no longer current",
			)),
			Outcome: "STATE_CONFLICT", Retryable: true,
		}, nil
	}
	switch grant.CapabilityID {
	case "patient.inpatient_records.read":
		return h.invokePatientRecordsRead(ctx, req, grant), nil
	case "doctor.inpatient_clinical.read":
		return h.invokeDoctorClinicalRead(ctx, req, grant), nil
	case "inpatient.care_order.list_eligible":
		return h.invokeCareOrderList(ctx, req, grant), nil
	case "inpatient.care_task.create_from_order":
		return h.invokeCareTaskCreate(ctx, req, grant), nil
	case "inpatient.bed.candidates.read":
		return h.invokeAgentBedCandidates(ctx, req, grant), nil
	case "inpatient.nursing_staff.availability.read":
		return h.invokeAgentNurseAvailability(ctx, req, grant), nil
	case "inpatient.nursing_task.load.read":
		return h.invokeAgentNursingTaskLoad(ctx, req, grant), nil
	case "inpatient.workload.aggregate.read":
		return h.invokeAgentWorkloadAggregate(ctx, req, grant), nil
	case "inpatient.nursing_task.get":
		return h.invokeAgentNursingTaskGet(ctx, req, grant), nil
	case "inpatient.care_task.reassign",
		"inpatient.care_task.cancel",
		"inpatient.care_task.priority.update":
		return h.invokeAgentNursingTaskAction(ctx, req, grant), nil
	case "inpatient.care_task.station.reschedule":
		return h.invokeAgentNursingStationReschedule(ctx, req, grant), nil
	case "inpatient.bed.reserve":
		return h.invokeAgentBedReserve(ctx, req, grant), nil
	case "inpatient.bed.transfer":
		return h.invokeAgentBedTransfer(ctx, req, grant), nil
	case "inpatient.bed.rearrange":
		return h.invokeAgentBedRearrange(ctx, req, grant), nil
	case "patient.record.response":
		return h.invokeAgentPatientRecordResponse(ctx, req, grant), nil
	case "patient.service_request.submit":
		return h.invokeAgentPatientRequestSubmit(ctx, req, grant), nil
	case "doctor.document.unconfirmed_draft.save":
		return h.invokeAgentDoctorDraftSave(ctx, req, grant), nil
	case "doctor.treatment_context.read":
		return h.invokeAgentTreatmentContext(ctx, req, grant), nil
	case "doctor.treatment_record.generate":
		return h.invokeAgentTreatmentRecord(ctx, req, grant), nil
	case "doctor.inpatient.archive":
		return h.invokeAgentTreatmentArchive(ctx, req, grant), nil
	case "shadow.inpatient.cpoe.precheck",
		"shadow.inpatient.medication.dispense.precheck",
		"shadow.inpatient.medication.administration.precheck",
		"shadow.inpatient.discharge.precheck",
		"shadow.inpatient.terminal.precheck",
		"shadow.inpatient.correction.precheck",
		"shadow.inpatient.permission.precheck",
		"shadow.inpatient.patient_merge.precheck":
		return h.invokeAgentShadowPrecheck(ctx, req, grant), nil
	case "inpatient.cpoe.order.create":
		return h.invokeAgentConfirmedCPOE(ctx, req, grant), nil
	}
	return &mra.AgentCapabilityResp{
		Base: errno.ToBaseResp(errno.ErrNotFound), Outcome: "CAPABILITY_NOT_OPEN",
	}, nil
}

func (h *Handler) invokeAgentConfirmedCPOE(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		DoctorID             string          `json:"doctor_id"`
		DoctorConfirmationID string          `json:"doctor_confirmation_id"`
		EncounterNo          string          `json:"encounter_no"`
		ExpectedVersion      int64           `json:"expected_version"`
		WardID               string          `json:"ward_id"`
		NurseStationID       string          `json:"nurse_station_id"`
		OrderType            string          `json:"order_type"`
		BusinessNo           string          `json:"business_no"`
		Priority             string          `json:"priority"`
		Items                json.RawMessage `json:"items"`
		Reason               string          `json:"reason"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		grant.GovernanceID == "" || grant.GovernanceVer <= 0 ||
		grant.ObjectType != "encounter" ||
		grant.ObjectID != input.EncounterNo ||
		grant.ExpectedVersion != input.ExpectedVersion ||
		!agentGrantCoversScope(grant, input.WardID, input.NurseStationID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	record, err := h.service.CreateAgentConfirmedOrder(
		ctx, biz.AgentConfirmedOrderInput{
			DoctorID:             input.DoctorID,
			DoctorConfirmationID: input.DoctorConfirmationID,
			GovernanceID:         grant.GovernanceID,
			EncounterNo:          input.EncounterNo,
			ExpectedVersion:      input.ExpectedVersion,
			WardID:               input.WardID,
			NurseStationID:       input.NurseStationID,
			OrderType:            input.OrderType,
			BusinessNo:           input.BusinessNo,
			Priority:             input.Priority,
			ItemsJSON:            string(input.Items),
			Reason:               input.Reason,
			RequestID:            grant.IdempotencyKey,
		},
	)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	result, err := json.Marshal(map[string]any{"order": record})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := []capabilityEvidence{
		{
			Type: "inpatient_order", ID: record.RecordId,
			Version: record.Version, Field: "confirmed_order_readback",
		},
		{
			Type: "doctor_confirmation", ID: input.DoctorConfirmationID,
			Version: input.ExpectedVersion, Field: "binding_plan",
		},
		{
			Type: "agent_governance", ID: grant.GovernanceID,
			Version: grant.GovernanceVer, Field: "active_scope",
		},
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "inpatient_order", ObjectId: record.RecordId,
		ObjectVersion: record.Version,
	}
}

func (h *Handler) invokeAgentShadowPrecheck(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		WardID          string `json:"ward_id"`
		NurseStationID  string `json:"nurse_station_id"`
		EncounterNo     string `json:"encounter_no"`
		PatientID       string `json:"patient_id"`
		TargetID        string `json:"target_id"`
		TaskID          string `json:"task_id"`
		StaffID         string `json:"staff_id"`
		ExpectedVersion int64  `json:"expected_version"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		input.ExpectedVersion != grant.ExpectedVersion ||
		!agentGrantCoversScope(grant, input.WardID, input.NurseStationID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	targetID := input.TargetID
	patientID := input.PatientID
	switch grant.CapabilityID {
	case "shadow.inpatient.cpoe.precheck",
		"shadow.inpatient.medication.dispense.precheck",
		"shadow.inpatient.medication.administration.precheck",
		"shadow.inpatient.discharge.precheck",
		"shadow.inpatient.terminal.precheck",
		"shadow.inpatient.correction.precheck":
		if targetID == "" {
			targetID = input.TaskID
		}
	case "shadow.inpatient.permission.precheck":
		if targetID == "" {
			targetID = input.StaffID
		}
	case "shadow.inpatient.patient_merge.precheck":
		if patientID == "" {
			patientID = input.TargetID
		}
	}
	result, err := h.service.PrecheckAgentShadow(
		ctx, biz.AgentShadowPrecheckInput{
			CapabilityID: grant.CapabilityID,
			WardID:       input.WardID, NurseStationID: input.NurseStationID,
			EncounterNo: input.EncounterNo, PatientID: patientID,
			TargetID: targetID, ExpectedVersion: input.ExpectedVersion,
			ProposalJSON: req.InputJson, AtMS: h.nowMS(),
		},
	)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	resultJSON, err := json.Marshal(result)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := []capabilityEvidence{
		{
			Type: result.ObjectType, ID: result.ObjectID,
			Version: result.ObjectVersion, Field: "shadow_precheck_fact",
		},
		{
			Type: "ward", ID: input.WardID,
			Version: grant.AuthorizationVer, Field: "shadow_scope",
		},
	}
	evidenceJSON, _ := json.Marshal(evidence)
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(resultJSON), EvidenceJson: string(evidenceJSON),
		ObjectType: result.ObjectType, ObjectId: result.ObjectID,
		ObjectVersion: result.ObjectVersion,
	}
}

func governedHighRiskCapability(capabilityID string) bool {
	switch capabilityID {
	case "inpatient.cpoe.order.create",
		"inpatient.medication.dispense.coordinate",
		"inpatient.medication.administer",
		"inpatient.discharge.complete",
		"inpatient.terminal.process.complete",
		"inpatient.permission.change",
		"inpatient.patient.merge",
		"inpatient.cross_institution.coordinate":
		return true
	default:
		return false
	}
}

func (h *Handler) invokeAgentBedRearrange(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		WardID         string `json:"ward_id"`
		NurseStationID string `json:"nurse_station_id"`
		PlanHash       string `json:"plan_hash"`
		Transfers      []struct {
			EncounterNo           string `json:"encounter_no"`
			ExpectedEncounterVer  int64  `json:"expected_encounter_version"`
			BedID                 string `json:"bed_id"`
			ExpectedBedVersion    int64  `json:"expected_bed_version"`
			RequiredBedClass      string `json:"required_bed_class"`
			RequiredIsolationKind string `json:"required_isolation_kind"`
		} `json:"transfers"`
		AuthorizationID string `json:"authorization_id"`
		Reason          string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		input.AuthorizationID != grant.AuthorizationID ||
		grant.ObjectType != "nurse_station" ||
		grant.ObjectID != input.NurseStationID ||
		!agentGrantCoversScope(grant, input.WardID, input.NurseStationID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	transfers := make([]biz.AgentBedTransferInput, 0, len(input.Transfers))
	for _, transfer := range input.Transfers {
		transfers = append(transfers, biz.AgentBedTransferInput{
			EncounterNo:          transfer.EncounterNo,
			ExpectedEncounterVer: transfer.ExpectedEncounterVer,
			BedID:                transfer.BedID,
			ExpectedBedVersion:   transfer.ExpectedBedVersion,
			WardID:               input.WardID, NurseStationID: input.NurseStationID,
			RequiredBedClass:      transfer.RequiredBedClass,
			RequiredIsolationKind: transfer.RequiredIsolationKind,
			AuthorizationID:       grant.AuthorizationID,
			Reason:                input.Reason,
		})
	}
	applied, rearrangeErr := h.service.RearrangeAgentBeds(
		ctx, biz.AgentBedRearrangeInput{
			WardID: input.WardID, NurseStationID: input.NurseStationID,
			PlanHash: input.PlanHash, Transfers: transfers,
			AuthorizationID: grant.AuthorizationID,
			Reason:          input.Reason, RequestID: grant.IdempotencyKey,
		},
	)
	evidence := make([]capabilityEvidence, 0, len(applied)+1)
	evidence = append(evidence, capabilityEvidence{
		Type: "nurse_station", ID: input.NurseStationID,
		Version: grant.AuthorizationVer, Field: "authorization_scope",
	})
	for _, encounter := range applied {
		evidence = append(evidence, capabilityEvidence{
			Type: "encounter", ID: encounter.EncounterNo,
			Version: encounter.Version, Field: "rearranged_readback",
		})
	}
	evidenceJSON, _ := json.Marshal(evidence)
	result, marshalErr := json.Marshal(map[string]any{
		"plan_hash": input.PlanHash, "applied_encounters": applied,
		"requested_count": len(input.Transfers),
		"applied_count":   len(applied),
	})
	if marshalErr != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(marshalErr), Outcome: "FAILED",
		}
	}
	if rearrangeErr != nil {
		if len(applied) > 0 {
			return &mra.AgentCapabilityResp{
				Base: errno.OkBaseResp(), Outcome: "PARTIAL_FAILURE",
				Authoritative: true, Retryable: false,
				ResultJson: string(result), EvidenceJson: string(evidenceJSON),
				ObjectType: "nurse_station", ObjectId: input.NurseStationID,
			}
		}
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(rearrangeErr), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "nurse_station", ObjectId: input.NurseStationID,
		ObjectVersion: int64(len(applied)),
	}
}

func (h *Handler) invokeAgentPatientRecordResponse(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		PatientID       string `json:"patient_id"`
		RecordID        string `json:"record_id"`
		ExpectedVersion int64  `json:"expected_version"`
		Action          string `json:"action"`
		Reason          string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		grant.ActorRole != "PATIENT" ||
		grant.ActorID == "" || input.PatientID != grant.ActorID ||
		grant.ObjectType != "inpatient_record" ||
		grant.ObjectID != input.RecordID ||
		grant.ExpectedVersion != input.ExpectedVersion {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	record, err := h.service.RespondAgentPatientRecord(
		ctx, biz.AgentPatientRecordResponseInput{
			PatientID: grant.ActorID, RecordID: input.RecordID,
			ExpectedVersion: input.ExpectedVersion, Action: input.Action,
			Reason: input.Reason, RequestID: grant.IdempotencyKey,
		},
	)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	result, err := json.Marshal(map[string]any{"record": record})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidenceJSON, _ := json.Marshal([]capabilityEvidence{{
		Type: "inpatient_record", ID: record.RecordId, Version: record.Version,
		Field: "patient_response_readback",
	}})
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "inpatient_record", ObjectId: record.RecordId,
		ObjectVersion: record.Version,
	}
}

func (h *Handler) invokeAgentPatientRequestSubmit(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		PatientID   string `json:"patient_id"`
		EncounterNo string `json:"encounter_no"`
		RequestType string `json:"request_type"`
		Title       string `json:"title"`
		DataJSON    string `json:"data_json"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		grant.ActorRole != "PATIENT" ||
		grant.ActorID == "" || input.PatientID != grant.ActorID ||
		grant.ObjectType != "patient" || grant.ObjectID != grant.ActorID {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	record, err := h.service.SubmitAgentPatientRequest(
		ctx, biz.AgentPatientRequestSubmitInput{
			PatientID: grant.ActorID, EncounterNo: input.EncounterNo,
			RequestType: input.RequestType, Title: input.Title,
			DataJSON: input.DataJSON, RequestID: grant.IdempotencyKey,
		},
	)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	result, err := json.Marshal(map[string]any{"record": record})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidenceJSON, _ := json.Marshal([]capabilityEvidence{{
		Type: "inpatient_record", ID: record.RecordId, Version: record.Version,
		Field: "patient_request_readback",
	}})
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "inpatient_record", ObjectId: record.RecordId,
		ObjectVersion: record.Version,
	}
}

func (h *Handler) invokeAgentDoctorDraftSave(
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
		grant.ActorRole != "DOCTOR" || grant.ActorID == "" ||
		grant.ObjectType != "encounter" ||
		grant.ObjectID != input.EncounterNo ||
		grant.ExpectedVersion != input.ExpectedVersion {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	document, err := h.service.SaveAgentDocumentDraft(
		ctx, biz.AgentDoctorDraftSaveInput{
			DoctorID: grant.ActorID, EncounterNo: input.EncounterNo,
			ExpectedVer: input.ExpectedVersion, DocType: input.DocType,
			Title: input.Title, Sections: input.Sections,
			Narrative: input.Narrative, CitationsJSON: input.CitationsJSON,
			Reason: input.Reason, RequestID: grant.IdempotencyKey,
			OccurredAtMS: input.OccurredAtMS,
		},
	)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	result, err := json.Marshal(map[string]any{
		"document": document, "draft": true, "unconfirmed": true,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidenceJSON, _ := json.Marshal([]capabilityEvidence{{
		Type: "document", ID: document.DocumentId,
		Version: int64(document.CurrentVersion), Field: "unconfirmed_draft_readback",
	}})
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "document", ObjectId: document.DocumentId,
		ObjectVersion: int64(document.CurrentVersion),
	}
}

func (h *Handler) invokeAgentBedTransfer(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		EncounterNo           string `json:"encounter_no"`
		ExpectedEncounterVer  int64  `json:"expected_encounter_version"`
		BedID                 string `json:"bed_id"`
		ExpectedBedVersion    int64  `json:"expected_bed_version"`
		WardID                string `json:"ward_id"`
		NurseStationID        string `json:"nurse_station_id"`
		RequiredBedClass      string `json:"required_bed_class"`
		RequiredIsolationKind string `json:"required_isolation_kind"`
		AuthorizationID       string `json:"authorization_id"`
		Reason                string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		input.AuthorizationID != grant.AuthorizationID ||
		grant.ObjectType != "encounter" ||
		grant.ObjectID != input.EncounterNo ||
		grant.ExpectedVersion != input.ExpectedEncounterVer ||
		!agentGrantCoversScope(grant, input.WardID, input.NurseStationID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	encounter, err := h.service.TransferAgentBed(
		ctx, biz.AgentBedTransferInput{
			EncounterNo:          input.EncounterNo,
			ExpectedEncounterVer: input.ExpectedEncounterVer,
			BedID:                input.BedID, ExpectedBedVersion: input.ExpectedBedVersion,
			WardID: input.WardID, NurseStationID: input.NurseStationID,
			RequiredBedClass:      input.RequiredBedClass,
			RequiredIsolationKind: input.RequiredIsolationKind,
			AuthorizationID:       grant.AuthorizationID,
			Reason:                input.Reason, RequestID: grant.IdempotencyKey,
		},
	)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	result, err := json.Marshal(map[string]any{
		"encounter": encounter, "cleaning_required_from_bed": true,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := []capabilityEvidence{
		{
			Type: "encounter", ID: encounter.EncounterNo,
			Version: encounter.Version, Field: "transfer_readback",
		},
		{
			Type: "bed", ID: input.BedID,
			Version: input.ExpectedBedVersion + 1, Field: "occupied_readback",
		},
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "encounter", ObjectId: encounter.EncounterNo,
		ObjectVersion: encounter.Version,
	}
}

func (h *Handler) invokeAgentBedReserve(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		PreAdmissionNo          string `json:"pre_admission_no"`
		ExpectedPreAdmissionVer int64  `json:"expected_pre_admission_version"`
		BedID                   string `json:"bed_id"`
		ExpectedBedVersion      int64  `json:"expected_bed_version"`
		WardID                  string `json:"ward_id"`
		NurseStationID          string `json:"nurse_station_id"`
		RequiredBedClass        string `json:"required_bed_class"`
		RequiredIsolationKind   string `json:"required_isolation_kind"`
		ExpiresAtMS             int64  `json:"expires_at_ms"`
		AuthorizationID         string `json:"authorization_id"`
		Reason                  string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		input.AuthorizationID != grant.AuthorizationID ||
		grant.ObjectType != "bed" || grant.ObjectID != input.BedID ||
		grant.ExpectedVersion != input.ExpectedBedVersion ||
		!agentGrantCoversScope(grant, input.WardID, input.NurseStationID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	preAdmission, err := h.service.ReserveAgentBed(
		ctx, biz.AgentBedReserveInput{
			PreAdmissionNo:          input.PreAdmissionNo,
			ExpectedPreAdmissionVer: input.ExpectedPreAdmissionVer,
			BedID:                   input.BedID, ExpectedBedVersion: input.ExpectedBedVersion,
			WardID: input.WardID, NurseStationID: input.NurseStationID,
			RequiredBedClass:      input.RequiredBedClass,
			RequiredIsolationKind: input.RequiredIsolationKind,
			ExpiresAtMS:           input.ExpiresAtMS,
			AuthorizationID:       grant.AuthorizationID,
			Reason:                input.Reason, RequestID: grant.IdempotencyKey,
		},
	)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	result, err := json.Marshal(map[string]any{
		"reservation": preAdmission, "bed_id": input.BedID,
		"bed_version": input.ExpectedBedVersion + 1,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := []capabilityEvidence{
		{
			Type: "bed", ID: input.BedID,
			Version: input.ExpectedBedVersion + 1, Field: "reserved_readback",
		},
		{
			Type: "pre_admission", ID: preAdmission.PreAdmissionNo,
			Version: preAdmission.Version, Field: "authoritative_readback",
		},
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "pre_admission", ObjectId: preAdmission.PreAdmissionNo,
		ObjectVersion: preAdmission.Version,
	}
}

func (h *Handler) invokeAgentNursingStationReschedule(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		WardID          string                               `json:"ward_id"`
		NurseStationID  string                               `json:"nurse_station_id"`
		PlanHash        string                               `json:"plan_hash"`
		Tasks           []biz.AgentNursingTaskRescheduleItem `json:"tasks"`
		AuthorizationID string                               `json:"authorization_id"`
		Reason          string                               `json:"reason"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		input.AuthorizationID != grant.AuthorizationID ||
		grant.ObjectType != "nurse_station" ||
		grant.ObjectID != input.NurseStationID ||
		!agentGrantCoversScope(grant, input.WardID, input.NurseStationID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	tasks, err := h.service.RescheduleAgentNursingStation(
		ctx, biz.AgentNursingStationRescheduleInput{
			WardID: input.WardID, NurseStationID: input.NurseStationID,
			PlanHash: input.PlanHash, Tasks: input.Tasks,
			AuthorizationID: grant.AuthorizationID,
			Reason:          input.Reason, RequestID: grant.IdempotencyKey,
			AtMS: h.nowMS(),
		},
	)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	result, err := json.Marshal(map[string]any{
		"plan_hash": input.PlanHash, "tasks": tasks,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := make([]capabilityEvidence, 0, len(tasks)+1)
	evidence = append(evidence, capabilityEvidence{
		Type: "nurse_station", ID: input.NurseStationID,
		Version: grant.AuthorizationVer, Field: "authorized_station",
	})
	var objectVersion int64
	for _, task := range tasks {
		evidence = append(evidence, capabilityEvidence{
			Type: "nursing_task", ID: task.TaskId, Version: task.Version,
			Field: "rescheduled_readback",
		})
		if task.Version > objectVersion {
			objectVersion = task.Version
		}
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "nurse_station", ObjectId: input.NurseStationID,
		ObjectVersion: objectVersion,
	}
}

func (h *Handler) invokeAgentNursingTaskAction(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		TaskID          string `json:"task_id"`
		ExpectedVersion int64  `json:"expected_version"`
		AssignedStaffID string `json:"assigned_staff_id"`
		Priority        string `json:"priority"`
		WardID          string `json:"ward_id"`
		NurseStationID  string `json:"nurse_station_id"`
		AuthorizationID string `json:"authorization_id"`
		Reason          string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		input.TaskID == "" || input.TaskID != grant.ObjectID ||
		input.ExpectedVersion != grant.ExpectedVersion ||
		input.AuthorizationID != grant.AuthorizationID ||
		grant.ObjectType != "nursing_task" ||
		!agentGrantCoversScope(grant, input.WardID, input.NurseStationID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	requestID := grant.IdempotencyKey
	var (
		task *mra.NursingTaskDTO
		err  error
	)
	switch grant.CapabilityID {
	case "inpatient.care_task.reassign":
		task, err = h.service.ReassignAgentNursingTask(
			ctx, biz.AgentNursingTaskReassignInput{
				TaskID: input.TaskID, ExpectedVersion: input.ExpectedVersion,
				AssignedStaffID: input.AssignedStaffID,
				WardID:          input.WardID, NurseStationID: input.NurseStationID,
				AuthorizationID: grant.AuthorizationID,
				Reason:          input.Reason, RequestID: requestID,
				AtMS: h.nowMS(),
			},
		)
	case "inpatient.care_task.cancel":
		task, err = h.service.CancelAgentNursingTask(
			ctx, biz.AgentNursingTaskCancelInput{
				TaskID: input.TaskID, ExpectedVersion: input.ExpectedVersion,
				WardID: input.WardID, NurseStationID: input.NurseStationID,
				AuthorizationID: grant.AuthorizationID,
				Reason:          input.Reason, RequestID: requestID,
				AtMS: h.nowMS(),
			},
		)
	case "inpatient.care_task.priority.update":
		task, err = h.service.UpdateAgentNursingTaskPriority(
			ctx, biz.AgentNursingTaskPriorityInput{
				TaskID: input.TaskID, ExpectedVersion: input.ExpectedVersion,
				Priority: input.Priority,
				WardID:   input.WardID, NurseStationID: input.NurseStationID,
				AuthorizationID: grant.AuthorizationID,
				Reason:          input.Reason, RequestID: requestID,
				AtMS: h.nowMS(),
			},
		)
	default:
		return &mra.AgentCapabilityResp{
			Base:    errno.ToBaseResp(errno.ErrNotFound),
			Outcome: "CAPABILITY_NOT_OPEN",
		}
	}
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	result, err := json.Marshal(map[string]any{"task": task})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := []capabilityEvidence{
		{
			Type: "nursing_task", ID: task.TaskId, Version: task.Version,
			Field: "authoritative_readback",
		},
		{
			Type: "ward", ID: input.WardID,
			Version: grant.AuthorizationVer, Field: "authorization_scope",
		},
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "nursing_task", ObjectId: task.TaskId,
		ObjectVersion: task.Version,
	}
}

func (h *Handler) invokeAgentNursingTaskGet(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		TaskID         string `json:"task_id"`
		WardID         string `json:"ward_id"`
		NurseStationID string `json:"nurse_station_id"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		input.TaskID == "" || input.TaskID != grant.ObjectID ||
		grant.ObjectType != "nursing_task" ||
		!agentGrantCoversScope(grant, input.WardID, input.NurseStationID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	task, err := h.service.GetAgentNursingTask(
		ctx, biz.AgentRuntimeScope{
			HospitalID: grant.HospitalID, DepartmentID: grant.DepartmentID,
			WardID: input.WardID, NurseStationID: input.NurseStationID,
		}, input.TaskID,
	)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	if grant.ExpectedVersion > 0 && task.Version != grant.ExpectedVersion {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrSessionBusy), Outcome: "STATE_CONFLICT",
			Retryable: true,
		}
	}
	result, err := json.Marshal(map[string]any{"task": task})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := []capabilityEvidence{
		{
			Type: "nursing_task", ID: task.TaskId, Version: task.Version,
			Field: "authoritative_readback",
		},
		{
			Type: "ward", ID: input.WardID,
			Version: grant.ExpectedVersion, Field: "authorization_scope",
		},
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "nursing_task", ObjectId: task.TaskId,
		ObjectVersion: task.Version,
	}
}

func (h *Handler) invokeAgentNurseAvailability(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		WardID         string `json:"ward_id"`
		NurseStationID string `json:"nurse_station_id"`
		AtMS           int64  `json:"at_ms"`
		Limit          int    `json:"limit"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		grant.ObjectType != "ward" || grant.ObjectID != input.WardID ||
		!agentGrantCoversScope(grant, input.WardID, input.NurseStationID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	staff, err := h.service.ListAgentNurseAvailability(
		ctx, biz.AgentNurseAvailabilityQuery{
			AgentRuntimeScope: biz.AgentRuntimeScope{
				HospitalID: grant.HospitalID, DepartmentID: grant.DepartmentID,
				WardID: input.WardID, NurseStationID: input.NurseStationID,
			},
			AtMS: input.AtMS, Limit: input.Limit,
		},
	)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	calculatedAtMS := input.AtMS
	if calculatedAtMS <= 0 {
		calculatedAtMS = h.nowMS()
	}
	result, err := json.Marshal(map[string]any{
		"calculated_at_ms": calculatedAtMS, "staff": staff,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := make([]capabilityEvidence, 0, len(staff)+1)
	evidence = append(evidence, capabilityEvidence{
		Type: "ward", ID: input.WardID,
		Version: grant.ExpectedVersion, Field: "authorization_scope",
	})
	for _, item := range staff {
		evidence = append(evidence, capabilityEvidence{
			Type: "staff_credential", ID: item.StaffID,
			Version: item.CredentialVersion, Field: "current_availability",
		})
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "ward", ObjectId: input.WardID,
		ObjectVersion: grant.ExpectedVersion,
	}
}

func (h *Handler) invokeAgentNursingTaskLoad(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		WardID         string `json:"ward_id"`
		NurseStationID string `json:"nurse_station_id"`
		StaffID        string `json:"staff_id"`
		AtMS           int64  `json:"at_ms"`
		Limit          int    `json:"limit"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		grant.ObjectType != "ward" || grant.ObjectID != input.WardID ||
		!agentGrantCoversScope(grant, input.WardID, input.NurseStationID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	loads, err := h.service.ListAgentNursingTaskLoad(
		ctx, biz.AgentTaskLoadQuery{
			AgentRuntimeScope: biz.AgentRuntimeScope{
				HospitalID: grant.HospitalID, DepartmentID: grant.DepartmentID,
				WardID: input.WardID, NurseStationID: input.NurseStationID,
			},
			StaffID: input.StaffID, AtMS: input.AtMS, Limit: input.Limit,
		},
	)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	calculatedAtMS := input.AtMS
	if calculatedAtMS <= 0 {
		calculatedAtMS = h.nowMS()
	}
	result, err := json.Marshal(map[string]any{
		"calculated_at_ms": calculatedAtMS, "loads": loads,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := make([]capabilityEvidence, 0, len(loads)+1)
	evidence = append(evidence, capabilityEvidence{
		Type: "nurse_station", ID: input.NurseStationID,
		Version: grant.ExpectedVersion, Field: "authorization_scope",
	})
	for _, load := range loads {
		evidence = append(evidence, capabilityEvidence{
			Type:    "nursing_task_load",
			ID:      input.NurseStationID + ":" + load.AssignedStaffID + ":" + load.Status,
			Version: load.Version, Field: "deadline_distribution",
		})
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "nurse_station", ObjectId: input.NurseStationID,
		ObjectVersion: grant.ExpectedVersion,
	}
}

func (h *Handler) invokeAgentWorkloadAggregate(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		WardID         string `json:"ward_id"`
		NurseStationID string `json:"nurse_station_id"`
		FromMS         int64  `json:"from_ms"`
		ToMS           int64  `json:"to_ms"`
		StaffID        string `json:"staff_id"`
		Dataset        string `json:"dataset"`
		Limit          int    `json:"limit"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		grant.ObjectType != "ward" || grant.ObjectID != input.WardID ||
		!agentGrantCoversScope(grant, input.WardID, input.NurseStationID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	if input.Dataset != "" && input.Dataset != "REAL" {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrInvalidParam), Outcome: "DENIED",
		}
	}
	aggregate, err := h.service.QueryAgentWorkloadAggregate(
		ctx, biz.AgentWorkloadQuery{
			AgentRuntimeScope: biz.AgentRuntimeScope{
				HospitalID: grant.HospitalID, DepartmentID: grant.DepartmentID,
				WardID: input.WardID, NurseStationID: input.NurseStationID,
			},
			FromMS: input.FromMS, ToMS: input.ToMS,
			StaffID: input.StaffID, Limit: input.Limit,
		},
	)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	result, err := json.Marshal(aggregate)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := []capabilityEvidence{
		{
			Type: "inpatient_workload_aggregate", ID: aggregate.CalculationHash,
			Version: aggregate.CalculatedAtMS, Field: "calculation",
		},
		{
			Type: "ward", ID: input.WardID,
			Version: grant.ExpectedVersion, Field: "authorization_scope",
		},
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType:    "inpatient_workload_aggregate",
		ObjectId:      aggregate.CalculationHash,
		ObjectVersion: aggregate.CalculatedAtMS,
	}
}

func (h *Handler) invokeAgentBedCandidates(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	var input struct {
		WardID         string `json:"ward_id"`
		NurseStationID string `json:"nurse_station_id"`
		Status         string `json:"status"`
		BedClass       string `json:"bed_class"`
		IsolationKind  string `json:"isolation_kind"`
		Limit          int    `json:"limit"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		grant.ObjectType != "ward" || grant.ObjectID != input.WardID ||
		!agentGrantCoversScope(grant, input.WardID, input.NurseStationID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	beds, err := h.service.ListAgentBedCandidates(ctx, biz.AgentBedQuery{
		AgentRuntimeScope: biz.AgentRuntimeScope{
			HospitalID: grant.HospitalID, DepartmentID: grant.DepartmentID,
			WardID: input.WardID, NurseStationID: input.NurseStationID,
		},
		Status: input.Status, BedClass: input.BedClass,
		IsolationKind: input.IsolationKind, Limit: input.Limit,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	result, err := json.Marshal(map[string]any{
		"calculated_at_ms": h.nowMS(),
		"beds":             beds,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := make([]capabilityEvidence, 0, len(beds)+1)
	evidence = append(evidence, capabilityEvidence{
		Type: "ward", ID: input.WardID,
		Version: grant.ExpectedVersion, Field: "authorization_scope",
	})
	for _, bed := range beds {
		evidence = append(evidence, capabilityEvidence{
			Type: "bed", ID: bed.BedID, Version: bed.Version,
			Field: "candidate_state",
		})
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "ward", ObjectId: input.WardID,
		ObjectVersion: grant.ExpectedVersion,
	}
}

func agentGrantCoversScope(
	grant agentcapability.Grant, wardID, nurseStationID string,
) bool {
	scopeMatches := grant.ActorID != "" &&
		grant.WardID == wardID &&
		grant.NurseStationID != "" && grant.NurseStationID == nurseStationID &&
		grant.ExpectedVersion >= 0
	if !scopeMatches {
		return false
	}
	if grant.ActorRole == "ADMIN" {
		return grant.AuthorizationID == "" && grant.AuthorizationVer == 0 &&
			grant.TaskID != "" && grant.DelegationID != ""
	}
	return grant.ActorRole == "AGENT" &&
		grant.AuthorizationID != "" && grant.AuthorizationVer > 0
}

func (h *Handler) nowMS() int64 {
	return time.Now().UnixMilli()
}

func validAgentGrant(
	grant agentcapability.Grant, secret string, nowMS int64,
) bool {
	return agentcapability.VerifyGrant(grant, secret, nowMS) == nil
}

func (h *Handler) ListAgentCapabilities(
	ctx context.Context, req *mra.ListAgentCapabilitiesReq,
) (*mra.ListAgentCapabilitiesResp, error) {
	role := ""
	if req != nil {
		role = req.ActorRole
	}
	definitions, err := h.service.ListAgentCapabilities(ctx, role)
	if err != nil {
		return &mra.ListAgentCapabilitiesResp{Base: errno.ToBaseResp(err)}, nil
	}
	out := make([]*mra.AgentCapabilityDefinitionDTO, 0, len(definitions))
	for _, item := range definitions {
		out = append(out, agentCapabilityDefinitionDTO(item))
	}
	return &mra.ListAgentCapabilitiesResp{
		Base: errno.OkBaseResp(), Capabilities: out,
	}, nil
}

func agentCapabilityDefinitionDTO(
	item *biz.AgentCapabilityDefinition,
) *mra.AgentCapabilityDefinitionDTO {
	if item == nil {
		return nil
	}
	return &mra.AgentCapabilityDefinitionDTO{
		CapabilityId:      item.CapabilityID,
		CapabilityVersion: int32(item.CapabilityVersion),
		DisplayName:       item.DisplayName, Description: item.Description,
		ActorRoles: append([]string(nil), item.ActorRoles...),
		RiskLevel:  item.RiskLevel, Reversible: item.Reversible,
		DefaultReviewRequired: item.DefaultReviewRequired,
		IdempotencyScope:      item.IdempotencyScope, Enabled: item.Enabled,
		InputSchemaJson:   item.InputSchemaJSON,
		OutputSchemaJson:  item.OutputSchemaJSON,
		PreconditionsJson: item.PreconditionsJSON,
		RiskRulesJson:     item.RiskRulesJSON,
		UnavailableReason: item.UnavailableReason,
		ReviewId:          item.ReviewID, ReviewedBy: item.ReviewedBy,
		ReviewedAtMs: item.ReviewedAtMS,
		PublishedBy:  item.PublishedBy, PublishedAtMs: item.PublishedAtMS,
		EffectiveFromMs:  item.EffectiveFromMS,
		EffectiveUntilMs: item.EffectiveUntilMS,
		ChangeReason:     item.ChangeReason, RowVersion: item.RowVersion,
		GovernanceId:      item.GovernanceID,
		GovernanceVersion: item.GovernanceVersion,
	}
}

func (h *Handler) invokeCareOrderList(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	if grant.CapabilityVer != 1 || grant.ActorRole != "AGENT" ||
		grant.AuthorizationID == "" || grant.ObjectType != "ward" ||
		grant.ObjectID == "" {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	var input struct {
		WardID          string `json:"ward_id"`
		NurseStationID  string `json:"nurse_station_id"`
		AssignedStaffID string `json:"assigned_staff_id"`
		Limit           int    `json:"limit"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		input.WardID != grant.ObjectID ||
		!agentGrantCoversScope(grant, input.WardID, input.NurseStationID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	orders, err := h.service.ListEligibleAgentCareOrders(ctx, biz.AgentCareScope{
		WardID: input.WardID, NurseStationID: input.NurseStationID,
		AssignedStaffID: input.AssignedStaffID, Limit: input.Limit,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	result, err := json.Marshal(map[string]any{"orders": orders})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := make([]capabilityEvidence, 0, len(orders))
	for _, order := range orders {
		evidence = append(evidence, capabilityEvidence{
			Type: "inpatient_order", ID: order.RecordID,
			Version: order.Version, Field: "executable_order",
		})
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "ward", ObjectId: input.WardID, ObjectVersion: grant.ExpectedVersion,
	}
}

func (h *Handler) invokeCareTaskCreate(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	if grant.CapabilityVer != 1 || grant.ActorRole != "AGENT" ||
		grant.AuthorizationID == "" || grant.ObjectType != "inpatient_order" ||
		grant.ObjectID == "" || grant.ExpectedVersion <= 0 {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	var input struct {
		OrderRecordID   string `json:"order_record_id"`
		OrderVersion    int64  `json:"order_version"`
		AssignedStaffID string `json:"assigned_staff_id"`
		WardID          string `json:"ward_id"`
		NurseStationID  string `json:"nurse_station_id"`
		AuthorizationID string `json:"authorization_id"`
	}
	if err := json.Unmarshal([]byte(req.InputJson), &input); err != nil ||
		input.OrderRecordID != grant.ObjectID ||
		input.OrderVersion != grant.ExpectedVersion ||
		input.AuthorizationID != grant.AuthorizationID ||
		!agentGrantCoversScope(grant, input.WardID, input.NurseStationID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	task, err := h.service.CreateAgentCareTask(ctx, biz.AgentCareTaskInput{
		OrderRecordID: input.OrderRecordID, OrderVersion: input.OrderVersion,
		AssignedStaffID: input.AssignedStaffID, WardID: input.WardID,
		NurseStationID:  input.NurseStationID,
		AuthorizationID: input.AuthorizationID, RequestID: grant.IdempotencyKey,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
			Retryable: errno.CodeOf(err) == errno.ErrSessionBusy.Code,
		}
	}
	result, err := json.Marshal(map[string]any{"task": task})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := []capabilityEvidence{
		{
			Type: "inpatient_order", ID: input.OrderRecordID,
			Version: input.OrderVersion, Field: "source_order",
		},
		{
			Type: "nursing_task", ID: task.TaskId,
			Version: task.Version, Field: "authoritative_readback",
		},
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "nursing_task", ObjectId: task.TaskId,
		ObjectVersion: task.Version,
	}
}

func (h *Handler) invokeDoctorClinicalRead(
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
		input.EncounterNo == "" || input.EncounterNo != grant.ObjectID {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	encounterResp, err := h.service.GetEncounter(ctx, &mra.GetEncounterReq{
		EncounterNo: input.EncounterNo, DoctorId: grant.ActorID,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	encounter := encounterResp.Encounter
	if encounter == nil ||
		(grant.ExpectedVersion > 0 && encounter.Version != grant.ExpectedVersion) ||
		(input.PatientID != "" && encounter.PatientId != input.PatientID) {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrSessionBusy), Outcome: "STATE_CONFLICT",
			Retryable: true,
		}
	}
	limit := input.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	documentsResp, err := h.service.ListDocuments(ctx, &mra.ListDocumentsReq{
		EncounterNo: input.EncounterNo, DoctorId: grant.ActorID,
		Limit: limit, Offset: 0,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	result, err := json.Marshal(map[string]any{
		"encounter": encounter, "documents": documentsResp.Documents,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := make([]capabilityEvidence, 0, len(documentsResp.Documents)+1)
	evidence = append(evidence, capabilityEvidence{
		Type: "encounter", ID: encounter.EncounterNo,
		Version: encounter.Version, Field: "encounter",
	})
	for _, document := range documentsResp.Documents {
		evidence = append(evidence, capabilityEvidence{
			Type: "document", ID: document.DocumentId,
			Version: int64(document.CurrentVersion), Field: "current_version",
		})
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base: errno.OkBaseResp(), Outcome: "SUCCEEDED", Authoritative: true,
		ResultJson: string(result), EvidenceJson: string(evidenceJSON),
		ObjectType: "encounter", ObjectId: encounter.EncounterNo,
		ObjectVersion: encounter.Version,
	}
}

type capabilityEvidence struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Version int64  `json:"version"`
	Field   string `json:"field,omitempty"`
}

func (h *Handler) invokePatientRecordsRead(
	ctx context.Context, req *mra.AgentCapabilityReq, grant agentcapability.Grant,
) *mra.AgentCapabilityResp {
	if grant.CapabilityVer != 1 || grant.ActorRole != "PATIENT" ||
		grant.ActorID == "" || grant.ObjectType != "patient" ||
		grant.ObjectID != grant.ActorID {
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
		input.PatientID != grant.ActorID {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(errno.ErrUnauthorized), Outcome: "DENIED",
		}
	}
	recordsResp, err := h.service.ListPatientInpatientRecords(
		ctx, &mra.ListPatientInpatientRecordsReq{
			PatientId: input.PatientID, EncounterNo: input.EncounterNo,
			Limit: input.Limit,
		},
	)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	archivesResp, err := h.service.ListPatientArchives(
		ctx, &mra.ListPatientArchivesReq{
			PatientId: input.PatientID, Limit: input.Limit,
		},
	)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	result, err := json.Marshal(map[string]any{
		"records": recordsResp.Records, "archives": archivesResp.Archives,
	})
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	evidence := make([]capabilityEvidence, 0,
		len(recordsResp.Records)+len(archivesResp.Archives))
	for _, record := range recordsResp.Records {
		evidence = append(evidence, capabilityEvidence{
			Type: "inpatient_record", ID: record.RecordId,
			Version: record.Version, Field: "record",
		})
	}
	for _, archive := range archivesResp.Archives {
		evidence = append(evidence, capabilityEvidence{
			Type: "archive", ID: archive.ArchiveId,
			Version: int64(archive.SnapshotVersion), Field: "manifest",
		})
	}
	evidenceJSON, err := json.Marshal(evidence)
	if err != nil {
		return &mra.AgentCapabilityResp{
			Base: errno.ToBaseResp(err), Outcome: "FAILED",
		}
	}
	return &mra.AgentCapabilityResp{
		Base:          errno.OkBaseResp(),
		Outcome:       "SUCCEEDED",
		Authoritative: true,
		ResultJson:    string(result),
		EvidenceJson:  string(evidenceJSON),
		ObjectType:    "patient",
		ObjectId:      grant.ActorID,
	}
}
