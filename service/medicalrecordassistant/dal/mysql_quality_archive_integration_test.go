//go:build integration

package dal

import (
	"bytes"
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/canonical"
)

func TestMySQLQualityHomepageArchiveSearchExportAndStatistics(t *testing.T) {
	if os.Getenv("MYSQL_DSN") == "" {
		t.Skip("requires MYSQL_DSN")
	}
	ctx := t.Context()
	db, err := dbx.Open(ctx, config.MySQLDSN("medicalrecordassistant"), dbx.PoolConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store := New(db)
	suffix := idgen.NewEventID()
	patientID := "P_QA_" + suffix
	caseNo := "CASE_QA_" + suffix
	encounterNo := "ENC_QA_" + suffix
	wardID, bedID := "WARD_QA_"+suffix, "BED_QA_"+suffix
	packageID, catalogVersion := "PKG_QA_"+suffix, "QA_ICD_"+suffix
	termPackageID, templatePackageID, rulePackageID :=
		"PKG_TERM_QA_"+suffix, "PKG_TPL_QA_"+suffix, "PKG_RULE_QA_"+suffix
	keyword := "质控归档唯一关键词" + suffix
	now := time.Now().UnixMilli()

	t.Cleanup(func() {
		cleanup := context.Background()
		for _, statement := range []string{
			`DELETE b FROM export_blobs b JOIN export_tasks t ON t.task_id=b.task_id JOIN case_archives a ON a.archive_id=t.archive_id JOIN inpatient_encounters e ON e.encounter_no=a.encounter_no WHERE e.patient_id=?`,
			`DELETE t FROM export_tasks t JOIN case_archives a ON a.archive_id=t.archive_id JOIN inpatient_encounters e ON e.encounter_no=a.encounter_no WHERE e.patient_id=?`,
			`DELETE i FROM archive_search_index i JOIN inpatient_encounters e ON e.encounter_no=i.encounter_no WHERE e.patient_id=?`,
			`DELETE a FROM case_archives a JOIN inpatient_encounters e ON e.encounter_no=a.encounter_no WHERE e.patient_id=?`,
			`DELETE m FROM icd_mappings m JOIN inpatient_encounters e ON e.encounter_no=m.encounter_no WHERE e.patient_id=?`,
			`DELETE h FROM homepage_revisions h JOIN inpatient_encounters e ON e.encounter_no=h.encounter_no WHERE e.patient_id=?`,
			`DELETE h FROM case_homepages h JOIN inpatient_encounters e ON e.encounter_no=h.encounter_no WHERE e.patient_id=?`,
			`DELETE t FROM quality_ai_tasks t JOIN inpatient_encounters e ON e.encounter_no=t.encounter_no WHERE e.patient_id=?`,
			`DELETE d FROM quality_defects d JOIN inpatient_encounters e ON e.encounter_no=d.encounter_no WHERE e.patient_id=?`,
			`DELETE r FROM quality_runs r JOIN inpatient_encounters e ON e.encounter_no=r.encounter_no WHERE e.patient_id=?`,
			`DELETE t FROM document_generation_tasks t JOIN inpatient_encounters e ON e.encounter_no=t.encounter_no WHERE e.patient_id=?`,
			`DELETE d FROM document_deadlines d JOIN inpatient_encounters e ON e.encounter_no=d.encounter_no WHERE e.patient_id=?`,
			`DELETE s FROM document_signatures s JOIN inpatient_documents d ON d.document_id=s.document_id JOIN inpatient_encounters e ON e.encounter_no=d.encounter_no WHERE e.patient_id=?`,
			`DELETE v FROM document_versions v JOIN inpatient_documents d ON d.document_id=v.document_id JOIN inpatient_encounters e ON e.encounter_no=d.encounter_no WHERE e.patient_id=?`,
			`DELETE d FROM inpatient_documents d JOIN inpatient_encounters e ON e.encounter_no=d.encounter_no WHERE e.patient_id=?`,
			`DELETE o FROM bed_occupancy_history o JOIN inpatient_encounters e ON e.encounter_no=o.encounter_no WHERE e.patient_id=?`,
			`DELETE ev FROM encounter_events ev JOIN inpatient_encounters e ON e.encounter_no=ev.encounter_no WHERE e.patient_id=?`,
			`DELETE r FROM case_revisions r JOIN inpatient_cases c ON c.case_no=r.case_no WHERE c.patient_id=?`,
			`DELETE e FROM inpatient_encounters e WHERE e.patient_id=?`,
			`DELETE c FROM inpatient_cases c WHERE c.patient_id=?`,
		} {
			_, _ = db.ExecContext(cleanup, statement, patientID)
		}
		_, _ = db.ExecContext(cleanup, `DELETE FROM beds WHERE ward_id=?`, wardID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM wards WHERE ward_id=?`, wardID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM standard_catalog_items WHERE package_id=?`, packageID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM standard_packages WHERE package_id=?`, packageID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM standard_catalog_items WHERE package_id=?`, termPackageID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM standard_packages WHERE package_id=?`, termPackageID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM document_templates WHERE request_id LIKE ?`, "REQ_TEMPLATE_PACKAGE_"+suffix+":TPL:%")
		_, _ = db.ExecContext(cleanup, `DELETE FROM standard_packages WHERE package_id=?`, templatePackageID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM quality_rules WHERE rule_code=?`, "AUDIT_PACKAGE_RULE_"+suffix)
		_, _ = db.ExecContext(cleanup, `DELETE FROM standard_packages WHERE package_id=?`, rulePackageID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM doctor_ward_assignments WHERE ward_id=?`, wardID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM doctor_patient_grants WHERE patient_id=?`, patientID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM work_dead_letters WHERE payload_json->>'$.encounter_no'=?`, encounterNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM audit_events WHERE resource_id=?`, caseNo)
		_, _ = db.ExecContext(cleanup, `DELETE FROM audit_events WHERE request_id LIKE ?`, "%"+suffix+"%")
	})

	_, err = store.CreateCase(ctx, &mra.InpatientCaseDTO{
		CaseNo: caseNo, PatientId: patientID,
		Profile: &mra.CaseProfile{
			PatientId: patientID, DisplayName: "质控测试患者", Gender: "FEMALE", Age: 52,
			Allergies: []string{"无"}, ChronicDiseases: []string{"高血压"},
		},
		FieldStates: map[string]string{
			"display_name": "AVAILABLE", "gender": "AVAILABLE", "age": "AVAILABLE",
			"allergies": "AVAILABLE", "chronic_diseases": "AVAILABLE",
		},
		Version: 1, CreatedAtMs: now, UpdatedAtMs: now,
	}, "DOC_QA", "建档", "REQ_CASE_"+suffix)
	if err != nil {
		t.Fatal(err)
	}
	accessService := biz.NewService(biz.Dependencies{Cases: store, Access: store})
	if _, err := accessService.GetCase(ctx, &mra.GetCaseReq{
		CaseNo: caseNo, DoctorId: "DOC_OTHER",
	}); err == nil {
		t.Fatal("unauthorized doctor read an inpatient case")
	}
	if _, err := store.CreateWard(ctx, &mra.WardDTO{
		WardId: wardID, Name: "质控病区-" + suffix, Department: "内科",
		Enabled: true, CreatedAtMs: now,
	}, "DOC_QA", "REQ_WARD_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateBed(ctx, &mra.BedDTO{
		BedId: bedID, WardId: wardID, RoomNo: "Q1", BedNo: "01",
		Status: "AVAILABLE", AllowedGender: "ANY", Version: 1, UpdatedAtMs: now,
	}, "DOC_QA", "REQ_BED_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AdmitPatient(ctx, &mra.EncounterDTO{
		EncounterNo: encounterNo, CaseNo: caseNo, WardId: wardID, BedId: bedID,
		AttendingDoctorId: "DOC_QA", NursingLevel: "LEVEL_2", ConditionLevel: "STABLE",
		ChiefComplaint: keyword, AdmissionDiagnosis: "高血压", Status: "IN_HOSPITAL",
		AdmittedAtMs: now, RecordedAtMs: now, Version: 1, UpdatedAtMs: now,
	}, "DOC_QA", "入院", "REQ_ADMIT_"+suffix); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertDoctorWardAssignment(
		ctx, "DOC_OTHER", wardID, "COVERING", true, 0, 0,
		"覆盖病区", "TECH_ADMIN", "REQ_ASSIGN_WARD_"+suffix,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := accessService.GetCase(ctx, &mra.GetCaseReq{
		CaseNo: caseNo, DoctorId: "DOC_OTHER",
	}); err != nil {
		t.Fatalf("doctor assigned to ward could not access case: %v", err)
	}
	var readAuditCount int
	if err := db.GetContext(ctx, &readAuditCount, `SELECT COUNT(*) FROM audit_events
 WHERE action='CASE_READ' AND resource_id=?`, caseNo); err != nil || readAuditCount == 0 {
		t.Fatalf("authorized case read audit count=%d err=%v", readAuditCount, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE doctor_ward_assignments SET active=0
 WHERE doctor_id='DOC_OTHER' AND ward_id=?`, wardID); err != nil {
		t.Fatal(err)
	}

	admission, err := store.CreateDocument(
		ctx, encounterNo, "ADMISSION_RECORD", "入院记录", "DOC_QA",
		"创建草稿", "REQ_ADMISSION_CREATE_"+suffix, 0,
	)
	if err != nil {
		t.Fatal(err)
	}
	blockedRun, err := store.CreateQualityRun(
		ctx, "QRUN_QA_"+suffix, encounterNo, admission.DocumentId,
		"DOC_QA", "REQ_QC_BLOCK_"+suffix,
	)
	if err != nil || blockedRun.DeterministicStatus != "FAIL" ||
		blockedRun.AiStatus != "PENDING" || blockedRun.BlockerCount == 0 {
		t.Fatalf("blocked quality run = %+v, %v", blockedRun, err)
	}
	blockedDefects, err := store.ListQualityDefects(
		ctx, encounterNo, admission.DocumentId, "OPEN", "DOC_QA", 20, 0,
	)
	if err != nil || len(blockedDefects) == 0 {
		t.Fatalf("blocked defects = %+v, %v", blockedDefects, err)
	}
	if _, err := store.GetQualityRun(ctx, blockedRun.RunId, "DOC_OTHER"); err == nil {
		t.Fatal("unauthorized doctor read quality run")
	}
	if leaked, err := store.ListQualityDefects(
		ctx, encounterNo, admission.DocumentId, "OPEN", "DOC_OTHER", 20, 0,
	); err != nil || len(leaked) != 0 {
		t.Fatalf("unauthorized quality defects=%+v err=%v", leaked, err)
	}
	remediatedDefect, err := store.SubmitDefectRemediation(
		ctx, blockedDefects[0].DefectId, "已补全缺失段落", "整改",
		"DOC_QA", "REQ_REMEDIATION_"+suffix,
	)
	if err != nil || remediatedDefect.Status != "REMEDIATION_SUBMITTED" {
		t.Fatalf("remediated defect = %+v, %v", remediatedDefect, err)
	}

	signRequiredDocument := func(docType, tag string, document *mra.DocumentDTO, sections map[string]string) *mra.DocumentDTO {
		t.Helper()
		if document == nil {
			var createErr error
			document, createErr = store.CreateDocument(
				ctx, encounterNo, docType, docType, "DOC_QA", "创建文档",
				"REQ_CREATE_"+tag+"_"+suffix, 0,
			)
			if createErr != nil {
				t.Fatal(createErr)
			}
		}
		updated, updateErr := store.UpdateDocumentVersion(
			ctx, document.DocumentId, int64(document.CurrentVersion), sections, "完成正文",
			"补全", "DOC_QA", "REQ_UPDATE_"+tag+"_"+suffix,
		)
		if updateErr != nil {
			t.Fatal(updateErr)
		}
		if _, directSubmitErr := store.SubmitDocument(
			ctx, document.DocumentId, int64(updated.CurrentVersion), "未质控提交",
			"DOC_QA", "REQ_SUBMIT_NO_QC_"+tag+"_"+suffix,
		); directSubmitErr == nil {
			t.Fatalf("%s submitted without passing quality control", docType)
		}
		if _, qualityErr := store.CreateQualityRun(
			ctx, "QRUN_"+tag+"_"+suffix, encounterNo, document.DocumentId,
			"DOC_QA", "REQ_QC_"+tag+"_"+suffix,
		); qualityErr != nil {
			t.Fatal(qualityErr)
		}
		submitted, submitErr := store.SubmitDocument(
			ctx, document.DocumentId, int64(updated.CurrentVersion), "提交",
			"DOC_QA", "REQ_SUBMIT_"+tag+"_"+suffix,
		)
		if submitErr != nil {
			t.Fatal(submitErr)
		}
		signed, signErr := store.SignDocument(
			ctx, document.DocumentId, int64(submitted.CurrentVersion), "医生已审核",
			canonical.DocumentContentHash(sections, "完成正文"),
			"DOC_QA", "REQ_SIGN_"+tag+"_"+suffix, now+100,
		)
		if signErr != nil {
			t.Fatal(signErr)
		}
		return signed
	}

	admission = signRequiredDocument("ADMISSION_RECORD", "ADMISSION_RECORD", admission, map[string]string{
		"chief_complaint": keyword, "present_illness": "高血压随访",
		"past_history": "资料不足", "personal_history": "资料不足",
		"family_history": "资料不足", "physical_exam": "生命体征平稳",
		"preliminary_diagnosis": "高血压", "plan": "继续观察",
	})
	closedDefect, err := store.GetQualityDefect(ctx, remediatedDefect.DefectId)
	if err != nil || closedDefect.Status != "RESOLVED" ||
		closedDefect.ClosureEvidence == "" {
		t.Fatalf("deterministic defect was not resolved by re-check: %+v, %v", closedDefect, err)
	}
	signRequiredDocument("FIRST_PROGRESS_NOTE", "FIRST_PROGRESS_NOTE", nil, map[string]string{
		"condition_summary": "一般情况稳定", "assessment": "高血压", "plan": "监测血压",
	})
	signRequiredDocument("DISCHARGE_SUMMARY", "DISCHARGE_SUMMARY", nil, map[string]string{
		"admission_condition": "血压控制", "diagnosis": "高血压",
		"treatment": "调整生活方式", "discharge_condition": "稳定", "discharge_plan": "门诊复诊",
	})
	firstDaily := signRequiredDocument("DAILY_PROGRESS_NOTE", "DAILY_PROGRESS_1", nil, map[string]string{
		"condition": "稳定", "assessment": "高血压", "plan": "继续观察",
	})
	secondDaily := signRequiredDocument("DAILY_PROGRESS_NOTE", "DAILY_PROGRESS_2", nil, map[string]string{
		"condition": "稳定", "assessment": "高血压", "plan": "继续观察",
	})
	if firstDaily.SequenceNo != 1 || secondDaily.SequenceNo != 2 {
		t.Fatalf("daily progress sequence = %d, %d", firstDaily.SequenceNo, secondDaily.SequenceNo)
	}
	packageDTO, err := store.ImportStandardPackage(ctx, &mra.StandardPackageDTO{
		PackageId: packageID, PackageKind: "ICD10", Name: "测试 ICD 词表",
		Version: catalogVersion, Source: "integration-test", Demo: true,
	}, `{"items":[{"code":"TEST.1","term":"测试主要诊断","synonyms":["测试诊断同义词"]}]}`,
		"DOC_QA", "REQ_PACKAGE_"+suffix)
	if err != nil || packageDTO.Status != "ACTIVE" || !packageDTO.Demo {
		t.Fatalf("standard package import = %+v, %v", packageDTO, err)
	}
	suggestions, err := store.SuggestIcdMappings(
		ctx, encounterNo, "测试诊断同义词", "PRIMARY", catalogVersion,
		"DOC_QA", "REQ_ICD_SUGGEST_"+suffix,
	)
	if err != nil || len(suggestions) != 1 || suggestions[0].Code != "TEST.1" ||
		suggestions[0].Status != "SUGGESTED" {
		t.Fatalf("ICD suggestions = %+v, %v", suggestions, err)
	}
	confirmedMapping, err := store.ConfirmIcdMapping(
		ctx, suggestions[0].MappingId, "TEST.1", catalogVersion,
		"医生确认", "DOC_QA", "REQ_ICD_CONFIRM_"+suffix,
	)
	if err != nil || confirmedMapping.Status != "CONFIRMED" ||
		confirmedMapping.Source != "DOCTOR" || confirmedMapping.ConfirmedBy != "DOC_QA" {
		t.Fatalf("confirmed ICD mapping = %+v, %v", confirmedMapping, err)
	}

	discharged, err := store.DischargeEncounter(
		ctx, encounterNo, "完成治疗", now+1000, 1, "DOC_QA", "REQ_DISCHARGE_"+suffix,
	)
	if err != nil || discharged.Status != "DISCHARGED" {
		t.Fatalf("discharged = %+v, %v", discharged, err)
	}
	if _, err := store.CreateArchive(
		ctx, "ARC_EARLY_"+suffix, encounterNo, "尝试归档", "DOC_QA",
		"REQ_ARCHIVE_EARLY_"+suffix,
	); err == nil {
		t.Fatal("archive must be rejected before homepage confirmation")
	}
	if absent, err := store.GetHomepage(ctx, encounterNo, "DOC_QA"); err != nil || absent != nil {
		t.Fatalf("homepage before generation = %+v, err=%v, want nil", absent, err)
	}
	if absent, err := store.GetHomepage(ctx, encounterNo, "DOC_OTHER"); err == nil || absent != nil {
		t.Fatalf("unauthorized homepage = %+v, err=%v, want not found", absent, err)
	}
	homepage, err := store.RefreshHomepage(
		ctx, encounterNo, "生成首页", "DOC_QA", "REQ_HOME_REFRESH_"+suffix, "HOMEPAGE_REFRESH",
	)
	if err != nil || homepage.FieldStates["surgery"] != "NOT_CONNECTED" {
		t.Fatalf("homepage = %+v, %v", homepage, err)
	}
	if homepage.FieldUpdatedAtMs["surgery"] <= 0 {
		t.Fatalf("homepage field timestamp missing: %+v", homepage.FieldUpdatedAtMs)
	}
	homepage, err = store.UpdateHomepage(
		ctx,
		&mra.HomepageDTO{
			EncounterNo: encounterNo,
			Fields:      map[string]string{"outcome": "好转"},
			FieldStates: map[string]string{"outcome": "MANUAL"},
		},
		homepage.Version,
		[]string{"outcome"},
		"医生修订转归",
		"DOC_QA",
		"REQ_HOME_UPDATE_"+suffix,
	)
	if err != nil || homepage.Version != 2 || homepage.Fields["outcome"] != "好转" ||
		homepage.FieldStates["surgery"] != "NOT_CONNECTED" {
		t.Fatalf("updated homepage = %+v, %v", homepage, err)
	}
	homepage, err = store.ConfirmHomepage(
		ctx, encounterNo, homepage.Version, "高血压", []string{"高血压"},
		"确认诊断", "DOC_QA", "REQ_HOME_CONFIRM_"+suffix,
	)
	if err != nil || homepage.Status != "CONFIRMED" {
		t.Fatalf("confirmed homepage = %+v, %v", homepage, err)
	}
	if _, err := store.CreateArchive(
		ctx, "ARC_NO_QC_"+suffix, encounterNo, "不应归档", "DOC_QA",
		"REQ_ARCHIVE_NO_QC_"+suffix,
	); err == nil {
		t.Fatal("archive succeeded without encounter completeness quality control")
	}
	if _, err := store.CreateQualityRun(
		ctx, "QRUN_COMPLETENESS_"+suffix, encounterNo, "", "DOC_QA",
		"REQ_QC_COMPLETENESS_"+suffix,
	); err != nil {
		t.Fatalf("create encounter completeness quality run: %v", err)
	}

	var archive *mra.ArchiveDTO
	var archiveErrors [2]error
	var archives [2]*mra.ArchiveDTO
	var wait sync.WaitGroup
	for index := range archives {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			archives[index], archiveErrors[index] = store.CreateArchive(
				ctx,
				"ARC_QA_"+suffix+"_"+string(rune('A'+index)),
				encounterNo,
				"出院归档",
				"DOC_QA",
				"REQ_ARCHIVE_"+suffix+"_"+string(rune('A'+index)),
			)
		}(index)
	}
	wait.Wait()
	if archiveErrors[0] != nil || archiveErrors[1] != nil ||
		archives[0] == nil || archives[1] == nil ||
		archives[0].ArchiveId != archives[1].ArchiveId {
		t.Fatalf("concurrent archive = %+v / %+v, errors=%v / %v",
			archives[0], archives[1], archiveErrors[0], archiveErrors[1])
	}
	archive = archives[0]
	if archive.Status != "READY" || len(archive.SnapshotHash) != 64 {
		t.Fatalf("archive = %+v", archive)
	}
	patientArchives, err := store.ListPatientArchives(ctx, patientID, 20, 0)
	if err != nil || len(patientArchives) != 1 || patientArchives[0].ArchiveId != archive.ArchiveId {
		t.Fatalf("patient archives = %+v, %v", patientArchives, err)
	}
	archivedAdmission, err := store.GetDocument(ctx, admission.DocumentId)
	if err != nil || archivedAdmission.Status != "ARCHIVED" {
		t.Fatalf("archived document status = %+v, %v", archivedAdmission, err)
	}
	var archivedSnapshot string
	if err := db.GetContext(ctx, &archivedSnapshot,
		`SELECT snapshot_json FROM case_archives WHERE archive_id=?`, archive.ArchiveId); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(archivedSnapshot, `"code":"TEST.1"`) ||
		!strings.Contains(archivedSnapshot, `"icd_mappings"`) ||
		!strings.Contains(archivedSnapshot, `"standard_packages"`) {
		t.Fatal("archive snapshot omitted ICD mappings or standard package versions")
	}
	replayed, err := store.CreateArchive(
		ctx, "ARC_REPLAY_"+suffix, encounterNo, "重复归档", "DOC_QA",
		"REQ_ARCHIVE_REPLAY_"+suffix,
	)
	if err != nil || replayed.ArchiveId != archive.ArchiveId {
		t.Fatalf("archive replay = %+v, %v", replayed, err)
	}
	revised, err := store.ReviseDocument(
		ctx, admission.DocumentId, int64(admission.CurrentVersion),
		"归档后更正", "DOC_QA", "REQ_POST_ARCHIVE_REVISE_"+suffix,
	)
	if err != nil || revised.Status != "DRAFT" || revised.CurrentVersion <= admission.CurrentVersion {
		t.Fatalf("post-archive revision = %+v, %v", revised, err)
	}
	unchangedArchive, err := store.GetArchive(ctx, encounterNo, "DOC_QA")
	if err != nil || unchangedArchive.SnapshotHash != archive.SnapshotHash {
		t.Fatalf("archive snapshot changed after revision: before=%s after=%+v err=%v",
			archive.SnapshotHash, unchangedArchive, err)
	}
	results, err := store.SearchArchives(
		ctx, keyword, "", "", "DOC_QA", 0, 0, 20, 0,
	)
	foundOwnArchive := false
	for _, result := range results {
		if result.ArchiveId == archive.ArchiveId {
			foundOwnArchive = true
			break
		}
	}
	if err != nil || !foundOwnArchive {
		t.Fatalf("authorized search = %+v, %v", results, err)
	}
	for _, search := range []struct {
		query string
		want  string
	}{
		{query: "质控测试患者", want: "patient"},
		{query: "内科", want: "department"},
		{query: "质控病区-" + suffix, want: "ward"},
		{query: caseNo, want: "identifier"},
	} {
		identityResults, searchErr := store.SearchArchives(
			ctx, search.query, "", "", "DOC_QA", 0, 0, 20, 0,
		)
		found := false
		for _, result := range identityResults {
			if result.ArchiveId == archive.ArchiveId {
				found = result.MatchLocation == search.want &&
					result.PatientName == "质控测试患者" &&
					result.Department == "内科" &&
					result.WardId == wardID &&
					result.WardName == "质控病区-"+suffix
				break
			}
		}
		if searchErr != nil || !found {
			t.Fatalf("identity search %q = %+v, err=%v", search.query, identityResults, searchErr)
		}
	}
	synonymResults, err := store.SearchArchives(
		ctx, "测试主要诊断", "", "", "DOC_QA", 0, 0, 20, 0,
	)
	foundSynonym := false
	for _, result := range synonymResults {
		if result.ArchiveId == archive.ArchiveId {
			foundSynonym = true
			break
		}
	}
	if err != nil || !foundSynonym {
		t.Fatalf("ICD terminology synonym search = %+v, %v", synonymResults, err)
	}
	unauthorized, err := store.SearchArchives(
		ctx, keyword, "", "", "DOC_OTHER", 0, 0, 20, 0,
	)
	if err != nil || len(unauthorized) != 0 {
		t.Fatalf("unauthorized search = %+v, %v", unauthorized, err)
	}
	rebuilt, err := store.RebuildArchiveSearchIndex(
		ctx, "TECH_ADMIN", "REQ_REBUILD_"+suffix,
	)
	if err != nil || rebuilt < 1 {
		t.Fatalf("rebuild archive index = %d, %v", rebuilt, err)
	}

	task, err := store.CreateExportTask(
		ctx, "EXP_QA_"+suffix, archive.ArchiveId, "PDF", "DOC_QA",
		"REQ_EXPORT_"+suffix,
	)
	if err != nil || task.Status != "PENDING" {
		t.Fatalf("export task = %+v, %v", task, err)
	}
	for attempts := 0; attempts < 10; attempts++ {
		processed, processErr := store.ProcessOneExport(ctx)
		if processErr != nil {
			t.Fatal(processErr)
		}
		task, err = store.GetExportTask(ctx, task.TaskId, "DOC_QA")
		if err != nil {
			t.Fatal(err)
		}
		if task.Status == "READY" {
			break
		}
		if !processed {
			break
		}
	}
	if task.Status != "READY" {
		t.Fatalf("export did not complete: %+v", task)
	}
	_, contentType, hash, content, err := store.GetExportContent(ctx, task.TaskId, "DOC_QA")
	if err != nil || contentType != "application/pdf" || len(hash) != 64 ||
		!bytes.HasPrefix(content, []byte("%PDF-1.4")) {
		t.Fatalf("export content type=%q hash=%q content=%q err=%v", contentType, hash, content, err)
	}
	if _, _, _, _, err := store.GetExportContent(ctx, task.TaskId, "DOC_OTHER"); err == nil {
		t.Fatal("unauthorized export download must fail")
	}

	rows, err := store.GetStatistics(ctx, 0, now+5000, "DOC_QA")
	if err != nil || len(rows) == 0 {
		t.Fatalf("statistics = %+v, %v", rows, err)
	}
	for _, row := range rows {
		if row.Dataset != "REAL" && row.Dataset != "DEMO" {
			t.Fatalf("statistics dataset was merged: %+v", row)
		}
	}
	otherRows, err := store.GetStatistics(ctx, 0, now+5000, "DOC_OTHER")
	if err != nil || len(otherRows) != 0 {
		t.Fatalf("unauthorized statistics leaked rows: %+v, %v", otherRows, err)
	}
	statsService := biz.NewService(biz.Dependencies{Archives: store})
	csvResp, err := statsService.GetStatisticsCsv(ctx, &mra.GetStatisticsReq{DoctorId: "DOC_QA"})
	if err != nil || !strings.HasPrefix(string(csvResp.Content), "dataset,grouping,dimension,metric,value") {
		t.Fatalf("statistics CSV=%q err=%v", csvResp, err)
	}
	if _, err := store.ImportStandardPackage(
		ctx,
		&mra.StandardPackageDTO{
			PackageId: termPackageID, PackageKind: "TERMINOLOGY", Name: "术语包",
			Version: "QA_TERM_1", Source: "test", Demo: true,
		},
		`{"items":[{"code":"TERM.1","term":"测试标准术语","synonyms":["测试旧术语"]}]}`,
		"TECH_ADMIN", "REQ_TERM_PACKAGE_"+suffix,
	); err != nil {
		t.Fatal(err)
	}
	termMatches, err := store.SuggestTerminology(ctx, "测试旧术语", "QA_TERM_1", 10)
	if err != nil || len(termMatches) != 1 || termMatches[0].Code != "TERM.1" {
		t.Fatalf("terminology matches = %+v, %v", termMatches, err)
	}
	if _, err := store.ImportStandardPackage(
		ctx,
		&mra.StandardPackageDTO{
			PackageId: templatePackageID, PackageKind: "TEMPLATE", Name: "模板包",
			Version: "QA_TPL_1", Source: "test", Demo: true,
		},
		`{"items":[{"doc_type":"AUDIT_TEMPLATE","name":"审计模板","sections":["summary","plan"],"due_minutes":120,"department_name":"审计科"}]}`,
		"TECH_ADMIN", "REQ_TEMPLATE_PACKAGE_"+suffix,
	); err != nil {
		t.Fatal(err)
	}
	var templateCount int
	if err := db.GetContext(ctx, &templateCount, `SELECT COUNT(*) FROM document_templates
 WHERE doc_type='AUDIT_TEMPLATE' AND department_name='审计科'`); err != nil || templateCount != 1 {
		t.Fatalf("applied template package count=%d err=%v", templateCount, err)
	}
	var auditTemplateID string
	if err := db.GetContext(ctx, &auditTemplateID, `SELECT template_id FROM document_templates
 WHERE doc_type='AUDIT_TEMPLATE' AND department_name='审计科'`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetDocumentTemplatePublished(
		ctx, auditTemplateID, false, "停用测试", "TECH_ADMIN", "REQ_TPL_DISABLE_"+suffix,
	); err != nil {
		t.Fatal(err)
	}
	rolledBack, err := store.RollbackDocumentTemplate(
		ctx, "AUDIT_TEMPLATE", 1, "恢复测试", "TECH_ADMIN", "REQ_TPL_ROLLBACK_"+suffix,
	)
	if err != nil || !rolledBack.Published || rolledBack.TemplateId != auditTemplateID {
		t.Fatalf("template rollback = %+v, %v", rolledBack, err)
	}
	ruleCode := "AUDIT_PACKAGE_RULE_" + suffix
	if _, err := store.ImportStandardPackage(
		ctx,
		&mra.StandardPackageDTO{
			PackageId: rulePackageID, PackageKind: "QC_RULE", Name: "规则包",
			Version: "QA_RULE_1", Source: "test", Demo: true,
		},
		`{"items":[{"code":"`+ruleCode+`","version":1,"title":"审计规则","description":"测试","category":"LOGIC","severity":"WARNING","blocking":false,"config":{"threshold":1}}]}`,
		"TECH_ADMIN", "REQ_RULE_PACKAGE_"+suffix,
	); err != nil {
		t.Fatal(err)
	}
	var ruleCount int
	if err := db.GetContext(ctx, &ruleCount, `SELECT COUNT(*) FROM quality_rules WHERE rule_code=? AND version=1`, ruleCode); err != nil || ruleCount != 1 {
		t.Fatalf("applied rule package count=%d err=%v", ruleCount, err)
	}
}
