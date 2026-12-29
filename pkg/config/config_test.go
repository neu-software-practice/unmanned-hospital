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
	t.Setenv("MEDICALRECORDASSISTANT_ADDR", "medicalrecordassistant:8885")
	t.Setenv("MEDICALRECORDAGENT_ADDR", "medicalrecordagent:8886")
	t.Setenv("MEDICALRECORDAGENT_CREDENTIAL_SECRET", "agent-credential-test")
	t.Setenv("MEDICALRECORDAGENT_AUTHORITY_URL", "https://accounts.example/internal")
	t.Setenv("MEDICALRECORDAGENT_AUTHORITY_TOKEN", "authority-service-token")
	t.Setenv("MEDICALRECORDAGENT_AUTHORITY_TIMEOUT_MS", "1500")
	t.Setenv("MEDICALRECORDAGENT_KAFKA_GROUP_ID", "hospital-medicalrecordagent-test")
	t.Setenv("MEDICALRECORDAGENT_L3_COMPLIANCE_URL", "https://compliance.example/internal")
	t.Setenv("MEDICALRECORDAGENT_L3_COMPLIANCE_TOKEN", "compliance-service-token")
	t.Setenv("MEDICALRECORDAGENT_L3_COMPLIANCE_TIMEOUT_MS", "2500")
	t.Setenv("MEDICALRECORDAGENT_RUN_MODE", "control")
	t.Setenv("MEDICALRECORDAGENT_WORKER_CONCURRENCY", "8")
	t.Setenv("MEDICALRECORDAGENT_MAX_ACTIVE_TASKS_PER_AUTHORIZATION", "12")
	t.Setenv("MEDICALRECORDAGENT_MAX_TASK_RETRIES", "4")
	t.Setenv("MEDICALRECORDAGENT_MAX_MODEL_TOKENS_PER_TASK", "12000")
	t.Setenv("MEDICALRECORDAGENT_MODEL_INPUT_COST_MICROS_PER_MILLION_TOKENS", "10000000")
	t.Setenv("MEDICALRECORDAGENT_MODEL_OUTPUT_COST_MICROS_PER_MILLION_TOKENS", "30000000")
	t.Setenv("MEDICALRECORDAGENT_MAX_MODEL_COST_MICROS_PER_TASK", "250000")
	t.Setenv("MEDICALRECORDAGENT_MODEL_ENABLED", "true")
	t.Setenv("MEDICALRECORDAGENT_MODEL_BASE_URL", "https://agent-model.example/v1")
	t.Setenv("MEDICALRECORDAGENT_MODEL_API_KEY", "agent-model-key")
	t.Setenv("MEDICALRECORDAGENT_MODEL_NAME", "agent-model")
	t.Setenv("MEDICALRECORDAGENT_MODEL_TIMEOUT_MS", "40000")
	t.Setenv("RECORD_IMPORT_TOKEN", "record-import-test")
	t.Setenv("MEDICALRECORDASSISTANT_IMPORT_TOKEN", "medicalrecordassistant-import-test")
	t.Setenv("MEDICALRECORDASSISTANT_LLM_ENABLED", "true")
	t.Setenv("MEDICALRECORDASSISTANT_LLM_BASE_URL", "https://llm.example/v1")
	t.Setenv("MEDICALRECORDASSISTANT_LLM_API_KEY", "doc-llm-key")
	t.Setenv("MEDICALRECORDASSISTANT_LLM_MODEL", "doc-model")
	t.Setenv("MEDICALRECORDASSISTANT_LLM_TIMEOUT_MS", "45000")
	t.Setenv("MEDICALRECORDASSISTANT_QC_LLM_ENABLED", "true")
	t.Setenv("MEDICALRECORDASSISTANT_QC_LLM_BASE_URL", "https://qc.example/v1")
	t.Setenv("MEDICALRECORDASSISTANT_QC_LLM_API_KEY", "qc-llm-key")
	t.Setenv("MEDICALRECORDASSISTANT_QC_LLM_MODEL", "qc-model")
	t.Setenv("MEDICALRECORDASSISTANT_QC_LLM_TIMEOUT_MS", "50000")
	t.Setenv("MEDICALRECORDASSISTANT_EXTERNAL_ADAPTERS_JSON", `[{"domain":"laboratory"}]`)
	t.Setenv("TRIAGE_HTTP_URL", "http://ai-triage:8890")
	t.Setenv("TRIAGE_INTERNAL_TOKEN", "test-triage-token")

	wantBrokers := []string{"kafka-a:9092", "kafka-b:9092"}

	gw := LoadGateway()
	if gw.JWTSecret != "test-jwt" || gw.ConsultAddr != "consult:8881" || gw.HTTPAddr != ":8080" ||
		gw.MedicalRecordAssistantAddr != "medicalrecordassistant:8885" ||
		gw.MedicalRecordAgentAddr != "medicalrecordagent:8886" ||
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
	if rec.RPCAddr != ":1234" || !strings.Contains(rec.MySQLDSN, "/hospital_record?") || !slices.Equal(rec.KafkaBrokers, wantBrokers) || rec.KafkaGroupID != "hospital-record" || rec.MedicalRecordAssistantImportToken != "medicalrecordassistant-import-test" {
		t.Fatalf("unexpected record config: %+v", rec)
	}
	assistant := LoadMedicalRecordAssistant()
	if assistant.RPCAddr != ":1234" || assistant.OpsAddr != ":6065" || !strings.Contains(assistant.MySQLDSN, "/hospital_medicalrecordassistant?") || assistant.RecordAddr != "127.0.0.1:8884" || assistant.RecordImportToken != "record-import-test" ||
		assistant.AgentCredentialSecret != "agent-credential-test" ||
		!assistant.LLMEnabled || assistant.LLMBaseURL != "https://llm.example/v1" || assistant.LLMAPIKey != "doc-llm-key" || assistant.LLMModel != "doc-model" || assistant.LLMTimeoutMS != 45000 ||
		!assistant.QCEnabled || assistant.QCBaseURL != "https://qc.example/v1" || assistant.QCAPIKey != "qc-llm-key" || assistant.QCModel != "qc-model" || assistant.QCTimeoutMS != 50000 ||
		assistant.ExternalAdaptersJSON != `[{"domain":"laboratory"}]` ||
		assistant.QCBaseURL == assistant.LLMBaseURL || assistant.QCAPIKey == assistant.LLMAPIKey {
		t.Fatalf("unexpected medicalrecordassistant config: %+v", assistant)
	}
	agent := LoadMedicalRecordAgent()
	if agent.RPCAddr != ":1234" || agent.OpsAddr != ":6066" ||
		!strings.Contains(agent.MySQLDSN, "/hospital_medicalrecordagent?") ||
		agent.MedicalRecordAssistantAddr != "medicalrecordassistant:8885" ||
		agent.CredentialSecret != "agent-credential-test" ||
		agent.AuthorityURL != "https://accounts.example/internal" ||
		agent.AuthorityToken != "authority-service-token" ||
		agent.AuthorityTimeoutMS != 1500 ||
		!slices.Equal(agent.KafkaBrokers, wantBrokers) ||
		agent.KafkaGroupID != "hospital-medicalrecordagent-test" ||
		agent.L3ComplianceURL != "https://compliance.example/internal" ||
		agent.L3ComplianceToken != "compliance-service-token" ||
		agent.L3ComplianceTimeoutMS != 2500 ||
		agent.RunMode != "control" ||
		agent.WorkerConcurrency != 8 ||
		agent.MaxActiveTasksPerAuthorization != 12 ||
		agent.MaxTaskRetries != 4 ||
		agent.MaxModelTokensPerTask != 12000 ||
		agent.ModelInputCostMicrosPerMillionTokens != 10000000 ||
		agent.ModelOutputCostMicrosPerMillionTokens != 30000000 ||
		agent.MaxModelCostMicrosPerTask != 250000 ||
		!agent.ModelEnabled ||
		agent.ModelBaseURL != "https://agent-model.example/v1" ||
		agent.ModelAPIKey != "agent-model-key" ||
		agent.ModelName != "agent-model" ||
		agent.ModelTimeoutMS != 40000 {
		t.Fatalf("unexpected medicalrecordagent config: %+v", agent)
	}
	t.Setenv("MEDICALRECORDASSISTANT_LLM_ENABLED", "")
	if LoadMedicalRecordAssistant().LLMEnabled {
		t.Fatal("medicalrecordassistant LLM must be disabled by default")
	}
	t.Setenv("MEDICALRECORDASSISTANT_QC_LLM_ENABLED", "")
	if LoadMedicalRecordAssistant().QCEnabled {
		t.Fatal("medicalrecordassistant QC model must be disabled independently by default")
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

func TestGatewayDefaultRateLimitAllowsAdministrationInitializationBurst(t *testing.T) {
	t.Setenv("GATEWAY_RATE_LIMIT_RATE", "")
	t.Setenv("GATEWAY_RATE_LIMIT_BURST", "")

	gateway := LoadGateway()
	if gateway.RateLimitRate < 20 || gateway.RateLimitBurst < 40 {
		t.Fatalf("gateway defaults rate=%d burst=%d, want at least 20/40 for management initialization",
			gateway.RateLimitRate, gateway.RateLimitBurst)
	}
}

func TestMedicalRecordAssistantKeepsNewDatabaseIdentityWithLegacyApplicationSettings(t *testing.T) {
	t.Setenv("MYSQL_DSN", "")
	t.Setenv("MEDICALRECORDASSISTANT_MYSQL_DSN", "")
	t.Setenv("CASEASSISTANT_MYSQL_DSN", "legacy:secret@tcp(mysql:3306)/hospital_caseassistant")
	t.Setenv("MEDICALRECORDASSISTANT_ADDR", "")
	t.Setenv("CASEASSISTANT_ADDR", "caseassistant:8885")
	t.Setenv("RECORD_IMPORT_TOKEN", "")
	t.Setenv("CASEASSISTANT_INTERNAL_TOKEN", "legacy-import-token")
	t.Setenv("MEDICALRECORDASSISTANT_IMPORT_TOKEN", "legacy-import-token")
	t.Setenv("MEDICALRECORDASSISTANT_LLM_ENABLED", "")
	t.Setenv("CASEASSISTANT_LLM_ENABLED", "true")
	t.Setenv("MEDICALRECORDASSISTANT_LLM_BASE_URL", "")
	t.Setenv("CASEASSISTANT_LLM_BASE_URL", "https://legacy-model.example/v1")
	t.Setenv("MEDICALRECORDASSISTANT_LLM_API_KEY", "")
	t.Setenv("CASEASSISTANT_LLM_API_KEY", "legacy-model-key")
	t.Setenv("MEDICALRECORDASSISTANT_LLM_MODEL", "")
	t.Setenv("CASEASSISTANT_LLM_MODEL", "legacy-model")
	t.Setenv("MEDICALRECORDASSISTANT_LLM_TIMEOUT_MS", "")
	t.Setenv("CASEASSISTANT_LLM_TIMEOUT_MS", "41000")

	gateway := LoadGateway()
	if gateway.MedicalRecordAssistantAddr != "caseassistant:8885" {
		t.Fatalf("gateway assistant addr=%q", gateway.MedicalRecordAssistantAddr)
	}
	record := LoadRecord()
	if record.MedicalRecordAssistantImportToken != "legacy-import-token" {
		t.Fatalf("record import token=%q", record.MedicalRecordAssistantImportToken)
	}
	assistant := LoadMedicalRecordAssistant()
	if assistant.MySQLDSN != "medicalrecordassistant:hospital-medicalrecordassistant-local@tcp(127.0.0.1:3306)/hospital_medicalrecordassistant?parseTime=true&charset=utf8mb4" ||
		assistant.RecordImportToken != "legacy-import-token" ||
		!assistant.LLMEnabled ||
		assistant.LLMBaseURL != "https://legacy-model.example/v1" ||
		assistant.LLMAPIKey != "legacy-model-key" ||
		assistant.LLMModel != "legacy-model" ||
		assistant.LLMTimeoutMS != 41000 {
		t.Fatalf("legacy medicalrecordassistant config=%+v", assistant)
	}
}

func TestMedicalRecordAssistantRequiresExplicitNewDSNWhenLegacyDSNIsSet(t *testing.T) {
	t.Setenv("MYSQL_DSN", "")
	t.Setenv("MEDICALRECORDASSISTANT_MYSQL_DSN", "")
	t.Setenv("CASEASSISTANT_MYSQL_DSN", "legacy:secret@tcp(mysql:3306)/hospital_caseassistant")
	if !MedicalRecordAssistantDSNNeedsRewrite() {
		t.Fatal("legacy-only DSN must require an explicit new database identity")
	}
	t.Setenv("MYSQL_DSN", "medicalrecordassistant:secret@tcp(mysql:3306)/hospital_medicalrecordassistant")
	if MedicalRecordAssistantDSNNeedsRewrite() {
		t.Fatal("explicit new DSN must not be reported as requiring rewrite")
	}
}
