package test

import (
	"os"
	"reflect"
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
		"/v1/case-assistant/cases":                                  {"get", "post"},
		"/v1/case-assistant/cases/{case_no}":                        {"get", "put"},
		"/v1/case-assistant/case-imports":                           {"post"},
		"/v1/case-assistant/case-imports/{candidate_id}":            {"get"},
		"/v1/case-assistant/case-imports/{candidate_id}/accept":     {"post"},
		"/v1/case-assistant/case-imports/{candidate_id}/discard":    {"post"},
		"/v1/case-assistant/wards":                                  {"get", "post"},
		"/v1/case-assistant/beds":                                   {"get", "post"},
		"/v1/case-assistant/beds/{bed_id}/status":                   {"patch"},
		"/v1/case-assistant/encounters":                             {"get", "post"},
		"/v1/case-assistant/encounters/{encounter_no}":              {"get", "patch"},
		"/v1/case-assistant/encounters/{encounter_no}/transfer-bed": {"post"},
		"/v1/case-assistant/encounters/{encounter_no}/discharge":    {"post"},
		"/v1/case-assistant/encounters/{encounter_no}/events":       {"get"},
		"/v1/case-assistant/care-sources":                           {"get", "post"},
		"/v1/case-assistant/care-sources/{source_id}":               {"patch"},
		"/v1/case-assistant/care-tasks":                             {"get", "post"},
		"/v1/case-assistant/care-tasks/{task_id}/confirm":           {"post"},
		"/v1/case-assistant/document-templates":                     {"get", "post"},
		"/v1/case-assistant/documents":                              {"get", "post"},
		"/v1/case-assistant/documents/{document_id}":                {"get"},
		"/v1/case-assistant/documents/{document_id}/versions":       {"get", "put"},
		"/v1/case-assistant/documents/{document_id}/submit":         {"post"},
		"/v1/case-assistant/documents/{document_id}/sign":           {"post"},
		"/v1/case-assistant/documents/{document_id}/revise":         {"post"},
		"/v1/case-assistant/document-deadlines":                     {"get"},
		"/v1/case-assistant/document-generation-tasks":              {"post"},
		"/v1/case-assistant/document-generation-tasks/{task_id}":    {"get"},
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
			if !reflect.DeepEqual(security, want) {
				t.Errorf("%s %s security=%v, want doctor JWT", method, path, security)
			}
		}
	}
}
