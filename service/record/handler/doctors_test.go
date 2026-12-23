package handler

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
)

func stringPointer(v string) *string { return &v }
func int32Pointer(v int32) *int32    { return &v }

func TestCreateDoctorHashesPasswordAndReturnsSafeProfile(t *testing.T) {
	h, m := mockDB(t)
	req := &record.CreateDoctorReq{
		Username: "  doc_new  ", Password: "secret", Name: " 李医生 ", Department: " 皮肤科 ", Title: " 副主任医师 ",
		Specialties: []string{" 皮肤感染 ", "湿疹", "湿疹"}, Bio: " 擅长皮肤感染 ", MaxConcurrent: int32Pointer(8), OnlineStatus: int32Pointer(0),
	}
	m.ExpectExec(`INSERT INTO doctors`).
		WithArgs(anyArg, "doc_new", passwordHash{}, "李医生", "皮肤科", "副主任医师", `["皮肤感染","湿疹"]`, "擅长皮肤感染", 8, 0, anyArg).
		WillReturnResult(okResult)
	resp, err := h.CreateDoctor(t.Context(), req)
	if err != nil || resp.Base.Code != 0 || resp.Doctor == nil {
		t.Fatalf("create failed: %+v err=%v", resp, err)
	}
	doctor := resp.Doctor
	if !strings.HasPrefix(doctor.DoctorId, "DOC_") || doctor.Name != "李医生" || doctor.Department != "皮肤科" || doctor.Title != "副主任医师" ||
		len(doctor.Specialties) != 2 || doctor.Specialties[0] != "皮肤感染" || doctor.Specialties[1] != "湿疹" || doctor.Bio != "擅长皮肤感染" ||
		doctor.MaxConcurrent != 8 || doctor.OnlineStatus != 0 {
		t.Fatalf("created profile mismatch: %+v", doctor)
	}
	body, err := json.Marshal(doctor)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"password", "hash", "username", "doc_new", "secret"} {
		if strings.Contains(string(body), secret) {
			t.Fatalf("response leaked credential field %q: %s", secret, body)
		}
	}

	defaults := &record.CreateDoctorReq{Username: "doc_default", Password: "secret", Name: "王医生", Department: "内科", Title: "医师"}
	m.ExpectExec(`INSERT INTO doctors`).
		WithArgs(anyArg, "doc_default", passwordHash{}, "王医生", "内科", "医师", `[]`, "", 5, 1, anyArg).
		WillReturnResult(okResult)
	resp, err = h.CreateDoctor(t.Context(), defaults)
	if err != nil || resp.Base.Code != 0 || resp.Doctor == nil || resp.Doctor.MaxConcurrent != 5 || resp.Doctor.OnlineStatus != 1 ||
		resp.Doctor.Specialties == nil || len(resp.Doctor.Specialties) != 0 {
		t.Fatalf("defaults wrong: %+v err=%v", resp, err)
	}

	m.ExpectExec(`INSERT INTO doctors`).WillReturnError(duplicateKey)
	resp, err = h.CreateDoctor(t.Context(), defaults)
	if err != nil || resp.Base.Code != 40001 || resp.Doctor != nil {
		t.Fatalf("duplicate username not mapped: %+v err=%v", resp, err)
	}
	failure := errors.New("db unavailable")
	m.ExpectExec(`INSERT INTO doctors`).WillReturnError(failure)
	if resp, err = h.CreateDoctor(t.Context(), defaults); !errors.Is(err, failure) || resp != nil {
		t.Fatalf("database failure was not returned: %+v err=%v", resp, err)
	}
}

func TestCreateDoctorValidation(t *testing.T) {
	h, m := mockDB(t)
	valid := func() *record.CreateDoctorReq {
		return &record.CreateDoctorReq{Username: "doc", Password: "secret", Name: "医生", Department: "全科", Title: "主任"}
	}
	tests := []struct {
		name   string
		mutate func(*record.CreateDoctorReq)
		nilReq bool
	}{
		{"nil", nil, true},
		{"blank username", func(r *record.CreateDoctorReq) { r.Username = " " }, false},
		{"long username", func(r *record.CreateDoctorReq) { r.Username = strings.Repeat("a", 65) }, false},
		{"empty password", func(r *record.CreateDoctorReq) { r.Password = "" }, false},
		{"bcrypt password limit", func(r *record.CreateDoctorReq) { r.Password = strings.Repeat("x", 73) }, false},
		{"blank name", func(r *record.CreateDoctorReq) { r.Name = " " }, false},
		{"long name", func(r *record.CreateDoctorReq) { r.Name = strings.Repeat("医", 65) }, false},
		{"blank department", func(r *record.CreateDoctorReq) { r.Department = " " }, false},
		{"long title", func(r *record.CreateDoctorReq) { r.Title = strings.Repeat("t", 65) }, false},
		{"long bio", func(r *record.CreateDoctorReq) { r.Bio = strings.Repeat("b", 256) }, false},
		{"zero concurrency", func(r *record.CreateDoctorReq) { r.MaxConcurrent = int32Pointer(0) }, false},
		{"negative concurrency", func(r *record.CreateDoctorReq) { r.MaxConcurrent = int32Pointer(-1) }, false},
		{"invalid online status", func(r *record.CreateDoctorReq) { r.OnlineStatus = int32Pointer(2) }, false},
		{"blank specialty", func(r *record.CreateDoctorReq) { r.Specialties = []string{"内科", " "} }, false},
		{"long specialty", func(r *record.CreateDoctorReq) { r.Specialties = []string{strings.Repeat("专", 65)} }, false},
		{"too many specialties", func(r *record.CreateDoctorReq) {
			r.Specialties = make([]string, 21)
			for i := range r.Specialties {
				r.Specialties[i] = "标签"
			}
		}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var req *record.CreateDoctorReq
			if !tc.nilReq {
				req = valid()
				tc.mutate(req)
			}
			resp, err := h.CreateDoctor(t.Context(), req)
			if err != nil || resp.Base.Code != 40001 || resp.Doctor != nil {
				t.Fatalf("invalid input accepted: %+v err=%v", resp, err)
			}
		})
	}
	if err := m.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateDoctorPartialFieldsAndClearSpecialties(t *testing.T) {
	h, m := mockDB(t)
	m.ExpectBegin()
	m.ExpectExec(`UPDATE doctors SET updated_at_ms=\?,name=\?,specialties=\?,online_status=\? WHERE doctor_id=\?`).
		WithArgs(anyArg, "王医生", `["呼吸科","慢病管理"]`, 0, "D1").WillReturnResult(sqlmock.NewResult(0, 1))
	m.ExpectQuery(`FROM doctors WHERE doctor_id=\?`).WithArgs("D1").
		WillReturnRows(row("id name dept title tags bio max online", "D1", "王医生", "皮肤科", "主任", `["呼吸科","慢病管理"]`, "旧简介", 5, 0))
	m.ExpectCommit()
	resp, err := h.UpdateDoctor(t.Context(), &record.UpdateDoctorReq{
		DoctorId: "D1", Name: stringPointer(" 王医生 "), Specialties: []string{" 呼吸科 ", "慢病管理", "呼吸科"}, OnlineStatus: int32Pointer(0),
	})
	if err != nil || resp.Base.Code != 0 || resp.Doctor == nil || resp.Doctor.Name != "王医生" || resp.Doctor.Department != "皮肤科" ||
		len(resp.Doctor.Specialties) != 2 || resp.Doctor.Specialties[0] != "呼吸科" || resp.Doctor.OnlineStatus != 0 {
		t.Fatalf("partial update wrong: %+v err=%v", resp, err)
	}

	m.ExpectBegin()
	m.ExpectExec(`UPDATE doctors SET updated_at_ms=\?,specialties=\? WHERE doctor_id=\?`).WithArgs(anyArg, `[]`, "D1").WillReturnResult(sqlmock.NewResult(0, 1))
	m.ExpectQuery(`FROM doctors WHERE doctor_id=\?`).WithArgs("D1").
		WillReturnRows(row("id name dept title tags bio max online", "D1", "王医生", "皮肤科", "主任", `[]`, "", 5, 0))
	m.ExpectCommit()
	resp, err = h.UpdateDoctor(t.Context(), &record.UpdateDoctorReq{DoctorId: "D1", Specialties: []string{}})
	if err != nil || resp.Base.Code != 0 || resp.Doctor == nil || resp.Doctor.Specialties == nil || len(resp.Doctor.Specialties) != 0 {
		t.Fatalf("clearing specialties failed: %+v err=%v", resp, err)
	}
}

func TestUpdateDoctorValidationAndMissing(t *testing.T) {
	h, m := mockDB(t)
	for _, req := range []*record.UpdateDoctorReq{
		nil,
		{},
		{DoctorId: "D1"},
		{DoctorId: "D1", Name: stringPointer(" ")},
		{DoctorId: "D1", Department: stringPointer(strings.Repeat("科", 65))},
		{DoctorId: "D1", Title: stringPointer(" ")},
		{DoctorId: "D1", Bio: stringPointer(strings.Repeat("b", 256))},
		{DoctorId: "D1", MaxConcurrent: int32Pointer(0)},
		{DoctorId: "D1", OnlineStatus: int32Pointer(2)},
		{DoctorId: "D1", Specialties: []string{""}},
	} {
		resp, err := h.UpdateDoctor(t.Context(), req)
		if err != nil || resp.Base.Code != 40001 || resp.Doctor != nil {
			t.Fatalf("invalid update %+v accepted: %+v err=%v", req, resp, err)
		}
	}
	m.ExpectBegin()
	m.ExpectExec(`UPDATE doctors SET updated_at_ms=\?,online_status=\? WHERE doctor_id=\?`).WithArgs(anyArg, 0, "missing").WillReturnResult(sqlmock.NewResult(0, 0))
	m.ExpectQuery(`FROM doctors WHERE doctor_id=\?`).WithArgs("missing").WillReturnRows(sqlmock.NewRows(strings.Fields(doctorColumns)))
	m.ExpectRollback()
	resp, err := h.UpdateDoctor(t.Context(), &record.UpdateDoctorReq{DoctorId: "missing", OnlineStatus: int32Pointer(0)})
	if err != nil || resp.Base.Code != 40401 || resp.Doctor != nil {
		t.Fatalf("missing doctor not mapped: %+v err=%v", resp, err)
	}
	m.ExpectBegin()
	m.ExpectExec(`UPDATE doctors SET updated_at_ms=\?,bio=\? WHERE doctor_id=\?`).WithArgs(anyArg, "", "D1").WillReturnError(errors.New("db down"))
	m.ExpectRollback()
	if resp, err = h.UpdateDoctor(t.Context(), &record.UpdateDoctorReq{DoctorId: "D1", Bio: stringPointer("")}); err == nil || resp != nil {
		t.Fatalf("database failure was not returned: %+v err=%v", resp, err)
	}
}
