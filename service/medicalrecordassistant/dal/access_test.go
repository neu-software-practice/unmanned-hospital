package dal

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type patientGrantFixture struct {
	active       int
	validUntilMS int64
}

type wardAccessFixture struct {
	active       int
	validFromMS  int64
	validUntilMS int64
}

func TestRequirePatientAccessUsesActualAuthorizationColumnsAndBoundaries(t *testing.T) {
	const nowMS int64 = 1_800_000_000_000

	tests := []struct {
		name        string
		grant       *patientGrantFixture
		ward        *wardAccessFixture
		wantAllowed bool
	}{
		{
			name:        "active patient grant before deadline",
			grant:       &patientGrantFixture{active: 1, validUntilMS: nowMS + 1},
			wantAllowed: true,
		},
		{
			name:        "active patient grant without deadline",
			grant:       &patientGrantFixture{active: 1, validUntilMS: 0},
			wantAllowed: true,
		},
		{
			name:  "patient grant expires at current instant",
			grant: &patientGrantFixture{active: 1, validUntilMS: nowMS},
		},
		{
			name:  "patient grant already expired",
			grant: &patientGrantFixture{active: 1, validUntilMS: nowMS - 1},
		},
		{
			name:  "patient grant disabled before deadline",
			grant: &patientGrantFixture{active: 0, validUntilMS: nowMS + 1},
		},
		{
			name: "no patient grant case or ward assignment",
		},
		{
			name: "active ward assignment at start boundary",
			ward: &wardAccessFixture{
				active: 1, validFromMS: nowMS, validUntilMS: nowMS + 1,
			},
			wantAllowed: true,
		},
		{
			name:        "active ward assignment without bounds",
			ward:        &wardAccessFixture{active: 1},
			wantAllowed: true,
		},
		{
			name: "ward assignment not started",
			ward: &wardAccessFixture{
				active: 1, validFromMS: nowMS + 1,
			},
		},
		{
			name: "ward assignment expires at current instant",
			ward: &wardAccessFixture{
				active: 1, validUntilMS: nowMS,
			},
		},
		{
			name: "ward assignment disabled within validity window",
			ward: &wardAccessFixture{
				active: 0, validFromMS: nowMS - 1, validUntilMS: nowMS + 1,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newAccessTestStore(t, nowMS)
			seedPatientAccessFixture(t, store.db, tt.grant, tt.ward)

			err := store.RequirePatientAccess(t.Context(), "DOC_1", "PAT_1")
			if tt.wantAllowed {
				if err != nil {
					t.Fatalf("RequirePatientAccess() error = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, errno.ErrNotFound) {
				t.Fatalf("RequirePatientAccess() error = %v, want %v", err, errno.ErrNotFound)
			}
		})
	}
}

func TestRequireCaseAccessUsesActivePatientGrant(t *testing.T) {
	const nowMS int64 = 1_800_000_000_000
	store := newAccessTestStore(t, nowMS)
	if _, err := store.db.Exec(`INSERT INTO inpatient_cases
(case_no, patient_id, owner_doctor_id) VALUES ('CASE_GRANT', 'PAT_GRANT', 'DOC_OWNER')`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`INSERT INTO doctor_patient_grants
(grant_id, doctor_id, patient_id, active, valid_until_ms)
VALUES ('DPG_GRANT', 'DOC_1', 'PAT_GRANT', 1, 0)`); err != nil {
		t.Fatal(err)
	}
	if err := store.RequireCaseAccess(t.Context(), "DOC_1", "CASE_GRANT"); err != nil {
		t.Fatalf("patient grant did not authorize its inpatient case: %v", err)
	}
}

func newAccessTestStore(t *testing.T, nowMS int64) *Store {
	t.Helper()

	rawDB, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	rawDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = rawDB.Close() })

	// These columns mirror the relevant medicalrecordassistant migration tables. In
	// particular, doctor_patient_grants intentionally has no valid_from_ms.
	schema := []string{
		`CREATE TABLE doctor_patient_grants (
			grant_id TEXT PRIMARY KEY,
			doctor_id TEXT NOT NULL,
			patient_id TEXT NOT NULL,
			active INTEGER NOT NULL,
			valid_until_ms INTEGER NOT NULL
		)`,
		`CREATE TABLE doctor_ward_assignments (
			assignment_id TEXT PRIMARY KEY,
			doctor_id TEXT NOT NULL,
			ward_id TEXT NOT NULL,
			active INTEGER NOT NULL,
			valid_from_ms INTEGER NOT NULL,
			valid_until_ms INTEGER NOT NULL
		)`,
		`CREATE TABLE inpatient_cases (
			case_no TEXT PRIMARY KEY,
			patient_id TEXT NOT NULL,
			owner_doctor_id TEXT NOT NULL
		)`,
		`CREATE TABLE inpatient_encounters (
			encounter_no TEXT PRIMARY KEY,
			case_no TEXT NOT NULL,
			patient_id TEXT NOT NULL,
			ward_id TEXT NOT NULL
		)`,
		`CREATE VIEW inpatient_staff_patient_grants AS
		 SELECT grant_id,doctor_id AS staff_id,patient_id,active,valid_until_ms
		 FROM doctor_patient_grants`,
		`CREATE VIEW inpatient_staff_ward_assignments AS
		 SELECT assignment_id,doctor_id AS staff_id,ward_id,active,valid_from_ms,valid_until_ms
		 FROM doctor_ward_assignments`,
	}
	for _, statement := range schema {
		if _, err := rawDB.Exec(statement); err != nil {
			t.Fatalf("create access test schema: %v", err)
		}
	}

	store := New(sqlx.NewDb(rawDB, "sqlite3"))
	store.now = func() time.Time { return time.UnixMilli(nowMS) }
	return store
}

func seedPatientAccessFixture(
	t *testing.T, db *sqlx.DB, grant *patientGrantFixture, ward *wardAccessFixture,
) {
	t.Helper()

	if grant != nil {
		_, err := db.Exec(`INSERT INTO doctor_patient_grants
(grant_id, doctor_id, patient_id, active, valid_until_ms)
VALUES (?, ?, ?, ?, ?)`,
			"DPG_1", "DOC_1", "PAT_1", grant.active, grant.validUntilMS)
		if err != nil {
			t.Fatalf("insert patient grant: %v", err)
		}
	}
	if ward == nil {
		return
	}

	if _, err := db.Exec(`INSERT INTO inpatient_cases
(case_no, patient_id, owner_doctor_id) VALUES (?, ?, ?)`,
		"CASE_1", "PAT_1", "DOC_OWNER"); err != nil {
		t.Fatalf("insert case: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO inpatient_encounters
(encounter_no, case_no, patient_id, ward_id) VALUES (?, ?, ?, ?)`,
		"ENC_1", "CASE_1", "PAT_1", "WARD_1"); err != nil {
		t.Fatalf("insert encounter: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO doctor_ward_assignments
(assignment_id, doctor_id, ward_id, active, valid_from_ms, valid_until_ms)
VALUES (?, ?, ?, ?, ?, ?)`,
		"DWA_1", "DOC_1", "WARD_1", ward.active, ward.validFromMS, ward.validUntilMS); err != nil {
		t.Fatalf("insert ward assignment: %v", err)
	}
}
