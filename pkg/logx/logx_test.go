package logx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/kitex/pkg/klog"
	"go.opentelemetry.io/otel/trace"
)

const (
	sampleCard = "6222020200112233445"
	maskedCard = "622202*********3445"
)

func TestRedactionAndFixedFields(t *testing.T) {
	const traceHex = "4bf92f3577b34da6a3ce929d0e0e4736"
	const spanHex = "1234567890123456"
	ctx := WithRequestID(remoteSpan(t, traceHex, spanHex), "req-1")

	var buf bytes.Buffer
	logger := New("billing", &buf)
	logger.InfoContext(ctx, "card "+sampleCard,
		"llm_api_key", "sk-secret",
		"phone", "13800138000",
		"id_card", "110101199001011234",
		"memo", "call 13912345678",
		"err", errors.New("card "+sampleCard),
		"trace_id", "override-attempt",
	)
	out := strings.TrimSpace(buf.String())
	if err := json.Unmarshal([]byte(out), &map[string]any{}); err != nil {
		t.Fatalf("invalid json: %v (%s)", err, out)
	}
	for _, leaked := range []string{"sk-secret", "13800138000", "13912345678", "110101199001011234", sampleCard, "override-attempt"} {
		if strings.Contains(out, leaked) {
			t.Fatalf("sensitive data leaked (%s): %s", leaked, out)
		}
	}
	for _, want := range []string{
		`"service":"billing"`,
		`"trace_id":"` + traceHex + `"`,
		`"span_id":"` + spanHex + `"`,
		`"request_id":"req-1"`,
		`"llm_api_key":"***"`,
		`"phone":"138****8000"`,
		`"id_card":"1****************4"`,
		`139****5678`,
		maskedCard,
		`+08:00`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %s in %s", want, out)
		}
	}
}

func TestAdaptersAndAccessLog(t *testing.T) {
	var buf bytes.Buffer
	SetDefault("gateway", &buf)
	hlog.Infof("hello hertz")
	klog.Info("phone 13800138000")
	Access(WithRequestID(context.Background(), "req-9"), "/v1/doctor/drugs/specs", 200, 12*time.Millisecond, "DOCTOR", "doc-1", "0")

	out := buf.String()
	if strings.Contains(out, "13800138000") || !strings.Contains(out, "138****8000") {
		t.Fatalf("klog redaction failed: %s", out)
	}
	for _, want := range []string{`"hello hertz"`, `"route":"/v1/doctor/drugs/specs"`, `"elapsed_ms":12`, `"err_code":"0"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %s in %s", want, out)
		}
	}
}

func remoteSpan(t *testing.T, traceHex, spanHex string) context.Context {
	t.Helper()
	tid, err := trace.TraceIDFromHex(traceHex)
	if err != nil {
		t.Fatal(err)
	}
	sid, err := trace.SpanIDFromHex(spanHex)
	if err != nil {
		t.Fatal(err)
	}
	return trace.ContextWithRemoteSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    tid,
		SpanID:     sid,
		TraceFlags: trace.FlagsSampled,
		Remote:     true,
	}))
}
