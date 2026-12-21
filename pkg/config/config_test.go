package config

import (
	"slices"
	"strings"
	"testing"
)

func TestServiceScope(t *testing.T) {
	t.Setenv("MYSQL_DSN", "")
	t.Setenv("KAFKA_BROKERS", " kafka-a:9092, kafka-b:9092 ")
	t.Setenv("JWT_SECRET", "test")
	t.Setenv("LLM_API_KEY", "test")
	t.Setenv("RPC_ADDR", ":1234")
	t.Setenv("CONSULT_ADDR", "consult:8881")
	for _, name := range []string{"gateway", "consult", "pharmacy", "billing", "record", "pay-mock"} {
		c := Load(name)
		db := name == "pharmacy" || name == "billing" || name == "record"
		if db && !strings.Contains(c.MySQLDSN, "/hospital_"+name+"?") || !db && c.MySQLDSN != "" {
			t.Errorf("%s: incorrect database scope", name)
		}
		if (c.JWTSecret != "") != (name == "gateway") || (c.LLMAPIKey != "") != (name == "consult") {
			t.Errorf("%s: incorrect credential scope", name)
		}
		if (c.RedisAddr != "") != (name == "consult" || name == "pharmacy") {
			t.Errorf("%s: incorrect Redis scope", name)
		}
		var want []string
		if name == "consult" || name == "billing" || name == "record" {
			want = []string{"kafka-a:9092", "kafka-b:9092"}
		}
		if !slices.Equal(c.KafkaBrokers, want) {
			t.Errorf("%s: incorrect Kafka brokers", name)
		}
	}
	if Load("consult").RPCAddr != ":1234" || Load("gateway").ConsultAddr != "consult:8881" {
		t.Fatal("listener and downstream overrides must be independent")
	}
	t.Setenv("MYSQL_DSN", "custom")
	if Load("record").MySQLDSN != "custom" {
		t.Fatal("MYSQL_DSN override ignored")
	}
}
