package obs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func TestInstallEmptyEndpointAndSamplerValidation(t *testing.T) {
	t.Setenv("OTEL_TRACES_SAMPLER", "")
	shutdown, err := Install(context.Background(), "gateway", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}

	t.Setenv("OTEL_TRACES_SAMPLER", "invalid_mode")
	if _, err := Install(context.Background(), "gateway", ""); err == nil || !strings.Contains(err.Error(), "OTEL_TRACES_SAMPLER") {
		t.Fatalf("expected sampler error, got %v", err)
	}

	t.Setenv("OTEL_TRACES_SAMPLER", "traceidratio")
	t.Setenv("OTEL_TRACES_SAMPLER_ARG", "1.5")
	if _, err := Install(context.Background(), "gateway", ""); err == nil {
		t.Fatal("expected out-of-range ratio error")
	}
}

func TestTraceparentRoundTripAndKitexMiddleware(t *testing.T) {
	prevTP := otel.GetTracerProvider()
	prevProp := otel.GetTextMapPropagator()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.AlwaysSample()))
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		_ = tp.Shutdown(context.Background())
		otel.SetTracerProvider(prevTP)
		otel.SetTextMapPropagator(prevProp)
	})

	var propagated string
	clientMW := ClientMiddleware("gateway")
	serverMW := ServerMiddleware("pharmacy")

	br := &baseRespStruct{BaseResp: &base.BaseResp{Code: 50301, Msg: "cache unavailable"}}
	res := &struct{ Success *baseRespStruct }{Success: br}

	var serverTraceID string
	ep := clientMW(func(ctx context.Context, req, resp any) error {
		propagated, _ = metainfo.GetPersistentValue(ctx, "traceparent")
		return serverMW(func(sctx context.Context, _, _ any) error {
			serverTraceID = trace.SpanContextFromContext(sctx).TraceID().String()
			return nil
		})(ctx, req, resp)
	})
	if err := ep(context.Background(), nil, res); err != nil {
		t.Fatal(err)
	}
	if _, ok := LinkFromTraceparent(propagated); !ok {
		t.Fatalf("invalid propagated traceparent: %q", propagated)
	}
	if !strings.Contains(propagated, serverTraceID) || serverTraceID == "" {
		t.Fatalf("server trace_id %q not propagated from %q", serverTraceID, propagated)
	}
}

type baseRespStruct struct{ BaseResp *base.BaseResp }

func (b *baseRespStruct) GetBaseResp() *base.BaseResp { return b.BaseResp }

func TestMetricsHandlerExportsHospitalMetrics(t *testing.T) {
	ObserveHTTP("/v1/doctor/drugs/specs", "200", 5*time.Millisecond)
	ObserveRPC("pharmacy", "QueryDrugSpecs", 0, 2*time.Millisecond)
	AddRateLimitRejected("rate")
	SetPharmacyBreakerOpen(true)
	SetPharmacyBreakerOpen(false)
	AddPharmacyCacheQuery("hit")
	AddPharmacyWarmup("ok")
	AddKafkaDLQ()
	AddMedicalRecordAgentOperation("reconciliation", "drift")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	Handler().ServeHTTP(rec, req)
	body := rec.Body.String()
	for _, metric := range []string{
		"hospital_process_up 1",
		"hospital_http_requests_total",
		"hospital_http_request_duration_seconds",
		"hospital_rpc_duration_seconds",
		"hospital_ratelimit_rejected_total",
		"hospital_pharmacy_cache_breaker_open",
		"hospital_pharmacy_cache_queries_total",
		"hospital_pharmacy_warmup_total",
		"hospital_kafka_dlq_total",
		"hospital_medicalrecordagent_operations_total",
	} {
		if !strings.Contains(body, metric) {
			t.Fatalf("missing metric %q in /metrics output", metric)
		}
	}
}
