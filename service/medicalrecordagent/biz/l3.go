package biz

import (
	"context"
	"errors"
	"strings"

	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

func (s *Service) gateL3(
	ctx context.Context, task *Task, nowMS int64,
) (*Task, bool, error) {
	if task == nil || task.Plan == nil || task.Plan.RiskLevel != RiskL3 ||
		task.PlanHash == "" {
		return task, false, ErrForbidden
	}
	votes, err := s.store.ListL3ReviewVotes(
		ctx, task.TaskID, task.PlanHash,
	)
	if err != nil {
		return task, false, err
	}
	approved, complete := validateL3Votes(votes)
	if !complete {
		if s.l3Reviewer == nil {
			return s.parkL3(
				ctx, task, "L3_REVIEW_UNAVAILABLE", nowMS,
			)
		}
		reviewed, reviewErr := s.l3Reviewer.ReviewL3(ctx, L3ReviewRequest{
			TaskID: task.TaskID, PlanHash: task.PlanHash,
			PlanJSON:      mustJSON(task.Plan),
			EvidenceJSON:  mustJSON(planEvidence(task.Plan)),
			PolicyVersion: "AGENT_L3_POLICY_V1",
		})
		if reviewErr != nil {
			return s.parkL3(
				ctx, task, "L3_REVIEW_UNAVAILABLE", nowMS,
			)
		}
		reviewedVotes := make([]*L3ReviewVote, 0, len(reviewed))
		for index := range reviewed {
			vote := &reviewed[index]
			vote.TaskID = task.TaskID
			vote.PlanHash = task.PlanHash
			if vote.CreatedAtMS <= 0 {
				vote.CreatedAtMS = nowMS
			}
			if vote.SessionID == "" {
				vote.SessionID = s.newID("L3SESSION_")
			}
			if vote.ReviewerID != "" &&
				vote.ReviewerID == task.Actor.ID {
				failErr := s.failTask(
					ctx, task, "L3_SELF_REVIEW_FORBIDDEN", nowMS,
				)
				return task, false, failErr
			}
			reviewedVotes = append(reviewedVotes, vote)
		}
		if !validL3Dimensions(reviewedVotes) {
			failErr := s.failTask(
				ctx, task, "L3_REVIEW_DIMENSIONS_INCOMPLETE", nowMS,
			)
			return task, false, failErr
		}
		stored, saveErr := s.store.SaveL3ReviewVotes(ctx, reviewedVotes)
		if saveErr != nil {
			return task, false, saveErr
		}
		votes = append(votes, stored...)
		approved, complete = validateL3Votes(votes)
		if !complete {
			failErr := s.failTask(
				ctx, task, "L3_REVIEW_DIMENSIONS_INCOMPLETE", nowMS,
			)
			return task, false, failErr
		}
	}
	if !approved {
		s.recordPilotMetric(ctx, task, "review_rejections")
		return s.parkL3Human(ctx, task, "L3_REVIEW_REJECTED", nowMS)
	}
	confirmation, confirmationErr := s.store.GetHumanConfirmation(
		ctx, task.TaskID, task.PlanHash,
	)
	if errors.Is(confirmationErr, ErrNotFound) {
		return s.parkL3(
			ctx, task, "L3_HUMAN_CONFIRMATION_REQUIRED", nowMS,
		)
	}
	if confirmationErr != nil {
		return task, false, confirmationErr
	}
	if confirmation == nil ||
		confirmation.ConfirmerID == "" ||
		confirmation.AuthorityVersion == "" ||
		confirmation.AuthorityCheckedAtMS <= 0 ||
		confirmation.EvidenceHash == "" {
		return s.parkL3Human(
			ctx, task, "L3_CONFIRMATION_INSUFFICIENT", nowMS,
		)
	}
	if required := requiredL3ConfirmationRole(task); required != "" &&
		confirmation.ConfirmerRole != required {
		return s.parkL3(
			ctx, task, "L3_REQUIRED_HUMAN_CONFIRMATION_MISSING", nowMS,
		)
	}
	if confirmation.Decision != "CONFIRMED" {
		return s.parkL3Human(ctx, task, "L3_HUMAN_REJECTED", nowMS)
	}
	if s.compliance == nil {
		return s.parkL3(
			ctx, task, "L3_COMPLIANCE_UNAVAILABLE", nowMS,
		)
	}
	decision, complianceErr := s.compliance.CheckCompliance(
		ctx, L3ComplianceRequest{
			TaskID: task.TaskID, PlanHash: task.PlanHash,
			PlanJSON:      mustJSON(task.Plan),
			ApprovedVotes: mustJSON(votes), AtMS: nowMS,
		},
	)
	if complianceErr != nil ||
		decision.ComplianceID == "" ||
		decision.EvidenceHash == "" ||
		decision.CheckedAtMS <= 0 {
		return s.parkL3(
			ctx, task, "L3_COMPLIANCE_UNAVAILABLE", nowMS,
		)
	}
	if !decision.Passed {
		s.recordPilotMetric(ctx, task, "compliance_rejections")
		return s.parkL3Human(
			ctx, task, "L3_COMPLIANCE_REJECTED", nowMS,
		)
	}
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "task", EntityID: task.TaskID,
		Action: "L3_GATE_APPROVED", ActorID: "SYSTEM_L3_GATE",
		AuthorizationID: task.AuthorizationID,
		PayloadJSON: mustJSON(map[string]any{
			"plan_hash":                task.PlanHash,
			"confirmation_request_id":  confirmation.RequestID,
			"compliance_id":            decision.ComplianceID,
			"compliance_evidence_hash": decision.EvidenceHash,
			"votes":                    len(votes),
		}), CreatedAtMS: nowMS,
	})
	return task, true, nil
}

func requiredL3ConfirmationRole(task *Task) string {
	if task == nil || task.Plan == nil || len(task.Plan.Steps) == 0 {
		return "INSTITUTION_LEAD"
	}
	switch task.Plan.Steps[0].CapabilityID {
	case "inpatient.cpoe.order.create":
		return "ORDERING_DOCTOR"
	default:
		return "INSTITUTION_LEAD"
	}
}

func (s *Service) parkL3(
	ctx context.Context, task *Task, code string, nowMS int64,
) (*Task, bool, error) {
	task.State = TaskStateWaitingReview
	task.ErrorCode = code
	task.LeaseOwner = ""
	task.LeaseUntilMS = nowMS + 5_000
	task.UpdatedAtMS = nowMS
	saved, err := s.store.SaveTask(ctx, task, task.Version)
	if err == nil {
		obs.AddMedicalRecordAgentOperation("l3_gate", code)
	}
	return saved, false, err
}

func (s *Service) parkL3Human(
	ctx context.Context, task *Task, code string, nowMS int64,
) (*Task, bool, error) {
	task.State = TaskStateWaitingHuman
	task.ErrorCode = code
	task.LeaseOwner = ""
	task.LeaseUntilMS = 0
	task.UpdatedAtMS = nowMS
	saved, err := s.store.SaveTask(ctx, task, task.Version)
	return saved, false, err
}

func validateL3Votes(votes []*L3ReviewVote) (approved, complete bool) {
	if !validL3Dimensions(votes) {
		return false, false
	}
	approved = true
	for _, vote := range votes {
		if vote == nil || vote.Decision != ReviewApproved ||
			strings.TrimSpace(vote.ReviewerID) == "" ||
			strings.TrimSpace(vote.SessionID) == "" ||
			strings.TrimSpace(vote.PromptVersion) == "" {
			approved = false
		}
	}
	return approved, true
}

func validL3Dimensions(votes []*L3ReviewVote) bool {
	required := map[string]struct{}{
		L3DimensionPermission: {},
		L3DimensionSafety:     {},
		L3DimensionResource:   {},
		L3DimensionRecovery:   {},
	}
	if len(votes) != len(required) {
		return false
	}
	sessions := map[string]struct{}{}
	reviewers := map[string]struct{}{}
	for _, vote := range votes {
		if vote == nil {
			return false
		}
		if _, ok := required[vote.Dimension]; !ok {
			return false
		}
		delete(required, vote.Dimension)
		if vote.SessionID != "" {
			if _, duplicate := sessions[vote.SessionID]; duplicate {
				return false
			}
			sessions[vote.SessionID] = struct{}{}
		}
		if vote.ReviewerID != "" {
			if _, duplicate := reviewers[vote.ReviewerID]; duplicate {
				return false
			}
			reviewers[vote.ReviewerID] = struct{}{}
		}
	}
	return len(required) == 0
}

func (s *Service) ConfirmL3Action(
	ctx context.Context, input ConfirmL3ActionInput,
) (*Task, error) {
	if s.store == nil ||
		(input.Actor.Role != "ADMIN" && input.Actor.Role != "DOCTOR") ||
		!validAgentText(input.Actor.ID, 128) ||
		!validAgentText(input.TaskID, 64) ||
		input.ExpectedVersion <= 0 ||
		!validAgentText(input.PlanHash, 64) ||
		(input.Decision != "CONFIRMED" && input.Decision != "REJECTED") ||
		!validAgentText(input.Reason, 1000) ||
		!validAgentText(input.EvidenceHash, 128) ||
		!validAgentText(input.RequestID, 128) {
		return nil, ErrForbidden
	}
	task, err := s.store.GetTask(ctx, input.TaskID)
	if err != nil {
		return nil, err
	}
	if task.Plan == nil || task.Plan.RiskLevel != RiskL3 ||
		task.PlanHash != input.PlanHash ||
		task.Version != input.ExpectedVersion ||
		task.State != TaskStateWaitingReview {
		return nil, ErrVersionConflict
	}
	authorization, err := s.store.GetAuthorization(
		ctx, task.AuthorizationID,
	)
	if err != nil {
		return nil, err
	}
	requiredRole := requiredL3ConfirmationRole(task)
	if requiredRole == "ORDERING_DOCTOR" {
		if input.Actor.Role != "DOCTOR" {
			return nil, ErrForbidden
		}
		if err := s.verifyDoctorL3ConfirmationAccess(
			ctx, task, input.Actor.ID,
		); err != nil {
			return nil, err
		}
	} else {
		if input.Actor.Role != "ADMIN" {
			return nil, ErrForbidden
		}
		active, checkErr := s.authorityIsActive(
			ctx, input.Actor.ID, authorization.HospitalID,
			authorization.DepartmentID, authorization.ResponsibleDepartment,
			"HIGH_RISK_INSTITUTION_CONFIRMATION",
		)
		if checkErr != nil {
			return nil, checkErr
		}
		if !active {
			return nil, ErrForbidden
		}
	}
	nowMS := s.now().UnixMilli()
	confirmation := &HumanConfirmation{
		RequestID: input.RequestID, TaskID: task.TaskID,
		PlanHash: task.PlanHash, ConfirmerID: input.Actor.ID,
		ConfirmerRole: requiredRole,
		HospitalID:    authorization.HospitalID,
		DepartmentID:  authorization.DepartmentID,
		Decision:      input.Decision, Reason: strings.TrimSpace(input.Reason),
		EvidenceHash:  strings.TrimSpace(input.EvidenceHash),
		ConfirmedAtMS: nowMS,
	}
	if requiredRole == "INSTITUTION_LEAD" &&
		s.scopedAuthority != nil {
		decision, checkErr := s.scopedAuthority.CheckAuthority(
			ctx, AuthorityRequest{
				ActorID:               input.Actor.ID,
				HospitalID:            authorization.HospitalID,
				DepartmentID:          authorization.DepartmentID,
				ResponsibleDepartment: authorization.ResponsibleDepartment,
				Action:                "HIGH_RISK_INSTITUTION_CONFIRMATION",
				AtMS:                  nowMS,
			},
		)
		if checkErr != nil {
			return nil, checkErr
		}
		if decision.AuthorityVersion == "" || decision.CheckedAtMS <= 0 {
			return nil, ErrCapabilityUnavailable
		}
		confirmation.AuthorityVersion = decision.AuthorityVersion
		confirmation.AuthorityCheckedAtMS = decision.CheckedAtMS
	} else if requiredRole == "INSTITUTION_LEAD" {
		confirmation.AuthorityVersion = "AUTHORITY_UNAVAILABLE"
		confirmation.AuthorityCheckedAtMS = nowMS
	} else {
		confirmation.AuthorityVersion = "DOCTOR_ENCOUNTER_ACCESS_VERIFIED"
		confirmation.AuthorityCheckedAtMS = nowMS
	}
	if err := s.store.SaveHumanConfirmation(ctx, confirmation); err != nil {
		return nil, err
	}
	if input.Decision == "REJECTED" {
		task.State = TaskStateWaitingHuman
		task.ErrorCode = "L3_HUMAN_REJECTED"
	} else {
		task.State = TaskStateWaitingReview
		task.ErrorCode = ""
	}
	task.LeaseOwner = ""
	task.LeaseUntilMS = 0
	task.UpdatedAtMS = nowMS
	saved, err := s.store.SaveTask(ctx, task, task.Version)
	if err != nil {
		return nil, err
	}
	_ = s.store.AppendAudit(ctx, AuditEvent{
		EntityType: "task", EntityID: task.TaskID,
		Action:          "L3_HUMAN_" + input.Decision,
		ActorID:         input.Actor.ID,
		AuthorizationID: task.AuthorizationID,
		PayloadJSON: mustJSON(map[string]any{
			"plan_hash": task.PlanHash, "request_id": input.RequestID,
			"evidence_hash":     input.EvidenceHash,
			"authority_version": confirmation.AuthorityVersion,
		}), CreatedAtMS: nowMS,
	})
	return saved, nil
}

func (s *Service) verifyDoctorL3ConfirmationAccess(
	ctx context.Context, task *Task, doctorID string,
) error {
	if s.core == nil || task == nil || task.Plan == nil ||
		len(task.Plan.Steps) == 0 {
		return ErrCapabilityUnavailable
	}
	action := task.Plan.Steps[0]
	encounterNo, _ := action.Input["encounter_no"].(string)
	expectedVersion := action.ExpectedVersion
	if encounterNo == "" || expectedVersion <= 0 {
		return ErrCapabilityUnavailable
	}
	definition, err := s.resolveCatalogCapability(
		ctx, CapabilityDoctorClinicalRead, "DOCTOR",
	)
	if err != nil {
		return err
	}
	verificationTask := *task
	verificationTask.Actor = Actor{ID: doctorID, Role: "DOCTOR"}
	verificationTask.AuthorizationID = ""
	verificationTask.AuthorizationVersion = 0
	verificationTask.PlanHash = "doctor-l3-confirmation:" + task.TaskID
	step := PlanStep{
		ActionID:      "doctor-confirm-verify",
		CapabilityID:  CapabilityDoctorClinicalRead,
		CapabilityVer: definition.Version,
		Input: map[string]any{
			"encounter_no": encounterNo, "limit": 1,
		},
		ObjectType: "encounter", ObjectID: encounterNo,
		ExpectedVersion: expectedVersion,
	}
	result, _, err := s.invoke(
		ctx, &verificationTask, step, step.ActionID, nil,
	)
	if err != nil {
		return err
	}
	if result.Outcome != CapabilitySucceeded || !result.Authoritative {
		return ErrForbidden
	}
	return nil
}
