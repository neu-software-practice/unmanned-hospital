package dal

import (
	"database/sql"
	"testing"

	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
)

func openAgentGovernanceTestDB(t *testing.T) *sqlx.DB {
	t.Helper()
	raw, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })
	_, err = raw.Exec(`CREATE TABLE agent_capability_governance (
 governance_id TEXT PRIMARY KEY,
 capability_id TEXT NOT NULL,
 capability_version INTEGER NOT NULL,
 hospital_id TEXT NOT NULL,
 campus_id TEXT NOT NULL,
 department_id TEXT NOT NULL,
 ward_id TEXT NOT NULL,
 nurse_station_id TEXT NOT NULL,
 shift_scope TEXT NOT NULL,
 data_fields_json TEXT NOT NULL,
 model_name TEXT NOT NULL,
 prompt_version TEXT NOT NULL,
 catalog_version TEXT NOT NULL,
 policy_version TEXT NOT NULL,
 risk_level TEXT NOT NULL,
 state TEXT NOT NULL,
 responsible_actor_id TEXT NOT NULL,
 created_by TEXT NOT NULL,
 effective_from_ms INTEGER NOT NULL,
 expires_at_ms INTEGER NOT NULL,
 review_at_ms INTEGER NOT NULL,
 metrics_json TEXT NOT NULL,
 stop_thresholds_json TEXT NOT NULL,
 request_id TEXT NOT NULL UNIQUE,
 created_at_ms INTEGER NOT NULL,
 updated_at_ms INTEGER NOT NULL,
 row_version INTEGER NOT NULL
);
CREATE TABLE agent_governance_approvals (
 governance_id TEXT NOT NULL,
 domain TEXT NOT NULL,
 reviewer_id TEXT NOT NULL,
 decision TEXT NOT NULL,
 evidence_hash TEXT NOT NULL,
 reason TEXT NOT NULL,
 request_id TEXT NOT NULL UNIQUE,
 reviewed_at_ms INTEGER NOT NULL,
 row_version INTEGER NOT NULL,
 PRIMARY KEY(governance_id, domain)
);
CREATE TABLE audit_events (
 audit_id TEXT PRIMARY KEY,
 actor_id TEXT NOT NULL,
 action TEXT NOT NULL,
 resource_type TEXT NOT NULL,
 resource_id TEXT NOT NULL,
 request_id TEXT NOT NULL,
 details_json TEXT NOT NULL,
 created_at_ms INTEGER NOT NULL
);`)
	if err != nil {
		t.Fatal(err)
	}
	return sqlx.NewDb(raw, "sqlite3")
}

func TestAgentGovernanceStorePersistsScopedRecordAndIndependentApprovals(t *testing.T) {
	store := New(openAgentGovernanceTestDB(t))
	item, err := store.CreateAgentGovernance(
		t.Context(), &biz.AgentCapabilityGovernance{
			GovernanceID: "GOV-1", CapabilityID: "inpatient.cpoe.order.create",
			CapabilityVersion: 1, HospitalID: "H1", CampusID: "C1",
			DepartmentID: "D1", WardID: "WARD-1", NurseStationID: "NS-1",
			ShiftScope: "*", DataFields: []string{"encounter_no", "items"},
			ModelName: "deterministic-workflow", PromptVersion: "v1",
			CatalogVersion: "1", PolicyVersion: "policy-v1", RiskLevel: "L3",
			State: biz.AgentGovernanceDraft, ResponsibleActorID: "LEAD-1",
			CreatedBy: "OWNER-1", EffectiveFromMS: 1_000, ExpiresAtMS: 100_000,
			ReviewAtMS: 50_000, MetricsJSON: `{}`, StopThresholdsJSON: `{}`,
			RequestID: "gov-request-1", CreatedAtMS: 1_000,
			UpdatedAtMS: 1_000, Version: 1,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveAgentGovernanceApproval(
		t.Context(), &biz.AgentGovernanceApproval{
			GovernanceID: item.GovernanceID, Domain: biz.AgentApprovalMedical,
			ReviewerID: "MEDICAL-1", Decision: biz.AgentGovernanceApprovalApprove,
			EvidenceHash: "evidence-1", Reason: "approved",
			RequestID: "approval-request-1", ReviewedAtMS: 2_000, Version: 1,
		},
	); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.GetAgentGovernance(t.Context(), item.GovernanceID)
	if err != nil || len(loaded.Approvals) != 1 ||
		loaded.Approvals[0].ReviewerID != "MEDICAL-1" ||
		len(loaded.DataFields) != 2 {
		t.Fatalf("loaded governance=%+v err=%v", loaded, err)
	}
	loaded.State = biz.AgentGovernanceActive
	loaded.UpdatedAtMS = 3_000
	saved, err := store.SaveAgentGovernance(
		t.Context(), loaded, loaded.Version,
	)
	if err != nil || saved.State != biz.AgentGovernanceActive ||
		saved.Version != 2 {
		t.Fatalf("saved governance=%+v err=%v", saved, err)
	}
}
