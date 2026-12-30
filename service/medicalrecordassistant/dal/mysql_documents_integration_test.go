//go:build integration

package dal

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/engine"
)

func TestMySQLDocumentsSigningAndGenerationTask(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires MYSQL_DSN")
	}
	ctx := t.Context()
	db, err := dbx.Open(ctx, config.MySQLDSN("medicalrecordassistant"), dbx.PoolConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := New(db)
	suffix := idgen.NewEventID()
	patientID := "P_DOC_" + suffix
	now := time.Now().UnixMilli()

	t.Cleanup(func() {
		cleanup := context.Background()
		_, _ = db.ExecContext(cleanup, "DELETE FROM work_dead_letters WHERE payload_json->>'$.encounter_no' IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM quality_ai_tasks WHERE encounter_no IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM quality_defects WHERE encounter_no IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM quality_runs WHERE encounter_no IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM document_generation_tasks WHERE encounter_no IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM document_versions WHERE document_id IN (SELECT document_id FROM inpatient_documents WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_documents WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM bed_occupancy_history WHERE encounter_no IN (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_encounters WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM beds WHERE bed_id=?", "BED_DOC_"+suffix)
		_, _ = db.ExecContext(cleanup, "DELETE FROM wards WHERE ward_id=?", "WARD_DOC_"+suffix)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_cases WHERE patient_id=?", patientID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM encounter_events WHERE encounter_no=?", "ENC_DOC_"+suffix)
		_, _ = db.ExecContext(cleanup, "DELETE FROM audit_events WHERE request_id LIKE ?", "%"+suffix+"%")
	})

	_, err = store.CreateCase(ctx, &mra.InpatientCaseDTO{
		CaseNo: "CASE_DOC_" + suffix, PatientId: patientID,
		Profile: &mra.CaseProfile{
			PatientId: patientID, DisplayName: "文书测试患者", Gender: "MALE", Age: 60,
			Allergies: []string{"青霉素"}, ChronicDiseases: []string{"高血压"},
		},
		FieldStates: map[string]string{
			"display_name": "AVAILABLE", "gender": "AVAILABLE", "age": "AVAILABLE",
			"allergies": "AVAILABLE", "chronic_diseases": "AVAILABLE",
			"identity_no": "NOT_PROVIDED", "contact": "NOT_PROVIDED",
			"past_history": "NOT_PROVIDED", "personal_history": "NOT_PROVIDED",
			"family_history": "NOT_PROVIDED", "immunizations": "NOT_PROVIDED",
			"history_summary": "NOT_PROVIDED",
		},
		Version: 1, CreatedAtMs: now, UpdatedAtMs: now,
	}, "DOC_1", "建档", "REQ_CASE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.CreateWard(ctx, &mra.WardDTO{
		WardId: "WARD_DOC_" + suffix, Name: "文书病区-" + suffix,
		Department: "心内科", Enabled: true, CreatedAtMs: now,
	}, "DOC_1", "REQ_WARD_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.CreateBed(ctx, &mra.BedDTO{
		BedId: "BED_DOC_" + suffix, WardId: "WARD_DOC_" + suffix,
		RoomNo: "D1", BedNo: "01", Status: "AVAILABLE", AllowedGender: "ANY",
		Version: 1, UpdatedAtMs: now,
	}, "DOC_1", "REQ_BED_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.admitPatientForFixture(ctx, &mra.EncounterDTO{
		EncounterNo: "ENC_DOC_" + suffix, CaseNo: "CASE_DOC_" + suffix,
		WardId: "WARD_DOC_" + suffix, BedId: "BED_DOC_" + suffix,
		AttendingDoctorId: "DOC_1", NursingLevel: "LEVEL_2", ConditionLevel: "STABLE",
		ChiefComplaint: "胸闷两天", AdmissionDiagnosis: "胸闷待查", Status: "IN_HOSPITAL",
		AdmittedAtMs: now, RecordedAtMs: now, Version: 1, UpdatedAtMs: now,
	}, "DOC_1", "入院", "REQ_ADMIT_"+suffix)
	if err != nil {
		t.Fatal(err)
	}

	deadlines, err := store.ListDocumentDeadlines(ctx, "ENC_DOC_"+suffix, "", 20, 0)
	if err != nil || len(deadlines) < 2 {
		t.Fatalf("deadlines = %v, %v", deadlines, err)
	}
	templates, err := store.ListDocumentTemplates(ctx, "ADMISSION_RECORD", 20, 0)
	if err != nil || len(templates) == 0 {
		t.Fatalf("templates = %v, %v", templates, err)
	}
	document, err := store.CreateDocument(
		ctx, "ENC_DOC_"+suffix, "ADMISSION_RECORD", "入院记录", "DOC_1", "创建草稿", "REQ_DOC_"+suffix, 0,
	)
	if err != nil || document.CurrentVersion != 1 || document.Status != "DRAFT" {
		t.Fatalf("document = %+v, %v", document, err)
	}
	templateForDocument, err := store.TemplateForDocument(ctx, document.DocumentId)
	if err != nil || templateForDocument.TemplateId != document.TemplateId ||
		len(templateForDocument.Sections) != 8 {
		t.Fatalf("template for document = %+v, %v", templateForDocument, err)
	}
	sections := map[string]string{
		"chief_complaint": "胸闷两天", "present_illness": "患者自述胸闷两天",
		"past_history": "资料不足", "personal_history": "资料不足",
		"family_history": "资料不足", "physical_exam": "生命体征未提供",
		"preliminary_diagnosis": "胸闷待查", "plan": "完善心电图",
	}
	updated, err := store.UpdateDocumentVersion(
		ctx, document.DocumentId, 1, sections, "医生整理文本",
		"补全草稿", "DOC_1", "REQ_DOC_UPDATE_"+suffix,
	)
	if err != nil || updated.CurrentVersion != 2 || updated.Current.SourceType != "MANUAL" {
		t.Fatalf("updated document = %+v, %v", updated, err)
	}
	if _, err := store.CreateQualityRun(
		ctx, "QRUN_DOC_"+suffix, "ENC_DOC_"+suffix, updated.DocumentId,
		"DOC_1", "REQ_DOC_QC_"+suffix,
	); err != nil {
		t.Fatalf("create document quality run: %v", err)
	}
	submitted, err := store.SubmitDocument(
		ctx, updated.DocumentId, 2, "提交签署", "DOC_1", "REQ_DOC_SUBMIT_"+suffix,
	)
	if err != nil || submitted.Status != "SUBMITTED" {
		t.Fatalf("submitted document = %+v, %v", submitted, err)
	}
	signed, err := store.SignDocument(
		ctx, submitted.DocumentId, 2, "本人已审核", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		"DOC_1", "REQ_DOC_SIGN_"+suffix, now+1000,
	)
	if err != nil || signed.Status != "SIGNED" || signed.Current.Signature == nil ||
		signed.Current.Signature.VersionId != signed.Current.VersionId {
		t.Fatalf("signed document = %+v, %v", signed, err)
	}
	revised, err := store.ReviseDocument(
		ctx, signed.DocumentId, 2, "补充病程", "DOC_1", "REQ_DOC_REVISE_"+suffix,
	)
	if err != nil || revised.Status != "DRAFT" || revised.CurrentVersion != 3 ||
		revised.Current.RevisionOfVersion != 2 {
		t.Fatalf("revised document = %+v, %v", revised, err)
	}
	versions, err := store.ListDocumentVersions(ctx, revised.DocumentId, 20, 0)
	if err != nil || len(versions) != 3 || !versions[1].Signed || versions[2].Signed {
		t.Fatalf("versions = %v, %v", versions, err)
	}

	deadlines, err = store.ListDocumentDeadlines(ctx, "ENC_DOC_"+suffix, "COMPLETED", 20, 0)
	if err != nil || len(deadlines) != 1 || deadlines[0].DocType != "ADMISSION_RECORD" {
		t.Fatalf("completed deadlines = %v, %v", deadlines, err)
	}

	generation, err := store.CreateGenerationTask(ctx, &mra.DocumentGenerationTaskDTO{
		TaskId: "GEN_DOC_" + suffix, EncounterNo: "ENC_DOC_" + suffix,
		DocType: "FIRST_PROGRESS_NOTE", Status: "PENDING",
		PromptVersion: engine.PromptVersionFirstProgress,
		RequestedBy:   "DOC_1", CreatedAtMs: now,
	}, "患者胸闷两天，完善心电图并观察。", "REQ_GEN_"+suffix, false)
	if err != nil || generation.TaskId == "" || generation.TemplateId == "" {
		t.Fatalf("generation task = %+v, %v", generation, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE document_generation_tasks SET
 status='PROCESSING',attempts=1,lease_expires_at_ms=? WHERE task_id=?`,
		now-1, generation.TaskId); err != nil {
		t.Fatal(err)
	}
	claimed, input, err := store.ClaimGenerationTask(ctx)
	if err != nil || claimed == nil || claimed.TaskId != generation.TaskId ||
		input == nil || input.DocType != "FIRST_PROGRESS_NOTE" || input.Attempt != 2 {
		t.Fatalf("claimed = %+v input=%+v err=%v", claimed, input, err)
	}
	completedTask, err := store.CompleteGenerationTask(ctx, claimed.TaskId, input.Attempt, engine.DraftResult{
		PromptVersion: engine.PromptVersionFirstProgress,
		Provider:      "test-provider",
		Model:         "test-model",
		Draft: engine.GeneratedDraft{
			Sections: map[string]string{
				"condition_summary": "胸闷两天[EV:ENC_CHIEF_COMPLAINT]。",
				"assessment":        "胸闷待查[EV:ENC_ADMISSION_DIAGNOSIS]。",
				"plan":              "完善心电图并观察[EV:NOTE_1]。",
			},
			Narrative: "首次病程草稿",
			Citations: []*mra.DocumentCitationDTO{
				{EvidenceId: "ENC_CHIEF_COMPLAINT", Field: "condition_summary", Quote: "胸闷两天"},
			},
		},
	})
	if err != nil || completedTask.Status != "READY" || completedTask.ResultDocumentId == "" ||
		completedTask.ResultVersionId == "" {
		t.Fatalf("completed generation = %+v, %v", completedTask, err)
	}
	generated, err := store.GetDocument(ctx, completedTask.ResultDocumentId)
	if err != nil || generated.Status != "GENERATED" || generated.Current.SourceType != "AI" ||
		generated.Current.GenerationTaskId != claimed.TaskId {
		t.Fatalf("generated document = %+v, %v", generated, err)
	}
	qualityRun, err := store.CreateQualityRun(
		ctx, "QRUN_GENERATED_"+suffix, "ENC_DOC_"+suffix, generated.DocumentId,
		"DOC_1", "REQ_QC_GENERATED_"+suffix,
	)
	if err != nil || qualityRun.DeterministicStatus != "PASS" || qualityRun.AiStatus != "PENDING" {
		t.Fatalf("generated document quality run = %+v, %v", qualityRun, err)
	}
	if _, err := store.SubmitDocument(
		ctx, generated.DocumentId, int64(generated.CurrentVersion), "过早提交",
		"DOC_1", "REQ_SUBMIT_GENERATED_EARLY_"+suffix,
	); err == nil {
		t.Fatal("AI-generated document submitted before AI quality control completed")
	}
	if _, err := db.ExecContext(ctx, `UPDATE quality_ai_tasks SET status='PROCESSING',attempts=1
 WHERE task_id=?`, qualityRun.AiTaskId); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CompleteQualityAITask(
		ctx, qualityRun.AiTaskId, 1, engine.QualityAIResult{
			Provider: "test", Model: "quality-test",
		},
	); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SubmitDocument(
		ctx, generated.DocumentId, int64(generated.CurrentVersion), "AI质控通过",
		"DOC_1", "REQ_SUBMIT_GENERATED_"+suffix,
	); err != nil {
		t.Fatalf("AI-generated document did not submit after QC: %v", err)
	}
	retryTask, err := store.CreateGenerationTask(ctx, &mra.DocumentGenerationTaskDTO{
		TaskId: "GEN_RETRY_" + suffix, EncounterNo: "ENC_DOC_" + suffix,
		DocType: "DAILY_PROGRESS_NOTE", Status: "PENDING",
		PromptVersion: engine.PromptVersionDailyProgress,
		RequestedBy:   "DOC_1", CreatedAtMs: now,
	}, "重试测试", "REQ_GEN_RETRY_"+suffix, false)
	if err != nil {
		t.Fatal(err)
	}
	firstAttempt, firstInput, err := store.ClaimGenerationTask(ctx)
	if err != nil || firstAttempt == nil || firstAttempt.TaskId != retryTask.TaskId ||
		firstInput == nil || firstInput.Attempt != 1 {
		t.Fatalf("first retry claim=%+v input=%+v err=%v", firstAttempt, firstInput, err)
	}
	retried, err := store.FailGenerationTask(
		ctx, firstAttempt.TaskId, firstInput.Attempt, "MODEL_RATE_LIMITED", "limited",
	)
	if err != nil || retried.Status != "PENDING" {
		t.Fatalf("retryable failure=%+v err=%v", retried, err)
	}
	secondAttempt, secondInput, err := store.ClaimGenerationTask(ctx)
	if err != nil || secondAttempt == nil || secondAttempt.TaskId != retryTask.TaskId ||
		secondInput == nil || secondInput.Attempt != 2 {
		t.Fatalf("second retry claim=%+v input=%+v err=%v", secondAttempt, secondInput, err)
	}
	terminated, err := store.FailGenerationTask(
		ctx, secondAttempt.TaskId, secondInput.Attempt, "INVALID_MODEL_OUTPUT", "bad",
	)
	if err != nil || terminated.Status != "FAILED" {
		t.Fatalf("terminal failure=%+v err=%v", terminated, err)
	}
	var deadLetters int
	if err := db.GetContext(ctx, &deadLetters,
		`SELECT COUNT(*) FROM work_dead_letters WHERE task_kind='DOCUMENT_GENERATION' AND task_id=?`,
		retryTask.TaskId); err != nil || deadLetters != 1 {
		t.Fatalf("dead letters=%d err=%v", deadLetters, err)
	}

	newDocumentTask, err := store.CreateGenerationTask(ctx, &mra.DocumentGenerationTaskDTO{
		TaskId: "GEN_NEW_" + suffix, EncounterNo: "ENC_DOC_" + suffix,
		DocType: "FIRST_PROGRESS_NOTE", Status: "PENDING",
		PromptVersion: engine.PromptVersionFirstProgress,
		RequestedBy:   "DOC_1", CreatedAtMs: now,
	}, "另建独立首次病程", "REQ_GEN_NEW_"+suffix, true)
	if err != nil || newDocumentTask.DocumentId != "" {
		t.Fatalf("create_new_document task = %+v, %v", newDocumentTask, err)
	}
	newClaimed, newInput, err := store.ClaimGenerationTask(ctx)
	if err != nil || newClaimed == nil || newClaimed.TaskId != newDocumentTask.TaskId ||
		newInput == nil || newInput.Attempt != 1 {
		t.Fatalf("new document claim=%+v input=%+v err=%v", newClaimed, newInput, err)
	}
	newCompleted, err := store.CompleteGenerationTask(ctx, newClaimed.TaskId, newInput.Attempt, engine.DraftResult{
		PromptVersion: engine.PromptVersionFirstProgress,
		Provider:      "test-provider",
		Model:         "test-model",
		Draft: engine.GeneratedDraft{
			Sections: map[string]string{
				"condition_summary": "胸闷两天[EV:ENC_CHIEF_COMPLAINT]。",
				"assessment":        "胸闷待查[EV:ENC_ADMISSION_DIAGNOSIS]。",
				"plan":              "完善心电图并观察[EV:NOTE_1]。",
			},
			Narrative: "独立首次病程草稿",
		},
	})
	if err != nil || newCompleted.Status != "READY" ||
		newCompleted.ResultDocumentId == "" ||
		newCompleted.ResultDocumentId == generated.DocumentId {
		t.Fatalf("completed create_new_document generation = %+v, %v", newCompleted, err)
	}
	newDocument, err := store.GetDocument(ctx, newCompleted.ResultDocumentId)
	if err != nil || newDocument.SequenceNo != 2 || newDocument.DocType != "FIRST_PROGRESS_NOTE" ||
		newDocument.Status != "GENERATED" {
		t.Fatalf("new document = %+v, %v", newDocument, err)
	}
	originalDocument, err := store.GetDocument(ctx, generated.DocumentId)
	if err != nil || originalDocument.SequenceNo != 1 || originalDocument.Status != "SUBMITTED" {
		t.Fatalf("original document changed = %+v, %v", originalDocument, err)
	}
}

func TestMySQLDischargedManualDischargeSummaryCreation(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires MYSQL_DSN")
	}
	ctx := t.Context()
	db, err := dbx.Open(ctx, config.MySQLDSN("medicalrecordassistant"), dbx.PoolConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := New(db)
	suffix := idgen.NewEventID()
	patientID := "P_DOC_CLOSED_" + suffix
	now := time.Now().UnixMilli()

	t.Cleanup(func() {
		cleanup := context.Background()
		_, _ = db.ExecContext(cleanup, `DELETE FROM document_versions WHERE document_id IN
 (SELECT document_id FROM inpatient_documents WHERE patient_id=?)`, patientID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_documents WHERE patient_id=?`, patientID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM encounter_events WHERE encounter_no IN
 (SELECT encounter_no FROM inpatient_encounters WHERE patient_id=?)`, patientID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM audit_events WHERE request_id LIKE ?`, "%"+suffix+"%")
		_, _ = db.ExecContext(cleanup, `DELETE FROM inpatient_encounters WHERE patient_id=?`, patientID)
	})

	encounterStatuses := map[string]string{
		"DISTINCT":    "DISCHARGED",
		"SAME_REPLAY": "DISCHARGED",
		"OTHER_TYPE":  "DISCHARGED",
		"ARCHIVED":    "ARCHIVED",
	}
	encounters := make(map[string]string, len(encounterStatuses))
	for name, status := range encounterStatuses {
		encounterNo := "ENC_DOC_CLOSED_" + name + "_" + suffix
		encounters[name] = encounterNo
		_, err := db.ExecContext(ctx, `INSERT INTO inpatient_encounters
 (encounter_no,case_no,patient_id,department,ward_id,bed_id,attending_doctor_id,nursing_level,
 condition_level,chief_complaint,admission_diagnosis,status,admitted_at_ms,discharged_at_ms,
 recorded_at_ms,version,demo,request_id,active_bed_slot,active_case_slot,created_at_ms,updated_at_ms)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,NULL,NULL,?,?)`,
			encounterNo, "CASE_DOC_CLOSED_"+name+"_"+suffix, patientID, "心内科",
			"WARD_DOC_CLOSED_"+name+"_"+suffix, "BED_DOC_CLOSED_"+name+"_"+suffix, "DOC_1",
			"LEVEL_2", "STABLE", "胸闷两天", "胸闷待查", status, now-1_000, now, now, 1, false,
			"REQ_CLOSED_ENCOUNTER_"+name+"_"+suffix, now, now)
		if err != nil {
			t.Fatalf("insert %s encounter: %v", name, err)
		}
	}

	type createResult struct {
		document *mra.DocumentDTO
		err      error
	}
	createConcurrently := func(encounterNo string, requestIDs []string) []createResult {
		results := make([]createResult, len(requestIDs))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i, requestID := range requestIDs {
			wg.Add(1)
			go func(i int, requestID string) {
				defer wg.Done()
				<-start
				document, err := store.CreateDocument(
					ctx, encounterNo, "DISCHARGE_SUMMARY", "出院小结", "DOC_1",
					"补录出院小结", requestID, 0,
				)
				results[i] = createResult{document: document, err: err}
			}(i, requestID)
		}
		close(start)
		wg.Wait()
		return results
	}
	countDocuments := func(encounterNo, docType string) int {
		var count int
		if err := db.GetContext(ctx, &count, `SELECT COUNT(*) FROM inpatient_documents
 WHERE encounter_no=? AND doc_type=?`, encounterNo, docType); err != nil {
			t.Fatalf("count documents: %v", err)
		}
		return count
	}

	distinctRequests := make([]string, 8)
	for i := range distinctRequests {
		distinctRequests[i] = "REQ_CLOSED_DISTINCT_" + suffix + "_" + string(rune('A'+i))
	}
	distinctResults := createConcurrently(encounters["DISTINCT"], distinctRequests)
	var createdDocumentID, winningRequestID string
	successes := 0
	for i, result := range distinctResults {
		if result.err == nil {
			successes++
			createdDocumentID = result.document.DocumentId
			winningRequestID = distinctRequests[i]
		}
	}
	if successes != 1 || createdDocumentID == "" {
		t.Fatalf("concurrent creates succeeded %d times, document=%q", successes, createdDocumentID)
	}
	if count := countDocuments(encounters["DISTINCT"], "DISCHARGE_SUMMARY"); count != 1 {
		t.Fatalf("discharge summaries after concurrent creates = %d, want 1", count)
	}
	replayed, err := store.CreateDocument(
		ctx, encounters["DISTINCT"], "DISCHARGE_SUMMARY", "出院小结", "DOC_1",
		"补录出院小结", winningRequestID, 0,
	)
	if err != nil || replayed.DocumentId != createdDocumentID || replayed.Status != "DRAFT" ||
		replayed.Current.SourceType != "MANUAL" {
		t.Fatalf("replayed document=%+v err=%v, want manual draft %q", replayed, err, createdDocumentID)
	}

	sameRequestID := "REQ_CLOSED_SAME_" + suffix
	sameRequests := make([]string, 8)
	for i := range sameRequests {
		sameRequests[i] = sameRequestID
	}
	sameResults := createConcurrently(encounters["SAME_REPLAY"], sameRequests)
	sameDocumentID := ""
	for _, result := range sameResults {
		if result.err != nil || result.document == nil {
			t.Fatalf("same request replay failed: document=%+v err=%v", result.document, result.err)
		}
		if sameDocumentID == "" {
			sameDocumentID = result.document.DocumentId
		} else if result.document.DocumentId != sameDocumentID {
			t.Fatalf("same request created different documents: %q and %q",
				sameDocumentID, result.document.DocumentId)
		}
	}
	if count := countDocuments(encounters["SAME_REPLAY"], "DISCHARGE_SUMMARY"); count != 1 {
		t.Fatalf("discharge summaries after same request replay = %d, want 1", count)
	}

	if _, err := store.CreateDocument(
		ctx, encounters["OTHER_TYPE"], "ADMISSION_RECORD", "入院记录", "DOC_1",
		"补录入院记录", "REQ_CLOSED_OTHER_"+suffix, 0,
	); err == nil {
		t.Fatal("discharged encounter allowed a new admission record")
	}
	if count := countDocuments(encounters["OTHER_TYPE"], "ADMISSION_RECORD"); count != 0 {
		t.Fatalf("admission records on discharged encounter = %d, want 0", count)
	}

	if _, err := store.CreateDocument(
		ctx, encounters["ARCHIVED"], "DISCHARGE_SUMMARY", "出院小结", "DOC_1",
		"补录出院小结", "REQ_CLOSED_ARCHIVED_"+suffix, 0,
	); err == nil {
		t.Fatal("archived encounter allowed a new discharge summary")
	}
	if count := countDocuments(encounters["ARCHIVED"], "DISCHARGE_SUMMARY"); count != 0 {
		t.Fatalf("discharge summaries on archived encounter = %d, want 0", count)
	}
}
