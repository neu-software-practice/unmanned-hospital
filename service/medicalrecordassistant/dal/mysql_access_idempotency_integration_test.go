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

func TestMySQLUpsertDoctorWardAssignmentReplayIsIdempotent(t *testing.T) {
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
	wardID := "WARD_IDEMP_" + suffix
	requestID := "REQ_WARD_ASSIGN_IDEMP_" + suffix
	now := time.Now().UnixMilli()
	t.Cleanup(func() {
		cleanup := context.Background()
		_, _ = db.ExecContext(cleanup,
			`DELETE FROM audit_events WHERE request_id IN (?,?)`,
			"REQ_WARD_IDEMP_"+suffix, requestID)
		_, _ = db.ExecContext(cleanup,
			`DELETE FROM inpatient_staff_ward_assignments WHERE source_kind='DOCTOR_WARD' AND ward_id=?`, wardID)
		_, _ = db.ExecContext(cleanup,
			`DELETE FROM wards WHERE ward_id=?`, wardID)
	})

	if _, err := store.CreateWard(ctx, &mra.WardDTO{
		WardId: wardID, Name: "幂等测试病区", Department: "测试科",
		Enabled: true, CreatedAtMs: now,
	}, "TECH_ADMIN", "REQ_WARD_IDEMP_"+suffix); err != nil {
		t.Fatalf("create ward: %v", err)
	}
	first, err := store.UpsertDoctorWardAssignment(
		ctx, "DOC_IDEMP", wardID, "ATTENDING", true, 0, 0,
		"幂等测试", "TECH_ADMIN", requestID,
	)
	if err != nil {
		t.Fatalf("first assignment: %v", err)
	}
	second, err := store.UpsertDoctorWardAssignment(
		ctx, "DOC_IDEMP", wardID, "ATTENDING", true, 0, 0,
		"幂等测试", "TECH_ADMIN", requestID,
	)
	if err != nil {
		t.Fatalf("replayed assignment: %v", err)
	}
	if second.AssignmentId != first.AssignmentId {
		t.Fatalf("assignment replay id=%q, want %q", second.AssignmentId, first.AssignmentId)
	}
}
