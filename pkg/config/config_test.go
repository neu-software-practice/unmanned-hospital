package config

import (
	"slices"
	"strings"
	"testing"
)

func TestTypedServiceLoaders(t *testing.T) {
	t.Setenv("MYSQL_DSN", "")
	t.Setenv("KAFKA_BROKERS", " kafka-a:9092, kafka-b:9092 ")
	t.Setenv("JWT_SECRET", "test-jwt")
	t.Setenv("LLM_API_KEY", "test-llm")
	t.Setenv("RPC_ADDR", ":1234")
	t.Setenv("CONSULT_ADDR", "consult:8881")
	t.Setenv("CASEASSISTANT_ADDR", "caseassistant:8885")
	t.Setenv("RECORD_IMPORT_TOKEN", "record-import-test")
	t.Setenv("CASEASSISTANT_IMPORT_TOKEN", "caseassistant-import-test")
	t.Setenv("CASEASSISTANT_LLM_ENABLED", "true")
	t.Setenv("CASEASSISTANT_LLM_BASE_URL", "https://llm.example/v1")
	t.Setenv("CASEASSISTANT_LLM_API_KEY", "doc-llm-key")
	t.Setenv("CASEASSISTANT_LLM_MODEL", "doc-model")
	t.Setenv("CASEASSISTANT_LLM_TIMEOUT_MS", "45000")
	t.Setenv("CASEASSISTANT_QC_LLM_ENABLED", "true")
	t.Setenv("CASEASSISTANT_QC_LLM_BASE_URL", "https://qc.example/v1")
	t.Setenv("CASEASSISTANT_QC_LLM_API_KEY", "qc-llm-key")
	t.Setenv("CASEASSISTANT_QC_LLM_MODEL", "qc-model")
	t.Setenv("CASEASSISTANT_QC_LLM_TIMEOUT_MS", "50000")
	t.Setenv("TRIAGE_HTTP_URL", "http://ai-triage:8890")
	t.Setenv("TRIAGE_INTERNAL_TOKEN", "test-triage-token")

	wantBrokers := []string{"kafka-a:9092", "kafka-b:9092"}

	gw := LoadGateway()
	if gw.JWTSecret != "test-jwt" || gw.ConsultAddr != "consult:8881" || gw.HTTPAddr != ":8080" ||
		gw.CaseAssistantAddr != "caseassistant:8885" ||
		gw.TriageHTTPURL != "http://ai-triage:8890" || gw.TriageInternalToken != "test-triage-token" {
		t.Fatalf("unexpected gateway config: %+v", gw)
	}
	con := LoadConsult()
	if con.RPCAddr != ":1234" || con.LLMAPIKey != "test-llm" || con.RedisAddr != "127.0.0.1:6379" || !slices.Equal(con.KafkaBrokers, wantBrokers) {
		t.Fatalf("unexpected consult config: %+v", con)
	}
	ph := LoadPharmacy()
	if ph.RPCAddr != ":1234" || !strings.Contains(ph.MySQLDSN, "/hospital_pharmacy?") || ph.RedisAddr != "127.0.0.1:6379" {
		t.Fatalf("unexpected pharmacy config: %+v", ph)
	}
	bil := LoadBilling()
	if bil.RPCAddr != ":1234" || !strings.Contains(bil.MySQLDSN, "/hospital_billing?") || !slices.Equal(bil.KafkaBrokers, wantBrokers) {
		t.Fatalf("unexpected billing config: %+v", bil)
	}
	rec := LoadRecord()
	if rec.RPCAddr != ":1234" || !strings.Contains(rec.MySQLDSN, "/hospital_record?") || !slices.Equal(rec.KafkaBrokers, wantBrokers) || rec.KafkaGroupID != "hospital-record" || rec.CaseAssistantImportToken != "caseassistant-import-test" {
		t.Fatalf("unexpected record config: %+v", rec)
	}
	assistant := LoadCaseAssistant()
	if assistant.RPCAddr != ":1234" || assistant.OpsAddr != ":6065" || !strings.Contains(assistant.MySQLDSN, "/hospital_caseassistant?") || assistant.RecordAddr != "127.0.0.1:8884" || assistant.RecordImportToken != "record-import-test" ||
		!assistant.LLMEnabled || assistant.LLMBaseURL != "https://llm.example/v1" || assistant.LLMAPIKey != "doc-llm-key" || assistant.LLMModel != "doc-model" || assistant.LLMTimeoutMS != 45000 ||
		!assistant.QCEnabled || assistant.QCBaseURL != "https://qc.example/v1" || assistant.QCAPIKey != "qc-llm-key" || assistant.QCModel != "qc-model" || assistant.QCTimeoutMS != 50000 ||
		assistant.QCBaseURL == assistant.LLMBaseURL || assistant.QCAPIKey == assistant.LLMAPIKey {
		t.Fatalf("unexpected caseassistant config: %+v", assistant)
	}
	t.Setenv("CASEASSISTANT_LLM_ENABLED", "")
	if LoadCaseAssistant().LLMEnabled {
		t.Fatal("caseassistant LLM must be disabled by default")
	}
	t.Setenv("CASEASSISTANT_QC_LLM_ENABLED", "")
	if LoadCaseAssistant().QCEnabled {
		t.Fatal("caseassistant QC model must be disabled independently by default")
	}
	pm := LoadPayMock()
	if pm.HTTPAddr != ":9080" {
		t.Fatalf("unexpected pay-mock config: %+v", pm)
	}

	t.Setenv("MYSQL_DSN", "custom")
	if LoadRecord().MySQLDSN != "custom" || MySQLDSN("pharmacy") != "custom" {
		t.Fatal("MYSQL_DSN override ignored")
	}
}
