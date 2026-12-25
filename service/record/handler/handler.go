package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"golang.org/x/crypto/bcrypt"
)

type sqlDialect struct {
	sqlite               bool
	timeMS               string
	reportedDate         string
	ensureSessionSQL     string
	advanceSessionSQL    string
	prescriptionPatchSQL string
}

var (
	mysqlDialect = sqlDialect{
		timeMS:            timeMS,
		reportedDate:      "COALESCE(DATE_FORMAT(reported_at,'%Y-%m-%d'),'')",
		ensureSessionSQL:  ensureSessionSQL,
		advanceSessionSQL: advanceSessionSQL,
		prescriptionPatchSQL: `UPDATE consult_sessions SET diagnosis=IF(diagnosis='',?,diagnosis),
 advice=COALESCE(NULLIF(advice,''),?),pickup_code=IF(pickup_code='',?,pickup_code),
 order_status=IF(order_status='',?,order_status),order_no=IF(order_no='',?,order_no),
 prescription_id=IF(prescription_id='',?,prescription_id) WHERE session_id=?`,
	}
	sqliteDialect = sqlDialect{
		sqlite:       true,
		timeMS:       "CAST(strftime('%s',created_at) AS INTEGER)*1000",
		reportedDate: "COALESCE(strftime('%Y-%m-%d',reported_at),'')",
		ensureSessionSQL: `INSERT INTO consult_sessions(session_id,patient_id,fsm_state,state_at_ms,created_at)
 VALUES (?,?,'S0_LOAD_RECORD',0,strftime('%Y-%m-%d %H:%M:%f',?/1000.0,'unixepoch'))
 ON CONFLICT(session_id) DO UPDATE SET
 created_at=MIN(created_at,excluded.created_at)`,
		advanceSessionSQL: `INSERT INTO consult_sessions(session_id,patient_id,fsm_state,state_at_ms,created_at)
 VALUES (?,?,?,?,strftime('%Y-%m-%d %H:%M:%f',?/1000.0,'unixepoch'))
 ON CONFLICT(session_id) DO UPDATE SET
 created_at=MIN(created_at,excluded.created_at),
 fsm_state=CASE
 WHEN consult_sessions.fsm_state IN ('S5_PAID_DISPENSED','S4_COMPLETED','S_EMERGENCY') THEN consult_sessions.fsm_state
 WHEN excluded.fsm_state IN ('S5_PAID_DISPENSED','S4_COMPLETED','S_EMERGENCY') THEN excluded.fsm_state
 WHEN excluded.state_at_ms<consult_sessions.state_at_ms THEN consult_sessions.fsm_state
 ELSE excluded.fsm_state END,
 state_at_ms=MAX(consult_sessions.state_at_ms,excluded.state_at_ms)`,
		prescriptionPatchSQL: `UPDATE consult_sessions SET diagnosis=IIF(diagnosis='',?,diagnosis),
 advice=COALESCE(NULLIF(advice,''),?),pickup_code=IIF(pickup_code='',?,pickup_code),
 order_status=IIF(order_status='',?,order_status),order_no=IIF(order_no='',?,order_no),
 prescription_id=IIF(prescription_id='',?,prescription_id) WHERE session_id=?`,
	}
)

type Handler struct {
	db          *sql.DB
	importToken string
	dialect     sqlDialect
	bcryptCost  int
}

func New(db *sql.DB) *Handler { return &Handler{db: db, dialect: mysqlDialect, bcryptCost: bcrypt.DefaultCost} }

func NewWithImportToken(db *sql.DB, importToken string) *Handler {
	return &Handler{db: db, importToken: importToken, dialect: mysqlDialect, bcryptCost: bcrypt.DefaultCost}
}

// UseSQLiteForTesting switches the handler to SQLite-compatible SQL syntax and
// minimum bcrypt cost so race-detector test runs remain fast and deterministic.
func (h *Handler) UseSQLiteForTesting() {
	h.dialect = sqliteDialect
	h.bcryptCost = bcrypt.MinCost
}

func (h *Handler) isDuplicate(err error) bool {
	if e, ok := errors.AsType[*mysql.MySQLError](err); ok && e.Number == 1062 {
		return true
	}
	return h.dialect.sqlite && err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func valid(s string, n int) bool { return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= n }

func listJSON(list []string) string {
	if list == nil {
		return "[]"
	}
	b, _ := json.Marshal(list)
	return string(b)
}

func validCredentials(username, password string) bool {
	return valid(username, 64) && password != "" && len(password) <= 72
}

func (h *Handler) RegisterPatient(ctx context.Context, r *record.RegisterPatientReq) (*record.AuthPatientResp, error) {
	out := &record.AuthPatientResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}
	if r == nil || !validCredentials(r.Username, r.Password) {
		return out, nil
	}
	name := strings.TrimSpace(r.Username)
	hash, err := bcrypt.GenerateFromPassword([]byte(r.Password), h.bcryptCost)
	if err != nil {
		return nil, err
	}
	id := idgen.NewPatientID()
	_, err = h.db.ExecContext(ctx, `INSERT INTO patient_profiles
 (patient_id,username,password_hash,allergies,chronic_diseases,updated_at_ms)
 VALUES (?,?,?,JSON_ARRAY(),JSON_ARRAY(),?)`, id, name, hash, time.Now().UnixMilli())
	if h.isDuplicate(err) {
		out.Base = errno.ToBaseResp(errno.ErrInvalidParam.WithMsg("username already exists"))
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	return &record.AuthPatientResp{Base: errno.OkBaseResp(), PatientId: id, Username: name}, nil
}

func (h *Handler) AuthPatient(ctx context.Context, r *record.AuthPatientReq) (*record.AuthPatientResp, error) {
	denied := &record.AuthPatientResp{Base: errno.ToBaseResp(errno.ErrUnauthorized)}
	if r == nil || !validCredentials(r.Username, r.Password) {
		return denied, nil
	}
	out := &record.AuthPatientResp{Base: errno.OkBaseResp()}
	var hash []byte
	err := h.db.QueryRowContext(ctx, `SELECT patient_id,username,password_hash,is_profile_initialized=1 FROM patient_profiles WHERE username=?`, strings.TrimSpace(r.Username)).Scan(&out.PatientId, &out.Username, &hash, &out.IsInitialized)
	if errors.Is(err, sql.ErrNoRows) {
		return denied, nil
	}
	if err != nil {
		return nil, err
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(r.Password)) != nil {
		return denied, nil //nolint:nilerr // Kitex business error returned via BaseResp
	}
	return out, nil
}

const doctorColumns = "doctor_id,name,department,title,specialties,bio,max_concurrent,online_status"

type scanner interface{ Scan(...any) error }

func scanDoctor(row scanner, extra ...any) (*record.DoctorInfoDTO, error) {
	d := &record.DoctorInfoDTO{}
	var raw []byte
	fields := []any{&d.DoctorId, &d.Name, &d.Department, &d.Title, &raw, &d.Bio, &d.MaxConcurrent, &d.OnlineStatus}
	if err := row.Scan(append(fields, extra...)...); err != nil {
		return nil, err
	}
	return d, json.Unmarshal(raw, &d.Specialties)
}

func (h *Handler) AuthDoctor(ctx context.Context, r *record.AuthDoctorReq) (*record.AuthDoctorResp, error) {
	denied := &record.AuthDoctorResp{Base: errno.ToBaseResp(errno.ErrUnauthorized)}
	if r == nil || !validCredentials(r.Username, r.Password) {
		return denied, nil
	}
	var hash []byte
	d, err := scanDoctor(h.db.QueryRowContext(ctx, "SELECT "+doctorColumns+",password_hash FROM doctors WHERE username=?", strings.TrimSpace(r.Username)), &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return denied, nil
	}
	if err != nil {
		return nil, err
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(r.Password)) != nil {
		return denied, nil //nolint:nilerr // Kitex business error returned via BaseResp
	}
	return &record.AuthDoctorResp{Base: errno.OkBaseResp(), Doctor: d}, nil
}

func (h *Handler) ListDoctors(ctx context.Context, r *record.ListDoctorsReq) (*record.ListDoctorsResp, error) {
	if r == nil {
		return &record.ListDoctorsResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	q := "SELECT " + doctorColumns + " FROM doctors"
	if r.OnlineOnly {
		q += " WHERE online_status=1"
	}
	rows, err := h.db.QueryContext(ctx, q+" ORDER BY doctor_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &record.ListDoctorsResp{Base: errno.OkBaseResp(), Doctors: []*record.DoctorInfoDTO{}}
	for rows.Next() {
		d, err := scanDoctor(rows)
		if err != nil {
			return nil, err
		}
		out.Doctors = append(out.Doctors, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (h *Handler) UpdateDoctorStatus(ctx context.Context, r *record.UpdateDoctorStatusReq) (*record.UpdateDoctorStatusResp, error) {
	if r == nil || !valid(r.DoctorId, 64) || (r.OnlineStatus != 0 && r.OnlineStatus != 1) {
		return &record.UpdateDoctorStatusResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, "UPDATE doctors SET online_status=?,updated_at_ms=? WHERE doctor_id=?", r.OnlineStatus, time.Now().UnixMilli(), r.DoctorId)
	if err != nil {
		return nil, err
	}
	d, err := scanDoctor(tx.QueryRowContext(ctx, "SELECT "+doctorColumns+" FROM doctors WHERE doctor_id=?", r.DoctorId))
	if errors.Is(err, sql.ErrNoRows) {
		return &record.UpdateDoctorStatusResp{Base: errno.ToBaseResp(errno.ErrNotFound)}, nil
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &record.UpdateDoctorStatusResp{Base: errno.OkBaseResp(), Doctor: d}, nil
}
