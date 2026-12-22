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

type Handler struct {
	db          *sql.DB
	importToken string
}

func New(db *sql.DB) *Handler { return &Handler{db: db} }

func NewWithImportToken(db *sql.DB, importToken string) *Handler {
	return &Handler{db: db, importToken: importToken}
}

func duplicate(err error) bool {
	e, ok := errors.AsType[*mysql.MySQLError](err)
	return ok && e.Number == 1062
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
	hash, err := bcrypt.GenerateFromPassword([]byte(r.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	id := idgen.NewPatientID()
	_, err = h.db.ExecContext(ctx, `INSERT INTO patient_profiles
 (patient_id,username,password_hash,allergies,chronic_diseases,updated_at_ms)
 VALUES (?,?,?,JSON_ARRAY(),JSON_ARRAY(),?)`, id, name, hash, time.Now().UnixMilli())
	if duplicate(err) {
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
