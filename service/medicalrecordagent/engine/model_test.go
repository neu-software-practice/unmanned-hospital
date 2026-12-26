package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
)

func TestModelGeneratorAcceptsOnlyCitationsPresentInOriginalEvidence(t *testing.T) {
	var requestBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" ||
			r.Header.Get("Authorization") != "Bearer model-test-key" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		answer := `{"content":"住院资料摘要草稿","citation_keys":["inpatient_record:REC-1:2"]}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": answer},
			}},
		})
	}))
	defer server.Close()

	generator, err := NewModelGenerator(ModelConfig{
		Enabled: true, BaseURL: server.URL + "/v1", APIKey: "model-test-key",
		Model: "record-model", Provider: "openai-compatible", Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := generator.Generate(t.Context(), biz.GenerationInput{
		TaskID: "TASK-1", Goal: "总结住院资料", Draft: true,
		DataJSON: `{"records":[{"record_id":"REC-1","title":"出院小结"}]}`,
		Evidence: []biz.EvidenceRef{{
			Type: "inpatient_record", ID: "REC-1", Version: 2, Field: "record",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Content != "住院资料摘要草稿" ||
		len(result.Citations) != 1 ||
		result.Citations[0].ID != "REC-1" {
		t.Fatalf("model result=%+v", result)
	}
	if requestBody["model"] != "record-model" {
		t.Fatalf("model request=%+v", requestBody)
	}
}

func TestModelGeneratorRejectsCitationNotBackedByInputEvidence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		answer := `{"content":"试图引用不存在资料","citation_keys":["document:DOC-404:9"]}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": answer},
			}},
		})
	}))
	defer server.Close()
	generator, err := NewModelGenerator(ModelConfig{
		Enabled: true, BaseURL: server.URL + "/v1", APIKey: "model-test-key",
		Model: "record-model", Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = generator.Generate(t.Context(), biz.GenerationInput{
		TaskID: "TASK-2", DataJSON: `{}`,
		Evidence: []biz.EvidenceRef{{
			Type: "document", ID: "DOC-1", Version: 1,
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "citation") {
		t.Fatalf("unexpected citation error=%v", err)
	}
}

func TestNewModelGeneratorRejectsMissingConfiguration(t *testing.T) {
	_, err := NewModelGenerator(ModelConfig{Enabled: true})
	if err == nil {
		t.Fatal("enabled model configuration without endpoint must fail")
	}
}
