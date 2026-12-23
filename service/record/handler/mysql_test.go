//go:build integration

package handler

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"golang.org/x/crypto/bcrypt"
)

// Run with -tags integration and MYSQL_DSN pointing at a disposable,
// migrated database populated by cmd/seed-records.
func TestMySQLArchive(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires disposable MYSQL_DSN")
	}
	db, err := sql.Open("mysql", config.MySQLDSN("record"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := New(db)
	ctx := t.Context()
	p, err := h.AuthPatient(ctx, &record.AuthPatientReq{Username: "patient_zhang", Password: "123456"})
	if err != nil || p.PatientId != "P10001" || !p.IsInitialized {
		t.Fatal(p, err)
	}
	doctor, err := h.AuthDoctor(ctx, &record.AuthDoctorReq{Username: "doc_li", Password: "123456"})
	if err != nil || doctor.Doctor.DoctorId != "DOC_002" {
		t.Fatal(doctor, err)
	}
	sid := idgen.NewSessionID()
	send := func(kind, body string, offset int64) {
		t.Helper()
		e := event(kind, body)
		e.PatientID = p.PatientId
		e.SessionID = sid
		e.EventID = idgen.NewEventID()
		e.OccurredAtMs += offset
		for range 2 {
			if err := h.HandleConsultEvent(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
	}
	send(contract.EventExamAdvised, `{"snapshot_json":"{\"turn_count\":2}","exam_advice":{"suggested_exams":["血常规"]}}`, 2)
	req := &record.GetSessionSnapshotReq{SessionId: sid, PatientId: p.PatientId}
	snap, err := h.GetSessionSnapshot(ctx, req)
	if err != nil || snap.SnapshotJson != `{"turn_count":2}` {
		t.Fatal(snap, err)
	}
	send(contract.EventSessionClosed, `{"final_state":"S5_PAID_DISPENSED","diagnosis":"诊断","pickup_code":"PICK-ABC123"}`, 5)
	send(contract.EventOrderStatusChanged, `{"order_status":"PICKED_UP"}`, 6)
	send(contract.EventPrescriptionIssued, `{"prescription":{"prescription_id":"`+idgen.NewPrescriptionID()+`","total_amount_cents":109,"pay_status":"UNPAID"}}`, 4)
	send(contract.EventExamUploaded, `{"turn_no":3,"media_ids":["IMG_2"],"exams":[{"exam_name":"血常规","reported_at":"2025-01-16"}]}`, 3)
	send(contract.EventSessionTurn, `{"turn_no":1,"consult_mode":"HUMAN","doctor_name":"李舒雅","chief_complaint":"皮疹","media_ids":["IMG_1"],"fsm_state":"S_WAIT_DOCTOR","assistant_reply":"收到"}`, 0)
	snap, err = h.GetSessionSnapshot(ctx, req)
	if err != nil || snap.Base.Code != 40401 {
		t.Fatal(snap, err)
	}
	d, err := h.GetSessionDetail(ctx, &record.GetSessionDetailReq{SessionId: sid, PatientId: p.PatientId})
	if err != nil || d.FinalState != "S5_PAID_DISPENSED" || d.DoctorName != "李舒雅" || d.GetOrderStatus() != "PICKED_UP" || d.Prescription.TotalAmountCents != 109 || len(d.Messages) != 3 || d.Messages[0].MediaIds[0] != "IMG_1" {
		t.Fatal(d, err)
	}
	med, err := h.GetPatientMedicalRecord(ctx, &record.GetPatientMedicalRecordReq{PatientId: p.PatientId})
	if err != nil || med.Record.PastVisits[0].CreatedAtMs != occurred || med.Record.RecentExams[0].ReportedAt != "2025-01-16" || med.Record.PastDiagnoses[0] != "诊断" {
		t.Fatal(med, err)
	}
}

func TestMySQLAdminDoctors(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires disposable MYSQL_DSN")
	}
	db, err := sql.Open("mysql", config.MySQLDSN("record"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := New(db)
	ctx := t.Context()
	username, password := "doc_it_"+idgen.NewEventID(), "Integration-Password-123!"
	defer db.Exec("DELETE FROM doctors WHERE username=?", username)
	created, err := h.CreateDoctor(ctx, &record.CreateDoctorReq{
		Username: username, Password: password, Name: "测试医生", Department: "全科", Title: "主治医师",
		Specialties: []string{"全科", "慢病管理", "全科"}, Bio: "集成测试档案", MaxConcurrent: int32Pointer(7), OnlineStatus: int32Pointer(0),
	})
	if err != nil || created.Base.Code != 0 || created.Doctor == nil || !strings.HasPrefix(created.Doctor.DoctorId, "DOC_") ||
		len(created.Doctor.Specialties) != 2 || created.Doctor.MaxConcurrent != 7 {
		t.Fatalf("MySQL doctor create failed: %+v err=%v", created, err)
	}
	var stored string
	if err = db.QueryRowContext(ctx, "SELECT password_hash FROM doctors WHERE doctor_id=?", created.Doctor.DoctorId).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == password || bcrypt.CompareHashAndPassword([]byte(stored), []byte(password)) != nil {
		t.Fatal("MySQL did not store a valid bcrypt hash")
	}
	if duplicate, _ := h.CreateDoctor(ctx, &record.CreateDoctorReq{Username: username, Password: password, Name: "重复", Department: "全科", Title: "医师"}); duplicate.Base.Code != 40001 {
		t.Fatalf("duplicate MySQL username not mapped: %+v", duplicate)
	}
	updated, err := h.UpdateDoctor(ctx, &record.UpdateDoctorReq{
		DoctorId: created.Doctor.DoctorId, Name: stringPointer(" 编辑后医生 "), Specialties: []string{}, OnlineStatus: int32Pointer(1),
	})
	if err != nil || updated.Base.Code != 0 || updated.Doctor == nil || updated.Doctor.Name != "编辑后医生" || updated.Doctor.Department != "全科" ||
		updated.Doctor.Specialties == nil || len(updated.Doctor.Specialties) != 0 || updated.Doctor.OnlineStatus != 1 {
		t.Fatalf("MySQL doctor partial update failed: %+v err=%v", updated, err)
	}
	login, err := h.AuthDoctor(ctx, &record.AuthDoctorReq{Username: username, Password: password})
	if err != nil || login.Base.Code != 0 || login.Doctor == nil || login.Doctor.DoctorId != created.Doctor.DoctorId ||
		login.Doctor.Name != "编辑后医生" || login.Doctor.OnlineStatus != 1 {
		t.Fatalf("created doctor cannot log in after update: %+v err=%v", login, err)
	}
	missing, err := h.UpdateDoctor(ctx, &record.UpdateDoctorReq{DoctorId: "DOC_missing_integration", Bio: stringPointer("x")})
	if err != nil || missing.Base.Code != 40401 {
		t.Fatalf("missing MySQL doctor not mapped: %+v err=%v", missing, err)
	}
}
