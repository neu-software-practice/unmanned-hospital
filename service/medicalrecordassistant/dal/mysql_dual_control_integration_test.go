//go:build integration

package dal

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

func TestMySQLDualControlApprovalLifecycle(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires MYSQL_DSN")
	}
	ctx := t.Context()
	db, err := dbx.Open(ctx, config.MySQLDSN("medicalrecordassistant"), dbx.PoolConfig{MaxOpen: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store := New(db)
	suffix := idgen.NewEventID()
	approvalID := "APPROVAL_IT_" + suffix
	requestID := "APPROVAL_REQ_IT_" + suffix
	now := time.Now().UnixMilli()
	t.Cleanup(func() {
		cleanup := context.Background()
		_, _ = db.ExecContext(cleanup,
			`DELETE FROM dual_control_approvals WHERE approval_id=?`, approvalID)
		_, _ = db.ExecContext(cleanup,
			`DELETE FROM audit_events WHERE request_id LIKE ?`, "%"+suffix+"%")
	})
	item, err := store.CreateDualControlApproval(ctx, &mra.DualControlApprovalDTO{
		ApprovalId: approvalID, Action: "INPATIENT_REFUND",
		ResourceType: "billing_order", ResourceId: "PAY_IT",
		PayloadHash: strings.Repeat("a", 64), RequestReason: "退款双人审批",
		CreatedAtMs: now, ExpiresAtMs: now + 60_000,
	}, "CASHIER_1", requestID)
	if err != nil || item.Status != "PENDING" || item.RequestedBy != "CASHIER_1" {
		t.Fatalf("created approval=%+v err=%v", item, err)
	}
	if _, err = store.DecideDualControlApproval(ctx, approvalID, 1, "APPROVE",
		"自审", "CASHIER_1", "DECIDE_SELF_"+suffix, now+1); errno.CodeOf(err) == 0 {
		t.Fatal("requester approved own command")
	}
	decided, err := store.DecideDualControlApproval(ctx, approvalID, 1, "APPROVE",
		"独立复核通过", "CASHIER_2", "DECIDE_OK_"+suffix, now+2)
	if err != nil || decided.Status != "APPROVED" || decided.DecidedBy != "CASHIER_2" {
		t.Fatalf("decided approval=%+v err=%v", decided, err)
	}
	applied, err := store.MarkDualControlApprovalApplied(
		ctx, approvalID, "CASHIER_1", "APPLY_OK_"+suffix,
	)
	if err != nil || applied.Status != "APPLIED" || applied.AppliedAtMs == 0 {
		t.Fatalf("applied approval=%+v err=%v", applied, err)
	}
	replay, err := store.MarkDualControlApprovalApplied(
		ctx, approvalID, "CASHIER_1", "APPLY_OK_"+suffix,
	)
	if err != nil || replay.Status != "APPLIED" {
		t.Fatalf("approval replay=%+v err=%v", replay, err)
	}
}

func TestMySQLInpatientAutomaticBillingJobsAreClaimedOnce(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires MYSQL_DSN")
	}
	ctx := t.Context()
	db, err := dbx.Open(ctx, config.MySQLDSN("medicalrecordassistant"), dbx.PoolConfig{MaxOpen: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store := New(db)
	suffix := idgen.NewEventID()
	encounterNo := "ENC_BILLJOB_" + suffix
	now := time.Now().UnixMilli()
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(),
			`DELETE FROM inpatient_billing_jobs WHERE encounter_no=?`, encounterNo)
	})
	for index, trigger := range []string{"BED_OCCUPANCY", "CARE_LEVEL"} {
		inserted, err := store.EnsureInpatientBillingJob(ctx, &contract.InpatientBillingJob{
			JobID:       "BILLJOB_IT_" + suffix + "_" + trigger,
			EncounterNo: encounterNo, PatientID: "P_JOB", BillingDate: "2026-12-24",
			TriggerType: trigger, SourceType: trigger,
			SourceID:      "AUTO:2026-12-24:" + trigger,
			EffectiveAtMs: now + int64(index), RequestID: "AUTO_REQ_" + suffix + "_" + trigger,
		})
		if err != nil || !inserted {
			t.Fatalf("ensure %s inserted=%v err=%v", trigger, inserted, err)
		}
	}
	duplicate, err := store.EnsureInpatientBillingJob(ctx, &contract.InpatientBillingJob{
		JobID: "BILLJOB_DUP_" + suffix, EncounterNo: encounterNo,
		PatientID: "P_JOB", BillingDate: "2026-12-24", TriggerType: "CARE_LEVEL",
		SourceType: "CARE_LEVEL", SourceID: "AUTO:2026-12-24:CARE_LEVEL",
		EffectiveAtMs: now, RequestID: "AUTO_REQ_DUP_" + suffix,
	})
	if err != nil || duplicate {
		t.Fatalf("duplicate job inserted=%v err=%v", duplicate, err)
	}
	owner := "owner-1"
	jobs, err := store.ClaimInpatientBillingJobs(ctx, owner, 10, 30_000)
	if err != nil || len(jobs) != 2 {
		t.Fatalf("claimed jobs=%+v err=%v", jobs, err)
	}
	if err = store.MarkInpatientBillingJobDone(ctx, jobs[0].JobID, owner); err != nil {
		t.Fatal(err)
	}
	dead, err := store.MarkInpatientBillingJobFailed(
		ctx, jobs[1].JobID, owner, "billing unavailable", now+1000,
	)
	if err != nil || dead {
		t.Fatalf("failed job dead=%v err=%v", dead, err)
	}
	again, err := store.ClaimInpatientBillingJobs(ctx, owner, 10, 30_000)
	if err != nil || len(again) != 0 {
		t.Fatalf("completed/in-backoff jobs reclaimed=%+v err=%v", again, err)
	}
}

func TestMySQLInformedConsentRecordViolatesNoLegacyTypeConstraint(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires MYSQL_DSN")
	}
	ctx := t.Context()
	db, err := dbx.Open(ctx, config.MySQLDSN("medicalrecordassistant"), dbx.PoolConfig{MaxOpen: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	suffix := idgen.NewEventID()
	recordID := "CONSENT_IT_" + suffix
	now := time.Now().UnixMilli()
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(),
			`DELETE FROM inpatient_records WHERE record_id=?`, recordID)
	})
	_, err = db.ExecContext(ctx, `INSERT INTO inpatient_records
 (record_id,resource_type,business_no,encounter_no,patient_id,ward_id,status,row_version,
  priority,source_type,source_id,effective_at_ms,amount_cents,data_json,request_id,
  dedupe_key,created_by,created_at_ms,updated_at_ms)
 VALUES(?,'INFORMED_CONSENT',?,'','P_CONSENT','','DRAFT',1,'NORMAL','','',?,
  0,JSON_OBJECT('consent_type','SURGERY'),?,'','DOC_CONSENT',?,?)`,
		recordID, "CONSENT_NO_"+suffix, now, "CONSENT_REQ_"+suffix, now, now)
	if err != nil {
		t.Fatalf("informed consent migration constraint rejected record: %v", err)
	}
}
