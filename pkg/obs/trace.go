// Package obs provides OpenTelemetry tracing, Kitex observability middleware,
// and Prometheus metrics for hospital services.
package obs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// Install configures the global OpenTelemetry TracerProvider using OTLP gRPC.
// When endpoint is empty, no exporter is created and a no-op shutdown function is returned.
func Install(ctx context.Context, service, endpoint string) (func(context.Context) error, error) {
	sampler, err := samplerFromEnv()
	if err != nil {
		return nil, err
	}
	endpoint = stripScheme(strings.TrimSpace(endpoint))
	if endpoint == "" {
		return func(context.Context) error { return nil }, nil
	}

	exp, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(endpoint),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		return nil, err
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", service))),
		sdktrace.WithSampler(sampler),
	)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	return tp.Shutdown, nil
}

// Use installs tracing and returns a cleanup callback bounded to 2 seconds.
// Invalid OTEL_TRACES_SAMPLER settings return an error; transient exporter errors log to logOut and continue.
func Use(ctx context.Context, service, endpoint string, logOut io.Writer) (func(), error) {
	prevTP := otel.GetTracerProvider()
	prevProp := otel.GetTextMapPropagator()
	shutdown, err := Install(ctx, service, endpoint)
	if err != nil {
		if strings.Contains(err.Error(), "OTEL_TRACES_SAMPLER") {
			return nil, err
		}
		if logOut != nil {
			_, _ = fmt.Fprintf(logOut, "otel install: %s\n", err.Error())
		}
		return func() {}, nil
	}
	return func() {
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_ = shutdown(stopCtx)
		otel.SetTracerProvider(prevTP)
		otel.SetTextMapPropagator(prevProp)
	}, nil
}

func samplerFromEnv() (sdktrace.Sampler, error) {
	name := strings.TrimSpace(os.Getenv("OTEL_TRACES_SAMPLER"))
	switch name {
	case "":
		return sdktrace.ParentBased(sdktrace.AlwaysSample()), nil
	case "always_on":
		return sdktrace.AlwaysSample(), nil
	case "always_off":
		return sdktrace.NeverSample(), nil
	case "traceidratio":
		ratio, err := parseRatio(os.Getenv("OTEL_TRACES_SAMPLER_ARG"))
		if err != nil {
			return nil, err
		}
		return sdktrace.TraceIDRatioBased(ratio), nil
	case "parentbased_always_on":
		return sdktrace.ParentBased(sdktrace.AlwaysSample()), nil
	case "parentbased_always_off":
		return sdktrace.ParentBased(sdktrace.NeverSample()), nil
	case "parentbased_traceidratio":
		ratio, err := parseRatio(os.Getenv("OTEL_TRACES_SAMPLER_ARG"))
		if err != nil {
			return nil, err
		}
		return sdktrace.ParentBased(sdktrace.TraceIDRatioBased(ratio)), nil
	default:
		return nil, fmt.Errorf("OTEL_TRACES_SAMPLER %q is unknown", name)
	}
}

func parseRatio(raw string) (float64, error) {
	arg := strings.TrimSpace(raw)
	if arg == "" {
		return 0, errors.New("OTEL_TRACES_SAMPLER_ARG is empty")
	}
	v, err := strconv.ParseFloat(arg, 64)
	if err != nil || math.IsNaN(v) || v < 0 || v > 1 {
		return 0, fmt.Errorf("OTEL_TRACES_SAMPLER_ARG %q must be in [0,1]", raw)
	}
	return v, nil
}

func stripScheme(endpoint string) string {
	endpoint = strings.TrimPrefix(endpoint, "https://")
	endpoint = strings.TrimPrefix(endpoint, "http://")
	return endpoint
}

// StartClient starts an outbound client span.
func StartClient(ctx context.Context, service, method string) (context.Context, func(error)) {
	ctx, span := otel.Tracer(service).Start(ctx, method, trace.WithSpanKind(trace.SpanKindClient))
	return ctx, finishSpan(span)
}

// StartServer starts an inbound server span.
func StartServer(ctx context.Context, service, method string) (context.Context, func(error)) {
	ctx, span := otel.Tracer(service).Start(ctx, method, trace.WithSpanKind(trace.SpanKindServer))
	return ctx, finishSpan(span)
}

func finishSpan(span trace.Span) func(error) {
	return func(err error) {
		if err != nil {
			span.SetStatus(codes.Error, "")
			if errno.IsBusiness(err) {
				span.SetAttributes(attribute.String("err_code", strconv.FormatInt(int64(errno.CodeOf(err)), 10)))
			}
		}
		span.End()
	}
}

// InjectMap injects the W3C trace context from ctx into a header map.
func InjectMap(ctx context.Context) map[string]string {
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	return map[string]string(carrier)
}

// ExtractMap extracts the W3C trace context from headers into ctx.
func ExtractMap(ctx context.Context, headers map[string]string) context.Context {
	if headers == nil {
		headers = map[string]string{}
	}
	return otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier(headers))
}

// LinkFromTraceparent parses a W3C traceparent string into a remote trace.Link.
func LinkFromTraceparent(raw string) (trace.Link, bool) {
	parts := strings.Split(raw, "-")
	if len(parts) != 4 || parts[0] != "00" || len(parts[1]) != 32 || len(parts[2]) != 16 || len(parts[3]) != 2 {
		return trace.Link{}, false
	}
	traceID, err := trace.TraceIDFromHex(parts[1])
	if err != nil {
		return trace.Link{}, false
	}
	spanID, err := trace.SpanIDFromHex(parts[2])
	if err != nil {
		return trace.Link{}, false
	}
	flags, err := strconv.ParseUint(parts[3], 16, 8)
	if err != nil {
		return trace.Link{}, false
	}
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.TraceFlags(flags),
		Remote:     true,
	})
	if !sc.IsValid() {
		return trace.Link{}, false
	}
	return trace.Link{SpanContext: sc}, true
}
