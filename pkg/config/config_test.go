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
	t.Setenv("TRIAGE_HTTP_URL", "http://ai-triage:8890")
	t.Setenv("TRIAGE_INTERNAL_TOKEN", "test-triage-token")

	wantBrokers := []string{"kafka-a:9092", "kafka-b:9092"}

	gw := LoadGateway()
	if gw.JWTSecret != "test-jwt" || gw.ConsultAddr != "consult:8881" || gw.HTTPAddr != ":8080" ||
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
	if rec.RPCAddr != ":1234" || !strings.Contains(rec.MySQLDSN, "/hospital_record?") || !slices.Equal(rec.KafkaBrokers, wantBrokers) || rec.KafkaGroupID != "hospital-record" {
		t.Fatalf("unexpected record config: %+v", rec)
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
