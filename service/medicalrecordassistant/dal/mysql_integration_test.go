//go:build integration

package dal

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

// Run with -tags=integration and MYSQL_DSN pointing at a migrated hospital_medicalrecordassistant DB.
func TestMySQLCaseAdmissionAndCareFlow(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires MYSQL_DSN")
	}
	ctx := t.Context()
	db, err := dbx.Open(ctx, config.MySQLDSN("medicalrecordassistant"), dbx.PoolConfig{MaxOpen: 32})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := New(db)
	suffix := idgen.NewEventID()
	patientID := "P_TEST_" + suffix
	now := time.Now().UnixMilli()

	t.Cleanup(func() {
		cleanup := context.Background()
		_, _ = db.ExecContext(cleanup, "DELETE FROM bed_cleaning_tasks WHERE ward_id IN (SELECT ward_id FROM wards WHERE name=?)", "测试病区-"+suffix)
		_, _ = db.ExecContext(cleanup, "DELETE FROM care_tasks WHERE encounter_no IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM care_sources WHERE ward_id IN (SELECT ward_id FROM wards WHERE name=?)", "测试病区-"+suffix)
		_, _ = db.ExecContext(cleanup, "DELETE FROM encounter_events WHERE encounter_no IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM bed_occupancy_history WHERE encounter_no IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_encounters WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM beds WHERE ward_id IN (SELECT ward_id FROM wards WHERE name=?)", "测试病区-"+suffix)
		_, _ = db.ExecContext(cleanup, "DELETE FROM wards WHERE name=?", "测试病区-"+suffix)
		_, _ = db.ExecContext(cleanup, "DELETE FROM case_import_candidates WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM case_revisions WHERE case_no IN (SELECT case_no FROM inpatient_cases WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_cases WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM audit_events WHERE request_id LIKE ?", "%"+suffix+"%")
	})

	created, err := store.CreateCase(ctx, &mra.InpatientCaseDTO{
		CaseNo:    "CASE_" + suffix,
		PatientId: patientID,
		Profile: &mra.CaseProfile{
			PatientId:       patientID,
			DisplayName:     "测试患者",
			Gender:          "FEMALE",
			Age:             32,
			Allergies:       []string{"青霉素"},
			ChronicDiseases: []string{"高血压"},
		},
		FieldStates: map[string]string{
			"allergies":        "AVAILABLE",
			"chronic_diseases": "AVAILABLE",
			"display_name":     "AVAILABLE",
			"gender":           "AVAILABLE",
			"age":              "AVAILABLE",
			"past_history":     "NOT_PROVIDED",
			"personal_history": "NOT_PROVIDED",
			"family_history":   "NOT_PROVIDED",
			"immunizations":    "NOT_PROVIDED",
			"identity_no":      "NOT_PROVIDED",
			"contact":          "NOT_PROVIDED",
			"history_summary":  "NOT_PROVIDED",
		},
		Version:     1,
		CreatedAtMs: now,
		UpdatedAtMs: now,
	}, "DOC_1", "首次建档", "REQ_CASE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	again, err := store.CreateCase(ctx, &mra.InpatientCaseDTO{
		CaseNo:      "CASE_" + suffix + "_DUP",
		PatientId:   patientID,
		Profile:     created.Profile,
		FieldStates: created.FieldStates,
		Version:     1,
	}, "DOC_1", "重复建档", "REQ_CASE_"+suffix)
	if err != nil || again.CaseNo != created.CaseNo {
		t.Fatalf("duplicate case create = %+v, %v", again, err)
	}

	candidate := &mra.ImportCandidateDTO{
		CandidateId:      "IMP_" + suffix,
		PatientId:        patientID,
		CaseNo:           created.CaseNo,
		SourceSnapshotId: "SRC_" + suffix,
		SourceVersion:    "V1",
		FetchedAtMs:      now,
		Profile: &mra.CaseProfile{
			PatientId:       patientID,
			DisplayName:     "测试患者",
			Allergies:       []string{"头孢"},
			ChronicDiseases: []string{"高血压"},
		},
		FieldStates: map[string]string{
			"allergies":        "AVAILABLE",
			"chronic_diseases": "AVAILABLE",
		},
		CurrentValues: map[string]string{"allergies": `["青霉素"]`},
		DiffFields:    map[string]string{"allergies": `["头孢"]`},
		Status:        "PENDING",
		CreatedAtMs:   now,
	}
	if _, err := store.SaveImportCandidate(ctx, candidate, "DOC_1", "REQ_IMP_"+suffix); err != nil {
		t.Fatal(err)
	}
	accepted, err := store.AcceptImportCandidate(
		ctx,
		candidate.CandidateId,
		created.CaseNo,
		created.Version,
		&mra.CaseProfile{
			PatientId:       patientID,
			DisplayName:     "测试患者",
			Gender:          "FEMALE",
			Age:             32,
			Allergies:       []string{"头孢"},
			ChronicDiseases: []string{"高血压"},
		},
		created.FieldStates,
		[]string{"allergies"},
		"DOC_1",
		"接受来源值",
		"REQ_ACCEPT_"+suffix,
	)
	if err != nil || accepted.Version != 2 || accepted.Profile.Allergies[0] != "头孢" {
		t.Fatalf("accept import = %+v, %v", accepted, err)
	}

	ward, err := store.CreateWard(ctx, &mra.WardDTO{
		WardId:      "WARD_" + suffix,
		Name:        "测试病区-" + suffix,
		Department:  "内科",
		Enabled:     true,
		CreatedAtMs: now,
	}, "DOC_1", "REQ_WARD_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	bed, err := store.CreateBed(ctx, &mra.BedDTO{
		BedId:         "BED_" + suffix,
		WardId:        ward.WardId,
		RoomNo:        "测试房",
		BedNo:         "01",
		Status:        "AVAILABLE",
		AllowedGender: "ANY",
		Version:       1,
		UpdatedAtMs:   now,
	}, "DOC_1", "REQ_BED_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	bed2, err := store.CreateBed(ctx, &mra.BedDTO{
		BedId:         "BED2_" + suffix,
		WardId:        ward.WardId,
		RoomNo:        "测试房",
		BedNo:         "02",
		Status:        "AVAILABLE",
		AllowedGender: "ANY",
		Version:       1,
		UpdatedAtMs:   now,
	}, "DOC_1", "REQ_BED2_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	bed2, err = store.UpdateBedStatus(ctx, bed2.BedId, "MAINTENANCE", bed2.Version, "DOC_1", "检修", "REQ_BED_MAINT_"+suffix)
	if err != nil || bed2.Status != "MAINTENANCE" || bed2.Version != 2 {
		t.Fatalf("maintenance bed = %+v, %v", bed2, err)
	}
	bed2, err = store.UpdateBedStatus(ctx, bed2.BedId, "AVAILABLE", bed2.Version, "DOC_1", "恢复使用", "REQ_BED_READY_"+suffix)
	if err != nil || bed2.Status != "AVAILABLE" || bed2.Version != 3 {
		t.Fatalf("ready bed = %+v, %v", bed2, err)
	}

	var success, conflict atomic.Int32
	var admitted *mra.EncounterDTO
	var admittedMu sync.Mutex
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range 8 {
		wg.Go(func() {
			<-start
			item, admitErr := store.AdmitPatient(ctx, &mra.EncounterDTO{
				EncounterNo:        fmt.Sprintf("ENC_%s_%d", suffix, i),
				CaseNo:             accepted.CaseNo,
				WardId:             ward.WardId,
				BedId:              bed.BedId,
				AttendingDoctorId:  "DOC_1",
				NursingLevel:       "LEVEL_2",
				ConditionLevel:     "STABLE",
				ChiefComplaint:     "测试",
				AdmissionDiagnosis: "待查",
				Status:             "IN_HOSPITAL",
				AdmittedAtMs:       now,
				RecordedAtMs:       now,
				Version:            1,
				UpdatedAtMs:        now,
			}, "DOC_1", "入院", fmt.Sprintf("REQ_ADMIT_%s_%d", suffix, i))
			switch {
			case admitErr == nil:
				success.Add(1)
				admittedMu.Lock()
				admitted = item
				admittedMu.Unlock()
			case errno.CodeOf(admitErr) == errno.ErrSessionBusy.Code:
				conflict.Add(1)
			default:
				t.Errorf("unexpected admission error: %v", admitErr)
			}
		})
	}
	close(start)
	wg.Wait()
	if success.Load() != 1 || conflict.Load() != 7 || admitted == nil {
		t.Fatalf("admission success=%d conflict=%d encounter=%v", success.Load(), conflict.Load(), admitted)
	}

	source, err := store.CreateCareSource(ctx, &mra.CareSourceDTO{
		SourceId:       "CARE_" + suffix,
		Name:           "护理设备",
		SourceType:     "DEVICE",
		WardId:         ward.WardId,
		TaskCategories: []string{"VITAL_SIGNS"},
		Enabled:        true,
		Demo:           true,
		CreatedAtMs:    now,
	}, "DOC_1", "REQ_SOURCE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	source, err = store.UpdateCareSource(
		ctx,
		source.SourceId,
		"护理设备",
		[]string{"VITAL_SIGNS", "RISK_REASSESS"},
		true,
		"DOC_1",
		"扩展可处理任务",
		"REQ_SOURCE_UPDATE_"+suffix,
	)
	if err != nil || !source.Enabled || len(source.TaskCategories) != 2 {
		t.Fatalf("updated care source = %+v, %v", source, err)
	}
	taskReq := "REQ_TASK_" + suffix
	task, err := store.CreateCareTask(ctx, &mra.CareTaskDTO{
		TaskId:         "TASK_" + suffix,
		EncounterNo:    admitted.EncounterNo,
		TaskName:       "采集生命体征",
		Requirements:   "体温、心率",
		TaskKind:       "VITAL_SIGNS",
		Priority:       "NORMAL",
		DueAtMs:        now + 60_000,
		SourceId:       source.SourceId,
		Status:         "DISPATCHED",
		DispatchedBy:   "DOC_1",
		DispatchedAtMs: now,
		Version:        1,
	}, "DOC_1", taskReq)
	if err != nil {
		t.Fatal(err)
	}
	taskAgain, err := store.CreateCareTask(ctx, &mra.CareTaskDTO{
		TaskId:         "TASK_" + suffix + "_DUP",
		EncounterNo:    admitted.EncounterNo,
		TaskName:       "采集生命体征",
		Requirements:   "体温、心率",
		TaskKind:       "VITAL_SIGNS",
		Priority:       "NORMAL",
		DueAtMs:        now + 60_000,
		SourceId:       source.SourceId,
		Status:         "DISPATCHED",
		DispatchedBy:   "DOC_1",
		DispatchedAtMs: now,
		Version:        1,
	}, "DOC_1", taskReq)
	if err != nil || taskAgain.TaskId != task.TaskId {
		t.Fatalf("idempotent task = %+v, %v; want ID %s", taskAgain, err, task.TaskId)
	}
	completed, err := store.ConfirmCareTask(ctx, task.TaskId, "DOC_1", "REQ_CONFIRM_"+suffix)
	if err != nil || completed.Status != "COMPLETED" {
		t.Fatalf("confirm task = %+v, %v", completed, err)
	}
	completedAgain, err := store.ConfirmCareTask(ctx, task.TaskId, "DOC_1", "REQ_CONFIRM_"+suffix)
	if err != nil || completedAgain.Status != "COMPLETED" || completedAgain.CompletedAtMs != completed.CompletedAtMs {
		t.Fatalf("repeat confirm task = %+v, %v", completedAgain, err)
	}
	transferRequest := "REQ_TRANSFER_" + suffix
	transferred, err := store.TransferBed(
		ctx, admitted.EncounterNo, bed2.BedId, "转入隔离观察", admitted.Version, "DOC_1", transferRequest,
	)
	if err != nil || transferred.BedId != bed2.BedId || transferred.Version != 2 {
		t.Fatalf("transfer = %+v, %v", transferred, err)
	}
	transferredAgain, err := store.TransferBed(
		ctx, admitted.EncounterNo, bed2.BedId, "转入隔离观察", admitted.Version, "DOC_1", transferRequest,
	)
	if err != nil || transferredAgain.Version != 2 || transferredAgain.BedId != bed2.BedId {
		t.Fatalf("repeat transfer = %+v, %v", transferredAgain, err)
	}
	updated, err := store.UpdateEncounter(
		ctx,
		admitted.EncounterNo,
		transferred.Version,
		"模拟护理员 B",
		"LEVEL_2",
		"WATCH",
		"胸闷加重",
		"冠心病待排",
		"DOC_1",
		"病情变化",
		"REQ_UPDATE_"+suffix,
	)
	if err != nil || updated.Version != 3 || updated.ConditionLevel != "WATCH" {
		t.Fatalf("update encounter = %+v, %v", updated, err)
	}
	discharged, err := store.DischargeEncounter(
		ctx, admitted.EncounterNo, "病情稳定", now+1_000, updated.Version, "DOC_1", "REQ_DISCHARGE_"+suffix,
	)
	if err != nil || discharged.Status != "DISCHARGED" || discharged.Version != 4 {
		t.Fatalf("discharge = %+v, %v", discharged, err)
	}
	events, err := store.ListEncounterEvents(ctx, admitted.EncounterNo, "", 20, 0)
	if err != nil || len(events) < 6 {
		t.Fatalf("events = %d, %v; want admission, transfer, update, care and discharge events", len(events), err)
	}
}
