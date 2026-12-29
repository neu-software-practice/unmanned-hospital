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
