package test

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type composeDocument struct {
	Services map[string]composeService `yaml:"services"`
}

type composeService struct {
	Image       string                   `yaml:"image"`
	Build       any                      `yaml:"build"`
	Environment map[string]any           `yaml:"environment"`
	DependsOn   map[string]composeDepend `yaml:"depends_on"`
	Ports       []any                    `yaml:"ports"`
	Profiles    []string                 `yaml:"profiles"`
	Healthcheck composeHealthcheck       `yaml:"healthcheck"`
	Command     any                      `yaml:"command"`
}

type composeDepend struct {
	Condition string `yaml:"condition"`
}

type composeHealthcheck struct {
	Test []string `yaml:"test"`
}

func readDeploymentFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func loadCompose(t *testing.T, name string) composeDocument {
	t.Helper()
	var document composeDocument
	if err := yaml.Unmarshal([]byte(readDeploymentFile(t, name)), &document); err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return document
}

func mergeCompose(base, overlay composeDocument) map[string]composeService {
	merged := make(map[string]composeService, len(base.Services)+len(overlay.Services))
	for name, source := range base.Services {
		service := source
		service.Environment = cloneEnvironment(source.Environment)
		service.DependsOn = cloneDependsOn(source.DependsOn)
		merged[name] = service
	}
	for name, source := range overlay.Services {
		service := merged[name]
		if service.Environment == nil {
			service.Environment = map[string]any{}
		}
		for key, value := range source.Environment {
			service.Environment[key] = value
		}
		if service.DependsOn == nil {
			service.DependsOn = map[string]composeDepend{}
		}
		for dependency, value := range source.DependsOn {
			service.DependsOn[dependency] = value
		}
		service.Ports = append(service.Ports, source.Ports...)
		if source.Image != "" {
			service.Image = source.Image
		}
		if source.Build != nil {
			service.Build = source.Build
		}
		if source.Command != nil {
			service.Command = source.Command
		}
		if len(source.Healthcheck.Test) > 0 {
			service.Healthcheck = source.Healthcheck
		}
		merged[name] = service
	}
	return merged
}

func cloneEnvironment(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}
	cloned := make(map[string]any, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func cloneDependsOn(source map[string]composeDepend) map[string]composeDepend {
	if source == nil {
		return nil
	}
	cloned := make(map[string]composeDepend, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func requireEnvironment(t *testing.T, service composeService, key string) string {
	t.Helper()
	value, ok := service.Environment[key]
	if !ok {
		t.Fatalf("missing environment %s", key)
	}
	return fmt.Sprint(value)
}

func requireDependency(t *testing.T, services map[string]composeService, service, dependency, condition string) {
	t.Helper()
	actual, ok := services[service].DependsOn[dependency]
	if !ok || actual.Condition != condition {
		t.Fatalf("%s must depend on %s with condition %s, got %q", service, dependency, condition, actual.Condition)
	}
}

func requireEnvironmentKeys(t *testing.T, serviceName string, service composeService, expected ...string) {
	t.Helper()
	want := make(map[string]struct{}, len(expected))
	for _, key := range expected {
		want[key] = struct{}{}
		if _, ok := service.Environment[key]; !ok {
			t.Errorf("%s missing environment %s", serviceName, key)
		}
	}
	for key := range service.Environment {
		if _, ok := want[key]; !ok {
			t.Errorf("%s received unexpected environment %s", serviceName, key)
		}
	}
}

func TestComposeEnvironment(t *testing.T) {
	base := loadCompose(t, "../deploy/docker-compose.yml")
	for name, keys := range map[string][]string{
		"gateway":                strings.Fields("ADMIN_ADDR ADMIN_TOKEN BILLING_ADDR MEDICALRECORDAGENT_ADDR MEDICALRECORDASSISTANT_ADDR CONSULT_ADDR DISPENSER_TOKEN HTTP_ADDR INVENTORY_MANAGER_IDS JWT_SECRET LAB_TOKEN MEDIA_DIR OPS_ADDR OTEL_EXPORTER_OTLP_ENDPOINT PHARMACY_ADDR PHARMACY_TOKEN RECORD_ADDR SCHEDULE_ADMIN_PASSWORD_HASH SCHEDULE_ADMIN_USERNAME TRIAGE_HTTP_URL TRIAGE_INTERNAL_TOKEN"),
		"ai-triage":              strings.Fields("HOSPITAL_TEMPORARY_24H_CHECK_IN_UNTIL_MS SPRING_PROFILES_ACTIVE TRIAGE_DB_PASSWORD TRIAGE_DB_URL TRIAGE_DB_USER TRIAGE_INTERNAL_TOKEN TRIAGE_LLM_API_KEY TRIAGE_LLM_BASE_URL TRIAGE_LLM_MODEL TRIAGE_MEDICINE_OCR_URL TRIAGE_STT_API_KEY TRIAGE_STT_MODEL TRIAGE_STT_URL TRIAGE_VISION_API_KEY TRIAGE_VISION_MODEL TRIAGE_VISION_URL TRIAGE_WECHAT_APP_ID TRIAGE_WECHAT_APP_SECRET"),
		"consult":                strings.Fields("BILLING_ADDR KAFKA_BROKERS LLM_API_KEY LLM_BASE_URL LLM_MODEL MEDIA_DIR OPS_ADDR OTEL_EXPORTER_OTLP_ENDPOINT PHARMACY_ADDR RECORD_ADDR REDIS_ADDR RPC_ADDR"),
		"pharmacy":               strings.Fields("MYSQL_DSN OPS_ADDR OTEL_EXPORTER_OTLP_ENDPOINT REDIS_ADDR RPC_ADDR"),
		"billing":                strings.Fields("KAFKA_BROKERS MYSQL_DSN OPS_ADDR OTEL_EXPORTER_OTLP_ENDPOINT PAY_MOCK_BASE_URL PHARMACY_ADDR RPC_ADDR"),
		"record":                 strings.Fields("MEDICALRECORDASSISTANT_IMPORT_TOKEN KAFKA_BROKERS KAFKA_GROUP_ID MYSQL_DSN OPS_ADDR OTEL_EXPORTER_OTLP_ENDPOINT RPC_ADDR"),
		"medicalrecordassistant": strings.Fields("BILLING_ADDR MEDICALRECORDAGENT_CREDENTIAL_SECRET MEDICALRECORDASSISTANT_EXTERNAL_ADAPTERS_JSON MEDICALRECORDASSISTANT_LLM_API_KEY MEDICALRECORDASSISTANT_LLM_BASE_URL MEDICALRECORDASSISTANT_LLM_ENABLED MEDICALRECORDASSISTANT_LLM_MODEL MEDICALRECORDASSISTANT_LLM_TIMEOUT_MS MEDICALRECORDASSISTANT_QC_LLM_API_KEY MEDICALRECORDASSISTANT_QC_LLM_BASE_URL MEDICALRECORDASSISTANT_QC_LLM_ENABLED MEDICALRECORDASSISTANT_QC_LLM_MODEL MEDICALRECORDASSISTANT_QC_LLM_TIMEOUT_MS KAFKA_BROKERS MYSQL_DSN OPS_ADDR OTEL_EXPORTER_OTLP_ENDPOINT PHARMACY_ADDR RECORD_ADDR RECORD_IMPORT_TOKEN RPC_ADDR TRIAGE_HTTP_URL TRIAGE_INTERNAL_TOKEN"),
		"medicalrecordagent":     strings.Fields("MEDICALRECORDAGENT_AUTHORITY_TOKEN MEDICALRECORDAGENT_AUTHORITY_TIMEOUT_MS MEDICALRECORDAGENT_AUTHORITY_URL MEDICALRECORDAGENT_CREDENTIAL_SECRET MEDICALRECORDAGENT_KAFKA_GROUP_ID MEDICALRECORDAGENT_L3_COMPLIANCE_TIMEOUT_MS MEDICALRECORDAGENT_L3_COMPLIANCE_TOKEN MEDICALRECORDAGENT_L3_COMPLIANCE_URL MEDICALRECORDAGENT_MAX_ACTIVE_TASKS_PER_AUTHORIZATION MEDICALRECORDAGENT_MAX_MODEL_COST_MICROS_PER_TASK MEDICALRECORDAGENT_MAX_MODEL_TOKENS_PER_TASK MEDICALRECORDAGENT_MAX_TASK_RETRIES MEDICALRECORDAGENT_MODEL_API_KEY MEDICALRECORDAGENT_MODEL_BASE_URL MEDICALRECORDAGENT_MODEL_ENABLED MEDICALRECORDAGENT_MODEL_INPUT_COST_MICROS_PER_MILLION_TOKENS MEDICALRECORDAGENT_MODEL_NAME MEDICALRECORDAGENT_MODEL_OUTPUT_COST_MICROS_PER_MILLION_TOKENS MEDICALRECORDAGENT_MODEL_TIMEOUT_MS MEDICALRECORDAGENT_RUN_MODE MEDICALRECORDAGENT_WORKER_CONCURRENCY MEDICALRECORDASSISTANT_ADDR MYSQL_DSN OPS_ADDR OTEL_EXPORTER_OTLP_ENDPOINT RPC_ADDR"),
		"pay-mock":               strings.Fields("HTTP_ADDR"),
	} {
		requireEnvironmentKeys(t, name, base.Services[name], keys...)
	}
	if got := requireEnvironment(t, base.Services["ai-triage"], "HOSPITAL_TEMPORARY_24H_CHECK_IN_UNTIL_MS"); got != "${HOSPITAL_TEMPORARY_24H_CHECK_IN_UNTIL_MS:-0}" {
		t.Errorf("temporary all-day check-in must default to disabled, got %s", got)
	}
	if len(base.Services["ai-triage"].Ports) != 0 {
		t.Error("ai-triage must not publish an internal service port")
	}

	overlay := loadCompose(t, "../deploy/docker-compose.exam.yml")
	for name, keys := range map[string][]string{
		"gateway":                 strings.Fields("EXAM_SCHEDULING_HTTP_URL EXAM_SCHEDULING_INTERNAL_TOKEN"),
		"ai-triage":               strings.Fields("EXAM_SCHEDULING_HTTP_URL EXAM_SCHEDULING_INTERNAL_TOKEN"),
		"medicalrecordassistant":  strings.Fields("EXAM_SCHEDULING_HTTP_URL EXAM_SCHEDULING_INTERNAL_TOKEN"),
		"navigation-db-init":      strings.Fields("SPRING_DATASOURCE_URL SPRING_DATASOURCE_USERNAME SPRING_DATASOURCE_PASSWORD SPRING_SQL_INIT_MODE EXAM_INIT_NAVIGATION_DEMO"),
		"navigation-demo-seed":    strings.Fields("MYSQL_PWD SEED_MODE"),
		"exam-scheduling-db-init": strings.Fields("SPRING_DATASOURCE_URL SPRING_DATASOURCE_USERNAME SPRING_DATASOURCE_PASSWORD SPRING_SQL_INIT_MODE"),
		"exam-scheduling":         strings.Fields("APP_DEMO_ENABLED SPRING_DATASOURCE_URL SPRING_DATASOURCE_USERNAME SPRING_DATASOURCE_PASSWORD TRIAGE_INTERNAL_TOKEN"),
	} {
		requireEnvironmentKeys(t, name, overlay.Services[name], keys...)
	}
}

func TestOptionalObservabilityAndConfigurablePayMockPort(t *testing.T) {
	base := loadCompose(t, "../deploy/docker-compose.yml")
	for _, name := range []string{"prometheus", "jaeger"} {
		if !slices.Contains(base.Services[name].Profiles, "observability") {
			t.Errorf("%s must be opt-in through the observability profile", name)
		}
	}
	ports := base.Services["pay-mock"].Ports
	if len(ports) != 1 || fmt.Sprint(ports[0]) != "127.0.0.1:${PAY_MOCK_PORT:-9080}:9080" {
		t.Fatalf("pay-mock ports=%v, want configurable host port", ports)
	}
}

func TestExamSchedulingComposeIntegration(t *testing.T) {
	base := loadCompose(t, "../deploy/docker-compose.yml")
	overlay := loadCompose(t, "../deploy/docker-compose.exam.yml")
	services := mergeCompose(base, overlay)

	for _, name := range []string{"gateway", "ai-triage"} {
		service := services[name]
		if got := requireEnvironment(t, service, "EXAM_SCHEDULING_HTTP_URL"); got != "${EXAM_SCHEDULING_HTTP_URL-http://exam-scheduling:8891}" {
			t.Errorf("%s EXAM_SCHEDULING_HTTP_URL = %q", name, got)
		}
		token := requireEnvironment(t, service, "EXAM_SCHEDULING_INTERNAL_TOKEN")
		if !strings.Contains(token, "EXAM_SCHEDULING_INTERNAL_TOKEN:-") || !strings.Contains(token, "TRIAGE_INTERNAL_TOKEN:-") {
			t.Errorf("%s must allow token override and default to the triage token", name)
		}
	}

	requireDependency(t, services, "navigation-db-init", "mysql", "service_healthy")
	requireDependency(t, services, "navigation-db-init", "ai-triage", "service_healthy")
	requireDependency(t, services, "navigation-demo-seed", "navigation-db-init", "service_completed_successfully")
	requireDependency(t, services, "exam-scheduling-db-init", "navigation-demo-seed", "service_completed_successfully")
	requireDependency(t, services, "exam-scheduling", "exam-scheduling-db-init", "service_completed_successfully")
	requireDependency(t, services, "gateway", "exam-scheduling", "service_healthy")

	for _, name := range []string{"navigation-db-init", "exam-scheduling-db-init", "exam-scheduling"} {
		service := services[name]
		if service.Image != "unmanned-hospital-exam-scheduling" || service.Build == nil {
			t.Errorf("%s must build and run the shared exam scheduling image", name)
		}
		if len(service.Ports) != 0 {
			t.Errorf("%s must stay on the internal Compose network", name)
		}
		if got := requireEnvironment(t, service, "SPRING_DATASOURCE_URL"); !strings.Contains(got, "mysql:3306/hospital_triage") {
			t.Errorf("%s must use hospital_triage on the Compose network, got %q", name, got)
		}
		if got := requireEnvironment(t, service, "SPRING_DATASOURCE_USERNAME"); got != "triage" {
			t.Errorf("%s datasource username = %q", name, got)
		}
		requireEnvironment(t, service, "SPRING_DATASOURCE_PASSWORD")
	}
	if seed := services["navigation-demo-seed"]; seed.Image != "mysql:8.4" || len(seed.Ports) != 0 {
		t.Errorf("navigation-demo-seed must use the existing internal MySQL client image")
	}
	seedCommand := fmt.Sprint(services["navigation-demo-seed"].Command)
	if !strings.Contains(seedCommand, "ai_triage_navigation_locations") || !strings.Contains(seedCommand, "skipping demo seed") {
		t.Error("navigation demo seed must skip an existing non-empty navigation dataset")
	}

	if got := requireEnvironment(t, services["navigation-db-init"], "EXAM_INIT_NAVIGATION_DEMO"); got != "false" {
		t.Errorf("navigation schema init must not write demo rows directly, got %q", got)
	}
	if got := requireEnvironment(t, services["navigation-demo-seed"], "SEED_MODE"); got != "${EXAM_INIT_NAVIGATION_DEMO-auto}" {
		t.Errorf("navigation demo seed must default to auto and remain overridable, got %q", got)
	}
	examService := services["exam-scheduling"]
	if len(examService.Healthcheck.Test) == 0 || !strings.Contains(strings.Join(examService.Healthcheck.Test, " "), "/actuator/health") {
		t.Error("exam-scheduling must expose a health check for gateway startup ordering")
	}
	if got := requireEnvironment(t, examService, "TRIAGE_INTERNAL_TOKEN"); !strings.Contains(got, "EXAM_SCHEDULING_INTERNAL_TOKEN:-") || !strings.Contains(got, "TRIAGE_INTERNAL_TOKEN:-") {
		t.Errorf("exam-scheduling internal token must accept the exam override and default to the shared triage token, got %q", got)
	}

	overlayText := readDeploymentFile(t, "../deploy/docker-compose.exam.yml")
	for _, forbidden := range []string{"demo-exams.sql", "demo-reset.sql", "demo-queue-change.sql"} {
		if strings.Contains(overlayText, forbidden) {
			t.Errorf("Compose initialization must not run patient demo script %s", forbidden)
		}
	}
}

func TestDefaultMakefileStartsExamScheduling(t *testing.T) {
	makefile := readDeploymentFile(t, "../Makefile")
	var composeLine, upLine string
	for _, line := range strings.Split(makefile, "\n") {
		if strings.HasPrefix(line, "COMPOSE =") {
			composeLine = line
		}
		if strings.HasPrefix(line, "\t$(COMPOSE) up -d --build --force-recreate --wait") {
			upLine = line
		}
	}
	if !strings.Contains(composeLine, "-f deploy/docker-compose.exam.yml") {
		t.Fatalf("default COMPOSE must include the exam overlay: %q", composeLine)
	}
	if !strings.Contains(upLine, " exam-scheduling") {
		t.Fatalf("default make up must start exam-scheduling: %q", upLine)
	}
}

func TestExamSchedulingImageIsReproducibleJava21(t *testing.T) {
	dockerfile := readDeploymentFile(t, "../service/exam-scheduling/Dockerfile")
	if !strings.Contains(dockerfile, "FROM maven:3.9.9-eclipse-temurin-21 AS build") {
		t.Error("build stage must use the pinned Maven 3.9.9 Java 21 image")
	}
	if !strings.Contains(dockerfile, "FROM eclipse-temurin:21-jre") {
		t.Error("runtime stage must use the multi-architecture Java 21 JRE image")
	}
	if strings.Contains(dockerfile, "--platform") || strings.Contains(dockerfile, "amd64") {
		t.Error("Dockerfile must not force one CPU architecture")
	}
	if strings.Contains(dockerfile, "arm64") {
		t.Error("Dockerfile must not force the ARM64 architecture on AMD64 hosts")
	}
	if !strings.Contains(dockerfile, "dependency:go-offline") {
		t.Error("Dockerfile must resolve Maven dependencies before copying application sources")
	}
	if !strings.Contains(dockerfile, "member-a-exam-scheduling-0.1.0.jar") {
		t.Error("Dockerfile must package the 0.1.0 exam scheduling artifact")
	}
	pom := readDeploymentFile(t, "../service/exam-scheduling/pom.xml")
	if !strings.Contains(pom, "<version>0.1.0</version>") || !strings.Contains(pom, "<java.version>21</java.version>") {
		t.Error("pom must stay on artifact version 0.1.0 and Java 21")
	}
}

func TestNavigationInitializationIsNonDestructive(t *testing.T) {
	for name, path := range map[string]string{
		"navigation schema": "../service/exam-scheduling/src/main/resources/db/handoff/navigation-schema.sql",
		"exam schema":       "../service/exam-scheduling/src/main/resources/db/migration/V1__exam_scheduling.sql",
		"navigation seed":   "../service/exam-scheduling/src/main/resources/db/handoff/navigation-demo-data.sql",
	} {
		sql := readDeploymentFile(t, path)
		if regexp.MustCompile(`(?i)\b(alter|drop|truncate|delete)\b`).MatchString(sql) {
			t.Errorf("%s must not contain destructive SQL", name)
		}
	}
	seed := readDeploymentFile(t, "../service/exam-scheduling/src/main/resources/db/handoff/navigation-demo-data.sql")
	if !strings.Contains(seed, "Demonstration seed only") {
		t.Error("navigation seed must remain explicitly marked as demonstration data")
	}
	if strings.Contains(seed, "ai_triage_exam_tasks") {
		t.Error("navigation seed must not create or modify patient exam tasks")
	}
}

func TestExampleEnvironmentDocumentsExamOverrides(t *testing.T) {
	example := readDeploymentFile(t, "../deploy/.env.example")
	for _, key := range []string{
		"# EXAM_SCHEDULING_HTTP_URL=http://exam-scheduling:8891",
		"# EXAM_SCHEDULING_INTERNAL_TOKEN=",
		"# EXAM_INIT_NAVIGATION_DEMO=auto",
	} {
		if !strings.Contains(example, key) {
			t.Errorf("deploy/.env.example must document optional override %q", key)
		}
	}
}
