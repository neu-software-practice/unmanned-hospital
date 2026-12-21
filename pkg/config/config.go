// Package config owns the environment contract for application processes.
package config

import (
	"os"
	"strings"
)

// Config contains only the settings used by the selected service.
// It may contain credentials. Never log the whole struct.
type Config struct {
	HTTPAddr, AdminAddr, RPCAddr, OpsAddr              string
	ConsultAddr, PharmacyAddr, BillingAddr, RecordAddr string
	MySQLDSN, RedisAddr                                string
	KafkaBrokers                                       []string
	KafkaGroupID                                       string
	PayMockBaseURL, MediaDir                           string
	JWTSecret, AdminToken                              string
	LLMBaseURL, LLMAPIKey, LLMModel                    string
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// Load uses host-side development defaults. Compose supplies container DNS names.
func Load(service string) Config {
	var c Config
	switch service {
	case "gateway":
		c.HTTPAddr = env("HTTP_ADDR", ":8080")
		c.AdminAddr = env("ADMIN_ADDR", ":8090")
		c.OpsAddr = env("OPS_ADDR", ":6060")
		c.JWTSecret = os.Getenv("JWT_SECRET")
		c.AdminToken = os.Getenv("ADMIN_TOKEN")
		c.ConsultAddr = env("CONSULT_ADDR", "127.0.0.1:8881")
	case "consult":
		c.RPCAddr = env("RPC_ADDR", ":8881")
		c.OpsAddr = env("OPS_ADDR", ":6061")
		c.LLMBaseURL = os.Getenv("LLM_BASE_URL")
		c.LLMAPIKey = os.Getenv("LLM_API_KEY")
		c.LLMModel = os.Getenv("LLM_MODEL")
	case "pharmacy":
		c.RPCAddr = env("RPC_ADDR", ":8882")
		c.OpsAddr = env("OPS_ADDR", ":6062")
	case "billing":
		c.RPCAddr = env("RPC_ADDR", ":8883")
		c.OpsAddr = env("OPS_ADDR", ":6063")
		c.PayMockBaseURL = env("PAY_MOCK_BASE_URL", "http://127.0.0.1:9080")
	case "record":
		c.RPCAddr = env("RPC_ADDR", ":8884")
		c.OpsAddr = env("OPS_ADDR", ":6064")
		c.KafkaGroupID = env("KAFKA_GROUP_ID", "hospital-record")
	case "pay-mock":
		c.HTTPAddr = env("HTTP_ADDR", ":9080")
	default:
		panic("unknown service: " + service)
	}
	if service == "gateway" || service == "consult" {
		c.MediaDir = env("MEDIA_DIR", "./data/hospital-media")
		c.BillingAddr = env("BILLING_ADDR", "127.0.0.1:8883")
		c.RecordAddr = env("RECORD_ADDR", "127.0.0.1:8884")
	}
	if service == "gateway" || service == "consult" || service == "billing" {
		c.PharmacyAddr = env("PHARMACY_ADDR", "127.0.0.1:8882")
	}
	if service == "pharmacy" || service == "billing" || service == "record" {
		c.MySQLDSN = env("MYSQL_DSN", service+":hospital-"+service+"-local@tcp(127.0.0.1:3306)/hospital_"+service+"?parseTime=true&charset=utf8mb4")
	}
	if service == "consult" || service == "pharmacy" {
		c.RedisAddr = env("REDIS_ADDR", "127.0.0.1:6379")
	}
	if service == "consult" || service == "billing" || service == "record" {
		for _, broker := range strings.Split(env("KAFKA_BROKERS", "127.0.0.1:9092"), ",") {
			if addr := strings.TrimSpace(broker); addr != "" {
				c.KafkaBrokers = append(c.KafkaBrokers, addr)
			}
		}
	}
	return c
}
