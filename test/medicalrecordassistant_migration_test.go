package test

import (
	"os"
	"strings"
	"testing"
)

func TestInpatientAggregateMigrationsPreserveHistoricalData(t *testing.T) {
	preMigration := readMigration(t,
		"../migrations/medicalrecordassistant/000042_pre_admission_into_encounters.up.sql")
	for _, statement := range []string{
		"UPDATE inpatient_encounters e",
		"JOIN migration_pre_admissions p ON p.encounter_no=e.encounter_no",
		"WHERE p.encounter_no<>''",
		"LEFT JOIN inpatient_encounters e ON p.encounter_no<>''",
	} {
		if !strings.Contains(preMigration, statement) {
			t.Fatalf("pre-admission migration is missing %q", statement)
		}
	}
	preDown := readMigration(t,
		"../migrations/medicalrecordassistant/000042_pre_admission_into_encounters.down.sql")
	for _, statement := range []string{
		"SELECT pre_admission_no,case_no",
		"CASE WHEN pre_status='ADMITTED' THEN encounter_no ELSE '' END",
	} {
		if !strings.Contains(preDown, statement) {
			t.Fatalf("pre-admission downgrade is missing %q", statement)
		}
	}

	homepageMigration := readMigration(t,
		"../migrations/medicalrecordassistant/000043_homepage_into_documents.up.sql")
	for _, statement := range []string{
		"FROM homepage_revisions",
		"'HOMEPAGE_REVISION_IMPORT'",
		"JSON_MERGE_PATCH",
		"INSERT IGNORE INTO document_versions",
	} {
		if !strings.Contains(homepageMigration, statement) {
			t.Fatalf("homepage migration is missing %q", statement)
		}
	}
	exportMigration := readMigration(t,
		"../migrations/medicalrecordassistant/000050_rebuild_archive_exports.up.sql")
	for _, statement := range []string{
		"requeue_legacy_archive_exports",
		"AUD_MIGRATION_050_REBUILD_ARCHIVE_EXPORTS",
		"status=''READY'' AND export_kind IN (''PDF'',''PRINT'')",
	} {
		if !strings.Contains(exportMigration, statement) {
			t.Fatalf("archive export migration is missing %q", statement)
		}
	}
	homepageDown := readMigration(t,
		"../migrations/medicalrecordassistant/000043_homepage_into_documents.down.sql")
	for _, statement := range []string{
		"HOMEPAGE_REVISION_IMPORT",
		"DELETE r",
		"WHERE r.revision_id LIKE 'HPR_MIG_%'",
	} {
		if !strings.Contains(homepageDown, statement) {
			t.Fatalf("homepage downgrade is missing %q", statement)
		}
	}

	permissionsMigration := readMigration(t,
		"../migrations/medicalrecordassistant/000041_physical_inpatient_authorization_tables.up.sql")
	if !strings.Contains(permissionsMigration, "LEGACY_STAFF_PERMISSIONS_IMPORT") {
		t.Fatal("authorization migration does not preserve legacy permissions for rollback")
	}

	sourceEncounterMigration := readMigration(t,
		"../migrations/medicalrecordassistant/000049_active_source_encounter.up.sql")
	for _, statement := range []string{
		"active_source_encounter_slot",
		"GENERATED ALWAYS AS (CASE WHEN source_encounter_id IS NOT NULL",
		"pre_status NOT IN (''CANCELLED'',''EXPIRED'')",
		"uk_inpatient_active_source_encounter",
		"information_schema.COLUMNS",
		"information_schema.STATISTICS",
	} {
		if !strings.Contains(sourceEncounterMigration, statement) {
			t.Fatalf("active source encounter migration is missing %q", statement)
		}
	}
	sourceEncounterDown := readMigration(t,
		"../migrations/medicalrecordassistant/000049_active_source_encounter.down.sql")
	for _, statement := range []string{
		"DROP INDEX uk_inpatient_active_source_encounter",
		"DROP COLUMN active_source_encounter_slot",
		"information_schema.COLUMNS",
		"information_schema.STATISTICS",
	} {
		if !strings.Contains(sourceEncounterDown, statement) {
			t.Fatalf("active source encounter downgrade is missing %q", statement)
		}
	}

	createNewDocumentMigration := readMigration(t,
		"../migrations/medicalrecordassistant/000051_document_generation_create_new_document.up.sql")
	for _, statement := range []string{
		"ALTER TABLE document_generation_tasks ADD COLUMN create_new_document TINYINT(1) NOT NULL DEFAULT 0 AFTER document_id",
		"information_schema.COLUMNS",
		"COLUMN_NAME = 'create_new_document'",
	} {
		if !strings.Contains(createNewDocumentMigration, statement) {
			t.Fatalf("create_new_document migration is missing %q", statement)
		}
	}
	createNewDocumentDown := readMigration(t,
		"../migrations/medicalrecordassistant/000051_document_generation_create_new_document.down.sql")
	for _, statement := range []string{
		"ALTER TABLE document_generation_tasks DROP COLUMN create_new_document",
		"information_schema.COLUMNS",
		"COLUMN_NAME = 'create_new_document'",
	} {
		if !strings.Contains(createNewDocumentDown, statement) {
			t.Fatalf("create_new_document downgrade is missing %q", statement)
		}
	}
}

func readMigration(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
