package dal

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
)

var chinaBusinessLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

func (s *Store) ListInpatientBillingCycles(
	ctx context.Context, nowMS int64,
) ([]*contract.InpatientBillingCycle, error) {
	var rows []struct {
		EncounterNo    string `db:"encounter_no"`
		PatientID      string `db:"patient_id"`
		WardID         string `db:"ward_id"`
		AdmittedAtMs   int64  `db:"admitted_at_ms"`
		DischargedAtMs int64  `db:"discharged_at_ms"`
		UpdatedAtMs    int64  `db:"updated_at_ms"`
		Status         string `db:"status"`
	}
	if err := sqlx.SelectContext(ctx, s.db, &rows, `SELECT encounter_no,patient_id,
 ward_id,admitted_at_ms,discharged_at_ms,updated_at_ms,status
 FROM inpatient_encounters
 WHERE status IN ('ADMITTED','IN_HOSPITAL','DISCHARGE_PENDING','DISCHARGED',
 'TRANSFERRED','DECEASED','LEFT_AGAINST_ADVICE')
 AND (status IN ('ADMITTED','IN_HOSPITAL','DISCHARGE_PENDING')
      OR updated_at_ms>=?)
 ORDER BY updated_at_ms DESC,encounter_no LIMIT 500`, nowMS-7*24*60*60*1000); err != nil {
		return nil, err
	}
	out := make([]*contract.InpatientBillingCycle, 0, len(rows))
	for _, row := range rows {
		out = append(out, &contract.InpatientBillingCycle{
			EncounterNo: row.EncounterNo, PatientID: row.PatientID,
			WardID: row.WardID, AdmittedAtMs: row.AdmittedAtMs,
			DischargedAtMs: row.DischargedAtMs, UpdatedAtMs: row.UpdatedAtMs,
			Status: row.Status,
		})
	}
	return out, nil
}

func (s *Store) ListInpatientTransferDays(
	ctx context.Context, encounterNo string, fromMS, toMS int64,
) (map[string]bool, error) {
	var timestamps []int64
	if err := sqlx.SelectContext(ctx, s.db, &timestamps, `SELECT effective_at_ms
 FROM encounter_events WHERE encounter_no=? AND event_type='BED_TRANSFER'
 AND effective_at_ms>=? AND effective_at_ms<?`, encounterNo, fromMS, toMS); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, atMS := range timestamps {
		out[time.UnixMilli(atMS).In(chinaBusinessLocation).Format("2006-01-02")] = true
	}
	return out, nil
}

func (s *Store) EnsureInpatientBillingJob(
	ctx context.Context, item *contract.InpatientBillingJob,
) (bool, error) {
	now := s.now().UnixMilli()
	result, err := s.db.ExecContext(ctx, `INSERT IGNORE INTO inpatient_billing_jobs
 (job_id,encounter_no,patient_id,billing_date,trigger_type,source_type,source_id,
 effective_at_ms,admission_day,discharge_day,transfer_day,status,attempts,
 max_attempts,available_at_ms,lease_owner,lease_expires_at_ms,request_id,
 last_error,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,'PENDING',0,5,?,'',0,?,'',?,?)`,
		item.JobID, item.EncounterNo, item.PatientID, item.BillingDate,
		item.TriggerType, item.SourceType, item.SourceID, item.EffectiveAtMs,
		item.AdmissionDay, item.DischargeDay, item.TransferDay, now,
		item.RequestID, now, now)
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected > 0, err
}

func (s *Store) ClaimInpatientBillingJobs(
	ctx context.Context, owner string, limit int, leaseMS int64,
) ([]*contract.InpatientBillingJob, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	now := s.now().UnixMilli()
	out := make([]*contract.InpatientBillingJob, 0, limit)
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var rows []struct {
			JobID         string `db:"job_id"`
			EncounterNo   string `db:"encounter_no"`
			PatientID     string `db:"patient_id"`
			BillingDate   string `db:"billing_date"`
			TriggerType   string `db:"trigger_type"`
			SourceType    string `db:"source_type"`
			SourceID      string `db:"source_id"`
			EffectiveAtMs int64  `db:"effective_at_ms"`
			AdmissionDay  bool   `db:"admission_day"`
			DischargeDay  bool   `db:"discharge_day"`
			TransferDay   bool   `db:"transfer_day"`
			Attempts      int    `db:"attempts"`
			MaxAttempts   int    `db:"max_attempts"`
			RequestID     string `db:"request_id"`
		}
		if err := sqlx.SelectContext(ctx, tx, &rows, `SELECT job_id,encounter_no,
 patient_id,billing_date,trigger_type,source_type,source_id,effective_at_ms,
 admission_day,discharge_day,transfer_day,attempts,max_attempts,request_id
 FROM inpatient_billing_jobs
 WHERE status='PENDING' AND available_at_ms<=?
   AND (lease_expires_at_ms=0 OR lease_expires_at_ms<=?)
 ORDER BY available_at_ms,job_id LIMIT ? FOR UPDATE SKIP LOCKED`,
			now, now, limit); err != nil {
			return err
		}
		for _, row := range rows {
			if _, err := tx.ExecContext(ctx, `UPDATE inpatient_billing_jobs
 SET status='PROCESSING',lease_owner=?,lease_expires_at_ms=?,updated_at_ms=?
 WHERE job_id=?`, owner, now+leaseMS, now, row.JobID); err != nil {
				return err
			}
			out = append(out, &contract.InpatientBillingJob{
				JobID: row.JobID, EncounterNo: row.EncounterNo,
				PatientID: row.PatientID, BillingDate: row.BillingDate,
				TriggerType: row.TriggerType, SourceType: row.SourceType,
				SourceID: row.SourceID, EffectiveAtMs: row.EffectiveAtMs,
				AdmissionDay: row.AdmissionDay, DischargeDay: row.DischargeDay,
				TransferDay: row.TransferDay, Status: "PROCESSING",
				Attempts: row.Attempts, MaxAttempts: row.MaxAttempts,
				RequestID: row.RequestID, LeaseOwner: owner,
			})
		}
		return nil
	})
	return out, err
}

func (s *Store) MarkInpatientBillingJobDone(
	ctx context.Context, jobID, owner string,
) error {
	now := s.now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `UPDATE inpatient_billing_jobs
 SET status='DONE',lease_owner='',lease_expires_at_ms=0,last_error='',updated_at_ms=?
 WHERE job_id=? AND lease_owner=? AND status='PROCESSING'`, now, jobID, owner)
	return err
}

func (s *Store) MarkInpatientBillingJobFailed(
	ctx context.Context, jobID, owner, message string, retryAtMS int64,
) (bool, error) {
	dead := false
	now := s.now().UnixMilli()
	message = truncateUTF8(message, 1000)
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var job struct {
			Attempts    int `db:"attempts"`
			MaxAttempts int `db:"max_attempts"`
		}
		if err := sqlx.GetContext(ctx, tx, &job, `SELECT attempts,max_attempts
 FROM inpatient_billing_jobs WHERE job_id=? AND lease_owner=? AND status='PROCESSING'
 FOR UPDATE`, jobID, owner); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		attempts := job.Attempts + 1
		nextStatus, available := "PENDING", retryAtMS
		if attempts >= job.MaxAttempts {
			dead = true
			nextStatus, available = "DEAD", now
		}
		_, err := tx.ExecContext(ctx, `UPDATE inpatient_billing_jobs
 SET status=?,attempts=?,available_at_ms=?,lease_owner='',lease_expires_at_ms=0,
 last_error=?,updated_at_ms=? WHERE job_id=?`,
			nextStatus, attempts, available, message, now, jobID)
		return err
	})
	return dead, err
}
