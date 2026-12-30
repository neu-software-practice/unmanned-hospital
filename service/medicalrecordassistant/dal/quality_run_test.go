package dal

import (
	"database/sql"
	"testing"

	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
)

func TestQualityRunMapsAIErrorFromTask(t *testing.T) {
	rawDB, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	rawDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = rawDB.Close() })
	for _, statement := range []string{
		`CREATE TABLE quality_runs (
 run_id TEXT PRIMARY KEY, encounter_no TEXT, document_id TEXT,
 document_version_id TEXT, document_version INTEGER, status TEXT,
 deterministic_status TEXT, ai_status TEXT, ai_task_id TEXT,
 blocker_count INTEGER, defect_count INTEGER, requested_by TEXT,
 request_id TEXT, created_at_ms INTEGER, completed_at_ms INTEGER)`,
		`CREATE TABLE quality_ai_tasks (
 task_id TEXT PRIMARY KEY, run_id TEXT, error_code TEXT, error_message TEXT)`,
		`INSERT INTO quality_runs VALUES
 ('QRUN_FAILED','ENC_1','DOC_1','VER_1',2,'DETERMINISTIC_COMPLETE','FAIL','FAILED','QAI_FAILED',1,2,'DOC_1','REQ_FAILED',1000,2000),
 ('QRUN_NO_AI','ENC_1','','',0,'COMPLETE','PASS','NOT_REQUESTED','',0,0,'DOC_1','REQ_NO_AI',3000,3000),
 ('QRUN_MISSING_TASK','ENC_1','DOC_2','VER_2',1,'DETERMINISTIC_COMPLETE','PASS','PENDING','QAI_MISSING',0,0,'DOC_1','REQ_MISSING',4000,4000)`,
		`INSERT INTO quality_ai_tasks VALUES
 ('QAI_FAILED','QRUN_FAILED','MODEL_DISABLED','quality model is disabled or not configured')`,
	} {
		if _, err := rawDB.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	store := New(sqlx.NewDb(rawDB, "sqlite3"))

	failed, err := store.getQualityRunUnscoped(t.Context(), "QRUN_FAILED")
	if err != nil {
		t.Fatal(err)
	}
	if failed.AiErrorCode != "MODEL_DISABLED" ||
		failed.AiErrorMessage != "quality model is disabled or not configured" ||
		failed.AiTaskId != "QAI_FAILED" || failed.AiStatus != "FAILED" {
		t.Fatalf("failed run = %+v", failed)
	}

	noAI, err := store.getQualityRunUnscoped(t.Context(), "QRUN_NO_AI")
	if err != nil {
		t.Fatal(err)
	}
	if noAI.AiErrorCode != "" || noAI.AiErrorMessage != "" {
		t.Fatalf("run without ai task = %+v", noAI)
	}

	missingTask, err := store.qualityRunByRequest(t.Context(), "REQ_MISSING")
	if err != nil {
		t.Fatal(err)
	}
	if missingTask.AiErrorCode != "" || missingTask.AiErrorMessage != "" {
		t.Fatalf("run with missing ai task = %+v", missingTask)
	}

	byRequest, err := store.qualityRunByRequest(t.Context(), "REQ_FAILED")
	if err != nil {
		t.Fatal(err)
	}
	if byRequest.AiErrorCode != "MODEL_DISABLED" ||
		byRequest.AiErrorMessage != "quality model is disabled or not configured" {
		t.Fatalf("run by request = %+v", byRequest)
	}

	idempotent, err := store.CreateQualityRun(
		t.Context(), "QRUN_DUPLICATE", "ENC_1", "DOC_1", "DOC_1", "REQ_FAILED",
	)
	if err != nil {
		t.Fatal(err)
	}
	if idempotent.RunId != "QRUN_FAILED" ||
		idempotent.AiErrorCode != "MODEL_DISABLED" ||
		idempotent.AiErrorMessage != "quality model is disabled or not configured" {
		t.Fatalf("idempotent create run = %+v", idempotent)
	}

	if _, err := store.getQualityRunUnscoped(t.Context(), "QRUN_UNKNOWN"); err == nil {
		t.Fatal("unknown quality run must return an error")
	}
}

func TestListQualityRunsByDocumentOrdersPaginatesAndMapsAIError(t *testing.T) {
	rawDB, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	rawDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = rawDB.Close() })
	for _, statement := range []string{
		`CREATE TABLE quality_runs (
 run_id TEXT PRIMARY KEY, encounter_no TEXT, document_id TEXT,
 document_version_id TEXT, document_version INTEGER, status TEXT,
 deterministic_status TEXT, ai_status TEXT, ai_task_id TEXT,
 blocker_count INTEGER, defect_count INTEGER, requested_by TEXT,
 request_id TEXT, created_at_ms INTEGER, completed_at_ms INTEGER)`,
		`CREATE TABLE quality_ai_tasks (
 task_id TEXT PRIMARY KEY, run_id TEXT, error_code TEXT, error_message TEXT)`,
		`INSERT INTO quality_runs VALUES
 ('QRUN_A','ENC_1','DOC_1','VER_1',1,'COMPLETE','PASS','READY','',0,0,'DOC_1','REQ_A',1000,1100),
 ('QRUN_B','ENC_1','DOC_1','VER_2',2,'DETERMINISTIC_COMPLETE','FAIL','PENDING','QAI_B',1,2,'DOC_1','REQ_B',3000,3000),
 ('QRUN_C','ENC_1','DOC_1','VER_3',3,'DETERMINISTIC_COMPLETE','PASS','FAILED','QAI_C',0,1,'DOC_1','REQ_C',3000,3100),
 ('QRUN_OLD','ENC_1','DOC_1','VER_1',1,'COMPLETE','PASS','READY','',0,0,'DOC_1','REQ_OLD',500,600),
 ('QRUN_OTHER','ENC_1','DOC_2','VER_9',1,'COMPLETE','PASS','READY','',0,0,'DOC_1','REQ_OTHER',4000,4100)`,
		`INSERT INTO quality_ai_tasks VALUES
 ('QAI_C','QRUN_C','MODEL_DISABLED','quality model is disabled')`,
	} {
		if _, err := rawDB.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	store := New(sqlx.NewDb(rawDB, "sqlite3"))

	firstPage, err := store.ListQualityRunsByDocument(t.Context(), "DOC_1", 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(firstPage) != 2 ||
		firstPage[0].RunId != "QRUN_C" || firstPage[1].RunId != "QRUN_B" {
		t.Fatalf("first page = %+v", firstPage)
	}
	if firstPage[0].AiErrorCode != "MODEL_DISABLED" ||
		firstPage[0].AiErrorMessage != "quality model is disabled" ||
		firstPage[0].BlockerCount != 0 || firstPage[0].DefectCount != 1 ||
		firstPage[0].DocumentVersionId != "VER_3" || firstPage[0].DocumentVersion != 3 ||
		firstPage[0].DeterministicStatus != "PASS" || firstPage[0].AiStatus != "FAILED" ||
		firstPage[0].CreatedAtMs != 3000 || firstPage[0].CompletedAtMs != 3100 {
		t.Fatalf("ai error run = %+v", firstPage[0])
	}
	if firstPage[1].AiErrorCode != "" || firstPage[1].AiErrorMessage != "" ||
		firstPage[1].BlockerCount != 1 || firstPage[1].DefectCount != 2 {
		t.Fatalf("second run = %+v", firstPage[1])
	}

	secondPage, err := store.ListQualityRunsByDocument(t.Context(), "DOC_1", 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(secondPage) != 2 ||
		secondPage[0].RunId != "QRUN_A" || secondPage[1].RunId != "QRUN_OLD" {
		t.Fatalf("second page = %+v", secondPage)
	}

	other, err := store.ListQualityRunsByDocument(t.Context(), "DOC_2", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(other) != 1 || other[0].RunId != "QRUN_OTHER" {
		t.Fatalf("other document runs = %+v", other)
	}

	empty, err := store.ListQualityRunsByDocument(t.Context(), "DOC_MISSING", 20, 0)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("missing document runs = %+v, %v", empty, err)
	}
}
