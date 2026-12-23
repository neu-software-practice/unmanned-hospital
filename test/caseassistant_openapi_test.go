package test

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestCaseAssistantM1M2OpenAPIContract(t *testing.T) {
	raw, err := os.ReadFile("../docs/api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	expected := map[string][]string{
		"/v1/case-assistant/cases":                                       {"get", "post"},
		"/v1/case-assistant/cases/{case_no}":                             {"get", "put"},
		"/v1/case-assistant/case-imports":                                {"post"},
		"/v1/case-assistant/case-imports/{candidate_id}":                 {"get"},
		"/v1/case-assistant/case-imports/{candidate_id}/accept":          {"post"},
		"/v1/case-assistant/case-imports/{candidate_id}/discard":         {"post"},
		"/v1/case-assistant/wards":                                       {"get", "post"},
		"/v1/case-assistant/beds":                                        {"get", "post"},
		"/v1/case-assistant/beds/{bed_id}/status":                        {"patch"},
		"/v1/case-assistant/encounters":                                  {"get", "post"},
		"/v1/case-assistant/encounters/{encounter_no}":                   {"get", "patch"},
		"/v1/case-assistant/encounters/{encounter_no}/transfer-bed":      {"post"},
		"/v1/case-assistant/encounters/{encounter_no}/discharge":         {"post"},
		"/v1/case-assistant/encounters/{encounter_no}/events":            {"get"},
		"/v1/case-assistant/care-sources":                                {"get", "post"},
		"/v1/case-assistant/care-sources/{source_id}":                    {"patch"},
		"/v1/case-assistant/care-tasks":                                  {"get", "post"},
		"/v1/case-assistant/care-tasks/{task_id}/confirm":                {"post"},
		"/v1/case-assistant/document-templates":                          {"get", "post"},
		"/v1/case-assistant/documents":                                   {"get", "post"},
		"/v1/case-assistant/documents/{document_id}":                     {"get"},
		"/v1/case-assistant/documents/{document_id}/versions":            {"get", "put"},
		"/v1/case-assistant/documents/{document_id}/submit":              {"post"},
		"/v1/case-assistant/documents/{document_id}/sign":                {"post"},
		"/v1/case-assistant/documents/{document_id}/revise":              {"post"},
		"/v1/case-assistant/document-deadlines":                          {"get"},
		"/v1/case-assistant/document-generation-tasks":                   {"post"},
		"/v1/case-assistant/document-generation-tasks/{task_id}":         {"get"},
		"/v1/case-assistant/quality-runs":                                {"post"},
		"/v1/case-assistant/quality-runs/{run_id}":                       {"get"},
		"/v1/case-assistant/quality-defects":                             {"get"},
		"/v1/case-assistant/quality-defects/{defect_id}/remediation":     {"post"},
		"/v1/case-assistant/quality-defects/{defect_id}/adjudicate":      {"post"},
		"/v1/case-assistant/encounters/{encounter_no}/homepage":          {"get", "put"},
		"/v1/case-assistant/encounters/{encounter_no}/homepage/refresh":  {"post"},
		"/v1/case-assistant/encounters/{encounter_no}/homepage/confirm":  {"post"},
		"/v1/case-assistant/standard-packages":                           {"get", "post"},
		"/v1/case-assistant/encounters/{encounter_no}/icd-suggestions":   {"post"},
		"/v1/case-assistant/icd-mappings/{mapping_id}/confirm":           {"post"},
		"/v1/case-assistant/encounters/{encounter_no}/archive":           {"get", "post"},
		"/v1/case-assistant/archives/search":                             {"get"},
		"/v1/case-assistant/export-tasks":                                {"post"},
		"/v1/case-assistant/export-tasks/{task_id}":                      {"get"},
		"/v1/case-assistant/export-tasks/{task_id}/content":              {"get"},
		"/v1/case-assistant/statistics":                                  {"get"},
		"/v1/case-assistant/statistics.csv":                              {"get"},
		"/v1/case-assistant/terminology-suggestions":                     {"post"},
		"/admin/case-assistant/doctor-ward-assignments":                  {"post"},
		"/admin/case-assistant/doctor-patient-grants":                    {"post"},
		"/admin/case-assistant/document-templates/{template_id}/publish": {"patch"},
		"/admin/case-assistant/document-templates/rollback":              {"post"},
		"/admin/case-assistant/archive-search-index/rebuild":             {"post"},
		"/v1/patient/case-assistant/archives":                            {"get"},
	}
	for path, methods := range expected {
		item, ok := spec.Paths[path]
		if !ok {
			t.Errorf("missing OpenAPI path %s", path)
			continue
		}
		for _, method := range methods {
			operation, ok := item[method].(map[string]any)
			if !ok {
				t.Errorf("missing %s %s", method, path)
				continue
			}
			security, _ := operation["security"].([]any)
			want := []any{map[string]any{"Doctor": []any{}}}
			if path == "/v1/case-assistant/standard-packages" && method == "post" {
				want = []any{map[string]any{"Admin": []any{}}}
			}
			if path == "/v1/case-assistant/document-templates" && method == "post" {
				want = []any{map[string]any{"Admin": []any{}}}
			}
			if strings.HasPrefix(path, "/admin/case-assistant/") {
				want = []any{map[string]any{"Admin": []any{}}}
			}
			if strings.HasPrefix(path, "/v1/patient/case-assistant/") {
				want = []any{map[string]any{"Patient": []any{}}}
			}
			if !reflect.DeepEqual(security, want) {
				t.Errorf("%s %s security=%v, want doctor JWT", method, path, security)
			}
		}
	}
}
