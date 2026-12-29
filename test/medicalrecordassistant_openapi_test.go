package test

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestMedicalRecordAssistantM1M2OpenAPIContract(t *testing.T) {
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
		"/v1/medical-record-assistant/cases":                                         {"get", "post"},
		"/v1/medical-record-assistant/cases/{case_no}":                               {"get", "put"},
		"/v1/medical-record-assistant/case-imports":                                  {"post"},
		"/v1/medical-record-assistant/case-imports/{candidate_id}":                   {"get"},
		"/v1/medical-record-assistant/case-imports/{candidate_id}/accept":            {"post"},
		"/v1/medical-record-assistant/case-imports/{candidate_id}/discard":           {"post"},
		"/v1/medical-record-assistant/wards":                                         {"get", "post"},
		"/v1/medical-record-assistant/beds":                                          {"get", "post"},
		"/v1/medical-record-assistant/beds/{bed_id}/status":                          {"patch"},
		"/v1/medical-record-assistant/encounters":                                    {"get", "post"},
		"/v1/medical-record-assistant/encounters/{encounter_no}":                     {"get", "patch"},
		"/v1/medical-record-assistant/encounters/{encounter_no}/transfer-bed":        {"post"},
		"/v1/medical-record-assistant/encounters/{encounter_no}/discharge":           {"post"},
		"/v1/medical-record-assistant/encounters/{encounter_no}/events":              {"get"},
		"/v1/medical-record-assistant/pre-admissions":                                {"get", "post"},
		"/v1/medical-record-assistant/pre-admissions/{pre_admission_no}":             {"get"},
		"/v1/medical-record-assistant/pre-admissions/{pre_admission_no}/reserve-bed": {"post"},
		"/v1/medical-record-assistant/pre-admissions/{pre_admission_no}/cancel":      {"post"},
		"/v1/medical-record-assistant/pre-admissions/{pre_admission_no}/admit":       {"post"},
		"/v1/medical-record-assistant/bed-waitlist":                                  {"get"},
		"/v1/medical-record-assistant/bed-cleaning-tasks":                            {"get"},
		"/v1/medical-record-assistant/bed-cleaning-tasks/{task_id}/complete":         {"post"},
		"/v1/medical-record-assistant/bed-occupancy-history":                         {"get"},
		"/v1/inpatient/admin/nurse-stations":                                         {"get", "post"},
		"/v1/inpatient/admin/campuses":                                               {"get", "post"},
		"/v1/inpatient/admin/departments":                                            {"get", "post"},
		"/v1/inpatient/admin/departments/{department_id}/status":                     {"patch"},
		"/v1/inpatient/admin/patient-merge-candidates":                               {"get", "post"},
		"/v1/inpatient/admin/patient-merge-candidates/{candidate_id}/decision":       {"post"},
		"/v1/inpatient/admin/audit":                                                  {"get"},
		"/v1/inpatient/admin/cases/{case_no}/revisions":                              {"get"},
		"/v1/inpatient/admin/ward-standards/{standard_id}/impact":                    {"get"},
		"/v1/inpatient/admin/encounters/{encounter_no}/ward-standard-migration":      {"post"},
		"/v1/inpatient/admin/beds/{bed_id}/nurse-station":                            {"patch"},
		"/v1/inpatient/admin/staff-credentials/{staff_id}":                           {"put"},
		"/v1/inpatient/admin/staff-credentials/{staff_id}/authorization":             {"get"},
		"/v1/inpatient/admin/coverage-assignments":                                   {"get", "post"},
		"/v1/inpatient/admin/coverage-assignments/{coverage_id}/cancel":              {"post"},
		"/v1/inpatient/admin/ward-standards":                                         {"get", "post"},
		"/v1/inpatient/admin/ward-standards/{standard_id}/publish":                   {"post"},
		"/v1/inpatient/admin/ward-shifts":                                            {"get", "post"},
		"/v1/inpatient/admin/ward-shifts/{shift_id}/publish":                         {"post"},
		"/v1/inpatient/doctor/encounters/{encounter_no}/nursing-level":               {"post"},
		"/v1/inpatient/doctor/encounters/{encounter_no}/nursing-levels":              {"get"},
		"/v1/inpatient/doctor/encounters/{encounter_no}/attending-doctor-change":     {"post"},
		"/v1/inpatient/doctor/encounters/{encounter_no}/terminate":                   {"post"},
		"/v1/inpatient/doctor/attending-doctor-changes/{change_id}/accept":           {"post"},
		"/v1/inpatient/doctor/nursing-tasks":                                         {"get", "post"},
		"/v1/inpatient/doctor/nursing-tasks/{task_id}/assign":                        {"post"},
		"/v1/inpatient/staff/nursing-tasks":                                          {"get"},
		"/v1/inpatient/staff/nursing-tasks/{task_id}/assign":                         {"post"},
		"/v1/inpatient/staff/nursing-tasks/{task_id}/complete":                       {"post"},
		"/v1/inpatient/staff/nurse-stations/{nurse_station_id}/board":                {"get"},
		"/v1/inpatient/staff/handovers":                                              {"get", "post"},
		"/v1/inpatient/staff/handovers/{handover_id}/acknowledge":                    {"post"},
		"/v1/inpatient/doctor/records":                                               {"get", "post"},
		"/v1/inpatient/doctor/records/{record_id}/transitions":                       {"post"},
		"/v1/inpatient/doctor/observations":                                          {"get", "post"},
		"/v1/inpatient/doctor/observations/batch":                                    {"post"},
		"/v1/inpatient/doctor/observations/fluid-balance":                            {"get"},
		"/v1/inpatient/doctor/observations/early-warning-score":                      {"post"},
		"/v1/inpatient/staff/records":                                                {"get", "post"},
		"/v1/inpatient/staff/records/{record_id}/transitions":                        {"post"},
		"/v1/inpatient/staff/observations":                                           {"get", "post"},
		"/v1/inpatient/staff/observations/batch":                                     {"post"},
		"/v1/inpatient/staff/observations/fluid-balance":                             {"get"},
		"/v1/inpatient/staff/observations/early-warning-score":                       {"post"},
		"/v1/inpatient/staff/clinical-results":                                       {"post"},
		"/v1/inpatient/doctor/clinical-results":                                      {"get"},
		"/v1/inpatient/staff/medication-orders/{record_id}/dispense":                 {"post"},
		"/v1/inpatient/staff/prices/resolve":                                         {"post"},
		"/v1/inpatient/admin/prices":                                                 {"post"},
		"/v1/inpatient/staff/approval-requests":                                      {"post"},
		"/v1/inpatient/staff/approval-requests/{approval_id}/decide":                 {"post"},
		"/v1/inpatient/staff/charges/{charge_id}/adjustments":                        {"post"},
		"/v1/inpatient/staff/charges/automatic":                                      {"post"},
		"/v1/inpatient/staff/encounters/{encounter_no}/settlements":                  {"post"},
		"/v1/inpatient/staff/financial-transactions":                                 {"post"},
		"/v1/inpatient/staff/financial-transactions/{record_id}/complete":            {"post"},
		"/v1/inpatient/staff/billing/orders/{order_no}/refund":                       {"post"},
		"/v1/inpatient/staff/consumable-usages":                                      {"get"},
		"/v1/inpatient/staff/consumable-batches/{batch_no}/recall":                   {"post"},
		"/v1/inpatient/staff/workload":                                               {"get"},
		"/v1/inpatient/staff/workload/snapshots":                                     {"get", "post"},
		"/v1/inpatient/staff/workload.csv":                                           {"get"},
		"/v1/inpatient/staff/safety-incidents":                                       {"post"},
		"/v1/inpatient/staff/safety-incidents/{record_id}/investigation":             {"post"},
		"/v1/inpatient/staff/corrections":                                            {"post"},
		"/v1/inpatient/doctor/rescues":                                               {"post"},
		"/v1/inpatient/doctor/rescues/{record_id}/entries":                           {"post"},
		"/v1/inpatient/doctor/rescues/{record_id}/complete":                          {"post"},
		"/v1/inpatient/doctor/notifications":                                         {"get"},
		"/v1/inpatient/doctor/notifications/{notification_id}/acknowledge":           {"post"},
		"/v1/inpatient/staff/notifications":                                          {"get"},
		"/v1/inpatient/staff/notifications/{notification_id}/acknowledge":            {"post"},
		"/v1/inpatient/doctor/consultations":                                         {"post"},
		"/v1/inpatient/doctor/consultations/{record_id}/transitions":                 {"post"},
		"/v1/inpatient/doctor/mdts":                                                  {"post"},
		"/v1/inpatient/doctor/mdts/{record_id}/opinions":                             {"post"},
		"/v1/inpatient/doctor/mdts/{record_id}/close":                                {"post"},
		"/v1/inpatient/doctor/verbal-orders":                                         {"post"},
		"/v1/inpatient/doctor/verbal-orders/{record_id}/confirm":                     {"post"},
		"/v1/inpatient/doctor/medication-reconciliations":                            {"post"},
		"/v1/inpatient/doctor/medication-reconciliations/{record_id}/confirm":        {"post"},
		"/v1/inpatient/doctor/order-set-templates":                                   {"post"},
		"/v1/inpatient/doctor/order-sets/apply":                                      {"post"},
		"/v1/inpatient/staff/medication-reviews":                                     {"post"},
		"/v1/inpatient/staff/medication-returns":                                     {"post"},
		"/v1/inpatient/doctor/surgeries":                                             {"post"},
		"/v1/inpatient/doctor/surgeries/{record_id}/transitions":                     {"post"},
		"/v1/inpatient/staff/surgeries/{record_id}/transitions":                      {"post"},
		"/v1/inpatient/doctor/transfusions":                                          {"post"},
		"/v1/inpatient/doctor/transfusions/{record_id}/transitions":                  {"post"},
		"/v1/inpatient/doctor/transfusions/{record_id}/process":                      {"post"},
		"/v1/inpatient/staff/transfusions/{record_id}/transitions":                   {"post"},
		"/v1/inpatient/staff/transfusions/{record_id}/process":                       {"post"},
		"/v1/inpatient/staff/demo-adapter/events":                                    {"post"},
		"/v1/inpatient/doctor/risk-scales":                                           {"post"},
		"/v1/inpatient/staff/risk-scales":                                            {"post"},
		"/v1/inpatient/staff/scale-rules":                                            {"get", "post"},
		"/v1/inpatient/staff/scale-rules/{rule_id}/retire":                           {"post"},
		"/v1/inpatient/doctor/care-devices":                                          {"get", "post"},
		"/v1/inpatient/staff/care-devices":                                           {"get", "post"},
		"/v1/inpatient/doctor/care-devices/{device_id}/review":                       {"post"},
		"/v1/inpatient/staff/care-devices/{device_id}/review":                        {"post"},
		"/v1/inpatient/doctor/care-devices/{device_id}/remove":                       {"post"},
		"/v1/inpatient/staff/care-devices/{device_id}/remove":                        {"post"},
		"/v1/medical-record-assistant/care-sources":                                  {"get", "post"},
		"/v1/medical-record-assistant/care-sources/{source_id}":                      {"patch"},
		"/v1/medical-record-assistant/care-tasks":                                    {"get", "post"},
		"/v1/medical-record-assistant/care-tasks/{task_id}/confirm":                  {"post"},
		"/v1/medical-record-assistant/document-templates":                            {"get", "post"},
		"/v1/medical-record-assistant/documents":                                     {"get", "post"},
		"/v1/medical-record-assistant/documents/{document_id}":                       {"get"},
		"/v1/medical-record-assistant/documents/{document_id}/versions":              {"get", "put"},
		"/v1/medical-record-assistant/documents/{document_id}/submit":                {"post"},
		"/v1/medical-record-assistant/documents/{document_id}/sign":                  {"post"},
		"/v1/medical-record-assistant/documents/{document_id}/revise":                {"post"},
		"/v1/medical-record-assistant/document-deadlines":                            {"get"},
		"/v1/medical-record-assistant/document-generation-tasks":                     {"post"},
		"/v1/medical-record-assistant/document-generation-tasks/{task_id}":           {"get"},
		"/v1/medical-record-assistant/quality-runs":                                  {"post"},
		"/v1/medical-record-assistant/quality-runs/{run_id}":                         {"get"},
		"/v1/medical-record-assistant/quality-defects":                               {"get"},
		"/v1/medical-record-assistant/quality-defects/{defect_id}/remediation":       {"post"},
		"/v1/medical-record-assistant/quality-defects/{defect_id}/adjudicate":        {"post"},
		"/v1/medical-record-assistant/encounters/{encounter_no}/homepage":            {"get", "put"},
		"/v1/medical-record-assistant/encounters/{encounter_no}/homepage/refresh":    {"post"},
		"/v1/medical-record-assistant/encounters/{encounter_no}/homepage/confirm":    {"post"},
		"/v1/medical-record-assistant/standard-packages":                             {"get", "post"},
		"/v1/medical-record-assistant/encounters/{encounter_no}/icd-suggestions":     {"post"},
		"/v1/medical-record-assistant/icd-mappings/{mapping_id}/confirm":             {"post"},
		"/v1/medical-record-assistant/encounters/{encounter_no}/archive":             {"get", "post"},
		"/v1/medical-record-assistant/archives/search":                               {"get"},
		"/v1/medical-record-assistant/export-tasks":                                  {"post"},
		"/v1/medical-record-assistant/export-tasks/{task_id}":                        {"get"},
		"/v1/medical-record-assistant/export-tasks/{task_id}/content":                {"get"},
		"/v1/medical-record-assistant/statistics":                                    {"get"},
		"/v1/medical-record-assistant/statistics.csv":                                {"get"},
		"/v1/medical-record-assistant/terminology-suggestions":                       {"post"},
		"/admin/medical-record-assistant/doctor-ward-assignments":                    {"post"},
		"/admin/medical-record-assistant/doctor-patient-grants":                      {"post"},
		"/admin/medical-record-assistant/document-templates/{template_id}/publish":   {"patch"},
		"/admin/medical-record-assistant/document-templates/rollback":                {"post"},
		"/admin/medical-record-assistant/archive-search-index/rebuild":               {"post"},
		"/v1/patient/medical-record-assistant/archives":                              {"get"},
		"/v1/patient/inpatient/portal":                                               {"get"},
		"/v1/patient/inpatient/records":                                              {"get"},
		"/v1/patient/inpatient/records/{record_id}/respond":                          {"post"},
		"/v1/patient/inpatient/requests":                                             {"post"},
		"/v1/patient/inpatient/billing":                                              {"get"},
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
			if path == "/v1/medical-record-assistant/standard-packages" && method == "post" {
				want = []any{map[string]any{"Admin": []any{}}}
			}
			if path == "/v1/medical-record-assistant/document-templates" && method == "post" {
				want = []any{map[string]any{"Admin": []any{}}}
			}
			if strings.HasPrefix(path, "/admin/medical-record-assistant/") {
				want = []any{map[string]any{"Admin": []any{}}}
			}
			if strings.HasPrefix(path, "/v1/patient/") {
				want = []any{map[string]any{"Patient": []any{}}}
			}
			if strings.HasPrefix(path, "/v1/inpatient/admin/") {
				want = []any{map[string]any{"Admin": []any{}}}
			}
			if strings.HasPrefix(path, "/v1/inpatient/staff/") {
				want = []any{map[string]any{"Staff": []any{}}}
			}
			if strings.HasPrefix(path, "/v1/inpatient/doctor/") {
				want = []any{map[string]any{"Doctor": []any{}}}
			}
			if strings.HasPrefix(path, "/v1/medical-record-assistant/pre-admissions") {
				want = []any{
					map[string]any{"Doctor": []any{}},
					map[string]any{"Staff": []any{}},
				}
			}
			if !reflect.DeepEqual(security, want) {
				t.Errorf("%s %s security=%v, want doctor JWT", method, path, security)
			}
		}
	}
}

func TestInpatientSelfcheckOpenAPIUsesConcreteResponsesAndRequestBodies(t *testing.T) {
	raw, err := os.ReadFile("../docs/api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	type response struct {
		Ref string `yaml:"$ref"`
	}
	type operation struct {
		RequestBody any                 `yaml:"requestBody"`
		Responses   map[string]response `yaml:"responses"`
	}
	var spec struct {
		Paths map[string]map[string]operation `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	mutations := map[string][]string{
		"/v1/inpatient/admin/campuses":                               {"post"},
		"/v1/inpatient/admin/departments":                            {"post"},
		"/v1/inpatient/admin/prices":                                 {"post"},
		"/v1/inpatient/staff/approval-requests":                      {"post"},
		"/v1/inpatient/staff/approval-requests/{approval_id}/decide": {"post"},
		"/v1/inpatient/staff/charges/{charge_id}/adjustments":        {"post"},
		"/v1/patient/inpatient/billing":                              {"get"},
		"/v1/inpatient/doctor/verbal-orders":                         {"post"},
		"/v1/inpatient/doctor/medication-reconciliations":            {"post"},
		"/v1/inpatient/doctor/order-set-templates":                   {"post"},
		"/v1/inpatient/doctor/order-sets/apply":                      {"post"},
		"/v1/inpatient/staff/medication-reviews":                     {"post"},
		"/v1/inpatient/staff/medication-returns":                     {"post"},
		"/v1/inpatient/admin/patient-merge-candidates":               {"post"},
	}
	for path, methods := range mutations {
		for _, method := range methods {
			item, ok := spec.Paths[path][method]
			if !ok {
				t.Fatalf("missing %s %s", method, path)
			}
			ref := item.Responses["200"].Ref
			if ref == "" || strings.HasSuffix(ref, "/MedicalRecordAssistantObjectResp") {
				t.Errorf("%s %s uses generic success response %q", method, path, ref)
			}
			if method != "get" && item.RequestBody == nil {
				t.Errorf("%s %s is missing a request body", method, path)
			}
		}
	}
}
