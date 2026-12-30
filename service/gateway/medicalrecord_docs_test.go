package gateway

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordagent/medicalrecordagentservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant/medicalrecordassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
)

type routeAuditAssistantClient struct {
	medicalrecordassistantservice.Client
}

type routeAuditAgentClient struct {
	medicalrecordagentservice.Client
}

func TestMedicalRecordHTTPRoutesMatchOpenAPI(t *testing.T) {
	cfg := config.GatewayConfig{
		MediaDir: t.TempDir(), JWTSecret: "route-audit", AdminToken: "route-audit",
	}
	consult := consultations{t: t}
	billing := &bills{}
	g := New(cfg, Clients{
		Consult:                consult,
		ConsultSlow:            consult,
		Billing:                billing,
		BillingPay:             billing,
		Record:                 records{},
		Pharmacy:               drugs{},
		PharmacyAdmin:          drugs{},
		MedicalRecordAssistant: routeAuditAssistantClient{},
		MedicalRecordAgent:     routeAuditAgentClient{},
	})
	public := g.Public(":8080")
	admin := g.Admin(":8090")

	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "api", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}

	want := map[string]struct{}{}
	for path, item := range spec.Paths {
		if !medicalRecordDocumentedPath(path) {
			continue
		}
		for method := range item {
			method = strings.ToUpper(method)
			if isHTTPMethod(method) {
				want[method+" "+canonicalPath(path)] = struct{}{}
			}
		}
	}
	got := map[string]struct{}{}
	type registeredOperation struct {
		method string
		path   string
		key    string
	}
	var registered []registeredOperation
	for _, route := range append(public.Routes(), admin.Routes()...) {
		path := normalizeRoutePath(route.Path)
		if !medicalRecordDocumentedPath(path) {
			continue
		}
		method := strings.ToUpper(route.Method)
		key := method + " " + canonicalPath(path)
		got[key] = struct{}{}
		registered = append(registered, registeredOperation{method: method, path: path, key: key})
	}

	for operation := range want {
		if _, ok := got[operation]; !ok {
			t.Errorf("OpenAPI operation is not registered by the gateway: %s", operation)
		}
	}
	delivery, err := os.ReadFile(filepath.Join("..", "..", "docs", "inpatient-system-delivery.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, operation := range registered {
		if _, ok := want[operation.key]; ok {
			continue
		}
		documented := "| " + operation.method + " | `" + operation.path + "` |"
		if !strings.Contains(string(delivery), documented) {
			t.Errorf("gateway route is missing from OpenAPI and delivery documentation: %s %s",
				operation.method, operation.path)
		}
	}
}

func TestLegacyCaseAssistantRoutesAreNotRegistered(t *testing.T) {
	g := New(config.GatewayConfig{
		MediaDir: t.TempDir(), JWTSecret: "route-audit", AdminToken: "route-audit",
	}, Clients{
		Consult:                consultations{t: t},
		ConsultSlow:            consultations{t: t},
		Billing:                &bills{},
		BillingPay:             &bills{},
		Record:                 records{},
		Pharmacy:               drugs{},
		PharmacyAdmin:          drugs{},
		MedicalRecordAssistant: routeAuditAssistantClient{},
		MedicalRecordAgent:     routeAuditAgentClient{},
	})
	routes := map[string]struct{}{}
	for _, current := range append(
		g.Public(":8080").Routes(), g.Admin(":8090").Routes()...,
	) {
		routes[strings.ToUpper(current.Method)+" "+normalizeRoutePath(current.Path)] = struct{}{}
	}
	for _, operation := range []string{
		"GET /v1/case-assistant/cases/{case_no}",
		"POST /v1/case-assistant/cases",
		"GET /v1/patient/case-assistant/archives",
		"POST /admin/case-assistant/doctor-patient-grants",
	} {
		if _, ok := routes[operation]; ok {
			t.Errorf("legacy case-assistant route is still registered: %s", operation)
		}
	}
}

func medicalRecordDocumentedPath(path string) bool {
	return strings.HasPrefix(path, "/v1/inpatient/") ||
		strings.HasPrefix(path, "/v1/patient/inpatient/") ||
		strings.HasPrefix(path, "/v1/medical-record-assistant/") ||
		strings.HasPrefix(path, "/v1/patient/medical-record-assistant/") ||
		strings.HasPrefix(path, "/admin/medical-record-assistant/") ||
		strings.HasPrefix(path, "/v1/billing/account") ||
		strings.HasPrefix(path, "/v1/billing/orders")
}

func normalizeRoutePath(path string) string {
	return routePathParam.ReplaceAllString(path, `{$1}`)
}

func canonicalPath(path string) string {
	path = routePathParam.ReplaceAllString(path, `{}`)
	return openAPIPathParam.ReplaceAllString(path, `{}`)
}

func isHTTPMethod(method string) bool {
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
		return true
	default:
		return false
	}
}

var routePathParam = regexp.MustCompile(`:([A-Za-z0-9_]+)`)
var openAPIPathParam = regexp.MustCompile(`\{[^}]+\}`)
