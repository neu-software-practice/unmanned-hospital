package handler

import (
	"database/sql/driver"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/go-sql-driver/mysql"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"golang.org/x/crypto/bcrypt"
)

func mockDB(t *testing.T) (*Handler, sqlmock.Sqlmock) {
	t.Helper()
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer db.Close()
		if err := m.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
	})
	return New(db), m
}

func row(columns string, values ...driver.Value) *sqlmock.Rows {
	return sqlmock.NewRows(strings.Fields(columns)).AddRow(values...)
}

type passwordHash struct{}

func (passwordHash) Match(v driver.Value) bool {
	b, ok := v.([]byte)
	return ok && bcrypt.CompareHashAndPassword(b, []byte("secret")) == nil
}

var okResult = sqlmock.NewResult(1, 1)
var duplicateKey = &mysql.MySQLError{Number: 1062}
var anyArg = sqlmock.AnyArg()

func TestRegisterPatient(t *testing.T) {
	h, m := mockDB(t)
	ctx := t.Context()
	req := &record.RegisterPatientReq{Username: " abc ", Password: "secret"}
	m.ExpectExec("INSERT INTO patient_profiles").WithArgs(anyArg, "abc", passwordHash{}, anyArg).WillReturnResult(okResult)
	r, err := h.RegisterPatient(ctx, req)
	if err != nil || r.Base.Code != 0 || !strings.HasPrefix(r.PatientId, "P") || r.IsInitialized {
		t.Fatal(r, err)
	}
	m.ExpectExec("INSERT INTO patient_profiles").WillReturnError(duplicateKey)
	if r, err = h.RegisterPatient(ctx, req); err != nil || r.Base.Code != 40001 {
		t.Fatal(r, err)
	}
	req.Username = "  "
	if r, err = h.RegisterPatient(ctx, req); err != nil || r.Base.Code != 40001 {
		t.Fatal(r, err)
	}
}

func TestAuthentication(t *testing.T) {
	h, m := mockDB(t)
	ctx := t.Context()
	hash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	for _, password := range []string{"secret", "bad"} {
		m.ExpectQuery("FROM patient_profiles WHERE username=").WithArgs("abc").WillReturnRows(row("id username hash initialized", "P1", "abc", hash, 1))
		p, err := h.AuthPatient(ctx, &record.AuthPatientReq{Username: "abc", Password: password})
		if err != nil {
			t.Fatal(err)
		}
		m.ExpectQuery("FROM doctors WHERE username=").WithArgs("abc").WillReturnRows(row("id name department title tags bio max online hash", "D1", "张", "科", "主任", `["发热"]`, "", 5, 1, hash))
		d, err := h.AuthDoctor(ctx, &record.AuthDoctorReq{Username: "abc", Password: password})
		if err != nil {
			t.Fatal(err)
		}
		if password == "secret" {
			if p.Base.Code != 0 || !p.IsInitialized || p.PatientId != "P1" || d.Base.Code != 0 || d.Doctor.Specialties[0] != "发热" {
				t.Fatal(p, d)
			}
		} else if p.Base.Code != 40101 || d.Base.Code != 40101 || d.Doctor != nil || p.PatientId != "" {
			t.Fatal(p, d)
		}
	}
	m.ExpectQuery("FROM doctors").WillReturnError(errors.New("offline"))
	if _, err := h.AuthDoctor(ctx, &record.AuthDoctorReq{Username: "abc", Password: "secret"}); err == nil {
		t.Fatal("database failure masked")
	}
}

func TestDoctorStatus(t *testing.T) {
	h, m := mockDB(t)
	ctx := t.Context()
	m.ExpectQuery("FROM doctors WHERE online_status=1 ORDER BY doctor_id").WillReturnRows(row("id name dept title tags bio max online", "D", "名", "科", "主任", "[]", "", 5, 1))
	list, err := h.ListDoctors(ctx, &record.ListDoctorsReq{OnlineOnly: true})
	if err != nil || len(list.Doctors) != 1 || list.Doctors[0].OnlineStatus != 1 {
		t.Fatal(list, err)
	}
	m.ExpectBegin()
	m.ExpectExec("UPDATE doctors").WithArgs(0, anyArg, "D").WillReturnResult(okResult)
	m.ExpectQuery("FROM doctors WHERE doctor_id=").WithArgs("D").WillReturnRows(row("id name dept title tags bio max online", "D", "名", "科", "主任", "[]", "", 5, 0))
	m.ExpectCommit()
	d, err := h.UpdateDoctorStatus(ctx, &record.UpdateDoctorStatusReq{DoctorId: "D"})
	if err != nil || d.Doctor.OnlineStatus != 0 {
		t.Fatal(d, err)
	}
	d, err = h.UpdateDoctorStatus(ctx, &record.UpdateDoctorStatusReq{DoctorId: "D", OnlineStatus: 2})
	if err != nil || d.Base.Code != 40001 {
		t.Fatal(d, err)
	}
}

func TestMissingProfileOnWrite(t *testing.T) {
	h, m := mockDB(t)
	m.ExpectBegin()
	m.ExpectExec("UPDATE patient_profiles").WillReturnResult(sqlmock.NewResult(0, 0))
	m.ExpectQuery("FROM patient_profiles WHERE patient_id=").WithArgs("missing").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	m.ExpectRollback()
	r, err := h.UpsertPatientProfile(t.Context(), &record.UpsertPatientProfileReq{PatientId: "missing"})
	if err != nil || r.Base.Code != 40401 {
		t.Fatal(r, err)
	}
}

func TestProfileAndHistory(t *testing.T) {
	h, m := mockDB(t)
	ctx := t.Context()
	const profile = "FROM patient_profiles WHERE patient_id="
	m.ExpectQuery(profile).WithArgs("P").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	p, err := h.GetPatientProfile(ctx, &record.GetPatientProfileReq{PatientId: "P"})
	if err != nil || p.Base.Code != 0 || p.Profile.IsInitialized {
		t.Fatal(p, err)
	}
	m.ExpectBegin()
	m.ExpectExec("UPDATE patient_profiles SET .*is_profile_initialized=1").WithArgs(28, "UNKNOWN", `["青霉素"]`, "[]", anyArg, "P").WillReturnResult(okResult)
	expectProfile := func() {
		m.ExpectQuery(profile).WithArgs("P").WillReturnRows(row("init age gender allergies chronic time", 1, 28, "UNKNOWN", `["青霉素"]`, "[]", 123))
	}
	expectProfile()
	m.ExpectCommit()
	saved, err := h.UpsertPatientProfile(ctx, &record.UpsertPatientProfileReq{PatientId: "P", Age: 28, Allergies: []string{"青霉素"}})
	if err != nil || !saved.Profile.IsInitialized {
		t.Fatal(saved, err)
	}
	expectProfile()
	m.ExpectQuery("FROM exam_reports .*LIMIT 10").WithArgs("P").WillReturnRows(row("name summary date", "血常规", "正常", "2025-01-15"))
	m.ExpectQuery("FROM consult_sessions .*ORDER BY created_at DESC.*LIMIT 10").WithArgs("P").WillReturnRows(row("sid mode name complaint state diagnosis advice time", "S", "HUMAN", "李", "皮疹", "S_WAIT_DOCTOR", "", "", 123))
	m.ExpectQuery("SELECT diagnosis .*TRIM.*LIMIT 5").WithArgs("P").WillReturnRows(row("diagnosis", "旧诊断"))
	r, err := h.GetPatientMedicalRecord(ctx, &record.GetPatientMedicalRecordReq{PatientId: "P"})
	if err != nil || r.Record.PastDiagnoses[0] != "旧诊断" || r.Record.RecentExams[0].ExamName != "血常规" || r.Record.PastVisits[0].ChiefComplaint != "皮疹" || r.Record.Allergies[0] != "青霉素" {
		t.Fatal(r, err)
	}
	m.ExpectQuery("FROM consult_sessions .*LIMIT .* OFFSET").WithArgs("P", 2, 4).WillReturnRows(row("sid mode name complaint state diagnosis time", "S", "HUMAN", "李", "皮疹", "S_WAIT_DOCTOR", "", 123))
	history, err := h.ListPatientRecords(ctx, &record.ListPatientRecordsReq{PatientId: "P", Limit: 2, Offset: 4})
	if err != nil || history.Sessions[0].CreatedAtMs != 123 {
		t.Fatal(history, err)
	}
}

func TestSessionReads(t *testing.T) {
	h, m := mockDB(t)
	ctx := t.Context()
	const detail = "FROM consult_sessions s WHERE session_id=. AND patient_id="
	for _, doctor := range []bool{false, true} {
		m.ExpectQuery(detail).WithArgs("S", "other").WillReturnRows(sqlmock.NewRows([]string{"id"}))
		d, err := h.GetSessionDetail(ctx, &record.GetSessionDetailReq{PatientId: "other", SessionId: "S", ByDoctor: doctor})
		if err != nil || d.Base.Code != 40401 {
			t.Fatal(d, err)
		}
	}
	m.ExpectQuery(detail).WithArgs("S", "P").WillReturnRows(row("state mode name diagnosis advice pickup status exam rx", "S5_PAID_DISPENSED", "AI", "AI诊疗引擎", nil, nil, "PICK-ABC123", "PAID", `{"suggested_exams":["检查"]}`, `{"total_amount_cents":108}`))
	m.ExpectQuery("FROM consult_messages .*ORDER BY turn_no,id").WithArgs("S").WillReturnRows(row("turn role state content tool time media", 1, "patient", "S1_CONSULTING", "你好", "", 123, `["IMG_1"]`))
	d, err := h.GetSessionDetail(ctx, &record.GetSessionDetailReq{PatientId: "P", SessionId: "S"})
	if err != nil || d.Messages[0].MediaIds[0] != "IMG_1" || d.Prescription.TotalAmountCents != 108 || d.ExamAdvice.SuggestedExams[0] != "检查" || d.GetOrderStatus() != "PAID" || d.Diagnosis != nil {
		t.Fatal(d, err)
	}
	m.ExpectQuery("WHERE session_id=. AND patient_id=. AND fsm_state='S_WAIT_EXAM'").WithArgs("S", "P").WillReturnRows(row("state snapshot", "S_WAIT_EXAM", "{}"))
	snap, err := h.GetSessionSnapshot(ctx, &record.GetSessionSnapshotReq{PatientId: "P", SessionId: "S"})
	if err != nil || snap.SnapshotJson != "{}" {
		t.Fatal(snap, err)
	}
	m.ExpectQuery("FROM patient_profiles WHERE patient_id=").WithArgs("P").WillReturnError(errors.New("db down"))
	if p, err := h.GetPatientProfile(ctx, &record.GetPatientProfileReq{PatientId: "P"}); err == nil || p != nil {
		t.Fatalf("expected (nil, err) on db error, got (%v, %v)", p, err)
	}
}
