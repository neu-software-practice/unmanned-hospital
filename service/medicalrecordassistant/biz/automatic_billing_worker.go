package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"strings"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/inpatientbilling"
)

var inpatientBillingLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

func (s *Service) RunInpatientAutomaticBillingOnce(ctx context.Context) (bool, error) {
	if s.automaticBilling == nil || s.inpatientBilling == nil {
		return false, nil
	}
	now := s.now()
	planned, err := s.planInpatientAutomaticBilling(ctx, now)
	if err != nil {
		return false, err
	}
	owner := "medicalrecordassistant-billing-" + idgen.NewEventID()
	jobs, err := s.automaticBilling.ClaimInpatientBillingJobs(
		ctx, owner, 20, (30 * time.Second).Milliseconds(),
	)
	if err != nil {
		return false, err
	}
	var firstErr error
	for _, job := range jobs {
		if err := s.executeInpatientBillingJob(ctx, job, owner, now); err != nil {
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return planned > 0 || len(jobs) > 0, firstErr
}

func (s *Service) planInpatientAutomaticBilling(
	ctx context.Context, now time.Time,
) (int, error) {
	cycles, err := s.automaticBilling.ListInpatientBillingCycles(
		ctx, now.UnixMilli(),
	)
	if err != nil {
		return 0, err
	}
	planned := 0
	today := dayStart(now)
	lookback := today.AddDate(0, 0, -7)
	for _, cycle := range cycles {
		if cycle == nil || cycle.EncounterNo == "" || cycle.AdmittedAtMs <= 0 {
			continue
		}
		admitted := time.UnixMilli(cycle.AdmittedAtMs).In(inpatientBillingLocation)
		end := now
		if !activeEncounterStatus(cycle.Status) {
			if cycle.DischargedAtMs > 0 {
				end = time.UnixMilli(cycle.DischargedAtMs).In(inpatientBillingLocation)
			} else if cycle.UpdatedAtMs > 0 {
				end = time.UnixMilli(cycle.UpdatedAtMs).In(inpatientBillingLocation)
			}
		}
		if end.Before(admitted) {
			continue
		}
		firstDay := dayStart(admitted)
		if firstDay.Before(lookback) {
			firstDay = lookback
		}
		lastDay := dayStart(end)
		if activeEncounterStatus(cycle.Status) {
			lastDay = today.AddDate(0, 0, -1)
		}
		if lastDay.Before(firstDay) {
			continue
		}
		transfers, err := s.automaticBilling.ListInpatientTransferDays(
			ctx, cycle.EncounterNo, firstDay.UnixMilli(),
			lastDay.AddDate(0, 0, 1).UnixMilli(),
		)
		if err != nil {
			return planned, err
		}
		for current := firstDay; !current.After(lastDay); current = current.AddDate(0, 0, 1) {
			date := current.Format("2006-01-02")
			nextDay := current.AddDate(0, 0, 1)
			if nextDay.UnixMilli() <= cycle.AdmittedAtMs || current.After(end) {
				continue
			}
			effective := nextDay.Add(-time.Millisecond)
			if cycle.DischargedAtMs > 0 && effective.After(end.Add(-time.Millisecond)) {
				effective = end.Add(-time.Millisecond)
			}
			if effective.Before(admitted) {
				effective = admitted
			}
			admissionDay := dayStart(admitted).Equal(current)
			dischargeDay := !activeEncounterStatus(cycle.Status) &&
				dayStart(end).Equal(current)
			transferDay := transfers[date]
			for _, trigger := range []string{"BED_OCCUPANCY", "CARE_LEVEL"} {
				job := &InpatientBillingJob{
					JobID: s.id("BILLJOB_"), EncounterNo: cycle.EncounterNo,
					PatientID: cycle.PatientID, BillingDate: date,
					TriggerType: trigger, SourceType: trigger,
					SourceID:      "AUTO:" + date + ":" + trigger,
					EffectiveAtMs: effective.UnixMilli(),
					AdmissionDay:  admissionDay, DischargeDay: dischargeDay,
					TransferDay: transferDay, Status: "PENDING",
					MaxAttempts: 5,
					RequestID: automaticBillingRequestID(
						cycle.EncounterNo, date, trigger,
					),
				}
				inserted, err := s.automaticBilling.EnsureInpatientBillingJob(ctx, job)
				if err != nil {
					return planned, err
				}
				if inserted {
					planned++
				}
			}
		}
	}
	return planned, nil
}

func (s *Service) executeInpatientBillingJob(
	ctx context.Context, job *InpatientBillingJob, owner string, now time.Time,
) error {
	resolver, ok := s.inpatient.(interface {
		ResolveInpatientBillingDimensions(
			context.Context, string, int64,
		) (*contract.InpatientBillingDimensions, error)
	})
	if !ok {
		err := errno.ErrInternal.WithMsg("inpatient billing dimensions resolver is unavailable")
		return s.failInpatientBillingJob(ctx, job, owner, err, now)
	}
	dimensions, err := resolver.ResolveInpatientBillingDimensions(
		ctx, job.EncounterNo, job.EffectiveAtMs,
	)
	if err != nil || dimensions == nil {
		if err == nil {
			err = errno.ErrInternal.WithMsg("inpatient billing dimensions are unavailable")
		}
		return s.failInpatientBillingJob(ctx, job, owner, err, now)
	}
	_, err = s.inpatientBilling.CreateAutomaticCharges(
		ctx, inpatientbilling.AutomaticInput{
			PatientID: job.PatientID, EncounterNo: job.EncounterNo,
			Department: dimensions.Department, WardID: dimensions.WardID,
			BedClass:     bedClassFromValue(dimensions.BedClass),
			NursingLevel: dimensions.NursingLevel,
			DoctorTitle:  dimensions.DoctorTitle,
			SourceType:   job.SourceType, SourceID: job.SourceID,
			ChargeTrigger: job.TriggerType, EffectiveAtMs: job.EffectiveAtMs,
			AdmissionDay: job.AdmissionDay, DischargeDay: job.DischargeDay,
			TransferDay: job.TransferDay, RequestID: job.RequestID,
			OperatorID: "SYSTEM_INPATIENT_BILLING",
		})
	if err != nil {
		return s.failInpatientBillingJob(ctx, job, owner, err, now)
	}
	if err := s.automaticBilling.MarkInpatientBillingJobDone(ctx, job.JobID, owner); err != nil {
		return err
	}
	obs.AddMedicalRecordAssistantJob("inpatient_billing", "done")
	return nil
}

func (s *Service) failInpatientBillingJob(
	ctx context.Context, job *InpatientBillingJob, owner string, cause error, now time.Time,
) error {
	message := cause.Error()
	attempts := job.Attempts + 1
	backoff := time.Duration(1<<min(attempts, 6)) * time.Second
	dead, err := s.automaticBilling.MarkInpatientBillingJobFailed(
		ctx, job.JobID, owner, message, now.Add(backoff).UnixMilli(),
	)
	if err != nil {
		return err
	}
	if dead {
		obs.AddMedicalRecordAssistantJob("inpatient_billing", "dead")
		log.Printf("ALERT [INPATIENT_BILLING_DLQ] job_id=%s encounter_no=%s error=%s",
			job.JobID, job.EncounterNo, strings.ReplaceAll(message, "\n", " "))
	} else {
		obs.AddMedicalRecordAssistantJob("inpatient_billing", "retry")
	}
	return cause
}

func automaticBillingRequestID(encounterNo, date, trigger string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		encounterNo, date, trigger,
	}, "\x00")))
	return "AUTOB_" + hex.EncodeToString(sum[:])[:58]
}

func activeEncounterStatus(status string) bool {
	switch status {
	case "ADMITTED", "IN_HOSPITAL", "DISCHARGE_PENDING":
		return true
	default:
		return false
	}
}

func dayStart(value time.Time) time.Time {
	local := value.In(inpatientBillingLocation)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0,
		inpatientBillingLocation)
}
