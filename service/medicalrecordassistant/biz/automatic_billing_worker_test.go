package biz

import (
	"context"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/inpatientbilling"
)

type automaticBillingStore struct {
	cycles    []*InpatientBillingCycle
	jobs      []*InpatientBillingJob
	done      []string
	failed    []string
	transfers map[string]bool
}

func (s *automaticBillingStore) ListInpatientBillingCycles(
	context.Context, int64,
) ([]*InpatientBillingCycle, error) {
	return s.cycles, nil
}

func (s *automaticBillingStore) ListInpatientTransferDays(
	context.Context, string, int64, int64,
) (map[string]bool, error) {
	return s.transfers, nil
}

func (s *automaticBillingStore) EnsureInpatientBillingJob(
	_ context.Context, item *InpatientBillingJob,
) (bool, error) {
	for _, job := range s.jobs {
		if job.EncounterNo == item.EncounterNo &&
			job.BillingDate == item.BillingDate &&
			job.TriggerType == item.TriggerType {
			return false, nil
		}
	}
	copy := *item
	s.jobs = append(s.jobs, &copy)
	return true, nil
}

func (s *automaticBillingStore) ClaimInpatientBillingJobs(
	_ context.Context, owner string, _ int, _ int64,
) ([]*InpatientBillingJob, error) {
	out := make([]*InpatientBillingJob, 0, len(s.jobs))
	for _, job := range s.jobs {
		if job.Status == "" || job.Status == "PENDING" {
			job.Status, job.LeaseOwner = "PROCESSING", owner
			out = append(out, job)
		}
	}
	return out, nil
}

func (s *automaticBillingStore) MarkInpatientBillingJobDone(
	_ context.Context, jobID, _ string,
) error {
	s.done = append(s.done, jobID)
	for _, job := range s.jobs {
		if job.JobID == jobID {
			job.Status = "DONE"
		}
	}
	return nil
}

func (s *automaticBillingStore) MarkInpatientBillingJobFailed(
	_ context.Context, jobID, _, message string, _ int64,
) (bool, error) {
	s.failed = append(s.failed, jobID+":"+message)
	return false, nil
}

type automaticBillingRecorder struct {
	*inpatientBillingRecorder
	requests []inpatientbilling.AutomaticInput
}

func (r *automaticBillingRecorder) CreateAutomaticCharges(
	_ context.Context, req inpatientbilling.AutomaticInput,
) ([]*mra.InpatientChargeDTO, error) {
	r.requests = append(r.requests, req)
	return []*mra.InpatientChargeDTO{{
		ChargeId: "AUTO_CHARGE_1", EncounterNo: req.EncounterNo,
		ItemCode: "AUTO_" + req.ChargeTrigger, AmountCents: 5000,
	}}, nil
}

func TestRunInpatientAutomaticBillingUsesShanghaiCalendarDays(t *testing.T) {
	location := time.FixedZone("Asia/Shanghai", 8*60*60)
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, location)
	admitted := time.Date(2026, 12, 24, 23, 0, 0, 0, location)
	store := &automaticBillingStore{
		cycles: []*InpatientBillingCycle{{
			EncounterNo: "ENC_AUTO", PatientID: "P_AUTO", WardID: "WARD_AUTO",
			AdmittedAtMs: admitted.UnixMilli(), Status: "IN_HOSPITAL",
		}},
	}
	bill := &automaticBillingRecorder{inpatientBillingRecorder: &inpatientBillingRecorder{}}
	dimensions := &historicalBillingDimensionsStub{dims: &contract.InpatientBillingDimensions{
		Department: "内科", WardID: "WARD_AUTO", BedClass: "STANDARD",
		NursingLevel: "LEVEL_2", DoctorTitle: "主治医师",
	}}
	service := NewService(Dependencies{
		AutomaticBilling: store, InpatientBilling: bill, Inpatient: dimensions,
	})
	service.now = func() time.Time { return now }

	processed, err := service.RunInpatientAutomaticBillingOnce(t.Context())
	if err != nil || !processed {
		t.Fatalf("processed=%v err=%v", processed, err)
	}
	if len(store.jobs) != 2 || len(bill.requests) != 2 || len(store.done) != 2 {
		t.Fatalf("jobs=%+v requests=%d done=%v", store.jobs, len(bill.requests), store.done)
	}
	seen := map[string]bool{}
	for _, job := range store.jobs {
		seen[job.BillingDate+"|"+job.TriggerType] = true
		if job.BillingDate == "2026-12-24" && !job.AdmissionDay {
			t.Fatalf("admission day not marked: %+v", job)
		}
		if job.BillingDate == "2026-12-25" && job.AdmissionDay {
			t.Fatalf("next calendar day marked as admission: %+v", job)
		}
	}
	for _, key := range []string{
		"2026-12-24|BED_OCCUPANCY", "2026-12-24|CARE_LEVEL",
	} {
		if !seen[key] {
			t.Fatalf("missing billing job %s in %+v", key, seen)
		}
	}
}
