//go:build integration

package test

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// Check the rendered environment, including the absence of other services' credentials.
func TestComposeEnvironment(t *testing.T) {
	data, err := exec.Command("docker", "compose", "-f", "../deploy/docker-compose.yml", "config", "--format", "json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var project struct {
		Services map[string]struct {
			Environment map[string]string
			Ports       []json.RawMessage
		}
	}
	if err := json.Unmarshal(data, &project); err != nil {
		t.Fatal(err)
	}
	for name, keys := range map[string]string{
		"gateway":       "HTTP_ADDR ADMIN_ADDR OPS_ADDR JWT_SECRET ADMIN_TOKEN DISPENSER_TOKEN PHARMACY_TOKEN LAB_TOKEN INVENTORY_MANAGER_IDS MEDIA_DIR CONSULT_ADDR PHARMACY_ADDR BILLING_ADDR RECORD_ADDR CASEASSISTANT_ADDR TRIAGE_HTTP_URL TRIAGE_INTERNAL_TOKEN SCHEDULE_ADMIN_USERNAME SCHEDULE_ADMIN_PASSWORD_HASH OTEL_EXPORTER_OTLP_ENDPOINT",
		"ai-triage":     "SPRING_PROFILES_ACTIVE TRIAGE_DB_URL TRIAGE_DB_USER TRIAGE_DB_PASSWORD TRIAGE_INTERNAL_TOKEN TRIAGE_LLM_BASE_URL TRIAGE_LLM_API_KEY TRIAGE_LLM_MODEL TRIAGE_WECHAT_APP_ID TRIAGE_WECHAT_APP_SECRET",
		"consult":       "RPC_ADDR OPS_ADDR MEDIA_DIR LLM_BASE_URL LLM_API_KEY LLM_MODEL REDIS_ADDR KAFKA_BROKERS PHARMACY_ADDR BILLING_ADDR RECORD_ADDR OTEL_EXPORTER_OTLP_ENDPOINT",
		"pharmacy":      "RPC_ADDR OPS_ADDR MYSQL_DSN REDIS_ADDR OTEL_EXPORTER_OTLP_ENDPOINT",
		"billing":       "RPC_ADDR OPS_ADDR MYSQL_DSN KAFKA_BROKERS PHARMACY_ADDR PAY_MOCK_BASE_URL OTEL_EXPORTER_OTLP_ENDPOINT",
		"record":        "RPC_ADDR OPS_ADDR MYSQL_DSN KAFKA_BROKERS KAFKA_GROUP_ID CASEASSISTANT_IMPORT_TOKEN OTEL_EXPORTER_OTLP_ENDPOINT",
		"caseassistant": "RPC_ADDR OPS_ADDR MYSQL_DSN RECORD_ADDR RECORD_IMPORT_TOKEN CASEASSISTANT_LLM_ENABLED CASEASSISTANT_LLM_BASE_URL CASEASSISTANT_LLM_API_KEY CASEASSISTANT_LLM_MODEL CASEASSISTANT_LLM_TIMEOUT_MS CASEASSISTANT_QC_LLM_ENABLED CASEASSISTANT_QC_LLM_BASE_URL CASEASSISTANT_QC_LLM_API_KEY CASEASSISTANT_QC_LLM_MODEL CASEASSISTANT_QC_LLM_TIMEOUT_MS OTEL_EXPORTER_OTLP_ENDPOINT",
		"pay-mock":      "HTTP_ADDR",
	} {
		env := project.Services[name].Environment
		for _, key := range strings.Fields(keys) {
			if _, ok := env[key]; !ok {
				t.Errorf("%s missing %s", name, key)
			}
			delete(env, key)
		}
		for key := range env {
			t.Errorf("%s received unexpected %s", name, key)
		}
	}
	if len(project.Services["ai-triage"].Ports) != 0 {
		t.Error("ai-triage must not publish an internal service port")
	}
}
