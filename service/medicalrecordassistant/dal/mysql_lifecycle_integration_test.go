//go:build integration

package dal

import (
	"context"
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

func TestMySQLLifecycleReservationExpiryAdmissionAndCleaning(t *testing.T) {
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
	clock := time.Now()
	store.now = func() time.Time { return clock }

	suffix := idgen.NewEventID()
	patientID := "P_LIFECYCLE_" + suffix
	patientIDs := []string{
		patientID,
		"P_COMPETE_A_" + suffix,
		"P_COMPETE_B_" + suffix,
	}
	wardID := "WARD_LIFECYCLE_" + suffix
	bedID := "BED_LIFECYCLE_" + suffix
	caseNo := "CASE_LIFECYCLE_" + suffix
	t.Cleanup(func() {
		cleanup := context.Background()
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_lifecycle_events
 WHERE aggregate_id IN (SELECT pre_admission_no FROM pre_admissions WHERE patient_id=?)
 OR aggregate_id IN (SELECT reservation_no FROM bed_reservations WHERE patient_id=?)`, patientID, patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM bed_cleaning_tasks WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM bed_waitlist_entries WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM ward_standards WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM bed_reservations WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM pre_admissions WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM document_deadlines WHERE encounter_no IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM encounter_events WHERE encounter_no IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM bed_occupancy_history WHERE encounter_no IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_encounters WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM beds WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM wards WHERE ward_id=?", wardID)
		for _, candidatePatientID := range patientIDs {
			_, _ = db.ExecContext(cleanup, "DELETE FROM case_revisions WHERE case_no IN (SELECT case_no FROM inpatient_cases WHERE patient_id=?)", candidatePatientID)
			_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_cases WHERE patient_id=?", candidatePatientID)
		}
		_, _ = db.ExecContext(cleanup, "DELETE FROM audit_events WHERE request_id LIKE ?", "%"+suffix+"%")
	})

	now := clock.UnixMilli()
	_, err = store.CreateCase(ctx, &mra.InpatientCaseDTO{
		CaseNo: caseNo, PatientId: patientID,
		Profile: &mra.CaseProfile{
			PatientId: patientID, DisplayName: "生命周期测试患者", Gender: "FEMALE", Age: 40,
		},
		FieldStates: map[string]string{
			"gender": "AVAILABLE", "display_name": "AVAILABLE", "age": "AVAILABLE",
		},
		Version: 1, CreatedAtMs: now, UpdatedAtMs: now,
	}, "DOC_LIFECYCLE", "创建测试病案", "CASE_CREATE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateWard(ctx, &mra.WardDTO{
		WardId: wardID, Name: "生命周期测试病区-" + suffix, Department: "内科",
		Enabled: true, CreatedAtMs: now,
	}, "DOC_LIFECYCLE", "WARD_CREATE_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateBed(ctx, &mra.BedDTO{
		BedId: bedID, WardId: wardID, RoomNo: "R1", BedNo: "01", Status: "AVAILABLE",
		AllowedGender: "ANY", Version: 1, UpdatedAtMs: now,
	}, "DOC_LIFECYCLE", "BED_CREATE_"+suffix); err != nil {
		t.Fatal(err)
	}
	standard, err := store.CreateWardStandard(ctx, &mra.WardStandardDTO{
		StandardId: "STD_LIFECYCLE_" + suffix, WardId: wardID, WardType: "GENERAL",
		SupportedCareLevels: []string{"LEVEL_2"}, ConfigJson: `{}`,
		EffectiveFromMs: now - 1000, Reason: "生命周期测试标准",
	}, "TECH_ADMIN", "LIFECYCLE_STANDARD_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.PublishWardStandard(ctx, standard.StandardId, standard.Version,
		"发布测试标准", "TECH_ADMIN", "LIFECYCLE_STANDARD_PUBLISH_"+suffix); err != nil {
		t.Fatal(err)
	}

	first := "PRE_FIRST_" + suffix
	created, err := store.CreatePreAdmission(ctx, &mra.PreAdmissionDTO{
		PreAdmissionNo: first, CaseNo: caseNo, Source: "OUTPATIENT", Department: "内科",
		PreferredWardId: wardID, AdmissionReason: "择期治疗", Priority: "NORMAL",
		Version: 1, CreatedAtMs: now, UpdatedAtMs: now,
	}, "", 0, "DOC_LIFECYCLE", "创建预入院", "PRE_CREATE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != preAdmissionWaiting {
		t.Fatalf("empty-bed pre-admission status=%q, want WAITING", created.Status)
	}
	activeEncounter, err := store.GetEncounter(ctx, first)
	if err != nil || activeEncounter.Status != "PRE_ADMISSION" ||
		activeEncounter.WardId != wardID {
		t.Fatalf("pre-admission encounter adapter=%+v err=%v", activeEncounter, err)
	}
	activeEncounters, err := store.ListEncounters(ctx, caseNo, wardID, "", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	foundPreAdmission := false
	for _, item := range activeEncounters {
		if item.EncounterNo == first && item.Status == "PRE_ADMISSION" {
			foundPreAdmission = true
			break
		}
	}
	if !foundPreAdmission {
		t.Fatalf("unified encounter list omitted pre-admission: %+v", activeEncounters)
	}
	waitlist, err := store.ListBedWaitlist(ctx, wardID, "WAITING", 20, 0)
	if err != nil || len(waitlist) != 1 || waitlist[0].PreAdmissionNo != first {
		t.Fatalf("initial waitlist=%+v err=%v", waitlist, err)
	}

	reserved, err := store.ReservePreAdmissionBed(ctx, first, bedID,
		clock.Add(time.Minute).UnixMilli(), created.Version, "预留床位",
		"DOC_LIFECYCLE", "PRE_RESERVE_"+suffix)
	if err != nil || reserved.Status != preAdmissionReserved || reserved.ReservedBedId != bedID {
		t.Fatalf("reserve=%+v err=%v", reserved, err)
	}
	bed, err := store.GetBed(ctx, bedID)
	if err != nil || bed.Status != "RESERVED" {
		t.Fatalf("reserved bed=%+v err=%v", bed, err)
	}
	cancelled, err := store.CancelPreAdmission(ctx, first, reserved.Version,
		"患者改期", "DOC_LIFECYCLE", "PRE_CANCEL_"+suffix)
	if err != nil || cancelled.Status != preAdmissionCancelled {
		t.Fatalf("cancel=%+v err=%v", cancelled, err)
	}
	bed, err = store.GetBed(ctx, bedID)
	if err != nil || bed.Status != "AVAILABLE" {
		t.Fatalf("bed after cancel=%+v err=%v", bed, err)
	}

	second := "PRE_SECOND_" + suffix
	created, err = store.CreatePreAdmission(ctx, &mra.PreAdmissionDTO{
		PreAdmissionNo: second, CaseNo: caseNo, Source: "DIRECT", Department: "内科",
		PreferredWardId: wardID, AdmissionReason: "住院观察", Priority: "URGENT",
		Version: 1, CreatedAtMs: now, UpdatedAtMs: now,
	}, "", 0, "DOC_LIFECYCLE", "重新登记", "PRE_RECREATE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReservePreAdmissionBed(ctx, second, bedID,
		clock.Add(10*time.Second).UnixMilli(), created.Version, "临时预留",
		"DOC_LIFECYCLE", "PRE_RESERVE_EXPIRING_"+suffix); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(time.Minute)
	processed, err := store.ExpireBedReservationsOnce(ctx)
	if err != nil || !processed {
		t.Fatalf("expiry processed=%v err=%v", processed, err)
	}
	bed, err = store.GetBed(ctx, bedID)
	if err != nil || bed.Status != "AVAILABLE" {
		t.Fatalf("bed after expiry=%+v err=%v", bed, err)
	}
	expiredPreAdmission, err := store.GetPreAdmission(ctx, second)
	if err != nil || expiredPreAdmission.Status != preAdmissionWaiting ||
		expiredPreAdmission.ReservationNo != "" {
		t.Fatalf("pre-admission after expiry=%+v err=%v", expiredPreAdmission, err)
	}

	reserved, err = store.ReservePreAdmissionBed(ctx, second, bedID,
		clock.Add(time.Hour).UnixMilli(), expiredPreAdmission.Version, "重新预留",
		"DOC_LIFECYCLE", "PRE_RESERVE_AGAIN_"+suffix)
	if err != nil || reserved.Status != preAdmissionReserved {
		t.Fatalf("reserve again=%+v err=%v", reserved, err)
	}
	encounterNo := "ENC_LIFECYCLE_" + suffix
	encounter, admitted, err := store.AdmitPreAdmission(ctx, &mra.EncounterDTO{
		EncounterNo: encounterNo, CaseNo: caseNo, PatientId: patientID,
		WardId: wardID, BedId: bedID, AttendingDoctorId: "DOC_LIFECYCLE",
		NursingLevel: "LEVEL_2", ConditionLevel: "STABLE", ChiefComplaint: "胸痛",
		AdmissionDiagnosis: "胸痛待查", Status: "IN_HOSPITAL",
		AdmittedAtMs: clock.UnixMilli(), RecordedAtMs: clock.UnixMilli(),
		Version: 1, UpdatedAtMs: clock.UnixMilli(),
	}, second, reserved.Version, "正式入院", "DOC_LIFECYCLE", "PRE_ADMIT_"+suffix)
	if err != nil || encounter.Status != "IN_HOSPITAL" || admitted.Status != preAdmissionAdmitted {
		t.Fatalf("admit encounter=%+v pre=%+v err=%v", encounter, admitted, err)
	}
	bed, err = store.GetBed(ctx, bedID)
	if err != nil || bed.Status != "OCCUPIED" {
		t.Fatalf("occupied bed=%+v err=%v", bed, err)
	}
	if _, err := store.CancelPreAdmission(ctx, second, admitted.Version,
		"错误撤销", "DOC_LIFECYCLE", "PRE_CANCEL_ADMITTED_"+suffix); errno.CodeOf(err) != errno.ErrInvalidParam.Code {
		t.Fatalf("cancel admitted error=%v, want invalid param", err)
	}

	discharged, err := store.DischargeEncounter(ctx, encounterNo, "治疗结束",
		clock.Add(time.Minute).UnixMilli(), encounter.Version, "DOC_LIFECYCLE",
		"ENC_DISCHARGE_"+suffix)
	if err != nil || discharged.Status != "DISCHARGED" {
		t.Fatalf("discharge=%+v err=%v", discharged, err)
	}
	tasks, err := store.ListBedCleaningTasks(ctx, wardID, "PENDING", 20, 0)
	if err != nil || len(tasks) != 1 || tasks[0].BedId != bedID {
		t.Fatalf("cleaning tasks=%+v err=%v", tasks, err)
	}
	completed, readyBed, err := store.CompleteBedCleaning(ctx, tasks[0].TaskId,
		tasks[0].Version, "清洁并复核", "DOC_LIFECYCLE", "BED_CLEAN_"+suffix)
	if err != nil || completed.Status != "COMPLETED" || readyBed.Status != "AVAILABLE" {
		t.Fatalf("clean completion=%+v bed=%+v err=%v", completed, readyBed, err)
	}
	history, err := store.ListBedOccupancyHistory(ctx, bedID, "", 20, 0)
	if err != nil || len(history) != 1 || history[0].EndedAtMs == 0 {
		t.Fatalf("occupancy history=%+v err=%v", history, err)
	}

	peers := patientIDs[1:]
	preAdmissions := make([]*mra.PreAdmissionDTO, 0, len(peers))
	for i, peerPatientID := range peers {
		peerCaseNo := "CASE_COMPETE_" + string(rune('A'+i)) + "_" + suffix
		if _, err := store.CreateCase(ctx, &mra.InpatientCaseDTO{
			CaseNo: peerCaseNo, PatientId: peerPatientID,
			Profile: &mra.CaseProfile{
				PatientId: peerPatientID, DisplayName: "并发床位测试", Gender: "FEMALE", Age: 35,
			},
			FieldStates: map[string]string{
				"gender": "AVAILABLE", "display_name": "AVAILABLE", "age": "AVAILABLE",
			},
			Version: 1, CreatedAtMs: clock.UnixMilli(), UpdatedAtMs: clock.UnixMilli(),
		}, "DOC_LIFECYCLE", "创建并发测试病案", "COMPETE_CASE_"+suffix+"_"+string(rune('A'+i))); err != nil {
			t.Fatal(err)
		}
		pre, err := store.CreatePreAdmission(ctx, &mra.PreAdmissionDTO{
			PreAdmissionNo: "PRE_COMPETE_" + string(rune('A'+i)) + "_" + suffix,
			CaseNo:         peerCaseNo, Source: "DIRECT", Department: "内科", PreferredWardId: wardID,
			AdmissionReason: "并发预留验证", Priority: "NORMAL",
			Version: 1, CreatedAtMs: clock.UnixMilli(), UpdatedAtMs: clock.UnixMilli(),
		}, "", 0, "DOC_LIFECYCLE", "并发预留", "COMPETE_CREATE_"+suffix+"_"+string(rune('A'+i)))
		if err != nil {
			t.Fatal(err)
		}
		preAdmissions = append(preAdmissions, pre)
	}
	var success, conflict atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, pre := range preAdmissions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := store.ReservePreAdmissionBed(ctx, pre.PreAdmissionNo, bedID,
				clock.Add(time.Hour).UnixMilli(), pre.Version, "并发抢占",
				"DOC_LIFECYCLE", "COMPETE_RESERVE_"+suffix+"_"+string(rune('A'+i)))
			switch {
			case err == nil:
				success.Add(1)
			case errno.CodeOf(err) == errno.ErrSessionBusy.Code:
				conflict.Add(1)
			default:
				t.Errorf("unexpected reservation error: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if success.Load() != 1 || conflict.Load() != 1 {
		t.Fatalf("concurrent reservation success=%d conflict=%d, want 1/1",
			success.Load(), conflict.Load())
	}
}
