//go:build integration

package dal

import (
	"context"
	"os"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

func TestMySQLOrganizationStandardsNursingAndDoctorCoverage(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires MYSQL_DSN")
	}
	ctx := t.Context()
	db, err := dbx.Open(ctx, config.MySQLDSN("medicalrecordassistant"), dbx.PoolConfig{MaxOpen: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := New(db)
	suffix := idgen.NewEventID()
	now := time.Now()
	nowMS := now.UnixMilli()
	patientID := "P_ORG_" + suffix
	caseNo := "CASE_ORG_" + suffix
	wardID := "WARD_ORG_" + suffix
	bedID := "BED_ORG_" + suffix
	stationID := "NS_ORG_" + suffix
	nurseID := "NURSE_ORG_" + suffix
	checkerID := "NURSE_CHECK_" + suffix
	doctorA := "DOC_A_" + suffix
	doctorB := "DOC_B_" + suffix

	t.Cleanup(func() {
		cleanup := context.Background()
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_lifecycle_events WHERE aggregate_id IN (SELECT task_id FROM nursing_tasks WHERE ward_id=?) OR aggregate_id IN (SELECT handover_id FROM clinical_handovers WHERE ward_id=?) OR aggregate_id IN (SELECT level_order_id FROM patient_nursing_levels WHERE ward_id=?)", wardID, wardID, wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM attending_doctor_changes WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM clinical_handovers WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM nursing_tasks WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM patient_nursing_levels WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM ward_shift_schedules WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM ward_standards WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM temporary_coverage_assignments WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM doctor_ward_assignments WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_staff_credentials WHERE staff_id IN (?,?,?,?)", nurseID, checkerID, doctorA, doctorB)
		_, _ = db.ExecContext(cleanup, "DELETE FROM nurse_stations WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM document_deadlines WHERE encounter_no IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM encounter_events WHERE encounter_no IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM bed_occupancy_history WHERE encounter_no IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM bed_cleaning_tasks WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_encounters WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM beds WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM wards WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM case_revisions WHERE case_no IN (SELECT case_no FROM inpatient_cases WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_cases WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM audit_events WHERE request_id LIKE ?", "%"+suffix+"%")
	})

	if _, err := store.CreateCase(ctx, &mra.InpatientCaseDTO{
		CaseNo: caseNo, PatientId: patientID,
		Profile: &mra.CaseProfile{
			PatientId: patientID, DisplayName: "组织能力测试患者", Gender: "FEMALE",
			Age: 54, Allergies: []string{"青霉素"},
		},
		FieldStates: map[string]string{
			"display_name": "AVAILABLE", "gender": "AVAILABLE", "age": "AVAILABLE",
			"allergies": "AVAILABLE",
		},
		Version: 1, CreatedAtMs: nowMS, UpdatedAtMs: nowMS,
	}, doctorA, "创建病案", "ORG_CASE_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateWard(ctx, &mra.WardDTO{
		WardId: wardID, Name: "组织能力病区-" + suffix, Department: "内科",
		Enabled: true, CreatedAtMs: nowMS,
	}, doctorA, "ORG_WARD_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateBed(ctx, &mra.BedDTO{
		BedId: bedID, WardId: wardID, RoomNo: "8", BedNo: "01", Status: "AVAILABLE",
		AllowedGender: "ANY", Version: 1, UpdatedAtMs: nowMS,
	}, doctorA, "ORG_BED_"+suffix); err != nil {
		t.Fatal(err)
	}
	station, err := store.CreateNurseStation(ctx, &mra.NurseStationDTO{
		NurseStationId: stationID, WardId: wardID, Name: "一站", Enabled: true,
	}, "TECH_ADMIN", "ORG_STATION_"+suffix)
	if err != nil || station.NurseStationId != stationID {
		t.Fatalf("create station=%+v err=%v", station, err)
	}
	bed, err := store.AssignBedNurseStation(ctx, bedID, stationID, 1, "归入护士站",
		"TECH_ADMIN", "ORG_ASSIGN_BED_"+suffix)
	if err != nil || bed.NurseStationId != stationID {
		t.Fatalf("assign bed=%+v err=%v", bed, err)
	}
	for _, credential := range []*mra.StaffCredentialDTO{
		{
			CredentialId: "CRED_DOC_" + suffix, StaffId: doctorA, StaffKind: "DOCTOR",
			JobRole: "ATTENDING", ProfessionalTitle: "主治医师", Status: "ACTIVE",
			Permissions: []string{"ORDER_CREATE", "MEDICAL_RECORD_SIGN"},
			ValidFromMs: nowMS - 1000, ValidUntilMs: nowMS + 3_600_000,
			Reason: "病区医生授权",
		},
		{
			CredentialId: "CRED_A_" + suffix, StaffId: nurseID, StaffKind: "NURSE",
			JobRole: "RESPONSIBLE_NURSE", NursingLevel: "N3", Status: "ACTIVE",
			Permissions: []string{"NURSING_TASK_EXECUTE", "NURSE_STATION_VIEW"},
			ValidFromMs: nowMS - 1000, ValidUntilMs: nowMS + 3_600_000,
			Reason: "病区护理授权",
		},
		{
			CredentialId: "CRED_C_" + suffix, StaffId: checkerID, StaffKind: "NURSE",
			JobRole: "CHECK_NURSE", NursingLevel: "N4", Status: "ACTIVE",
			Permissions: []string{"NURSING_TASK_EXECUTE"},
			ValidFromMs: nowMS - 1000, ValidUntilMs: nowMS + 3_600_000,
			Reason: "双人核对授权",
		},
	} {
		if _, err := store.UpsertStaffCredential(ctx, credential, "TECH_ADMIN",
			credential.CredentialId+"_REQ"); err != nil {
			t.Fatal(err)
		}
	}
	for i, staffID := range []string{nurseID, checkerID} {
		if _, err := store.CreateCoverageAssignment(ctx, &mra.CoverageAssignmentDTO{
			CoverageId: "COV_ORG_" + string(rune('A'+i)) + "_" + suffix,
			StaffId:    staffID, StaffKind: "NURSE", WardId: wardID,
			NurseStationId: stationID, CoverageRole: "RESPONSIBLE_NURSE",
			Scopes: []string{"NURSING_TASK_EXECUTE"}, ValidFromMs: nowMS - 1000,
			ValidUntilMs: nowMS + 3_600_000, Reason: "当班护理覆盖",
		}, "TECH_ADMIN", "ORG_COVERAGE_"+string(rune('A'+i))+"_"+suffix); err != nil {
			t.Fatal(err)
		}
	}
	standard, err := store.CreateWardStandard(ctx, &mra.WardStandardDTO{
		StandardId: "STD_ORG_" + suffix, WardId: wardID, WardType: "GENERAL",
		SupportedCareLevels: []string{"LEVEL_1", "LEVEL_2", "SELF_CARE"},
		ConfigJson:          `{"rounds_per_shift":2}`, EffectiveFromMs: nowMS - 1000,
		Reason: "普通病区标准",
	}, "TECH_ADMIN", "ORG_STANDARD_"+suffix)
	if err != nil || standard.StandardVersion != 1 {
		t.Fatalf("create standard=%+v err=%v", standard, err)
	}
	standard, err = store.PublishWardStandard(ctx, standard.StandardId, standard.Version,
		"发布标准", "TECH_ADMIN", "ORG_STANDARD_PUBLISH_"+suffix)
	if err != nil || standard.Status != "PUBLISHED" {
		t.Fatalf("publish standard=%+v err=%v", standard, err)
	}

	encounter, err := store.AdmitPatient(ctx, &mra.EncounterDTO{
		EncounterNo: "ENC_ORG_" + suffix, CaseNo: caseNo, WardId: wardID, BedId: bedID,
		AttendingDoctorId: doctorA, NursingLevel: "LEVEL_2", ConditionLevel: "STABLE",
		ChiefComplaint: "头晕", AdmissionDiagnosis: "高血压", Status: "IN_HOSPITAL",
		AdmittedAtMs: nowMS, RecordedAtMs: nowMS, Version: 1, UpdatedAtMs: nowMS,
	}, doctorA, "入院", "ORG_ADMIT_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	level, err := store.SetPatientNursingLevel(ctx, encounter.EncounterNo, "LEVEL_1",
		"跌倒风险升高", nowMS+100, encounter.Version, "升级护理",
		doctorA, "ORG_LEVEL_"+suffix, "LVL_ORG_"+suffix)
	if err != nil || level.NursingLevel != "LEVEL_1" ||
		level.StandardId != standard.StandardId {
		t.Fatalf("nursing level=%+v err=%v", level, err)
	}
	beforeChange, err := store.ResolveInpatientBillingDimensions(
		ctx, encounter.EncounterNo, nowMS+50,
	)
	if err != nil || beforeChange.NursingLevel != "LEVEL_2" ||
		beforeChange.Department != "内科" || beforeChange.WardID != wardID ||
		beforeChange.BedID != bedID || beforeChange.BedClass != "STANDARD" {
		t.Fatalf("pre-change billing dimensions=%+v err=%v", beforeChange, err)
	}
	afterChange, err := store.ResolveInpatientBillingDimensions(
		ctx, encounter.EncounterNo, nowMS+150,
	)
	if err != nil || afterChange.NursingLevel != "LEVEL_1" {
		t.Fatalf("post-change billing dimensions=%+v err=%v", afterChange, err)
	}
	encounter, err = store.GetEncounter(ctx, encounter.EncounterNo)
	if err != nil || encounter.Version != 2 || encounter.NursingLevel != "LEVEL_1" {
		t.Fatalf("encounter after level=%+v err=%v", encounter, err)
	}
	task, err := store.CreateNursingTask(ctx, &mra.NursingTaskDTO{
		TaskId: "NTASK_ORG_" + suffix, EncounterNo: encounter.EncounterNo,
		NurseStationId: stationID, TaskType: "VITAL_SIGNS", Title: "测量生命体征",
		Requirements: "体温、血压", Priority: "URGENT", PlannedAtMs: nowMS,
		DueAtMs: nowMS + 600_000, AssignedStaffId: nurseID,
		DoubleCheckRequired: true, Demo: true,
		SourceType: "INPATIENT_ORDER", SourceId: "ORDER_ORG_" + suffix,
		SourceVersion: 2,
	}, doctorA, "ORG_TASK_"+suffix)
	if err != nil || task.Status != "PENDING" ||
		task.SourceType != "INPATIENT_ORDER" ||
		task.SourceId != "ORDER_ORG_"+suffix || task.SourceVersion != 2 {
		t.Fatalf("nursing task=%+v err=%v", task, err)
	}
	task, err = store.AssignNursingTask(ctx, task.TaskId, checkerID, task.Version,
		"改派当前班次", nurseID, "ORG_TASK_ASSIGN_"+suffix)
	if err != nil || task.AssignedStaffId != checkerID || task.Version != 2 {
		t.Fatalf("assigned task=%+v err=%v", task, err)
	}
	task, err = store.CompleteNursingTask(ctx, task.TaskId, "COMPLETED",
		`{"temperature_c":39.1}`, true, true, nurseID, task.Version,
		"复测确认", checkerID, "ORG_TASK_COMPLETE_"+suffix)
	if err != nil || task.Status != "COMPLETED" || !task.Abnormal ||
		task.CheckerStaffId != nurseID {
		t.Fatalf("completed task=%+v err=%v", task, err)
	}

	handover, err := store.CreateClinicalHandover(ctx, "HAND_ORG_"+suffix,
		encounter.EncounterNo, stationID, "NIGHT", checkerID, "重点观察高热",
		nurseID, "ORG_HANDOVER_"+suffix)
	if err != nil || handover.Status != "PENDING" {
		t.Fatalf("handover=%+v err=%v", handover, err)
	}
	handover, err = store.AcknowledgeClinicalHandover(ctx, handover.HandoverId,
		handover.Version, "已接班", checkerID, "ORG_HANDOVER_ACK_"+suffix)
	if err != nil || handover.Status != "ACKNOWLEDGED" {
		t.Fatalf("ack handover=%+v err=%v", handover, err)
	}
	board, err := store.GetNurseStationBoard(ctx, stationID, 20)
	if err != nil || len(board.Patients) != 1 || len(board.Beds) != 1 {
		t.Fatalf("board=%+v err=%v", board, err)
	}

	shift, err := store.CreateWardShift(ctx, &mra.WardShiftDTO{
		ShiftId: "SHIFT_ORG_" + suffix, WardId: wardID, ShiftType: "NIGHT",
		CoverageScope: "普通病区夜间值班", PrimaryStaffId: doctorA,
		BackupStaffId: doctorB, EscalationStaffId: doctorB,
		StartsAtMs: nowMS, EndsAtMs: nowMS + 43_200_000, Reason: "夜间值班",
	}, "TECH_ADMIN", "ORG_SHIFT_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	shift, err = store.SetWardShiftPublished(ctx, shift.ShiftId, true, shift.Version,
		"发布排班", "TECH_ADMIN", "ORG_SHIFT_PUBLISH_"+suffix)
	if err != nil || shift.Status != "PUBLISHED" {
		t.Fatalf("shift=%+v err=%v", shift, err)
	}

	change, err := store.ChangeAttendingDoctor(ctx, encounter.EncounterNo, doctorB,
		nowMS, `[{"type":"DOCUMENT","status":"DRAFT"}]`, "主管医生交接",
		encounter.Version, doctorA, "ORG_DOC_CHANGE_"+suffix, "CHG_ORG_"+suffix)
	if err != nil || change.Status != "PENDING" {
		t.Fatalf("doctor change=%+v err=%v", change, err)
	}
	change, err = store.AcceptAttendingDoctorChange(ctx, change.ChangeId, change.Version,
		doctorB, "ORG_DOC_ACCEPT_"+suffix)
	if err != nil || change.Status != "COMPLETED" {
		t.Fatalf("accepted doctor change=%+v err=%v", change, err)
	}
	encounter, err = store.GetEncounter(ctx, encounter.EncounterNo)
	if err != nil || encounter.AttendingDoctorId != doctorB {
		t.Fatalf("encounter doctor=%+v err=%v", encounter, err)
	}
	historicalDimensions, err := store.ResolveInpatientBillingDimensions(
		ctx, encounter.EncounterNo, nowMS-1,
	)
	if err != nil || historicalDimensions.AttendingDoctorID != doctorA ||
		historicalDimensions.DoctorTitle != "主治医师" {
		t.Fatalf("historical doctor dimensions=%+v err=%v",
			historicalDimensions, err)
	}
}
