//go:build integration

package dal

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

func TestMySQLExtendedObservationScaleMDTTransfusionAndDemoAdapter(t *testing.T) {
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
	patientID := "P_EXT_" + suffix
	caseNo := "CASE_EXT_" + suffix
	wardID := "WARD_EXT_" + suffix
	bedID := "BED_EXT_" + suffix
	encounterNo := "ENC_EXT_" + suffix
	doctorID := "DOC_EXT_" + suffix
	ruleID := "SCALE_EXT_" + suffix
	scaleVersion := "EXT_" + suffix
	mdtID := "MDT_EXT_" + suffix
	transfusionID := "TRANS_EXT_" + suffix
	surgeryID := "SURG_EXT_" + suffix

	t.Cleanup(func() {
		cleanup := context.Background()
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_observation_batches WHERE encounter_no=?`, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_observations WHERE encounter_no=?`, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM nursing_tasks WHERE encounter_no=?`, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_notifications WHERE encounter_no=?`, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_outbox_events WHERE request_id LIKE ?`, "%"+suffix+"%")
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_lifecycle_events
			WHERE aggregate_id IN (?,?,?) OR aggregate_id LIKE ?`,
			mdtID, transfusionID, surgeryID, "%"+suffix+"%")
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_records WHERE encounter_no=?`, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM encounter_events WHERE encounter_no=?`, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM bed_occupancy_history WHERE encounter_no=?`, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_encounters WHERE encounter_no=?`, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM beds WHERE bed_id=?`, bedID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM wards WHERE ward_id=?`, wardID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM case_revisions WHERE case_no=?`, caseNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_cases WHERE case_no=?`, caseNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_scale_rules WHERE rule_id=?`, ruleID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM audit_events WHERE request_id LIKE ?`, "%"+suffix+"%")
	})

	if _, err := store.CreateCase(ctx, &mra.InpatientCaseDTO{
		CaseNo: caseNo, PatientId: patientID,
		Profile: &mra.CaseProfile{
			PatientId: patientID, DisplayName: "扩展住院测试", Gender: "MALE", Age: 60,
		},
		FieldStates: map[string]string{
			"display_name": "AVAILABLE", "gender": "AVAILABLE", "age": "AVAILABLE",
		},
		Version: 1, CreatedAtMs: now, UpdatedAtMs: now,
	}, doctorID, "创建扩展测试病案", "EXT_CASE_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateWard(ctx, &mra.WardDTO{
		WardId: wardID, Name: "扩展测试病区", Department: "内科",
		Enabled: true, CreatedAtMs: now,
	}, doctorID, "EXT_WARD_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateBed(ctx, &mra.BedDTO{
		BedId: bedID, WardId: wardID, RoomNo: "8", BedNo: "01", Status: "AVAILABLE",
		AllowedGender: "ANY", Version: 1, UpdatedAtMs: now,
	}, doctorID, "EXT_BED_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AdmitPatient(ctx, &mra.EncounterDTO{
		EncounterNo: encounterNo, CaseNo: caseNo, WardId: wardID, BedId: bedID,
		AttendingDoctorId: doctorID, NursingLevel: "LEVEL_2", ConditionLevel: "STABLE",
		ChiefComplaint: "扩展流程验证", AdmissionDiagnosis: "待查", Status: "IN_HOSPITAL",
		AdmittedAtMs: now, RecordedAtMs: now, Version: 1, UpdatedAtMs: now,
	}, doctorID, "入院", "EXT_ADMIT_"+suffix); err != nil {
		t.Fatal(err)
	}

	duplicateID := "OBS_DUP_" + suffix
	duplicateBatch := []*mra.InpatientObservationDTO{
		observationFixture(duplicateID, encounterNo, patientID, wardID, doctorID, now),
		observationFixture(duplicateID, encounterNo, patientID, wardID, doctorID, now+1),
	}
	if _, err := store.RecordInpatientObservationBatch(
		ctx, duplicateBatch, "EXT_BATCH_BAD_"+suffix, doctorID,
	); err == nil {
		t.Fatal("duplicate observation id was accepted in a batch")
	}
	var batchCount, observationCount int
	if err := db.GetContext(ctx, &batchCount, `SELECT COUNT(*) FROM inpatient_observation_batches
		WHERE request_id=?`, "EXT_BATCH_BAD_"+suffix); err != nil {
		t.Fatal(err)
	}
	if err := db.GetContext(ctx, &observationCount, `SELECT COUNT(*) FROM inpatient_observations
		WHERE encounter_no=?`, encounterNo); err != nil {
		t.Fatal(err)
	}
	if batchCount != 0 || observationCount != 0 {
		t.Fatalf("failed batch was not atomic: batches=%d observations=%d", batchCount, observationCount)
	}

	firstBatch := []*mra.InpatientObservationDTO{
		observationFixture("OBS_A_"+suffix, encounterNo, patientID, wardID, doctorID, now),
		observationFixture("OBS_B_"+suffix, encounterNo, patientID, wardID, doctorID, now+1),
	}
	recorded, err := store.RecordInpatientObservationBatch(
		ctx, firstBatch, "EXT_BATCH_OK_"+suffix, doctorID,
	)
	if err != nil || len(recorded) != 2 {
		t.Fatalf("valid batch failed: count=%d err=%v", len(recorded), err)
	}
	retryItems := []*mra.InpatientObservationDTO{
		observationFixture("OBS_RETRY_A_"+suffix, encounterNo, patientID, wardID, doctorID, now),
		observationFixture("OBS_RETRY_B_"+suffix, encounterNo, patientID, wardID, doctorID, now+1),
	}
	replayed, err := store.RecordInpatientObservationBatch(
		ctx, retryItems, "EXT_BATCH_OK_"+suffix, doctorID,
	)
	if err != nil || len(replayed) != 2 ||
		replayed[0].ObservationId != "OBS_A_"+suffix {
		t.Fatalf("batch retry did not return original observations: %#v, %v", replayed, err)
	}
	abnormalObservation := observationFixture(
		"OBS_ABNORMAL_"+suffix, encounterNo, patientID, wardID, doctorID, now+2,
	)
	abnormalObservation.Abnormal = true
	abnormalObservation.RiskLevel = "HIGH"
	if _, err = store.RecordInpatientObservation(
		ctx, abnormalObservation, "EXT_OBS_ABNORMAL_"+suffix, doctorID,
	); err != nil {
		t.Fatalf("record abnormal observation: %v", err)
	}
	var taskSource struct {
		SourceType    string `db:"source_type"`
		SourceId      string `db:"source_id"`
		SourceVersion int64  `db:"source_version"`
	}
	if err = db.GetContext(ctx, &taskSource, `SELECT source_type,source_id,source_version
 FROM nursing_tasks WHERE request_id=?`, "EXT_OBS_ABNORMAL_"+suffix+":observation"); err != nil ||
		taskSource.SourceType != "OBSERVATION" ||
		taskSource.SourceId != "OBS_ABNORMAL_"+suffix ||
		taskSource.SourceVersion != 1 {
		t.Fatalf("observation task source=%+v err=%v", taskSource, err)
	}

	rule, err := store.CreateInpatientScaleRule(ctx, &mra.InpatientScaleRuleDTO{
		RuleId: ruleID, ScaleType: "PAIN", Version: scaleVersion,
		ConfigJson: `{"score_min":0}`, ConfigHash: strings.Repeat("a", 64),
	}, "TECH_ADMIN", "EXT_SCALE_"+suffix)
	if err != nil || rule.Status != "PUBLISHED" {
		t.Fatalf("scale rule create failed: %#v, %v", rule, err)
	}
	if active, err := store.GetActiveInpatientScaleRule(
		ctx, "PAIN", scaleVersion,
	); err != nil || active.RuleId != ruleID {
		t.Fatalf("active scale rule lookup failed: %#v, %v", active, err)
	}
	retired, err := store.RetireInpatientScaleRule(
		ctx, ruleID, "test", "TECH_ADMIN", "EXT_SCALE_RETIRE_"+suffix,
	)
	if err != nil || retired.Status != "RETIRED" {
		t.Fatalf("scale rule retire failed: %#v, %v", retired, err)
	}
	if _, err := store.GetActiveInpatientScaleRule(ctx, "PAIN", scaleVersion); err == nil {
		t.Fatal("retired scale rule remained active")
	}

	mdt, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: mdtID, ResourceType: "MDT", BusinessNo: "MDT_" + suffix,
		EncounterNo: encounterNo, PatientId: patientID, WardId: wardID,
		Priority: "NORMAL", EffectiveAtMs: now,
		DataJson: `{"member_ids":["DOC_A","DOC_B"],"opinions":[]}`,
	}, "IN_PROGRESS", "", doctorID, "EXT_MDT_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	mdt, err = store.AppendInpatientMDTOpinion(ctx, mdt.RecordId,
		"independent opinion", "follow plan", mdt.Version, "DOC_A", "EXT_MDT_OP_"+suffix)
	if err != nil || mdt.Version != 2 || !strings.Contains(mdt.DataJson, "independent opinion") {
		t.Fatalf("MDT opinion append failed: %#v, %v", mdt, err)
	}

	transfusion, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: transfusionID, ResourceType: "CLINICAL_REQUEST",
		BusinessNo: "TRA_" + suffix, EncounterNo: encounterNo,
		PatientId: patientID, WardId: wardID, Priority: "URGENT",
		EffectiveAtMs: now, DataJson: `{"request_kind":"TRANSFUSION"}`,
	}, "TRANSFUSING", "", doctorID, "EXT_TRANS_CREATE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	transfusion, err = store.AppendInpatientTransfusionProcess(
		ctx, transfusion.RecordId, now+1000, 2.5, 90,
		`{"temperature_c":36.7}`, "stable", transfusion.Version,
		doctorID, "EXT_TRANS_PROC_1_"+suffix,
	)
	if err != nil {
		t.Fatal(err)
	}
	transfusion, err = store.AppendInpatientTransfusionProcess(
		ctx, transfusion.RecordId, now+2000, 2.5, 80,
		`{"temperature_c":36.8}`, "stable", transfusion.Version,
		doctorID, "EXT_TRANS_PROC_2_"+suffix,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AppendInpatientTransfusionProcess(
		ctx, transfusion.RecordId, now+3000, 2.5, 85,
		`{"temperature_c":36.8}`, "invalid increase", transfusion.Version,
		doctorID, "EXT_TRANS_PROC_BAD_"+suffix,
	); err == nil {
		t.Fatal("remaining blood volume increase was accepted")
	}

	surgery, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: surgeryID, ResourceType: "CLINICAL_REQUEST",
		BusinessNo: "SURG_" + suffix, EncounterNo: encounterNo,
		PatientId: patientID, WardId: wardID, Priority: "EMERGENT",
		EffectiveAtMs: now, DataJson: `{"request_kind":"SURGERY"}`,
	}, "SCHEDULED", "", doctorID, "EXT_SURG_CREATE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	surgery, err = store.EmitInpatientDemoAdapterEvent(ctx,
		"SURGERY", surgery.RecordId, "DEMO_DELIVERY_"+suffix,
		now+3000, surgery.Version, `{"stage":"SIMULATED_ANESTHESIA"}`,
		doctorID, "EXT_DEMO_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	demoData := map[string]any{}
	_ = json.Unmarshal([]byte(surgery.DataJson), &demoData)
	events, _ := demoData["demo_events"].([]any)
	if len(events) != 1 {
		t.Fatalf("demo adapter events=%d", len(events))
	}
	firstEvent, _ := events[0].(map[string]any)
	if firstEvent["demo"] != true ||
		firstEvent["evidence_boundary"] != "SIMULATION_ONLY" {
		t.Fatalf("demo adapter event was not explicitly marked: %#v", surgery)
	}
	replayedSurgery, err := store.EmitInpatientDemoAdapterEvent(ctx,
		"SURGERY", surgery.RecordId, "DEMO_DELIVERY_"+suffix,
		now+3000, surgery.Version, `{"stage":"SIMULATED_ANESTHESIA"}`,
		doctorID, "EXT_DEMO_"+suffix)
	if err != nil || replayedSurgery.Version != surgery.Version {
		t.Fatalf("demo adapter retry was not idempotent: %#v, %v", replayedSurgery, err)
	}
}

func observationFixture(
	id, encounterNo, patientID, wardID, actorID string, measuredAt int64,
) *mra.InpatientObservationDTO {
	return &mra.InpatientObservationDTO{
		ObservationId: id, EncounterNo: encounterNo, PatientId: patientID,
		WardId: wardID, Category: "VITAL_SIGNS", Code: "HEART_RATE",
		NumericValue: 72, HasNumericValue: true, Unit: "bpm",
		MeasuredAtMs: measuredAt, RecordedAtMs: measuredAt,
		RiskLevel: "NONE", DataJson: `{}`, RecordedBy: actorID,
	}
}
