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
	CaseAssistantAddr                                  string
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
	RPCAddr, OpsAddr         string
	MySQLDSN                 string
	KafkaBrokers             []string
	KafkaGroupID             string
	CaseAssistantImportToken string
}

type CaseAssistantConfig struct {
	RPCAddr, OpsAddr  string
	MySQLDSN          string
	RecordAddr        string
	PharmacyAddr      string
	BillingAddr       string
	RecordImportToken string
	KafkaBrokers      []string
	LLMEnabled        bool
	LLMBaseURL        string
	LLMAPIKey         string
	LLMModel          string
	LLMTimeoutMS      int
	QCEnabled         bool
	QCBaseURL         string
	QCAPIKey          string
	QCModel           string
	QCTimeoutMS       int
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

func envInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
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
	value, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(key)))
	return err == nil && value
}

func LoadGateway() GatewayConfig {
	return GatewayConfig{
		HTTPAddr:                  env("HTTP_ADDR", ":8080"),
		AdminAddr:                 env("ADMIN_ADDR", ":8090"),
		OpsAddr:                   env("OPS_ADDR", ":6060"),
		JWTSecret:                 os.Getenv("JWT_SECRET"),
		AdminToken:                os.Getenv("ADMIN_TOKEN"),
		DispenserToken:            os.Getenv("DISPENSER_TOKEN"),
		LabToken:                  os.Getenv("LAB_TOKEN"),
		PharmacyToken:             os.Getenv("PHARMACY_TOKEN"),
		MediaDir:                  env("MEDIA_DIR", "./data/hospital-media"),
		ConsultAddr:               env("CONSULT_ADDR", "127.0.0.1:8881"),
		PharmacyAddr:              env("PHARMACY_ADDR", "127.0.0.1:8882"),
		BillingAddr:               env("BILLING_ADDR", "127.0.0.1:8883"),
		RecordAddr:                env("RECORD_ADDR", "127.0.0.1:8884"),
		CaseAssistantAddr:         env("CASEASSISTANT_ADDR", "127.0.0.1:8885"),
		TriageHTTPURL:             os.Getenv("TRIAGE_HTTP_URL"),
		TriageInternalToken:       os.Getenv("TRIAGE_INTERNAL_TOKEN"),
		ScheduleAdminUsername:     os.Getenv("SCHEDULE_ADMIN_USERNAME"),
		ScheduleAdminPasswordHash: os.Getenv("SCHEDULE_ADMIN_PASSWORD_HASH"),
		RateLimitRate:             envInt("GATEWAY_RATE_LIMIT_RATE", 5),
		RateLimitBurst:            envInt("GATEWAY_RATE_LIMIT_BURST", 10),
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
		RPCAddr:                  env("RPC_ADDR", ":8884"),
		OpsAddr:                  env("OPS_ADDR", ":6064"),
		MySQLDSN:                 MySQLDSN("record"),
		KafkaBrokers:             kafkaBrokers(),
		KafkaGroupID:             env("KAFKA_GROUP_ID", "hospital-record"),
		CaseAssistantImportToken: os.Getenv("CASEASSISTANT_IMPORT_TOKEN"),
	}
}

func LoadCaseAssistant() CaseAssistantConfig {
	return CaseAssistantConfig{
		RPCAddr:           env("RPC_ADDR", ":8885"),
		OpsAddr:           env("OPS_ADDR", ":6065"),
		MySQLDSN:          MySQLDSN("caseassistant"),
		RecordAddr:        env("RECORD_ADDR", "127.0.0.1:8884"),
		PharmacyAddr:      env("PHARMACY_ADDR", "127.0.0.1:8882"),
		BillingAddr:       env("BILLING_ADDR", "127.0.0.1:8883"),
		RecordImportToken: os.Getenv("RECORD_IMPORT_TOKEN"),
		KafkaBrokers:      kafkaBrokers(),
		LLMEnabled:        envBool("CASEASSISTANT_LLM_ENABLED"),
		LLMBaseURL:        os.Getenv("CASEASSISTANT_LLM_BASE_URL"),
		LLMAPIKey:         os.Getenv("CASEASSISTANT_LLM_API_KEY"),
		LLMModel:          os.Getenv("CASEASSISTANT_LLM_MODEL"),
		LLMTimeoutMS:      envInt("CASEASSISTANT_LLM_TIMEOUT_MS", 30000),
		QCEnabled:         envBool("CASEASSISTANT_QC_LLM_ENABLED"),
		QCBaseURL:         os.Getenv("CASEASSISTANT_QC_LLM_BASE_URL"),
		QCAPIKey:          os.Getenv("CASEASSISTANT_QC_LLM_API_KEY"),
		QCModel:           os.Getenv("CASEASSISTANT_QC_LLM_MODEL"),
		QCTimeoutMS:       envInt("CASEASSISTANT_QC_LLM_TIMEOUT_MS", 30000),
	}
}

func LoadPayMock() PayMockConfig {
	return PayMockConfig{
		HTTPAddr: env("HTTP_ADDR", ":9080"),
	}
}
