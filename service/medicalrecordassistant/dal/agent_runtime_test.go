package dal

import (
	"database/sql"
	"testing"

	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
)

func TestListAgentNursingTaskLoadAggregatesDeadlineBucketsByStation(t *testing.T) {
	rawDB, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	rawDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = rawDB.Close() })
	_, err = rawDB.Exec(`CREATE TABLE nursing_tasks (
 ward_id TEXT NOT NULL,
 nurse_station_id TEXT NOT NULL,
 assigned_staff_id TEXT NOT NULL,
 status TEXT NOT NULL,
 due_at_ms INTEGER NOT NULL,
 row_version INTEGER NOT NULL,
 updated_at_ms INTEGER NOT NULL
);
INSERT INTO nursing_tasks VALUES
 ('WARD-1','NS-1','NURSE-1','PENDING',900,2,1000),
 ('WARD-1','NS-1','NURSE-1','PENDING',1200,3,1100),
 ('WARD-1','NS-1','NURSE-1','IN_PROGRESS',5000,4,1200),
 ('WARD-1','NS-2','NURSE-2','PENDING',900,1,1000);`)
	if err != nil {
		t.Fatal(err)
	}
	store := New(sqlx.NewDb(rawDB, "sqlite3"))
	loads, err := store.ListAgentNursingTaskLoad(
		t.Context(), "WARD-1", "NS-1", "", 1_000, 50,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(loads) != 2 || loads[0].AssignedStaffID != "NURSE-1" {
		t.Fatalf("loads = %+v", loads)
	}
	byStatus := map[string]int64{}
	for _, load := range loads {
		byStatus[load.Status] = load.Count
		if load.NurseStationID != "NS-1" || load.AssignedStaffID != "NURSE-1" {
			t.Fatalf("cross-scope load leaked: %+v", load)
		}
	}
	if byStatus["PENDING"] != 2 || byStatus["IN_PROGRESS"] != 1 {
		t.Fatalf("load counts = %+v", byStatus)
	}
}
