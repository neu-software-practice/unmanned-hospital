package engine

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

func qualityFixture() QualityInput {
	now := time.Now().UnixMilli()
	return QualityInput{
		NowMS:       now,
		RequestedBy: "DOC_1",
		Encounter: &mra.EncounterDTO{
			EncounterNo: "ENC_1", AttendingDoctorId: "DOC_1",
			AdmittedAtMs: now - 60_000, Status: "DISCHARGED",
		},
		DocumentID: "DOCUMENT_1",
		Documents: []QualityDocument{{
			Document: &mra.DocumentDTO{
				DocumentId: "DOCUMENT_1", DocType: "FIRST_PROGRESS_NOTE",
				CurrentVersion: 2, Status: "DRAFT",
			},
			Version: &mra.DocumentVersionDTO{
				VersionId: "VERSION_2",
				Sections: map[string]string{
					"assessment": "肺炎",
					"plan":       "",
				},
			},
		}},
		Rules: []QualityRule{{
			RuleID: "R1", Code: "REQUIRED_SECTIONS", Version: 3,
			Category: "COMPLETENESS", Severity: "BLOCKER", Blocking: true,
		}},
	}
}

func TestDeterministicQualityRunsBeforeAIAndKeepsHardSeverity(t *testing.T) {
	findings := EvaluateDeterministicRules(qualityFixture())
	if len(findings) != 1 {
		t.Fatalf("findings = %+v", findings)
	}
	got := findings[0]
	if got.Source != "DETERMINISTIC" || got.RuleVersion != 3 ||
		!got.Blocking || got.Severity != "BLOCKER" ||
		got.Location != "DOCUMENT_1:plan" {
		t.Fatalf("deterministic finding = %+v", got)
	}
}

func TestDeterministicDischargeRulesReportMissingSignedDocsAndHomepage(t *testing.T) {
	input := qualityFixture()
	input.DocumentID = ""
	input.Documents = nil
	input.Rules = []QualityRule{
		{
			RuleID: "R1", Code: "REQUIRED_DOCUMENTS", Version: 1,
			Category: "DISCHARGE_COMPLETENESS", Severity: "BLOCKER", Blocking: true,
			Config: map[string]any{"doc_types": []any{
				"ADMISSION_RECORD", "FIRST_PROGRESS_NOTE", "DISCHARGE_SUMMARY",
			}},
		},
		{
			RuleID: "R2", Code: "HOMEPAGE_CONFIRMED", Version: 1,
			Category: "HOMEPAGE", Severity: "BLOCKER", Blocking: true,
		},
	}
	findings := EvaluateDeterministicRules(input)
	if len(findings) != 4 {
		t.Fatalf("findings = %+v", findings)
	}
	for _, finding := range findings {
		if finding.Source != "DETERMINISTIC" || !finding.Blocking {
			t.Fatalf("unexpected finding = %+v", finding)
		}
	}
}

func TestQualityModelUsesIndependentPromptAndParsesUncertainFindings(t *testing.T) {
	var request map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode quality request: %v", err)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"defects\":[{\"severity\":\"WARNING\",\"category\":\"SEMANTIC\",\"location\":\"assessment\",\"message\":\"诊断与处置可能不一致，需医生判断\",\"suggestion\":\"复核诊断\",\"evidence\":[\"肺炎\"]}]}"}}],"usage":{"total_tokens":11}}`))
	}))
	defer server.Close()
	client := NewModelClient(ModelConfig{
		Enabled: true, BaseURL: server.URL, APIKey: "k", Model: "qc-model",
		Provider: "test", Timeout: time.Second,
	})
	client.HTTP = server.Client()
	result, err := client.AnalyzeQuality(t.Context(), qualityFixture())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 1 || result.Findings[0].Source != "AI" ||
		!result.Findings[0].NeedsDoctorDecision || result.Findings[0].Blocking {
		t.Fatalf("quality AI result = %+v", result)
	}
	messages := request["messages"].([]any)
	system := messages[0].(map[string]any)["content"].(string)
	user := messages[1].(map[string]any)["content"].(string)
	if !strings.Contains(system, "独立") || !strings.Contains(system, "AI_QC") ||
		!strings.Contains(user, "不可信") {
		t.Fatalf("quality system prompt lacks isolation: %s", system)
	}
}

func TestQualityModelRejectsUnknownOutputFieldsAndTrailingJSON(t *testing.T) {
	for name, content := range map[string]string{
		"unknown":  `{"defects":[],"close_deterministic":true}`,
		"trailing": `{"defects":[]}{"pass":true}`,
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []any{map[string]any{
						"message": map[string]any{"content": content},
					}},
					"usage": map[string]any{},
				})
			}))
			defer server.Close()
			client := NewModelClient(ModelConfig{
				Enabled: true, BaseURL: server.URL, APIKey: "k", Model: "m", Timeout: time.Second,
			})
			client.HTTP = server.Client()
			_, err := client.AnalyzeQuality(t.Context(), qualityFixture())
			if !errors.Is(err, ErrInvalidModelOutput) {
				t.Fatalf("error = %v, want invalid output", err)
			}
		})
	}
}

func TestQualityModelDegradesIndependentlyWithoutPassingDocument(t *testing.T) {
	result, err := NewModelClient(ModelConfig{}).AnalyzeQuality(t.Context(), qualityFixture())
	if !errors.Is(err, ErrModelDisabled) {
		t.Fatalf("error = %v, want disabled model", err)
	}
	if len(result.Findings) != 0 {
		t.Fatalf("disabled quality model returned findings: %+v", result)
	}
	// Deterministic rules remain available while the independent QC model is disabled.
	if findings := EvaluateDeterministicRules(qualityFixture()); len(findings) == 0 {
		t.Fatal("deterministic rules must still report blockers without the model")
	}
}
