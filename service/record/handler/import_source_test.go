package handler

import (
	"context"
	"database/sql"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
)

func importContext(token string) context.Context {
	ctx := context.Background()
	if token == "" {
		return ctx
	}
	return metainfo.WithPersistentValue(ctx, "x-medicalrecordassistant-token", token)
}

func TestImportSourceRequiresTrustedServiceToken(t *testing.T) {
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := NewWithImportToken(db, "trusted-token")
	resp, err := h.GetInpatientCaseImportSource(
		importContext("wrong-token"),
		&record.GetInpatientCaseImportSourceReq{PatientId: "P1"},
	)
	if err != nil || resp.Base.Code != 40101 {
		t.Fatalf("unauthorized response = %+v, %v", resp, err)
	}
	if err := m.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestImportSourceMapsAvailableUnknownAndPastVisits(t *testing.T) {
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := NewWithImportToken(db, "trusted-token")
	m.ExpectQuery("FROM patient_profiles WHERE patient_id=").WithArgs("P1").WillReturnRows(
		row("init age gender allergies chronic updated", 1, 42, "FEMALE", `["青霉素"]`, `[]`, 12345),
	)
	m.ExpectQuery("FROM consult_sessions WHERE patient_id=.*LIMIT 10").WithArgs("P1").WillReturnRows(
		row("sid mode doctor complaint diagnosis advice time", "S1", "HUMAN", "李医生", "咳嗽", "上呼吸道感染", "休息", 99),
	)

	resp, err := h.GetInpatientCaseImportSource(
		importContext("trusted-token"),
		&record.GetInpatientCaseImportSourceReq{PatientId: "P1"},
	)
	if err != nil || resp.Base.Code != 0 {
		t.Fatalf("import source = %+v, %v", resp, err)
	}
	if resp.SourceVersion != "12345" ||
		resp.Gender.State != "AVAILABLE" ||
		resp.Age.State != "AVAILABLE" ||
		resp.Allergies.State != "AVAILABLE" ||
		resp.ChronicDiseases.State != "KNOWN_NONE" ||
		resp.IdentityNo.State != "NOT_PROVIDED" ||
		len(resp.PastVisits) != 1 ||
		resp.PastVisits[0].Diagnosis != "上呼吸道感染" {
		t.Fatalf("unexpected import mapping: %+v", resp)
	}
	if err := m.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestImportSourceDoesNotTreatMissingPatientAsUnknownProfile(t *testing.T) {
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := NewWithImportToken(db, "trusted-token")
	m.ExpectQuery("FROM patient_profiles WHERE patient_id=").WithArgs("missing").WillReturnError(sql.ErrNoRows)

	resp, err := h.GetInpatientCaseImportSource(
		importContext("trusted-token"),
		&record.GetInpatientCaseImportSourceReq{PatientId: "missing"},
	)
	if err != nil || resp.Base.Code != 40401 {
		t.Fatalf("missing patient = %+v, %v", resp, err)
	}
	if err := m.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
