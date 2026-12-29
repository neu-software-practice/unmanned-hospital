package dal

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func TestGetHomepageReturnsNilAfterAuthorizedEncounterLookup(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := New(sqlx.NewDb(db, "mysql"))
	store.now = func() time.Time { return time.UnixMilli(1_000) }

	mock.ExpectQuery(`(?s).*FROM inpatient_encounters e.*`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`(?s).*FROM case_homepages.*`).
		WillReturnRows(sqlmock.NewRows([]string{"encounter_no"}))

	homepage, err := store.GetHomepage(t.Context(), "ENC_1", "DOC_1")
	if err != nil {
		t.Fatalf("get absent homepage: %v", err)
	}
	if homepage != nil {
		t.Fatalf("homepage=%+v, want nil", homepage)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestGetHomepageKeepsUnauthorizedEncounterNotFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := New(sqlx.NewDb(db, "mysql"))
	store.now = func() time.Time { return time.UnixMilli(1_000) }

	mock.ExpectQuery(`(?s).*FROM inpatient_encounters e.*`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	homepage, err := store.GetHomepage(t.Context(), "ENC_DENIED", "DOC_1")
	if errno.CodeOf(err) != errno.ErrNotFound.Code || homepage != nil {
		t.Fatalf("homepage=%+v err=%v, want not found", homepage, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSearchArchivesMatchesArchivedPatientName(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherFunc(
		func(expectedSQL, actualSQL string) error {
			required := []string{
				"i.patient_name", "i.ward_id", "i.ward_name",
				"i.patient_name LIKE ?", "i.department LIKE ?",
				"i.ward_id=?", "i.ward_name LIKE ?",
			}
			for _, fragment := range required {
				if !containsSQL(actualSQL, fragment) {
					return &sqlMockMismatch{expected: expectedSQL, actual: actualSQL}
				}
			}
			return nil
		},
	)))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := New(sqlx.NewDb(db, "mysql"))
	store.now = func() time.Time { return time.UnixMilli(1_000) }

	columns := []string{
		"archive_id", "encounter_no", "case_no", "patient_id", "patient_name",
		"department", "ward_id", "ward_name", "attending_doctor_id",
		"doc_types_json", "diagnosis_text", "document_text", "snapshot_hash",
		"archived_at_ms",
	}
	mock.ExpectQuery("archive search").WillReturnRows(
		sqlmock.NewRows(columns).AddRow(
			"ARC_1", "ENC_1", "CASE_1", "P_1", "张三", "心内科",
			"WARD_1", "演示病区", "DOC_1", []byte(`["ADMISSION_RECORD"]`),
			"高血压", "病程记录", "hash", int64(900),
		),
	)

	results, err := store.SearchArchives(
		t.Context(), "张三", "", "", "DOC_1", 0, 0, 20, 0,
	)
	if err != nil {
		t.Fatalf("search archives: %v", err)
	}
	if len(results) != 1 || results[0].MatchLocation != "patient" ||
		results[0].PatientName != "张三" || results[0].WardId != "WARD_1" ||
		results[0].WardName != "演示病区" {
		t.Fatalf("search results=%+v", results)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveSearchMatchLocations(t *testing.T) {
	for _, test := range []struct {
		name         string
		query        string
		wantLocation string
		wantSnippet  string
	}{
		{name: "patient", query: "张三", wantLocation: "patient", wantSnippet: "张三"},
		{name: "department", query: "心内", wantLocation: "department", wantSnippet: "心内科"},
		{name: "ward name", query: "演示", wantLocation: "ward", wantSnippet: "演示病区"},
		{name: "ward id", query: "WARD_1", wantLocation: "ward", wantSnippet: "演示病区"},
		{name: "identifier", query: "CASE_1", wantLocation: "identifier", wantSnippet: "CASE_1"},
		{name: "diagnosis", query: "高血压", wantLocation: "diagnosis", wantSnippet: "高血压；冠心病"},
		{name: "document", query: "病程", wantLocation: "document", wantSnippet: "病程记录"},
		{name: "empty query", wantLocation: "document", wantSnippet: "病程记录"},
	} {
		t.Run(test.name, func(t *testing.T) {
			location, snippet := archiveSearchMatch(
				test.query, "张三", "心内科", "WARD_1", "演示病区",
				"P_1", "CASE_1", "ENC_1",
				"高血压；冠心病", "病程记录",
			)
			if location != test.wantLocation || snippet != test.wantSnippet {
				t.Fatalf("location=%q snippet=%q, want %q/%q",
					location, snippet, test.wantLocation, test.wantSnippet)
			}
		})
	}
}

type sqlMockMismatch struct {
	expected string
	actual   string
}

func (e *sqlMockMismatch) Error() string {
	return "archive search SQL does not include identity fields and predicates"
}

func containsSQL(value, fragment string) bool {
	for index := 0; index+len(fragment) <= len(value); index++ {
		if value[index:index+len(fragment)] == fragment {
			return true
		}
	}
	return false
}
