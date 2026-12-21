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
		Services map[string]struct{ Environment map[string]string }
	}
	if err := json.Unmarshal(data, &project); err != nil {
		t.Fatal(err)
	}
	for name, keys := range map[string]string{
		"gateway":  "HTTP_ADDR ADMIN_ADDR OPS_ADDR JWT_SECRET ADMIN_TOKEN MEDIA_DIR CONSULT_ADDR PHARMACY_ADDR BILLING_ADDR RECORD_ADDR",
		"consult":  "RPC_ADDR OPS_ADDR MEDIA_DIR LLM_BASE_URL LLM_API_KEY LLM_MODEL REDIS_ADDR KAFKA_BROKERS PHARMACY_ADDR BILLING_ADDR RECORD_ADDR",
		"pharmacy": "RPC_ADDR OPS_ADDR MYSQL_DSN REDIS_ADDR",
		"billing":  "RPC_ADDR OPS_ADDR MYSQL_DSN KAFKA_BROKERS PHARMACY_ADDR PAY_MOCK_BASE_URL",
		"record":   "RPC_ADDR OPS_ADDR MYSQL_DSN KAFKA_BROKERS KAFKA_GROUP_ID",
		"pay-mock": "HTTP_ADDR",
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
}
