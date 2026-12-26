package dal

import (
	"context"
	"errors"

	"github.com/jmoiron/sqlx"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type clinicalResultRow struct {
	ResultId          string `db:"result_id"`
	ResultNo          string `db:"result_no"`
	ReportVersion     int32  `db:"report_version"`
	EncounterNo       string `db:"encounter_no"`
	PatientId         string `db:"patient_id"`
	RequestRecordId   string `db:"request_record_id"`
	RequestBusinessNo string `db:"request_business_no"`
	ResultKind        string `db:"result_kind"`
	Status            string `db:"status"`
	SourceSystem      string `db:"source_system"`
	SourceResultId    string `db:"source_result_id"`
	SourceVersion     string `db:"source_version"`
	Summary           string `db:"summary"`
	ContentJSON       []byte `db:"content_json"`
	Critical          bool   `db:"critical"`
	CriticalRecordId  string `db:"critical_record_id"`
	PublishedAtMs     int64  `db:"published_at_ms"`
	CreatedAtMs       int64  `db:"created_at_ms"`
}

func (r clinicalResultRow) dto() *mra.ClinicalResultDTO {
	return &mra.ClinicalResultDTO{
		ResultId: r.ResultId, ResultNo: r.ResultNo, ReportVersion: r.ReportVersion,
		EncounterNo: r.EncounterNo, PatientId: r.PatientId,
		RequestRecordId: r.RequestRecordId, RequestBusinessNo: r.RequestBusinessNo,
		ResultKind: r.ResultKind, Status: r.Status, SourceSystem: r.SourceSystem,
		SourceResultId: r.SourceResultId, SourceVersion: r.SourceVersion,
		Summary: r.Summary, ContentJson: string(r.ContentJSON), Critical: r.Critical,
		CriticalRecordId: r.CriticalRecordId, PublishedAtMs: r.PublishedAtMs,
		CreatedAtMs: r.CreatedAtMs,
	}
}

const clinicalResultSelect = `SELECT result_id,result_no,report_version,encounter_no,
 patient_id,request_record_id,request_business_no,result_kind,status,source_system,
 source_result_id,source_version,summary,content_json,critical,critical_record_id,
 published_at_ms,created_at_ms FROM clinical_results`

func (s *Store) PublishClinicalResult(
	ctx context.Context, item *mra.ClinicalResultDTO, actorID, requestID string,
) (*mra.ClinicalResultDTO, error) {
	if existing, err := s.clinicalResultByRequest(ctx, requestID); err == nil {
		return existing, nil
	} else if !errors.Is(err, errno.ErrNotFound) {
		return nil, err
	}
	now := s.now().UnixMilli()
	err := dbx.WithTx(ctx, s.db, func(tx *sqlx.Tx) error {
		var request inpatientRecordRow
		if err := sqlx.GetContext(ctx, tx, &request, inpatientRecordSelect+
			" WHERE record_id=? FOR UPDATE", item.RequestRecordId); err != nil {
			return notFound(err)
		}
		if request.ResourceType != "CLINICAL_REQUEST" && request.ResourceType != "SPECIMEN" {
			return errno.ErrInvalidParam.WithMsg("result must bind to a clinical request or specimen")
		}
		encounter, err := getEncounterBy(ctx, tx, "encounter_no=?", request.EncounterNo, true)
		if err != nil {
			return notFound(err)
		}
		if encounter.Status == "ARCHIVED" {
			return errno.ErrInvalidParam.WithMsg("archived encounter cannot accept new results")
		}
		item.EncounterNo = encounter.EncounterNo
		item.PatientId = encounter.PatientId
		item.RequestBusinessNo = request.BusinessNo
		var latestVersion int32
		if err := tx.GetContext(ctx, &latestVersion, `SELECT COALESCE(MAX(report_version),0)
 FROM clinical_results WHERE result_no=? FOR UPDATE`, item.ResultNo); err != nil {
			return err
		}
		item.ReportVersion = latestVersion + 1
		if latestVersion > 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE clinical_results SET status='SUPERSEDED'
 WHERE result_no=? AND status='PUBLISHED'`, item.ResultNo); err != nil {
				return err
			}
		}
		item.Status = "PUBLISHED"
		item.CriticalRecordId = ""
		if item.Critical {
			item.CriticalRecordId = newID("CRITREC_")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO clinical_results
 (result_id,result_no,report_version,encounter_no,patient_id,request_record_id,
 request_business_no,result_kind,status,source_system,source_result_id,source_version,
 summary,content_json,critical,critical_record_id,published_at_ms,request_id,created_by,created_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			item.ResultId, item.ResultNo, item.ReportVersion, item.EncounterNo,
			item.PatientId, item.RequestRecordId, item.RequestBusinessNo, item.ResultKind,
			item.Status, item.SourceSystem, item.SourceResultId, item.SourceVersion,
			item.Summary, []byte(item.ContentJson), item.Critical, item.CriticalRecordId,
			item.PublishedAtMs, requestID, actorID, now); err != nil {
			return duplicateConflict(err, "clinical result version or source already exists")
		}
		if item.CriticalRecordId != "" {
			criticalData, err := jsonValue(map[string]any{
				"result_id": item.ResultId, "result_no": item.ResultNo,
				"report_version": item.ReportVersion, "result_kind": item.ResultKind,
				"summary": item.Summary, "source_result_id": item.SourceResultId,
				"request_record_id": item.RequestRecordId,
			})
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO inpatient_records
 (record_id,resource_type,business_no,encounter_no,patient_id,ward_id,status,row_version,
 priority,source_type,source_id,effective_at_ms,amount_cents,data_json,request_id,
 dedupe_key,created_by,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,1,'URGENT','CLINICAL_RESULT',?,?,0,?,?,?,?,?,?)`,
				item.CriticalRecordId, "CRITICAL_VALUE", "CRIT_"+item.CriticalRecordId,
				encounter.EncounterNo, encounter.PatientId, encounter.WardId, "OPEN",
				item.ResultId, item.PublishedAtMs, criticalData,
				"CRITICAL:"+item.ResultId, "CRITICAL:"+item.ResultId,
				actorID, now, now); err != nil {
				return duplicateConflict(err, "critical value already generated")
			}
			if err := s.enqueueOutboxTx(ctx, tx, "CRITICAL_VALUE", item.CriticalRecordId,
				"CRITICAL_VALUE_OPENED", map[string]any{
					"record_id": item.CriticalRecordId, "result_id": item.ResultId,
					"encounter_no": encounter.EncounterNo, "summary": item.Summary,
				}, "CRITICAL:"+item.ResultId, now); err != nil {
				return err
			}
			if encounter.AttendingDoctorId != "" {
				if err := createNotificationTx(ctx, tx, encounter.AttendingDoctorId, "DOCTOR",
					encounter.WardId, encounter.EncounterNo, encounter.PatientId,
					"CRITICAL_VALUE", item.CriticalRecordId,
					"危急结果待确认: "+item.Summary, "CRITICAL",
					item.PublishedAtMs+300_000, map[string]any{
						"result_id": item.ResultId, "critical_record_id": item.CriticalRecordId,
						"summary": item.Summary,
					}, "CRITICAL:"+item.CriticalRecordId, now); err != nil {
					return err
				}
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inpatient_records SET status='REPORTED',
 data_json=JSON_SET(data_json,'$.latest_result_id',?,'$.latest_result_version',?),
 row_version=row_version+1,updated_at_ms=? WHERE record_id=? AND status NOT IN ('CLOSED','CANCELLED')`,
			item.ResultId, item.ReportVersion, now, item.RequestRecordId); err != nil {
			return err
		}
		if err := s.enqueueOutboxTx(ctx, tx, "CLINICAL_RESULT", item.ResultId,
			"CLINICAL_RESULT_PUBLISHED", map[string]any{
				"result_id": item.ResultId, "result_no": item.ResultNo,
				"report_version": item.ReportVersion, "encounter_no": encounter.EncounterNo,
				"request_record_id": item.RequestRecordId, "critical": item.Critical,
			}, requestID, now); err != nil {
			return err
		}
		if err := s.lifecycleEvent(ctx, tx, "CLINICAL_RESULT", item.ResultId,
			"PUBLISHED", map[string]any{
				"result_no": item.ResultNo, "report_version": item.ReportVersion,
				"request_record_id": item.RequestRecordId, "critical": item.Critical,
				"source_system": item.SourceSystem, "source_version": item.SourceVersion,
			}, item.PublishedAtMs, now, actorID, requestID); err != nil {
			return err
		}
		return s.audit(ctx, tx, actorID, "CLINICAL_RESULT_PUBLISH", "clinical_result",
			item.ResultId, requestID, map[string]any{
				"result_no": item.ResultNo, "report_version": item.ReportVersion,
				"request_record_id": item.RequestRecordId, "critical": item.Critical,
			}, now)
	})
	if err != nil {
		if existing, getErr := s.clinicalResultByRequest(ctx, requestID); getErr == nil {
			return existing, nil
		}
		return nil, err
	}
	return s.GetClinicalResult(ctx, item.ResultId)
}

func (s *Store) clinicalResultByRequest(
	ctx context.Context, requestID string,
) (*mra.ClinicalResultDTO, error) {
	var row clinicalResultRow
	if err := sqlx.GetContext(ctx, s.db, &row, clinicalResultSelect+" WHERE request_id=?",
		requestID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) GetClinicalResult(
	ctx context.Context, resultID string,
) (*mra.ClinicalResultDTO, error) {
	var row clinicalResultRow
	if err := sqlx.GetContext(ctx, s.db, &row, clinicalResultSelect+" WHERE result_id=?",
		resultID); err != nil {
		return nil, notFound(err)
	}
	return row.dto(), nil
}

func (s *Store) ListClinicalResults(
	ctx context.Context, encounterNo, requestRecordID string, includeSuperseded bool,
	limit, offset int32,
) ([]*mra.ClinicalResultDTO, error) {
	query := clinicalResultSelect + " WHERE encounter_no=?"
	args := []any{encounterNo}
	if requestRecordID != "" {
		query += " AND request_record_id=?"
		args = append(args, requestRecordID)
	}
	if !includeSuperseded {
		query += " AND status='PUBLISHED'"
	}
	query += " ORDER BY published_at_ms DESC,report_version DESC,result_id DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	var rows []clinicalResultRow
	if err := sqlx.SelectContext(ctx, s.db, &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]*mra.ClinicalResultDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.dto())
	}
	return out, nil
}
