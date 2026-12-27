//go:build integration

package dal

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

func TestMySQLOutboxLeaseRetryAndDeadLetter(t *testing.T) {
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
	suffix := idgen.NewEventID()
	outboxID := "OBX_TEST_" + suffix
	now := time.Now().UnixMilli()
	if _, err := db.ExecContext(ctx, `INSERT INTO inpatient_outbox_events
 (outbox_id,aggregate_type,aggregate_id,event_type,payload_json,status,available_at_ms,
 attempts,max_attempts,last_error,lease_owner,lease_expires_at_ms,created_at_ms,
 published_at_ms,request_id) VALUES(?,?,?,?,?,'PENDING',?,0,2,'','',0,?,0,?)`,
		outboxID, "TEST", "AGG_"+suffix, "TEST_EVENT", []byte(`{"ok":true}`),
		now, now, "REQ_"+suffix); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup := context.Background()
		_, _ = db.ExecContext(cleanup, "DELETE FROM work_dead_letters WHERE task_id=?", outboxID)
		_, _ = db.ExecContext(cleanup, "DELETE FROM inpatient_outbox_events WHERE outbox_id=?", outboxID)
	})

	claimed, err := store.ClaimInpatientOutboxEvents(ctx, "worker-a", 100, time.Minute)
	eventIndex := -1
	for i, event := range claimed {
		if event.OutboxID == outboxID {
			eventIndex = i
			break
		}
	}
	if err != nil || eventIndex < 0 {
		t.Fatalf("claim did not return test event=%+v err=%v", claimed, err)
	}
	dead, err := store.MarkInpatientOutboxFailed(ctx, claimed[eventIndex], "worker-a",
		strings.Repeat("temporary failure ", 100))
	if err != nil || dead {
		t.Fatalf("first failure dead=%v err=%v", dead, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE inpatient_outbox_events
 SET available_at_ms=0 WHERE outbox_id=?`, outboxID); err != nil {
		t.Fatal(err)
	}
	claimed, err = store.ClaimInpatientOutboxEvents(ctx, "worker-b", 100, time.Minute)
	eventIndex = -1
	for i, event := range claimed {
		if event.OutboxID == outboxID {
			eventIndex = i
			break
		}
	}
	if err != nil || eventIndex < 0 || claimed[eventIndex].Attempts != 1 {
		t.Fatalf("retry claim did not return test event=%+v err=%v", claimed, err)
	}
	dead, err = store.MarkInpatientOutboxFailed(ctx, claimed[eventIndex], "worker-b", "permanent")
	if err != nil || !dead {
		t.Fatalf("dead letter result dead=%v err=%v", dead, err)
	}
	counts, err := store.InpatientOutboxCounts(ctx)
	if err != nil || counts["DEAD"] == 0 {
		t.Fatalf("counts=%v err=%v", counts, err)
	}
	var deadCount int
	if err := db.GetContext(ctx, &deadCount, `SELECT COUNT(*) FROM work_dead_letters
 WHERE task_kind='INPATIENT_OUTBOX' AND task_id=?`, outboxID); err != nil {
		t.Fatal(err)
	}
	if deadCount != 1 {
		t.Fatalf("dead letter count=%d", deadCount)
	}
	if err := store.MarkInpatientOutboxPublished(ctx, outboxID, "worker-b"); err != nil {
		// The row is DEAD; the update affects no rows but must not fail.
		t.Fatal(err)
	}
}
