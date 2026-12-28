// Package config owns the environment contract for application processes.
package config

import (
	"os"
	"strconv"
	"strings"
)

type GatewayConfig struct {
	DispenserToken, LabToken, PharmacyToken            string
	HTTPAddr, AdminAddr, OpsAddr                       string
	JWTSecret, AdminToken, MediaDir                    string
	ConsultAddr, PharmacyAddr, BillingAddr, RecordAddr string
	MedicalRecordAssistantAddr                         string
	MedicalRecordAgentAddr                             string
	TriageHTTPURL, TriageInternalToken                 string
	ScheduleAdminUsername, ScheduleAdminPasswordHash   string
	RateLimitRate, RateLimitBurst, ConsultMaxInFlight  int
}

type ConsultConfig struct {
	RPCAddr, OpsAddr                      string
	MediaDir                              string
	LLMBaseURL, LLMAPIKey, LLMModel       string
	RedisAddr                             string
	KafkaBrokers                          []string
	PharmacyAddr, BillingAddr, RecordAddr string
}

type PharmacyConfig struct {
	RPCAddr, OpsAddr string
	MySQLDSN         string
	RedisAddr        string
}

type BillingConfig struct {
	RPCAddr, OpsAddr string
	MySQLDSN         string
	KafkaBrokers     []string
	PharmacyAddr     string
	PayMockBaseURL   string
}

type RecordConfig struct {
	RPCAddr, OpsAddr                  string
	MySQLDSN                          string
	KafkaBrokers                      []string
	KafkaGroupID                      string
	MedicalRecordAssistantImportToken string
}

type MedicalRecordAssistantConfig struct {
	RPCAddr, OpsAddr      string
	MySQLDSN              string
	RecordAddr            string
	PharmacyAddr          string
	BillingAddr           string
	RecordImportToken     string
	TriageHTTPURL         string
	TriageInternalToken   string
	ExamSchedulingURL     string
	ExamSchedulingToken   string
	KafkaBrokers          []string
	LLMEnabled            bool
	LLMBaseURL            string
	LLMAPIKey             string
	LLMModel              string
	LLMTimeoutMS          int
	QCEnabled             bool
	QCBaseURL             string
	QCAPIKey              string
	QCModel               string
	QCTimeoutMS           int
	AgentCredentialSecret string
	ExternalAdaptersJSON  string
}

type MedicalRecordAgentConfig struct {
	RPCAddr                               string
	OpsAddr                               string
	MySQLDSN                              string
	MedicalRecordAssistantAddr            string
	CredentialSecret                      string
	AuthorityURL                          string
	AuthorityToken                        string
	AuthorityTimeoutMS                    int
	KafkaBrokers                          []string
	KafkaGroupID                          string
	L3ComplianceURL                       string
	L3ComplianceToken                     string
	L3ComplianceTimeoutMS                 int
	RunMode                               string
	WorkerConcurrency                     int
	MaxActiveTasksPerAuthorization        int
	MaxTaskRetries                        int
	MaxModelTokensPerTask                 int64
	ModelInputCostMicrosPerMillionTokens  int64
	ModelOutputCostMicrosPerMillionTokens int64
	MaxModelCostMicrosPerTask             int64
	ModelEnabled                          bool
	ModelBaseURL                          string
	ModelAPIKey                           string
	ModelName                             string
	ModelTimeoutMS                        int
}

type PayMockConfig struct {
	HTTPAddr string
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envAlias(primary, legacy, fallback string) string {
	if value := os.Getenv(primary); value != "" {
		return value
	}
	return env(legacy, fallback)
}

func envAliases(keys ...string) string {
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}

func kafkaBrokers() []string {
	var brokers []string
	for _, broker := range strings.Split(env("KAFKA_BROKERS", "127.0.0.1:9092"), ",") {
		if addr := strings.TrimSpace(broker); addr != "" {
			brokers = append(brokers, addr)
		}
	}
	return brokers
}

// MySQLDSN returns MYSQL_DSN if explicitly set, or the local development DSN for service.
func MySQLDSN(service string) string {
	return env("MYSQL_DSN", service+":hospital-"+service+"-local@tcp(127.0.0.1:3306)/hospital_"+service+"?parseTime=true&charset=utf8mb4")
}

func mysqlDSNAliases(service string, keys ...string) string {
	if value := envAliases(append([]string{"MYSQL_DSN"}, keys...)...); value != "" {
		return value
	}
	return service + ":hospital-" + service + "-local@tcp(127.0.0.1:3306)/hospital_" + service + "?parseTime=true&charset=utf8mb4"
}

// MedicalRecordAssistantDSNNeedsRewrite reports a legacy-only database
// override. The service must not silently fall back to an unrelated database
// after the rename migration moves its tables.
func MedicalRecordAssistantDSNNeedsRewrite() bool {
	return envAliases("MYSQL_DSN", "MEDICALRECORDASSISTANT_MYSQL_DSN") == "" &&
		strings.TrimSpace(os.Getenv("CASEASSISTANT_MYSQL_DSN")) != ""
}

func envInt(key string, fallback int) int {
	return envIntAlias(key, "", fallback)
}

func envIntAlias(primary, legacy string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(primary))
	if raw == "" && legacy != "" {
		raw = strings.TrimSpace(os.Getenv(legacy))
	}
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return fallback
	}
	return v
}

func envBool(key string) bool {
	return envBoolAlias(key, "")
}

func envBoolAlias(primary, legacy string) bool {
	raw := strings.TrimSpace(os.Getenv(primary))
	if raw == "" && legacy != "" {
		raw = strings.TrimSpace(os.Getenv(legacy))
	}
	value, err := strconv.ParseBool(raw)
	return err == nil && value
}

func LoadGateway() GatewayConfig {
	return GatewayConfig{
		HTTPAddr:       env("HTTP_ADDR", ":8080"),
		AdminAddr:      env("ADMIN_ADDR", ":8090"),
		OpsAddr:        env("OPS_ADDR", ":6060"),
		JWTSecret:      os.Getenv("JWT_SECRET"),
		AdminToken:     os.Getenv("ADMIN_TOKEN"),
		DispenserToken: os.Getenv("DISPENSER_TOKEN"),
		LabToken:       os.Getenv("LAB_TOKEN"),
		PharmacyToken:  os.Getenv("PHARMACY_TOKEN"),
		MediaDir:       env("MEDIA_DIR", "./data/hospital-media"),
		ConsultAddr:    env("CONSULT_ADDR", "127.0.0.1:8881"),
		PharmacyAddr:   env("PHARMACY_ADDR", "127.0.0.1:8882"),
		BillingAddr:    env("BILLING_ADDR", "127.0.0.1:8883"),
		RecordAddr:     env("RECORD_ADDR", "127.0.0.1:8884"),
		MedicalRecordAssistantAddr: envAlias(
			"MEDICALRECORDASSISTANT_ADDR", "CASEASSISTANT_ADDR", "127.0.0.1:8885",
		),
		MedicalRecordAgentAddr:    env("MEDICALRECORDAGENT_ADDR", "127.0.0.1:8886"),
		TriageHTTPURL:             os.Getenv("TRIAGE_HTTP_URL"),
		TriageInternalToken:       os.Getenv("TRIAGE_INTERNAL_TOKEN"),
		ScheduleAdminUsername:     os.Getenv("SCHEDULE_ADMIN_USERNAME"),
		ScheduleAdminPasswordHash: os.Getenv("SCHEDULE_ADMIN_PASSWORD_HASH"),
		RateLimitRate:             envInt("GATEWAY_RATE_LIMIT_RATE", 20),
		RateLimitBurst:            envInt("GATEWAY_RATE_LIMIT_BURST", 40),
		ConsultMaxInFlight:        envInt("GATEWAY_CONSULT_MAX_IN_FLIGHT", 200),
	}
}

func LoadConsult() ConsultConfig {
	return ConsultConfig{
		RPCAddr:      env("RPC_ADDR", ":8881"),
		OpsAddr:      env("OPS_ADDR", ":6061"),
		MediaDir:     env("MEDIA_DIR", "./data/hospital-media"),
		LLMBaseURL:   os.Getenv("LLM_BASE_URL"),
		LLMAPIKey:    os.Getenv("LLM_API_KEY"),
		LLMModel:     os.Getenv("LLM_MODEL"),
		RedisAddr:    env("REDIS_ADDR", "127.0.0.1:6379"),
		KafkaBrokers: kafkaBrokers(),
		PharmacyAddr: env("PHARMACY_ADDR", "127.0.0.1:8882"),
		BillingAddr:  env("BILLING_ADDR", "127.0.0.1:8883"),
		RecordAddr:   env("RECORD_ADDR", "127.0.0.1:8884"),
	}
}

func LoadPharmacy() PharmacyConfig {
	return PharmacyConfig{
		RPCAddr:   env("RPC_ADDR", ":8882"),
		OpsAddr:   env("OPS_ADDR", ":6062"),
		MySQLDSN:  MySQLDSN("pharmacy"),
		RedisAddr: env("REDIS_ADDR", "127.0.0.1:6379"),
	}
}

func LoadBilling() BillingConfig {
	return BillingConfig{
		RPCAddr:        env("RPC_ADDR", ":8883"),
		OpsAddr:        env("OPS_ADDR", ":6063"),
		MySQLDSN:       MySQLDSN("billing"),
		KafkaBrokers:   kafkaBrokers(),
		PharmacyAddr:   env("PHARMACY_ADDR", "127.0.0.1:8882"),
		PayMockBaseURL: env("PAY_MOCK_BASE_URL", "http://127.0.0.1:9080"),
	}
}

func LoadRecord() RecordConfig {
	return RecordConfig{
		RPCAddr:      env("RPC_ADDR", ":8884"),
		OpsAddr:      env("OPS_ADDR", ":6064"),
		MySQLDSN:     MySQLDSN("record"),
		KafkaBrokers: kafkaBrokers(),
		KafkaGroupID: env("KAFKA_GROUP_ID", "hospital-record"),
		MedicalRecordAssistantImportToken: envAliases(
			"MEDICALRECORDASSISTANT_IMPORT_TOKEN",
			"CASEASSISTANT_IMPORT_TOKEN",
			"CASEASSISTANT_INTERNAL_TOKEN",
		),
	}
}

func LoadMedicalRecordAssistant() MedicalRecordAssistantConfig {
	return MedicalRecordAssistantConfig{
		RPCAddr: env("RPC_ADDR", ":8885"),
		OpsAddr: env("OPS_ADDR", ":6065"),
		MySQLDSN: mysqlDSNAliases(
			"medicalrecordassistant",
			"MEDICALRECORDASSISTANT_MYSQL_DSN",
		),
		RecordAddr:   env("RECORD_ADDR", "127.0.0.1:8884"),
		PharmacyAddr: env("PHARMACY_ADDR", "127.0.0.1:8882"),
		BillingAddr:  env("BILLING_ADDR", "127.0.0.1:8883"),
		RecordImportToken: envAliases(
			"RECORD_IMPORT_TOKEN",
			"MEDICALRECORDASSISTANT_INTERNAL_TOKEN",
			"CASEASSISTANT_INTERNAL_TOKEN",
		),
		TriageHTTPURL:       os.Getenv("TRIAGE_HTTP_URL"),
		TriageInternalToken: os.Getenv("TRIAGE_INTERNAL_TOKEN"),
		ExamSchedulingURL:   os.Getenv("EXAM_SCHEDULING_HTTP_URL"),
		ExamSchedulingToken: os.Getenv("EXAM_SCHEDULING_INTERNAL_TOKEN"),
		KafkaBrokers:        kafkaBrokers(),
		LLMEnabled: envBoolAlias(
			"MEDICALRECORDASSISTANT_LLM_ENABLED", "CASEASSISTANT_LLM_ENABLED",
		),
		LLMBaseURL: envAlias(
			"MEDICALRECORDASSISTANT_LLM_BASE_URL", "CASEASSISTANT_LLM_BASE_URL", "",
		),
		LLMAPIKey: envAlias(
			"MEDICALRECORDASSISTANT_LLM_API_KEY", "CASEASSISTANT_LLM_API_KEY", "",
		),
		LLMModel: envAlias(
			"MEDICALRECORDASSISTANT_LLM_MODEL", "CASEASSISTANT_LLM_MODEL", "",
		),
		LLMTimeoutMS: envIntAlias(
			"MEDICALRECORDASSISTANT_LLM_TIMEOUT_MS",
			"CASEASSISTANT_LLM_TIMEOUT_MS", 30000,
		),
		QCEnabled: envBoolAlias(
			"MEDICALRECORDASSISTANT_QC_LLM_ENABLED", "CASEASSISTANT_QC_LLM_ENABLED",
		),
		QCBaseURL: envAlias(
			"MEDICALRECORDASSISTANT_QC_LLM_BASE_URL", "CASEASSISTANT_QC_LLM_BASE_URL", "",
		),
		QCAPIKey: envAlias(
			"MEDICALRECORDASSISTANT_QC_LLM_API_KEY", "CASEASSISTANT_QC_LLM_API_KEY", "",
		),
		QCModel: envAlias(
			"MEDICALRECORDASSISTANT_QC_LLM_MODEL", "CASEASSISTANT_QC_LLM_MODEL", "",
		),
		QCTimeoutMS: envIntAlias(
			"MEDICALRECORDASSISTANT_QC_LLM_TIMEOUT_MS",
			"CASEASSISTANT_QC_LLM_TIMEOUT_MS", 30000,
		),
		AgentCredentialSecret: os.Getenv("MEDICALRECORDAGENT_CREDENTIAL_SECRET"),
		ExternalAdaptersJSON:  os.Getenv("MEDICALRECORDASSISTANT_EXTERNAL_ADAPTERS_JSON"),
	}
}

func LoadMedicalRecordAgent() MedicalRecordAgentConfig {
	return MedicalRecordAgentConfig{
		RPCAddr:  env("RPC_ADDR", ":8886"),
		OpsAddr:  env("OPS_ADDR", ":6066"),
		MySQLDSN: MySQLDSN("medicalrecordagent"),
		MedicalRecordAssistantAddr: env(
			"MEDICALRECORDASSISTANT_ADDR", "127.0.0.1:8885",
		),
		CredentialSecret:   os.Getenv("MEDICALRECORDAGENT_CREDENTIAL_SECRET"),
		AuthorityURL:       os.Getenv("MEDICALRECORDAGENT_AUTHORITY_URL"),
		AuthorityToken:     os.Getenv("MEDICALRECORDAGENT_AUTHORITY_TOKEN"),
		AuthorityTimeoutMS: envInt("MEDICALRECORDAGENT_AUTHORITY_TIMEOUT_MS", 3000),
		KafkaBrokers:       kafkaBrokers(),
		KafkaGroupID:       env("MEDICALRECORDAGENT_KAFKA_GROUP_ID", "hospital-medicalrecordagent"),
		L3ComplianceURL:    os.Getenv("MEDICALRECORDAGENT_L3_COMPLIANCE_URL"),
		L3ComplianceToken:  os.Getenv("MEDICALRECORDAGENT_L3_COMPLIANCE_TOKEN"),
		L3ComplianceTimeoutMS: envInt(
			"MEDICALRECORDAGENT_L3_COMPLIANCE_TIMEOUT_MS", 5000,
		),
		RunMode:           env("MEDICALRECORDAGENT_RUN_MODE", "all"),
		WorkerConcurrency: envInt("MEDICALRECORDAGENT_WORKER_CONCURRENCY", 1),
		MaxActiveTasksPerAuthorization: envInt(
			"MEDICALRECORDAGENT_MAX_ACTIVE_TASKS_PER_AUTHORIZATION", 20,
		),
		MaxTaskRetries: envInt("MEDICALRECORDAGENT_MAX_TASK_RETRIES", 3),
		MaxModelTokensPerTask: int64(envInt(
			"MEDICALRECORDAGENT_MAX_MODEL_TOKENS_PER_TASK", 16000,
		)),
		ModelInputCostMicrosPerMillionTokens: int64(envInt(
			"MEDICALRECORDAGENT_MODEL_INPUT_COST_MICROS_PER_MILLION_TOKENS", 0,
		)),
		ModelOutputCostMicrosPerMillionTokens: int64(envInt(
			"MEDICALRECORDAGENT_MODEL_OUTPUT_COST_MICROS_PER_MILLION_TOKENS", 0,
		)),
		MaxModelCostMicrosPerTask: int64(envInt(
			"MEDICALRECORDAGENT_MAX_MODEL_COST_MICROS_PER_TASK", 1000000,
		)),
		ModelEnabled:   envBool("MEDICALRECORDAGENT_MODEL_ENABLED"),
		ModelBaseURL:   os.Getenv("MEDICALRECORDAGENT_MODEL_BASE_URL"),
		ModelAPIKey:    os.Getenv("MEDICALRECORDAGENT_MODEL_API_KEY"),
		ModelName:      os.Getenv("MEDICALRECORDAGENT_MODEL_NAME"),
		ModelTimeoutMS: envInt("MEDICALRECORDAGENT_MODEL_TIMEOUT_MS", 30000),
	}
}

func LoadPayMock() PayMockConfig {
	return PayMockConfig{
		HTTPAddr: env("HTTP_ADDR", ":9080"),
	}
}
