//go:build integration

package dal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

func TestMySQLClinicalWorkflowObservationBillingAndDischargeGate(t *testing.T) {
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
	now := time.Now().UnixMilli()
	patientID := "P_CLINICAL_" + suffix
	caseNo := "CASE_CLINICAL_" + suffix
	wardID := "WARD_CLINICAL_" + suffix
	bedID := "BED_CLINICAL_" + suffix
	secondBedID := "BED_CLINICAL_2_" + suffix
	encounterNo := "ENC_CLINICAL_" + suffix
	stationID := "NS_CLINICAL_" + suffix
	doctorID := "DOC_CLINICAL_" + suffix
	checkerID := "DOC_CHECK_" + suffix

	t.Cleanup(func() {
		cleanup := context.Background()
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_outbox_events
 WHERE aggregate_id IN (SELECT record_id FROM inpatient_records WHERE patient_id=?)
 OR aggregate_id IN (SELECT result_id FROM clinical_results WHERE encounter_no=?)`, patientID, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_lifecycle_events
 WHERE aggregate_id IN (SELECT record_id FROM inpatient_records WHERE patient_id=?)
 OR aggregate_id IN (SELECT observation_id FROM inpatient_observations WHERE encounter_no=?)
 OR aggregate_id IN (SELECT task_id FROM nursing_tasks WHERE encounter_no=?)
 OR aggregate_id IN (SELECT result_id FROM clinical_results WHERE encounter_no=?)`,
			patientID, encounterNo, encounterNo, encounterNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM clinical_results WHERE encounter_no=?", encounterNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_records WHERE encounter_no=?", encounterNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_records WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_workload_snapshots WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_notifications WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_care_devices WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_observations WHERE encounter_no=?", encounterNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM nursing_tasks WHERE encounter_no=?", encounterNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM quality_defects WHERE encounter_no=?", encounterNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM document_signatures WHERE document_id=?", "DOC_OUT_"+suffix)
		_, _ = db.ExecContext(cleanup, "DELETE FROM document_versions WHERE document_id=?", "DOC_OUT_"+suffix)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_documents WHERE encounter_no=?", encounterNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM case_homepages WHERE encounter_no=?", encounterNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM document_deadlines WHERE encounter_no=?", encounterNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM encounter_events WHERE encounter_no=?", encounterNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM bed_occupancy_history WHERE encounter_no=?", encounterNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM bed_cleaning_tasks WHERE encounter_no=?", encounterNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_encounters WHERE encounter_no=?", encounterNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM beds WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM ward_standards WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM doctor_ward_assignments WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM wards WHERE ward_id=?", wardID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM case_revisions WHERE case_no=?", caseNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_cases WHERE case_no=?", caseNo)
		_, _ = db.ExecContext(cleanup, "DELETE FROM audit_events WHERE request_id LIKE ?", "%"+suffix+"%")
	})

	if _, err := store.CreateCase(ctx, &mra.InpatientCaseDTO{
		CaseNo: caseNo, PatientId: patientID,
		Profile: &mra.CaseProfile{
			PatientId: patientID, DisplayName: "临床闭环测试", Gender: "MALE", Age: 62,
		},
		FieldStates: map[string]string{
			"display_name": "AVAILABLE", "gender": "AVAILABLE", "age": "AVAILABLE",
		},
		Version: 1, CreatedAtMs: now, UpdatedAtMs: now,
	}, doctorID, "创建临床测试病案", "CLINICAL_CASE_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateWard(ctx, &mra.WardDTO{
		WardId: wardID, Name: "临床闭环病区-" + suffix, Department: "内科",
		Enabled: true, CreatedAtMs: now,
	}, doctorID, "CLINICAL_WARD_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertDoctorWardAssignment(ctx, checkerID, wardID, "ATTENDING",
		true, 0, 0, "双人核对授权", "TECH_ADMIN", "CLINICAL_CHECK_AUTH_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateBed(ctx, &mra.BedDTO{
		BedId: bedID, WardId: wardID, RoomNo: "9", BedNo: "01", Status: "AVAILABLE",
		AllowedGender: "ANY", Version: 1, UpdatedAtMs: now,
	}, doctorID, "CLINICAL_BED_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateBed(ctx, &mra.BedDTO{
		BedId: secondBedID, WardId: wardID, RoomNo: "9", BedNo: "02", Status: "AVAILABLE",
		AllowedGender: "ANY", Version: 1, UpdatedAtMs: now,
	}, doctorID, "CLINICAL_BED_2_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateNurseStation(ctx, &mra.NurseStationDTO{
		NurseStationId: stationID, WardId: wardID, Name: "临床一站", Enabled: true,
	}, "TECH_ADMIN", "CLINICAL_STATION_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AssignBedNurseStation(ctx, bedID, stationID, 1, "归属护士站",
		"TECH_ADMIN", "CLINICAL_ASSIGN_BED_"+suffix); err != nil {
		t.Fatal(err)
	}
	encounter, err := store.AdmitPatient(ctx, &mra.EncounterDTO{
		EncounterNo: encounterNo, CaseNo: caseNo, WardId: wardID, BedId: bedID,
		AttendingDoctorId: doctorID, NursingLevel: "LEVEL_2", ConditionLevel: "STABLE",
		ChiefComplaint: "胸痛", AdmissionDiagnosis: "冠心病", Status: "IN_HOSPITAL",
		AdmittedAtMs: now, RecordedAtMs: now, Version: 1, UpdatedAtMs: now,
	}, doctorID, "入院", "CLINICAL_ADMIT_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	isolation, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: "ISOLATION_CLINICAL_" + suffix, ResourceType: "ISOLATION",
		BusinessNo: "ISO_" + suffix, EncounterNo: encounterNo, Priority: "URGENT",
		EffectiveAtMs: now,
		DataJson:      `{"isolation_type":"CONTACT","bed_isolation_kind":"CONTACT"}`,
	}, "OPEN", "", doctorID, "CLINICAL_ISOLATION_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.TransferBed(ctx, encounterNo, secondBedID,
		"转入无隔离能力床位", encounter.Version, doctorID, "CLINICAL_ISOLATION_TRANSFER_"+suffix); err == nil {
		t.Fatal("transfer into a bed without isolation capability was accepted")
	}
	encounter, err = store.GetEncounter(ctx, encounterNo)
	if err != nil || encounter.BedId != bedID {
		t.Fatalf("encounter changed after rejected isolation transfer=%+v err=%v", encounter, err)
	}
	isolation, err = store.TransitionInpatientRecord(ctx, isolation.RecordId, "RESOLVE",
		"RESOLVED", "隔离评估解除", "", checkerID, now+1, isolation.Version,
		doctorID, "CLINICAL_ISOLATION_RESOLVE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.TransitionInpatientRecord(ctx, isolation.RecordId, "CLOSE",
		"CLOSED", "复核解除", "", checkerID, now+2, isolation.Version,
		doctorID, "CLINICAL_ISOLATION_CLOSE_"+suffix); err != nil {
		t.Fatal(err)
	}

	order, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: "ORDER_CLINICAL_" + suffix, ResourceType: "MEDICATION_ORDER",
		BusinessNo: "MO_" + suffix, EncounterNo: encounterNo, Priority: "URGENT",
		EffectiveAtMs: now, DataJson: `{"drug_code":"TEST","dose":"1片"}`,
	}, "SUBMITTED", "", doctorID, "CLINICAL_ORDER_"+suffix)
	if err != nil || order.Status != "SUBMITTED" {
		t.Fatalf("order=%+v err=%v", order, err)
	}
	order, err = store.TransitionInpatientRecord(ctx, order.RecordId, "START", "EXECUTING",
		"开始执行", "", "", 0, order.Version, doctorID, "CLINICAL_ORDER_START_"+suffix)
	if err != nil || order.Status != "EXECUTING" {
		t.Fatalf("started order=%+v err=%v", order, err)
	}
	order, err = store.TransitionInpatientRecord(ctx, order.RecordId, "COMPLETE", "COMPLETED",
		"执行完成", "", "", 0, order.Version, doctorID, "CLINICAL_ORDER_COMPLETE_"+suffix)
	if err != nil || order.Status != "COMPLETED" {
		t.Fatalf("completed order=%+v err=%v", order, err)
	}
	observation, err := store.RecordInpatientObservation(ctx, &mra.InpatientObservationDTO{
		ObservationId: "OBS_CLINICAL_" + suffix, EncounterNo: encounterNo,
		NurseStationId: stationID, Category: "VITAL_SIGNS", Code: "HEART_RATE",
		NumericValue: 150, HasNumericValue: true, Unit: "bpm",
		MeasuredAtMs: now, Abnormal: true, RiskLevel: "HIGH", DataJson: `{}`,
	}, "CLINICAL_OBS_"+suffix, doctorID)
	if err != nil || !observation.Abnormal {
		t.Fatalf("observation=%+v err=%v", observation, err)
	}
	tasks, err := store.ListNursingTasks(ctx, encounterNo, "", stationID, "", "PENDING",
		"ABNORMAL_OBSERVATION", 10, 0)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("abnormal observation tasks=%+v err=%v", tasks, err)
	}
	request, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: "REQUEST_CLINICAL_" + suffix, ResourceType: "CLINICAL_REQUEST",
		BusinessNo: "LAB_" + suffix, EncounterNo: encounterNo, Priority: "URGENT",
		EffectiveAtMs: now, DataJson: `{"request_kind":"LAB","item_code":"TROPONIN"}`,
	}, "REQUESTED", "", doctorID, "CLINICAL_REQUEST_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	firstResult, err := store.PublishClinicalResult(ctx, &mra.ClinicalResultDTO{
		ResultId: "RESULT_A_" + suffix, ResultNo: "RES_REPORT_" + suffix,
		RequestRecordId: request.RecordId, ResultKind: "LAB", SourceSystem: "LIS",
		SourceResultId: "LIS_" + suffix, SourceVersion: "1",
		Summary: "肌钙蛋白结果", ContentJson: `{"value":0.01,"unit":"ng/ml"}`,
		PublishedAtMs: now,
	}, doctorID, "RESULT_PUBLISH_1_"+suffix)
	if err != nil || firstResult.ReportVersion != 1 {
		t.Fatalf("first result=%+v err=%v", firstResult, err)
	}
	secondResult, err := store.PublishClinicalResult(ctx, &mra.ClinicalResultDTO{
		ResultId: "RESULT_B_" + suffix, ResultNo: "RES_REPORT_" + suffix,
		RequestRecordId: request.RecordId, ResultKind: "LAB", SourceSystem: "LIS",
		SourceResultId: "LIS_" + suffix, SourceVersion: "2",
		Summary: "肌钙蛋白危急值", ContentJson: `{"value":2.50,"unit":"ng/ml"}`,
		Critical: true, PublishedAtMs: now + 1000,
	}, doctorID, "RESULT_PUBLISH_2_"+suffix)
	if err != nil || secondResult.ReportVersion != 2 ||
		secondResult.CriticalRecordId == "" {
		t.Fatalf("second result=%+v err=%v", secondResult, err)
	}
	currentResults, err := store.ListClinicalResults(ctx, encounterNo, request.RecordId,
		false, 10, 0)
	if err != nil || len(currentResults) != 1 ||
		currentResults[0].ResultId != secondResult.ResultId {
		t.Fatalf("current results=%+v err=%v", currentResults, err)
	}
	allResults, err := store.ListClinicalResults(ctx, encounterNo, request.RecordId,
		true, 10, 0)
	if err != nil || len(allResults) != 2 || allResults[1].Status != "SUPERSEDED" {
		t.Fatalf("all results=%+v err=%v", allResults, err)
	}
	request, err = store.GetInpatientRecord(ctx, request.RecordId)
	if err != nil || request.Status != "REPORTED" {
		t.Fatalf("request after result=%+v err=%v", request, err)
	}
	critical, err := store.GetInpatientRecord(ctx, secondResult.CriticalRecordId)
	if err != nil || critical.ResourceType != "CRITICAL_VALUE" {
		t.Fatalf("critical record=%+v err=%v", critical, err)
	}
	critical, err = store.TransitionInpatientRecord(ctx, critical.RecordId, "RESOLVE",
		"RESOLVED", "已通知并处置", "", checkerID, now+2000, critical.Version,
		doctorID, "CRITICAL_RESOLVE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.TransitionInpatientRecord(ctx, critical.RecordId, "CLOSE",
		"CLOSED", "复核关闭", "", checkerID, now+3000, critical.Version,
		doctorID, "CRITICAL_CLOSE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}

	price, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: "PRICE_CLINICAL_" + suffix, ResourceType: "PRICE_ITEM",
		BusinessNo: "BEDFEE_" + suffix, Priority: "NORMAL",
		SourceType: "VERSION", SourceId: "V1", EffectiveAtMs: now,
		DataJson: `{"code":"BED_STD","price_cents":2000}`,
	}, "DRAFT", "", "TECH_ADMIN", "CLINICAL_PRICE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	price, err = store.TransitionInpatientRecord(ctx, price.RecordId, "PUBLISH", "PUBLISHED",
		"发布价格", "", "", now, price.Version, "TECH_ADMIN", "CLINICAL_PRICE_PUBLISH_"+suffix)
	if err != nil || price.Status != "PUBLISHED" {
		t.Fatalf("price=%+v err=%v", price, err)
	}
	charge, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: "CHARGE_CLINICAL_" + suffix, ResourceType: "CHARGE",
		BusinessNo: "CHG_" + suffix, EncounterNo: encounterNo, Priority: "NORMAL",
		SourceType: "ORDER", SourceId: order.RecordId, EffectiveAtMs: now,
		AmountCents: 2000, DataJson: `{"item_code":"BED_STD"}`,
	}, "ACTIVE", "",
		doctorID, "CLINICAL_CHARGE_"+suffix)
	if err != nil || charge.Status != "ACTIVE" {
		t.Fatalf("charge=%+v err=%v", charge, err)
	}
	settlement, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: "SETTLEMENT_CLINICAL_" + suffix, ResourceType: "SETTLEMENT",
		BusinessNo: "SET_" + suffix, EncounterNo: encounterNo, Priority: "NORMAL",
		SourceType: "SELF_PAY", SourceId: charge.RecordId, EffectiveAtMs: now,
		AmountCents: 2500, DataJson: `{}`,
	}, "OPEN", "", doctorID, "CLINICAL_SETTLEMENT_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	settlement, err = store.TransitionInpatientRecord(ctx, settlement.RecordId,
		"PRE_SETTLE", "PRE_SETTLED", "预结算", "", "", now, settlement.Version,
		doctorID, "CLINICAL_PRE_SETTLE_"+suffix)
	if err != nil || settlement.Status != "PRE_SETTLED" {
		t.Fatalf("pre-settlement=%+v err=%v", settlement, err)
	}
	_, err = store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: "CHARGE_CLINICAL_2_" + suffix, ResourceType: "CHARGE",
		BusinessNo: "CHG2_" + suffix, EncounterNo: encounterNo, Priority: "NORMAL",
		SourceType: "ORDER", SourceId: "ORDER2_" + suffix, EffectiveAtMs: now,
		AmountCents: 500, DataJson: `{"item_code":"EXTRA"}`,
	}, "ACTIVE", "",
		doctorID, "CLINICAL_CHARGE_2_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	settlement, err = store.GetInpatientRecord(ctx, settlement.RecordId)
	if err != nil || settlement.Status != "OPEN" {
		t.Fatalf("pre-settlement after charge=%+v err=%v", settlement, err)
	}
	calculatedSettlement, err := store.CreateInpatientSettlement(ctx, &mra.InpatientRecordDTO{
		RecordId: "SETTLEMENT_CALC_" + suffix, BusinessNo: "SETCALC_" + suffix,
		EncounterNo: encounterNo,
	}, doctorID, "CLINICAL_SETTLEMENT_CALC_"+suffix)
	if err != nil || calculatedSettlement.AmountCents != 2500 {
		t.Fatalf("calculated settlement=%+v err=%v", calculatedSettlement, err)
	}
	settlement = calculatedSettlement
	settlement, err = store.TransitionInpatientRecord(ctx, settlement.RecordId,
		"PRE_SETTLE", "PRE_SETTLED", "重新预结算", "", "", now, settlement.Version,
		doctorID, "CLINICAL_PRE_SETTLE_2_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	settlement, err = store.TransitionInpatientRecord(ctx, settlement.RecordId,
		"SETTLE", "SETTLED", "完成自费结算", "", "", now, settlement.Version,
		doctorID, "CLINICAL_SETTLE_"+suffix)
	if err != nil || settlement.Status != "SETTLED" {
		t.Fatalf("settlement=%+v err=%v", settlement, err)
	}
	paymentOne, err := store.CreateInpatientFinancialTransaction(ctx, &mra.InpatientRecordDTO{
		RecordId: "PAYMENT_ONE_" + suffix, ResourceType: "PAYMENT",
		BusinessNo: "PAY1_" + suffix, SourceType: "SETTLEMENT",
		SourceId: settlement.RecordId, AmountCents: 2000, DataJson: `{"channel":"SELF_PAY"}`,
	}, doctorID, "", "FIN_PAY_1_"+suffix)
	if err != nil || paymentOne.Status != "PENDING" {
		t.Fatalf("payment one=%+v err=%v", paymentOne, err)
	}
	if _, err := store.CreateInpatientFinancialTransaction(ctx, &mra.InpatientRecordDTO{
		RecordId: "PAYMENT_OVER_" + suffix, ResourceType: "PAYMENT",
		BusinessNo: "PAYOVER_" + suffix, SourceType: "SETTLEMENT",
		SourceId: settlement.RecordId, AmountCents: 600, DataJson: `{"channel":"SELF_PAY"}`,
	}, doctorID, "", "FIN_PAY_OVER_"+suffix); err == nil {
		t.Fatal("overpayment was accepted")
	}
	paymentOne, err = store.CompleteInpatientFinancialTransaction(ctx, paymentOne.RecordId,
		"SUCCEEDED", "支付成功", "EXT-PAY-1", doctorID, "FIN_PAY_1_OK_"+suffix)
	if err != nil || paymentOne.Status != "SUCCEEDED" {
		t.Fatalf("completed payment one=%+v err=%v", paymentOne, err)
	}
	var paymentTwo *mra.InpatientRecordDTO
	var paymentTwoMu sync.Mutex
	var concurrentSuccess, concurrentRejected atomic.Int32
	var paymentWG sync.WaitGroup
	paymentStart := make(chan struct{})
	for i := range 2 {
		paymentWG.Add(1)
		go func() {
			defer paymentWG.Done()
			<-paymentStart
			item, createErr := store.CreateInpatientFinancialTransaction(ctx, &mra.InpatientRecordDTO{
				RecordId:     "PAYMENT_TWO_" + string(rune('A'+i)) + "_" + suffix,
				ResourceType: "PAYMENT", BusinessNo: "PAY2_" + string(rune('A'+i)) + "_" + suffix,
				SourceType: "SETTLEMENT", SourceId: settlement.RecordId, AmountCents: 500,
				DataJson: `{"channel":"SELF_PAY"}`,
			}, doctorID, "", "FIN_PAY_2_"+string(rune('A'+i))+"_"+suffix)
			if createErr == nil {
				concurrentSuccess.Add(1)
				paymentTwoMu.Lock()
				paymentTwo = item
				paymentTwoMu.Unlock()
			} else {
				concurrentRejected.Add(1)
			}
		}()
	}
	close(paymentStart)
	paymentWG.Wait()
	if concurrentSuccess.Load() != 1 || concurrentRejected.Load() != 1 || paymentTwo == nil {
		t.Fatalf("concurrent payment success=%d rejected=%d record=%+v",
			concurrentSuccess.Load(), concurrentRejected.Load(), paymentTwo)
	}
	if _, err := store.CompleteInpatientFinancialTransaction(ctx, paymentTwo.RecordId,
		"SUCCEEDED", "支付成功", "EXT-PAY-2", doctorID, "FIN_PAY_2_OK_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateInpatientFinancialTransaction(ctx, &mra.InpatientRecordDTO{
		RecordId: "REFUND_OVER_" + suffix, ResourceType: "REFUND",
		BusinessNo: "REFOVER_" + suffix, SourceType: "PAYMENT",
		SourceId: paymentOne.RecordId, AmountCents: 3000, DataJson: `{"reason":"超退"}`,
	}, doctorID, checkerID, "FIN_REF_OVER_"+suffix); err == nil {
		t.Fatal("over-refund was accepted")
	}
	refund, err := store.CreateInpatientFinancialTransaction(ctx, &mra.InpatientRecordDTO{
		RecordId: "REFUND_ONE_" + suffix, ResourceType: "REFUND",
		BusinessNo: "REF1_" + suffix, SourceType: "PAYMENT",
		SourceId: paymentOne.RecordId, AmountCents: 1000,
		DataJson: `{"reason":"费用更正"}`,
	}, doctorID, checkerID, "FIN_REF_1_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	refund, err = store.CompleteInpatientFinancialTransaction(ctx, refund.RecordId,
		"SUCCEEDED", "退款完成", "EXT-REF-1", doctorID, "FIN_REF_1_OK_"+suffix)
	if err != nil || refund.Status != "SUCCEEDED" {
		t.Fatalf("refund=%+v err=%v", refund, err)
	}
	for i := 0; i < 2; i++ {
		usage, createErr := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
			RecordId:     "USAGE_" + string(rune('A'+i)) + "_" + suffix,
			ResourceType: "IMPLANT_USAGE", BusinessNo: "IMP_" + string(rune('A'+i)) + "_" + suffix,
			EncounterNo: encounterNo, Priority: "NORMAL", SourceType: "PROCEDURE",
			SourceId: order.RecordId, EffectiveAtMs: now,
			DataJson: `{"product_code":"P001","batch_no":"LOT-RECALL","barcode":"BC-001","serial_no":"SN-001","sterile_batch_no":"ST-001","quantity":1}`,
		}, "RECORDED", "", doctorID, "CONSUMABLE_USAGE_"+string(rune('A'+i))+"_"+suffix)
		if createErr != nil {
			t.Fatal(createErr)
		}
		_ = usage
	}
	usages, err := store.ListConsumableUsage(ctx, patientID, "LOT-RECALL", "", 20, 0)
	if err != nil || len(usages) != 2 {
		t.Fatalf("consumable lookup=%+v err=%v", usages, err)
	}
	affected, followUps, err := store.RecallConsumableBatch(ctx, "LOT-RECALL",
		"厂商召回", "TECH_ADMIN", "CONSUMABLE_RECALL_"+suffix)
	if err != nil || affected != 2 || len(followUps) != 2 {
		t.Fatalf("recall affected=%d followups=%v err=%v", affected, followUps, err)
	}
	usages, err = store.ListConsumableUsage(ctx, patientID, "LOT-RECALL", "", 20, 0)
	if err != nil || len(usages) != 2 || usages[0].Status != "RECALLED" {
		t.Fatalf("recalled usages=%+v err=%v", usages, err)
	}
	incident, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: "INCIDENT_CLINICAL_" + suffix, ResourceType: "ADVERSE_EVENT",
		BusinessNo: "AE_" + suffix, EncounterNo: encounterNo, Priority: "URGENT",
		EffectiveAtMs: now,
		DataJson:      `{"category":"FALL","severity":"HIGH","description":"跌倒未受伤","immediate_action":"床边评估"}`,
	}, "OPEN", "", doctorID, "CLINICAL_INCIDENT_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	incident, followUps, err = store.InvestigateInpatientSafetyIncident(ctx,
		incident.RecordId,
		`{"category":"FALL","severity":"HIGH","investigation":"夜间巡视不足","root_cause":"排班不足","corrective_actions":["增加夜巡","床栏检查"]}`,
		[]string{"增加夜巡", "床栏检查"}, now+86_400_000, doctorID, checkerID,
		"CLINICAL_INCIDENT_INVESTIGATE_"+suffix)
	if err != nil || incident.Status != "RESOLVED" ||
		!strings.Contains(incident.DataJson, `"root_cause"`) ||
		!strings.Contains(incident.DataJson, `排班不足`) ||
		len(followUps) != 2 {
		t.Fatalf("investigation=%+v followups=%v err=%v", incident, followUps, err)
	}
	incident, err = store.TransitionInpatientRecord(ctx, incident.RecordId,
		"CLOSE", "CLOSED", "整改任务已提交", `{"disposition":"已提交整改并要求复盘"}`,
		checkerID, now+10, incident.Version, doctorID, "CLINICAL_INCIDENT_CLOSE_"+suffix)
	if err != nil || incident.Status != "CLOSED" ||
		!strings.Contains(incident.DataJson, "夜间巡视不足") ||
		!strings.Contains(incident.DataJson, "已提交整改并要求复盘") {
		t.Fatalf("closed incident=%+v err=%v", incident, err)
	}
	consultation, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: "CONSULT_CLINICAL_" + suffix, ResourceType: "CLINICAL_REQUEST",
		BusinessNo: "CONS_" + suffix, EncounterNo: encounterNo, Priority: "URGENT",
		EffectiveAtMs: now,
		DataJson: `{"request_kind":"CONSULT","assigned_doctor_id":"` + checkerID +
			`","expected_due_at_ms":` + strconv.FormatInt(now-1000, 10) + `}`,
	}, "REQUESTED", "", doctorID, "CLINICAL_CONSULT_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.EscalateOverdueConsultationsOnce(ctx); err != nil {
		t.Fatal(err)
	}
	consultation, err = store.GetInpatientRecord(ctx, consultation.RecordId)
	if err != nil || !strings.Contains(consultation.DataJson, "escalated_at_ms") {
		t.Fatalf("escalated consultation=%+v err=%v", consultation, err)
	}
	if _, err := store.TransitionInpatientRecord(ctx, consultation.RecordId, "CANCEL",
		"CANCELLED", "测试结束", "", "", now+2, consultation.Version, doctorID,
		"CLINICAL_CONSULT_CANCEL_"+suffix); err != nil {
		t.Fatal(err)
	}
	transfusion, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: "TRANSFUSION_CLINICAL_" + suffix, ResourceType: "CLINICAL_REQUEST",
		BusinessNo: "TRANS_" + suffix, EncounterNo: encounterNo, Priority: "URGENT",
		EffectiveAtMs: now,
		DataJson:      `{"request_kind":"TRANSFUSION","blood_bag_no":"BAG-1","product_type":"RBC","quantity":1}`,
	}, "TRANSFUSING", "", doctorID, "CLINICAL_TRANSFUSION_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	transfusion, err = store.TransitionInpatientRecord(ctx, transfusion.RecordId,
		"REACTION", "REACTION_REPORTED", "已停止输注并通知医生",
		`{"reaction_description":"寒战发热","reaction_action":"停止输注并评估"}`, checkerID,
		now+3, transfusion.Version, doctorID, "CLINICAL_TRANSFUSION_REACTION_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	reactionData := map[string]any{}
	_ = json.Unmarshal([]byte(transfusion.DataJson), &reactionData)
	reactionID := stringValue(reactionData["reaction_event_record_id"])
	if reactionID == "" {
		t.Fatalf("transfusion reaction did not create safety incident: %s", transfusion.DataJson)
	}
	reaction, err := store.GetInpatientRecord(ctx, reactionID)
	if err != nil || reaction.ResourceType != "ADVERSE_EVENT" {
		t.Fatalf("transfusion reaction incident=%+v err=%v", reaction, err)
	}
	for _, transition := range []struct {
		action string
		status string
		data   string
	}{
		{"RESOLVE", "RESOLVED", `{"disposition":"已处置"}`},
		{"CLOSE", "CLOSED", `{"disposition":"输血反应闭环"}`},
	} {
		reaction, err = store.TransitionInpatientRecord(ctx, reaction.RecordId,
			transition.action, transition.status, "输血反应处置", transition.data,
			checkerID, now+4, reaction.Version, doctorID,
			"CLINICAL_REACTION_"+transition.action+"_"+suffix)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.TransitionInpatientRecord(ctx, transfusion.RecordId, "COMPLETE",
		"COMPLETED", "输血反应处理完成", "", checkerID, now+5,
		transfusion.Version, doctorID, "CLINICAL_TRANSFUSION_COMPLETE_"+suffix); err != nil {
		t.Fatal(err)
	}
	device, reviewTaskID, err := store.PlaceInpatientCareDevice(ctx,
		&mra.InpatientCareDeviceDTO{
			DeviceId: "DEVICE_CLINICAL_" + suffix, EncounterNo: encounterNo,
			PatientId: patientID, WardId: wardID, DeviceType: "CVC",
			DeviceIdentifier: "CVC-001", Status: "ACTIVE", PlacedAtMs: now,
			PlacedBy: doctorID, ReviewDueAtMs: now + 86_400_000,
			DataJson: `{"site":"右颈内","insertion_length_cm":15}`, Version: 1,
		}, "DEVICE_TASK_1_"+suffix, doctorID, "DEVICE_PLACE_"+suffix)
	if err != nil || reviewTaskID == "" {
		t.Fatalf("placed device=%+v task=%q err=%v", device, reviewTaskID, err)
	}
	device, reviewTaskID, err = store.ReviewInpatientCareDevice(ctx, device.DeviceId,
		device.Version, now+2*86_400_000, `{"site_clean":true}`, "每日复核",
		doctorID, "DEVICE_REVIEW_"+suffix, "DEVICE_TASK_2_"+suffix)
	if err != nil || reviewTaskID == "" || device.Version != 2 {
		t.Fatalf("reviewed device=%+v task=%q err=%v", device, reviewTaskID, err)
	}
	device, err = store.RemoveInpatientCareDevice(ctx, device.DeviceId, device.Version,
		"治疗结束拔管", `{"tip_culture_sent":true}`, doctorID, "DEVICE_REMOVE_"+suffix)
	if err != nil || device.Status != "REMOVED" || device.RemovalReason != "治疗结束拔管" {
		t.Fatalf("removed device=%+v err=%v", device, err)
	}
	devices, err := store.ListInpatientCareDevices(ctx, encounterNo, "REMOVED", "CVC", 10, 0)
	if err != nil || len(devices) != 1 {
		t.Fatalf("device history=%+v err=%v", devices, err)
	}
	rescue, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: "RESCUE_CLINICAL_" + suffix, ResourceType: "RESCUE",
		BusinessNo: "RESCUE_" + suffix, EncounterNo: encounterNo, Priority: "RESCUE",
		EffectiveAtMs: now,
		DataJson:      `{"reason":"突发呼吸骤停","team_ids":["DOC_A","NURSE_A"],"started_at_ms":1798120000000,"initial":{},"entries":[]}`,
	}, "IN_PROGRESS", "", doctorID, "CLINICAL_RESCUE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	rescue, err = store.AppendInpatientRescue(ctx, rescue.RecordId, now-1000,
		[]string{doctorID, checkerID}, `{"action":"气管插管","result":"成功"}`,
		rescue.Version, doctorID, "CLINICAL_RESCUE_ENTRY_1_"+suffix)
	if err != nil || !strings.Contains(rescue.DataJson, "recorded_at_ms") ||
		!strings.Contains(rescue.DataJson, "occurred_at_ms") {
		t.Fatalf("rescue entry=%+v err=%v", rescue, err)
	}
	rescue, err = store.AppendInpatientRescue(ctx, rescue.RecordId, now-500,
		[]string{doctorID}, `{"action":"恢复自主循环"}`, rescue.Version,
		doctorID, "CLINICAL_RESCUE_ENTRY_2_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	rescue, err = store.TransitionInpatientRecord(ctx, rescue.RecordId, "COMPLETE",
		"COMPLETED", "抢救结束", `{"outcome":"ROSC","summary":"抢救成功","reviewer_ids":["DOC_A","DOC_B"]}`,
		checkerID, now, rescue.Version, doctorID, "CLINICAL_RESCUE_COMPLETE_"+suffix)
	if err != nil || rescue.Status != "COMPLETED" ||
		!strings.Contains(rescue.DataJson, "气管插管") ||
		!strings.Contains(rescue.DataJson, "恢复自主循环") {
		t.Fatalf("completed rescue=%+v err=%v", rescue, err)
	}

	signedAt := now + 1000
	_, err = db.ExecContext(ctx, `INSERT INTO inpatient_documents
 (document_id,encounter_no,case_no,patient_id,doc_type,title,template_id,template_version,
 current_version,status,created_by,request_id,created_at_ms,updated_at_ms,sequence_no,occurred_at_ms)
 VALUES(?,?,?,?,?,'出院小结','TPL_DISCHARGE',1,1,'SIGNED',?,?,?,?,1,?)`,
		"DOC_OUT_"+suffix, encounterNo, caseNo, patientID, "DISCHARGE_SUMMARY",
		doctorID, "CLINICAL_DOC_"+suffix, signedAt, signedAt, signedAt)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO case_homepages
 (encounter_no,version,status,fields_json,field_states_json,field_updated_at_json,
 diagnoses_json,primary_diagnosis,confirmed_by,confirmed_at_ms,generated_at_ms,updated_at_ms,request_id)
 VALUES(?,1,'CONFIRMED',JSON_OBJECT(),JSON_OBJECT(),JSON_OBJECT(),JSON_ARRAY(),'冠心病',?,?,?,?,?)`,
		encounterNo, doctorID, signedAt, signedAt, signedAt, "CLINICAL_HOME_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	discharge, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: "DISCHARGE_CLINICAL_" + suffix, ResourceType: "DISCHARGE_APPLICATION",
		BusinessNo: "DIS_" + suffix, EncounterNo: encounterNo, Priority: "NORMAL",
		EffectiveAtMs: signedAt, DataJson: `{}`,
	}, "REQUESTED", "", doctorID, "CLINICAL_DISCHARGE_REQ_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	discharge, err = store.TransitionInpatientRecord(ctx, discharge.RecordId,
		"CONFIRM", "CONFIRMED", "确认出院", "", checkerID, signedAt, discharge.Version,
		doctorID, "CLINICAL_DISCHARGE_CONFIRM_"+suffix)
	if err != nil || discharge.Status != "CONFIRMED" {
		t.Fatalf("discharge=%+v err=%v", discharge, err)
	}
	encounter, err = store.GetEncounter(ctx, encounter.EncounterNo)
	if err != nil || encounter.Status != "DISCHARGED" {
		t.Fatalf("encounter after discharge=%+v err=%v", encounter, err)
	}
	completedTask, err := store.CompleteNursingTask(ctx, tasks[0].TaskId, "COMPLETED",
		`{"handled":true}`, false, false, "", tasks[0].Version,
		"处理异常观察", doctorID, "CLINICAL_TASK_COMPLETE_"+suffix)
	if err != nil || completedTask.Status != "COMPLETED" {
		t.Fatalf("completed nursing task=%+v err=%v", completedTask, err)
	}
	workloadRows, sourceCount, err := store.QueryInpatientWorkload(ctx,
		now-1, now+86_400_000, wardID, "", "ALL", 0, 0)
	if err != nil || sourceCount == 0 || len(workloadRows) == 0 {
		t.Fatalf("workload rows=%+v sources=%d err=%v", workloadRows, sourceCount, err)
	}
	foundTaskMetric := false
	for _, row := range workloadRows {
		if strings.HasPrefix(row.Metric, "TASK:") {
			foundTaskMetric = true
			break
		}
	}
	if !foundTaskMetric {
		t.Fatalf("workload did not derive completed task metric: %+v", workloadRows)
	}
	notifications, err := store.ListInpatientNotifications(ctx, doctorID, wardID,
		"OPEN", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	foundCritical := false
	for _, notification := range notifications {
		if notification.Severity == "CRITICAL" &&
			notification.SourceType == "CRITICAL_VALUE" {
			foundCritical = true
			acknowledged, ackErr := store.AcknowledgeInpatientNotification(ctx,
				notification.NotificationId, notification.Version, "已接收",
				doctorID, "NOTIFICATION_ACK_"+suffix)
			if ackErr != nil || acknowledged.Status != "ACKNOWLEDGED" {
				t.Fatalf("ack notification=%+v err=%v", acknowledged, ackErr)
			}
			break
		}
	}
	if !foundCritical {
		t.Fatalf("critical result notification missing: %+v", notifications)
	}
	rowsJSON, err := json.Marshal(workloadRows)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(append([]byte("INPATIENT_WORKLOAD_V1:"), rowsJSON...))
	snapshot, err := store.CreateInpatientWorkloadSnapshot(ctx,
		&mra.InpatientWorkloadSnapshotDTO{
			SnapshotId: "WLS_" + suffix, FromMs: now - 1, ToMs: now + 86_400_000,
			Dataset: "REAL", WardId: wardID, RuleVersion: "INPATIENT_WORKLOAD_V1",
			RowsJson: string(rowsJSON), SourceEventCount: sourceCount,
			SnapshotHash: hex.EncodeToString(hash[:]),
		}, rowsJSON, sourceCount, doctorID, "WORKLOAD_SNAPSHOT_"+suffix)
	if err != nil || snapshot.SourceEventCount == 0 {
		t.Fatalf("workload snapshot=%+v err=%v", snapshot, err)
	}
	snapshots, err := store.ListInpatientWorkloadSnapshots(ctx, now-1,
		now+86_400_000, wardID, "REAL", 10, 0)
	if err != nil || len(snapshots) != 1 {
		t.Fatalf("snapshots=%+v err=%v", snapshots, err)
	}
	terminalBedID := "BED_TERMINAL_" + suffix
	if _, err := store.CreateBed(ctx, &mra.BedDTO{
		BedId: terminalBedID, WardId: wardID, RoomNo: "10", BedNo: "01",
		Status: "AVAILABLE", AllowedGender: "ANY", Version: 1, UpdatedAtMs: now,
	}, doctorID, "TERMINAL_BED_"+suffix); err != nil {
		t.Fatal(err)
	}
	terminalEncounterNo := "ENC_TERMINAL_" + suffix
	_, err = store.AdmitPatient(ctx, &mra.EncounterDTO{
		EncounterNo: terminalEncounterNo, CaseNo: caseNo, WardId: wardID,
		BedId: terminalBedID, AttendingDoctorId: doctorID, NursingLevel: "LEVEL_2",
		ConditionLevel: "STABLE", ChiefComplaint: "转院前观察", AdmissionDiagnosis: "待转院",
		Status: "IN_HOSPITAL", AdmittedAtMs: now, RecordedAtMs: now,
		Version: 1, UpdatedAtMs: now,
	}, doctorID, "转院前入院", "TERMINAL_ADMIT_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	activeOrder, err := store.CreateInpatientRecord(ctx, &mra.InpatientRecordDTO{
		RecordId: "TERMINAL_ORDER_" + suffix, ResourceType: "ORDER",
		BusinessNo: "TERM_ORDER_" + suffix, EncounterNo: terminalEncounterNo,
		Priority: "NORMAL", EffectiveAtMs: now, DataJson: `{"content":"待执行"}`,
	}, "SUBMITTED", "", doctorID, "TERMINAL_ORDER_CREATE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	terminalEncounter, terminalRecord, err := store.TerminateInpatientStay(ctx,
		&mra.InpatientRecordDTO{
			RecordId: "TERMINAL_RECORD_" + suffix, ResourceType: "TRANSFER",
			BusinessNo: "TERMINAL_" + suffix, EncounterNo: terminalEncounterNo,
			PatientId: patientID, WardId: wardID, Priority: "URGENT",
			EffectiveAtMs: now + 100,
			DataJson:      `{"termination_type":"TRANSFER","reason":"转院治疗","summary":"病情及风险交接","receiver_confirmation":"RECEIVER-OK"}`,
		}, "TRANSFERRED", now+100, doctorID, "", "TERMINAL_TRANSFER_"+suffix)
	if err != nil || terminalEncounter.Status != "TRANSFERRED" ||
		terminalRecord.Status != "COMPLETED" {
		t.Fatalf("terminal stay encounter=%+v record=%+v err=%v",
			terminalEncounter, terminalRecord, err)
	}
	activeOrder, err = store.GetInpatientRecord(ctx, activeOrder.RecordId)
	if err != nil || activeOrder.Status != "STOPPED" {
		t.Fatalf("active order after termination=%+v err=%v", activeOrder, err)
	}
	terminalBed, err := store.GetBed(ctx, terminalBedID)
	if err != nil || terminalBed.Status != "CLEANING" {
		t.Fatalf("terminal bed=%+v err=%v", terminalBed, err)
	}
	correctionBedID := "BED_CORRECTION_" + suffix
	if _, err := store.CreateBed(ctx, &mra.BedDTO{
		BedId: correctionBedID, WardId: wardID, RoomNo: "11", BedNo: "01",
		Status: "AVAILABLE", AllowedGender: "ANY", Version: 1, UpdatedAtMs: now,
	}, doctorID, "CORRECTION_BED_"+suffix); err != nil {
		t.Fatal(err)
	}
	correctionEncounterNo := "ENC_CORRECTION_" + suffix
	if _, err := store.AdmitPatient(ctx, &mra.EncounterDTO{
		EncounterNo: correctionEncounterNo, CaseNo: caseNo, WardId: wardID,
		BedId: correctionBedID, AttendingDoctorId: doctorID, NursingLevel: "LEVEL_2",
		ConditionLevel: "STABLE", ChiefComplaint: "误登记", AdmissionDiagnosis: "待更正",
		Status: "IN_HOSPITAL", AdmittedAtMs: now, RecordedAtMs: now,
		Version: 1, UpdatedAtMs: now,
	}, doctorID, "误入院登记", "CORRECTION_ADMIT_"+suffix); err != nil {
		t.Fatal(err)
	}
	correction, correctedEncounter, err := store.CreateInpatientCorrection(ctx,
		&mra.InpatientRecordDTO{
			RecordId: "CORRECTION_RECORD_" + suffix, ResourceType: "CORRECTION",
			BusinessNo: "CORR_" + suffix, EncounterNo: correctionEncounterNo,
			PatientId: patientID, WardId: wardID, Priority: "URGENT",
			EffectiveAtMs: now + 200,
			DataJson:      `{"finance_handled":true,"before":{"status":"IN_HOSPITAL"},"after":{"status":"CANCELLED_ADMISSION"}}`,
		}, "WRONG_ADMISSION", checkerID, "TECH_ADMIN",
		"CORRECTION_CREATE_"+suffix)
	if err != nil || correctedEncounter.Status != "CANCELLED_ADMISSION" ||
		correction.Status != "COMPLETED" {
		t.Fatalf("correction=%+v encounter=%+v err=%v",
			correction, correctedEncounter, err)
	}
	correctionBed, err := store.GetBed(ctx, correctionBedID)
	if err != nil || correctionBed.Status != "CLEANING" {
		t.Fatalf("correction bed=%+v err=%v", correctionBed, err)
	}
}
