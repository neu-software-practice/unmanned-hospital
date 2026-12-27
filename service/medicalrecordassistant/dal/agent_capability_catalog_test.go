package dal

import (
	"database/sql"
	"testing"

	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
)

func TestListAgentCapabilityVersionsPreservesEveryPublishedVersion(t *testing.T) {
	rawDB, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	rawDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = rawDB.Close() })
	_, err = rawDB.Exec(`CREATE TABLE agent_capability_versions (
 capability_id TEXT NOT NULL,
 capability_version INTEGER NOT NULL,
 display_name TEXT NOT NULL,
 description TEXT NOT NULL,
 actor_roles_json TEXT NOT NULL,
 input_schema_json TEXT NOT NULL,
 output_schema_json TEXT NOT NULL,
 preconditions_json TEXT NOT NULL,
 risk_level TEXT NOT NULL,
 risk_rules_json TEXT NOT NULL,
 reversible INTEGER NOT NULL,
 default_review_required INTEGER NOT NULL,
 idempotency_scope TEXT NOT NULL,
 state TEXT NOT NULL,
 unavailable_reason TEXT NOT NULL,
 review_id TEXT NOT NULL,
 reviewed_by TEXT NOT NULL,
 reviewed_at_ms INTEGER NOT NULL,
 published_by TEXT NOT NULL,
 published_at_ms INTEGER NOT NULL,
 effective_from_ms INTEGER NOT NULL,
 effective_until_ms INTEGER NOT NULL,
 change_reason TEXT NOT NULL,
 row_version INTEGER NOT NULL,
 PRIMARY KEY(capability_id, capability_version)
)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = rawDB.Exec(`INSERT INTO agent_capability_versions VALUES
 ('inpatient.bed.candidates.read',1,'床位候选','v1','["AGENT"]','{}','{}','{}','L0','{}',1,0,'task-action','PUBLISHED','','REV-1','REVIEWER',100,'ADMIN',200,100,0,'initial',1),
 ('inpatient.bed.candidates.read',2,'床位候选','v2','["AGENT"]','{}','{}','{}','L0','{}',1,0,'task-action','PUBLISHED','','REV-2','REVIEWER',300,'ADMIN',400,300,0,'add field',1)`)
	if err != nil {
		t.Fatal(err)
	}
	store := New(sqlx.NewDb(rawDB, "sqlite3"))
	versions, err := store.ListAgentCapabilityVersions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 2 || versions[0].CapabilityVersion != 2 ||
		versions[1].CapabilityVersion != 1 ||
		versions[1].ReviewID != "REV-1" ||
		versions[1].InputSchemaJSON != "{}" {
		t.Fatalf("versions = %+v", versions)
	}
}
