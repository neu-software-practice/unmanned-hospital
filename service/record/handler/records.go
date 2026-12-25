package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (h *Handler) profileOrDefault(ctx context.Context, id string) (*record.PatientProfileDTO, error) {
	p, err := lookupProfile(ctx, h.db, id)
	if errors.Is(err, sql.ErrNoRows) {
		return &record.PatientProfileDTO{PatientId: id, Gender: "UNKNOWN", Allergies: []string{}, ChronicDiseases: []string{}}, nil
	}
	return p, err
}

func lookupProfile(ctx context.Context, q rowQuerier, id string) (*record.PatientProfileDTO, error) {
	p := &record.PatientProfileDTO{PatientId: id}
	var allergies, chronic []byte
	err := q.QueryRowContext(ctx, `SELECT is_profile_initialized=1,age,gender,allergies,chronic_diseases,updated_at_ms
 FROM patient_profiles WHERE patient_id=?`, id).Scan(&p.IsInitialized, &p.Age, &p.Gender, &allergies, &chronic, &p.UpdatedAtMs)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(allergies, &p.Allergies); err != nil {
		return nil, err
	}
	return p, json.Unmarshal(chronic, &p.ChronicDiseases)
}

func (h *Handler) GetPatientProfile(ctx context.Context, r *record.GetPatientProfileReq) (*record.GetPatientProfileResp, error) {
	if r == nil || !valid(r.PatientId, 64) {
		return &record.GetPatientProfileResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	p, err := h.profileOrDefault(ctx, r.PatientId)
	if err != nil {
		return nil, err
	}
	return &record.GetPatientProfileResp{Base: errno.OkBaseResp(), Profile: p}, nil
}

func (h *Handler) UpsertPatientProfile(ctx context.Context, r *record.UpsertPatientProfileReq) (*record.UpsertPatientProfileResp, error) {
	if r == nil || !valid(r.PatientId, 64) || r.Age < 0 || utf8.RuneCountInString(r.Gender) > 16 {
		return &record.UpsertPatientProfileResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	gender := r.Gender
	if gender == "" {
		gender = "UNKNOWN"
	}
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Registration owns the account. A profile save cannot create credentials.
	_, err = tx.ExecContext(ctx, `UPDATE patient_profiles SET age=?,gender=?,allergies=?,chronic_diseases=?,
 is_profile_initialized=1,updated_at_ms=? WHERE patient_id=?`, r.Age, gender, listJSON(r.Allergies), listJSON(r.ChronicDiseases), time.Now().UnixMilli(), r.PatientId)
	if err != nil {
		return nil, err
	}
	p, err := lookupProfile(ctx, tx, r.PatientId)
	if errors.Is(err, sql.ErrNoRows) {
		return &record.UpsertPatientProfileResp{Base: errno.ToBaseResp(errno.ErrNotFound)}, nil
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &record.UpsertPatientProfileResp{Base: errno.OkBaseResp(), Profile: p}, nil
}

func queryList[T any](ctx context.Context, db *sql.DB, scan func(*sql.Rows, *T) error, q string, args ...any) ([]*T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []*T{}
	for rows.Next() {
		item := new(T)
		if err := scan(rows, item); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

const historyOrder = " ORDER BY created_at DESC,session_id DESC LIMIT "
const timeMS = "CAST(UNIX_TIMESTAMP(created_at)*1000 AS SIGNED)"

func (h *Handler) GetPatientMedicalRecord(ctx context.Context, r *record.GetPatientMedicalRecordReq) (*record.GetPatientMedicalRecordResp, error) {
	if r == nil || !valid(r.PatientId, 64) {
		return &record.GetPatientMedicalRecordResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	p, err := h.profileOrDefault(ctx, r.PatientId)
	if err != nil {
		return nil, err
	}
	m := &record.MedicalRecordSummary{PatientId: p.PatientId, Age: p.Age, Gender: p.Gender, Allergies: p.Allergies, ChronicDiseases: p.ChronicDiseases, PastDiagnoses: []string{}}
	m.RecentExams, err = queryList(ctx, h.db, func(row *sql.Rows, e *consult.ExamItemResult_) error {
		return row.Scan(&e.ExamName, &e.Summary, &e.ReportedAt)
	}, `SELECT exam_name,summary,`+h.dialect.reportedDate+` FROM exam_reports
 WHERE patient_id=? ORDER BY reported_at DESC,created_at_ms DESC,report_id DESC LIMIT 10`, r.PatientId) //nolint:gosec // G202: static SQL dialect constant.
	if err != nil {
		return nil, err
	}
	m.PastVisits, err = queryList(ctx, h.db, func(row *sql.Rows, v *record.PastVisitSummary) error {
		return row.Scan(&v.SessionId, &v.ConsultMode, &v.DoctorName, &v.ChiefComplaint, &v.FsmState, &v.Diagnosis, &v.Advice, &v.CreatedAtMs)
	}, `SELECT session_id,consult_mode,doctor_name,chief_complaint,fsm_state,diagnosis,COALESCE(advice,''),`+h.dialect.timeMS+
		" FROM consult_sessions WHERE patient_id=?"+historyOrder+"10", r.PatientId) //nolint:gosec // G202: static SQL dialect constant.
	if err != nil {
		return nil, err
	}
	rows, err := h.db.QueryContext(ctx, "SELECT diagnosis FROM consult_sessions WHERE patient_id=? AND TRIM(diagnosis)<>''"+historyOrder+"5", r.PatientId)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		m.PastDiagnoses = append(m.PastDiagnoses, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &record.GetPatientMedicalRecordResp{Base: errno.OkBaseResp(), Record: m}, nil
}

func (h *Handler) ListPatientRecords(ctx context.Context, r *record.ListPatientRecordsReq) (*record.ListPatientRecordsResp, error) {
	if r == nil || !valid(r.PatientId, 64) || r.Limit < 0 || r.Offset < 0 {
		return &record.ListPatientRecordsResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	limit := r.Limit
	if limit == 0 {
		limit = 20
	}
	sessions, err := queryList(ctx, h.db, func(row *sql.Rows, s *record.SessionBrief) error {
		return row.Scan(&s.SessionId, &s.ConsultMode, &s.DoctorName, &s.ChiefComplaint, &s.FinalState, &s.DiagnosisSummary, &s.CreatedAtMs)
	}, "SELECT session_id,consult_mode,doctor_name,chief_complaint,fsm_state,diagnosis,"+h.dialect.timeMS+
		" FROM consult_sessions WHERE patient_id=?"+historyOrder+"? OFFSET ?", r.PatientId, limit, r.Offset) //nolint:gosec // G202: static SQL dialect constant.
	if err != nil {
		return nil, err
	}
	return &record.ListPatientRecordsResp{Base: errno.OkBaseResp(), Sessions: sessions}, nil
}

func (h *Handler) GetSessionSnapshot(ctx context.Context, r *record.GetSessionSnapshotReq) (*record.GetSessionSnapshotResp, error) {
	if r == nil || !valid(r.SessionId, 64) || !valid(r.PatientId, 64) {
		return &record.GetSessionSnapshotResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	out := &record.GetSessionSnapshotResp{Base: errno.OkBaseResp(), SessionId: r.SessionId}
	err := h.db.QueryRowContext(ctx, `SELECT fsm_state,snapshot_json FROM consult_sessions
 WHERE session_id=? AND patient_id=? AND fsm_state='S_WAIT_EXAM' AND snapshot_json<>''`, r.SessionId, r.PatientId).Scan(&out.FsmState, &out.SnapshotJson)
	if errors.Is(err, sql.ErrNoRows) {
		return &record.GetSessionSnapshotResp{Base: errno.ToBaseResp(errno.ErrNotFound)}, nil
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (h *Handler) GetSessionDetail(ctx context.Context, r *record.GetSessionDetailReq) (*record.GetSessionDetailResp, error) {
	if r == nil || !valid(r.SessionId, 64) || !valid(r.PatientId, 64) {
		return &record.GetSessionDetailResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	out := &record.GetSessionDetailResp{Base: errno.OkBaseResp(), SessionId: r.SessionId}
	var exam, rx []byte
	// ByDoctor changes who the gateway authorizes, never the patient filter.
	err := h.db.QueryRowContext(ctx, `SELECT fsm_state,consult_mode,doctor_name,NULLIF(diagnosis,''),NULLIF(advice,''),
 NULLIF(pickup_code,''),NULLIF(order_status,''),exam_advice_json,
 (SELECT prescription_json FROM prescriptions WHERE session_id=s.session_id ORDER BY created_at_ms DESC LIMIT 1)
 FROM consult_sessions s WHERE session_id=? AND patient_id=?`, r.SessionId, r.PatientId).Scan(
		&out.FinalState, &out.ConsultMode, &out.DoctorName, &out.Diagnosis, &out.Advice, &out.PickupCode, &out.OrderStatus, &exam, &rx)
	if errors.Is(err, sql.ErrNoRows) {
		return &record.GetSessionDetailResp{Base: errno.ToBaseResp(errno.ErrNotFound)}, nil
	}
	if err != nil {
		return nil, err
	}
	if len(exam) > 0 {
		if err = json.Unmarshal(exam, &out.ExamAdvice); err != nil {
			return nil, err
		}
	}
	if len(rx) > 0 {
		if err = json.Unmarshal(rx, &out.Prescription); err != nil {
			return nil, err
		}
	}
	out.Messages, err = queryList(ctx, h.db, func(row *sql.Rows, m *record.MessageItem) error {
		var ids []byte
		if err := row.Scan(&m.TurnNo, &m.Role, &m.FsmState, &m.Content, &m.ToolCallJson, &m.CreatedAtMs, &ids); err != nil {
			return err
		}
		return json.Unmarshal(ids, &m.MediaIds)
	}, `SELECT turn_no,role,fsm_state,content,COALESCE(tool_call_json,''),created_at_ms,media_ids_json
 FROM consult_messages WHERE session_id=? ORDER BY turn_no,id`, r.SessionId)
	if err != nil {
		return nil, err
	}
	return out, nil
}
