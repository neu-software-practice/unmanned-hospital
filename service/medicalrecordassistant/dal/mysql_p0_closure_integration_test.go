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
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

func TestMySQLOrgMasterStandardBindingMergeQueueAndRecordBatch(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires MYSQL_DSN")
	}
	ctx := t.Context()
	db, err := dbx.Open(ctx, config.MySQLDSN("medicalrecordassistant"), dbx.PoolConfig{MaxOpen: 8})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := New(db)
	now := time.Now().UnixMilli()
	suffix := idgen.NewEventID()
	campusID := "CAMPUS_" + suffix
	departmentID := "DEPT_" + suffix
	wardID := "WARD_" + suffix
	bedID := "BED_" + suffix
	sourceCase := "CASE_SRC_" + suffix
	targetCase := "CASE_DST_" + suffix
	encounterCase := "CASE_ENC_" + suffix
	sourcePatient := "P_SRC_" + suffix
	targetPatient := "P_DST_" + suffix
	encounterPatient := "P_ENC_" + suffix
	encounterNo := "ENC_" + suffix
	standardOne := "STD1_" + suffix
	standardTwo := "STD2_" + suffix
	candidateID := "PMERGE_" + suffix

	t.Cleanup(func() {
		cleanup := context.Background()
		_, _ = db.ExecContext(cleanup, `DELETE FROM patient_merge_aliases WHERE candidate_id=?`, candidateID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM patient_merge_candidates WHERE candidate_id=?`, candidateID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_records WHERE encounter_no=?`, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_lifecycle_events WHERE aggregate_id LIKE ?`, "%"+suffix+"%")
		_, _ = db.ExecContext(cleanup, `DELETE FROM document_deadlines WHERE encounter_no=?`, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM encounter_events WHERE encounter_no=?`, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM bed_occupancy_history WHERE encounter_no=?`, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_encounters WHERE encounter_no=?`, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM beds WHERE bed_id=?`, bedID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM ward_standards WHERE ward_id=?`, wardID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM wards WHERE ward_id=?`, wardID)
		for _, caseNo := range []string{sourceCase, targetCase, encounterCase} {
			_, _ = db.ExecContext(cleanup, `DELETE FROM case_revisions WHERE case_no=?`, caseNo)
			_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_cases WHERE case_no=?`, caseNo)
		}
		_, _ = db.ExecContext(cleanup, `DELETE FROM hospital_departments WHERE department_id=?`, departmentID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM hospital_campuses WHERE campus_id=?`, campusID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM audit_events WHERE request_id LIKE ?`, "%"+suffix+"%")
	})

	if _, err = store.CreateCampus(ctx, &mra.CampusDTO{
		CampusId: campusID, Name: "主院区-" + suffix, Status: "ACTIVE",
		Version: 1, CreatedAtMs: now, UpdatedAtMs: now,
	}, "TECH_ADMIN", "CLOSE_CAMPUS_"+suffix); err != nil {
		t.Fatal(err)
	}
	_, err = store.CreateCampus(ctx, &mra.CampusDTO{
		CampusId: campusID + "_CONFLICT", Name: "冲突院区-" + suffix,
		CreatedAtMs: now,
	}, "TECH_ADMIN", "CLOSE_CAMPUS_"+suffix)
	if errno.CodeOf(err) != errno.ErrSessionBusy.Code {
		t.Fatalf("campus request payload conflict error=%v", err)
	}
	if _, err = store.CreateDepartment(ctx, &mra.DepartmentDTO{
		DepartmentId: departmentID, CampusId: campusID, Name: "内科-" + suffix,
		Status: "ACTIVE", Version: 1, CreatedAtMs: now, UpdatedAtMs: now,
	}, "TECH_ADMIN", "CLOSE_DEPT_"+suffix); err != nil {
		t.Fatal(err)
	}
	_, err = store.CreateDepartment(ctx, &mra.DepartmentDTO{
		DepartmentId: departmentID + "_CONFLICT", CampusId: campusID,
		Name: "冲突科室-" + suffix, CreatedAtMs: now,
	}, "TECH_ADMIN", "CLOSE_DEPT_"+suffix)
	if errno.CodeOf(err) != errno.ErrSessionBusy.Code {
		t.Fatalf("department request payload conflict error=%v", err)
	}
	for _, patient := range []struct{ caseNo, patientID string }{
		{sourceCase, sourcePatient}, {targetCase, targetPatient}, {encounterCase, encounterPatient},
	} {
		if _, err = store.CreateCase(ctx, &mra.InpatientCaseDTO{
			CaseNo: patient.caseNo, PatientId: patient.patientID,
			Profile: &mra.CaseProfile{
				PatientId: patient.patientID, DisplayName: "闭环测试", Gender: "MALE", Age: 50,
			},
			FieldStates: map[string]string{"display_name": "AVAILABLE"},
			Version:     1, CreatedAtMs: now, UpdatedAtMs: now,
		}, "DOC_CLOSE", "创建闭环病案", "CLOSE_CASE_"+patient.caseNo); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = store.CreateWard(ctx, &mra.WardDTO{
		WardId: wardID, Name: "闭环病区", Department: "内科",
		CampusId: campusID, DepartmentId: departmentID,
		Enabled: true, CreatedAtMs: now,
	}, "TECH_ADMIN", "CLOSE_WARD_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err = store.SetDepartmentDisabled(ctx, departmentID, true, 1,
		"停用验证", "TECH_ADMIN", "CLOSE_DEPT_DISABLE_"+suffix); err == nil ||
		errno.CodeOf(err) != errno.ErrInvalidParam.Code {
		t.Fatalf("department with enabled ward was disabled: %v", err)
	}
	createdBed, err := store.CreateBed(ctx, &mra.BedDTO{
		BedId: bedID, WardId: wardID, RoomNo: "1", BedNo: "1", Status: "AVAILABLE",
		AllowedGender: "ANY", IsolationKind: "CONTACT", BedClass: "VIP",
		Version: 1, UpdatedAtMs: now,
	}, "DOC_CLOSE", "CLOSE_BED_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	if createdBed.BedClass != "VIP" || createdBed.IsolationKind != "CONTACT" {
		t.Fatalf("bed attributes=%+v", createdBed)
	}
	_, err = store.CreateBed(ctx, &mra.BedDTO{
		BedId: bedID + "_CONFLICT", WardId: wardID, RoomNo: "2", BedNo: "2",
		Status: "AVAILABLE", AllowedGender: "ANY", BedClass: "STANDARD",
		Version: 1, UpdatedAtMs: now,
	}, "DOC_CLOSE", "CLOSE_BED_"+suffix)
	if errno.CodeOf(err) != errno.ErrSessionBusy.Code {
		t.Fatalf("bed request payload conflict error=%v", err)
	}
	standard, err := store.CreateWardStandard(ctx, &mra.WardStandardDTO{
		StandardId: standardOne, WardId: wardID, WardType: "GENERAL",
		SupportedCareLevels: []string{"LEVEL_2"}, ConfigJson: `{"rounds_per_shift":2}`,
		EffectiveFromMs: now - 1000, Reason: "首版标准",
	}, "TECH_ADMIN", "CLOSE_STD1_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	standard, err = store.PublishWardStandard(ctx, standard.StandardId, standard.Version,
		"发布首版", "TECH_ADMIN", "CLOSE_STD1_PUBLISH_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	encounter, err := store.AdmitPatient(ctx, &mra.EncounterDTO{
		EncounterNo: encounterNo, CaseNo: encounterCase, WardId: wardID, BedId: bedID,
		AttendingDoctorId: "DOC_CLOSE", NursingLevel: "LEVEL_2", ConditionLevel: "STABLE",
		ChiefComplaint: "测试", AdmissionDiagnosis: "待查", Status: "IN_HOSPITAL",
		AdmittedAtMs: now, RecordedAtMs: now, Version: 1, UpdatedAtMs: now,
	}, "DOC_CLOSE", "入院", "CLOSE_ADMIT_"+suffix)
	if err != nil || encounter.StandardId != standard.StandardId {
		t.Fatalf("admission did not bind standard: encounter=%+v standard=%+v err=%v",
			encounter, standard, err)
	}
	nextStandard, err := store.CreateWardStandard(ctx, &mra.WardStandardDTO{
		StandardId: standardTwo, WardId: wardID, WardType: "GENERAL",
		SupportedCareLevels: []string{"LEVEL_2"}, ConfigJson: `{"rounds_per_shift":3}`,
		EffectiveFromMs: now + 1000, Reason: "新版标准",
	}, "TECH_ADMIN", "CLOSE_STD2_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	nextStandard, err = store.PublishWardStandard(ctx, nextStandard.StandardId,
		nextStandard.Version, "发布新版", "TECH_ADMIN", "CLOSE_STD2_PUBLISH_"+suffix)
	if err != nil || nextStandard.Status != "PUBLISHED" {
		t.Fatalf("publish next standard=%+v err=%v", nextStandard, err)
	}
	impact, err := store.PreviewWardStandardImpact(ctx, nextStandard.StandardId)
	if err != nil || impact.ActiveEncounters != 1 {
		t.Fatalf("standard impact=%+v err=%v", impact, err)
	}
	encounter, err = store.MigrateInpatientWardStandard(ctx, encounterNo,
		nextStandard.StandardId, encounter.Version, "临床路径升级",
		"TECH_ADMIN", "CLOSE_STD_MIGRATE_"+suffix)
	if err != nil || encounter.StandardId != nextStandard.StandardId {
		t.Fatalf("migrated encounter=%+v err=%v", encounter, err)
	}

	items := []*mra.InpatientRecordDTO{
		{
			RecordId: "OS_PARENT_" + suffix, ResourceType: "ORDER_SET",
			BusinessNo: "OS_PARENT_" + suffix, EncounterNo: encounterNo,
			Priority: "NORMAL", EffectiveAtMs: now, DataJson: `{"items":[1,2]}`,
		},
		{
			RecordId: "OS_CHILD_" + suffix, ResourceType: "ORDER",
			BusinessNo: "OS_CHILD_" + suffix, EncounterNo: encounterNo,
			SourceType: "ORDER_SET", SourceId: "OS_PARENT_" + suffix,
			Priority: "NORMAL", EffectiveAtMs: now, DataJson: `{"content":"卧床休息"}`,
		},
	}
	records, err := store.CreateInpatientRecordBatch(ctx, items,
		[]string{"SUBMITTED", "SUBMITTED"},
		[]string{"CLOSE_OS_PARENT_" + suffix, "CLOSE_OS_CHILD_" + suffix},
		"DOC_CLOSE")
	if err != nil || len(records) != 2 {
		t.Fatalf("record batch=%d err=%v", len(records), err)
	}

	candidate, err := store.CreatePatientMergeCandidate(ctx,
		&mra.PatientMergeCandidateDTO{
			CandidateId: candidateID, SourcePatientId: sourcePatient,
			TargetPatientId: targetPatient, Reason: "身份信息一致",
			EvidenceJson: `{"matched":["name","identity_no"]}`,
			CreatedBy:    "TECH_ADMIN", CreatedAtMs: now,
		}, "CLOSE_MERGE_CREATE_"+suffix)
	if err != nil || candidate.Status != "PENDING" {
		t.Fatalf("merge candidate=%+v err=%v", candidate, err)
	}
	_, err = store.CreatePatientMergeCandidate(ctx,
		&mra.PatientMergeCandidateDTO{
			CandidateId: candidateID + "_CONFLICT", SourcePatientId: targetPatient,
			TargetPatientId: sourcePatient, Reason: "请求编号被错误复用",
			EvidenceJson: `{"matched":["phone"]}`, CreatedBy: "TECH_ADMIN_OTHER",
			CreatedAtMs: now,
		}, "CLOSE_MERGE_CREATE_"+suffix)
	if errno.CodeOf(err) != errno.ErrSessionBusy.Code {
		t.Fatalf("merge request payload conflict error=%v", err)
	}
	for range 2 {
		if err = store.RecordInpatientRefundAudit(
			ctx, "CASHIER_1", "CASHIER_2", "PAY_AUDIT_"+suffix,
			targetPatient, encounterNo, "双人核对退款", "REFUND_AUDIT_"+suffix,
		); err != nil {
			t.Fatalf("record refund audit: %v", err)
		}
	}
	var refundAuditCount int
	var refundAuditDetails string
	if err = db.GetContext(ctx, &refundAuditCount, `SELECT COUNT(*) FROM audit_events
 WHERE request_id=? AND action='INPATIENT_REFUND_AUTHORIZED'`,
		"REFUND_AUDIT_"+suffix); err != nil || refundAuditCount != 1 {
		t.Fatalf("refund audit count=%d err=%v", refundAuditCount, err)
	}
	if err = db.GetContext(ctx, &refundAuditDetails, `SELECT details_json FROM audit_events
 WHERE request_id=? AND action='INPATIENT_REFUND_AUTHORIZED'`,
		"REFUND_AUDIT_"+suffix); err != nil ||
		!strings.Contains(strings.ReplaceAll(refundAuditDetails, " ", ""),
			`"secondary_actor_id":"CASHIER_2"`) ||
		!strings.Contains(strings.ReplaceAll(refundAuditDetails, " ", ""),
			`"reason":"双人核对退款"`) {
		t.Fatalf("refund audit details=%s err=%v", refundAuditDetails, err)
	}
	candidate, err = store.DecidePatientMergeCandidate(ctx, candidateID, "APPROVE",
		candidate.Version, "双人复核通过", "TECH_ADMIN_2",
		"TECH_ADMIN_1", "CLOSE_MERGE_DECIDE_"+suffix)
	if err != nil || candidate.Status != "APPROVED" {
		t.Fatalf("merge decision=%+v err=%v", candidate, err)
	}
	var alias string
	if err = db.GetContext(ctx, &alias, `SELECT target_patient_id
 FROM patient_merge_aliases WHERE source_patient_id=?`, sourcePatient); err != nil ||
		alias != targetPatient {
		t.Fatalf("patient merge alias=%q err=%v", alias, err)
	}
}
