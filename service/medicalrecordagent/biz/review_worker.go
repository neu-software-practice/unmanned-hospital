package biz

import (
	"context"
	"errors"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
)

func (s *Service) RunReviewOnce(
	ctx context.Context, workerID string,
) (bool, error) {
	store, ok := s.store.(L3ReviewTaskStore)
	if !ok || s.core == nil || s.catalog == nil {
		return false, nil
	}
	nowMS := s.now().UnixMilli()
	task, err := store.ClaimL3ReviewTask(
		ctx, workerID, nowMS, nowMS+int64((30*time.Second)/time.Millisecond),
	)
	if errors.Is(err, ErrNoWork) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if task.Plan == nil || task.Plan.RiskLevel != RiskL3 {
		task.LeaseOwner = ""
		task.LeaseUntilMS = 0
		task.UpdatedAtMS = nowMS
		_, saveErr := s.store.SaveTask(ctx, task, task.Version)
		return true, saveErr
	}
	if task.StopRequested {
		return true, s.finishStoppedTask(ctx, task, "STOP_REQUESTED")
	}
	if s.cancelTaskIfGovernanceChanged(ctx, task, nowMS) ||
		func() bool {
			stopped, _ := s.applyTaskEmergencyStop(ctx, task, nowMS)
			return stopped
		}() {
		return true, nil
	}
	votes, err := s.store.ListL3ReviewVotes(
		ctx, task.TaskID, task.PlanHash,
	)
	if err != nil {
		return true, err
	}
	approved, complete := validateL3Votes(votes)
	if !complete {
		if s.l3Reviewer == nil {
			task.ErrorCode = "L3_REVIEW_UNAVAILABLE"
			task.LeaseOwner = ""
			task.LeaseUntilMS = nowMS + 10_000
			task.UpdatedAtMS = nowMS
			_, err = s.store.SaveTask(ctx, task, task.Version)
			return true, err
		}
		reviewed, reviewErr := s.l3Reviewer.ReviewL3(ctx, L3ReviewRequest{
			TaskID: task.TaskID, PlanHash: task.PlanHash,
			PlanJSON:      mustJSON(task.Plan),
			EvidenceJSON:  mustJSON(planEvidence(task.Plan)),
			PolicyVersion: "AGENT_L3_POLICY_V1",
		})
		if reviewErr != nil {
			task.ErrorCode = "L3_REVIEW_UNAVAILABLE"
			task.LeaseOwner = ""
			task.LeaseUntilMS = nowMS + 10_000
			task.UpdatedAtMS = nowMS
			_, err = s.store.SaveTask(ctx, task, task.Version)
			return true, err
		}
		pointers := make([]*L3ReviewVote, 0, len(reviewed))
		for index := range reviewed {
			vote := &reviewed[index]
			vote.TaskID, vote.PlanHash = task.TaskID, task.PlanHash
			if vote.CreatedAtMS <= 0 {
				vote.CreatedAtMS = nowMS
			}
			if vote.SessionID == "" {
				vote.SessionID = s.newID("L3SESSION_")
			}
			if vote.ReviewerID != "" && vote.ReviewerID == task.Actor.ID {
				return true, s.failTask(
					ctx, task, "L3_SELF_REVIEW_FORBIDDEN", nowMS,
				)
			}
			pointers = append(pointers, vote)
		}
		if !validL3Dimensions(pointers) {
			return true, s.failTask(
				ctx, task, "L3_REVIEW_DIMENSIONS_INCOMPLETE", nowMS,
			)
		}
		if _, saveErr := s.store.SaveL3ReviewVotes(ctx, pointers); saveErr != nil {
			return true, saveErr
		}
		votes = pointers
		approved, complete = validateL3Votes(votes)
		if !complete {
			return true, s.failTask(
				ctx, task, "L3_REVIEW_DIMENSIONS_INCOMPLETE", nowMS,
			)
		}
	}
	task.LeaseOwner = ""
	task.LeaseUntilMS = 0
	task.UpdatedAtMS = nowMS
	if approved {
		task.State = TaskStateWaitingReview
		task.ErrorCode = "L3_REVIEW_APPROVED_AWAITING_HUMAN_CONFIRMATION"
		obs.AddMedicalRecordAgentOperation("l3_review_worker", "APPROVED")
	} else {
		task.State = TaskStateWaitingHuman
		task.ErrorCode = "L3_REVIEW_REJECTED"
		s.recordPilotMetric(ctx, task, "review_rejections")
		obs.AddMedicalRecordAgentOperation("l3_review_worker", "REJECTED")
	}
	_, err = s.store.SaveTask(ctx, task, task.Version)
	return true, err
}
