package test

import (
	"os"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestOpenAPIIsValidYAML(t *testing.T) {
	raw, err := os.ReadFile("../docs/api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := yaml.Unmarshal(raw, &document); err != nil {
		t.Fatalf("openapi.yaml is not valid YAML: %v", err)
	}
	if document["openapi"] == nil || document["paths"] == nil {
		t.Fatal("openapi.yaml is missing openapi or paths")
	}
}

func TestOperationalYAMLFilesParse(t *testing.T) {
	for _, path := range []string{
		"../deploy/alerts.yml",
		"../deploy/prometheus.yml",
		"../deploy/docker-compose.yml",
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var document any
		if err := yaml.Unmarshal(raw, &document); err != nil {
			t.Fatalf("%s is not valid YAML: %v", path, err)
		}
	}
}
