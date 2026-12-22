// Package logx provides structured JSON logging with trace correlation and PII redaction.
//
// Every log entry carries fixed fields: service, trace_id, span_id, request_id.
// Sensitive field names are redacted automatically and string/error values are scanned
// for unmasked phone and card number sequences.
package logx

import (
	"context"
	"io"
	"log/slog"
	"time"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/kitex/pkg/klog"
	"go.opentelemetry.io/otel/trace"
)

// Fixed +08:00 zone avoids depending on tzdata in minimal Alpine runtime images.
var shanghai = time.FixedZone("Asia/Shanghai", 8*60*60)

type requestIDKey struct{}

// WithRequestID attaches request_id to ctx for structured log correlation.
func WithRequestID(ctx context.Context, id string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, requestIDKey{}, id)
}

// New returns a JSON *slog.Logger writing to w without modifying process globals.
func New(service string, w io.Writer) *slog.Logger {
	logger, _ := newLogger(service, w)
	return logger
}

// SetDefault installs a shared JSON handler for slog, Hertz hlog, and Kitex klog.
func SetDefault(service string, w io.Writer) {
	logger, level := newLogger(service, w)
	slog.SetDefault(logger)
	shared := &bridge{logger: logger, level: level}
	hlog.SetLogger(&hertzLogger{bridge: shared})
	klog.SetLogger(&kitexLogger{bridge: shared})
}

// Access logs a single gateway HTTP access entry without request/response bodies.
func Access(ctx context.Context, route string, status int, latency time.Duration, role, subject, errCode string) {
	slog.Default().InfoContext(ctx, "request handled",
		"route", route,
		"status", status,
		"elapsed_ms", latency.Milliseconds(),
		"role", role,
		"subject", subject,
		"err_code", errCode,
	)
}

type op struct {
	group   string
	attr    slog.Attr
	isGroup bool
}

type handler struct {
	inner   slog.Handler
	level   *slog.LevelVar
	service string
	ops     []op
}

func newLogger(service string, w io.Writer) (*slog.Logger, *slog.LevelVar) {
	if w == nil {
		w = io.Discard
	}
	level := new(slog.LevelVar)
	h := &handler{level: level, service: service}
	h.inner = slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level:       level,
		ReplaceAttr: replaceAttr,
	})
	return slog.New(h), level
}

func (h *handler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level.Level()
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	rec := make([]slog.Attr, 0, r.NumAttrs())
	r.Attrs(func(a slog.Attr) bool {
		rec = append(rec, a)
		return true
	})
	user := withoutFixedKeys(nest(h.ops, rec))
	redacted := make([]slog.Attr, len(user))
	for i, a := range user {
		redacted[i] = redactAttr(a)
	}

	traceID, spanID := traceIDs(ctx)
	out := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	out.AddAttrs(
		slog.String("service", h.service),
		slog.String("trace_id", traceID),
		slog.String("span_id", spanID),
		slog.String("request_id", requestIDFrom(ctx)),
	)
	out.AddAttrs(redacted...)
	return h.inner.Handle(ctx, out)
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	h2 := h.clone(len(attrs))
	for _, a := range attrs {
		h2.ops = append(h2.ops, op{attr: a})
	}
	return h2
}

func (h *handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	h2 := h.clone(1)
	h2.ops = append(h2.ops, op{isGroup: true, group: name})
	return h2
}

func (h *handler) clone(extra int) *handler {
	h2 := *h
	h2.ops = make([]op, len(h.ops), len(h.ops)+extra)
	copy(h2.ops, h.ops)
	return &h2
}

func nest(ops []op, rec []slog.Attr) []slog.Attr {
	type frame struct {
		name  string
		attrs []slog.Attr
	}
	stack := []frame{{}}
	for _, item := range ops {
		if item.isGroup {
			stack = append(stack, frame{name: item.group})
			continue
		}
		top := &stack[len(stack)-1]
		top.attrs = append(top.attrs, item.attr)
	}
	stack[len(stack)-1].attrs = append(stack[len(stack)-1].attrs, rec...)
	for len(stack) > 1 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if len(top.attrs) == 0 {
			continue
		}
		copied := make([]slog.Attr, len(top.attrs))
		copy(copied, top.attrs)
		parent := &stack[len(stack)-1]
		parent.attrs = append(parent.attrs, slog.Attr{
			Key:   top.name,
			Value: slog.GroupValue(copied...),
		})
	}
	return stack[0].attrs
}

func withoutFixedKeys(attrs []slog.Attr) []slog.Attr {
	out := make([]slog.Attr, 0, len(attrs))
	for _, a := range attrs {
		if isFixedKey(a.Key) {
			continue
		}
		out = append(out, a)
	}
	return out
}

func isFixedKey(key string) bool {
	switch key {
	case "service", "trace_id", "span_id", "request_id":
		return true
	default:
		return false
	}
}

func replaceAttr(groups []string, a slog.Attr) slog.Attr {
	if len(groups) == 0 {
		switch a.Key {
		case slog.TimeKey:
			return slog.Time(slog.TimeKey, a.Value.Time().In(shanghai))
		case slog.LevelKey:
			lv, ok := a.Value.Any().(slog.Level)
			if !ok {
				return a
			}
			return slog.String(slog.LevelKey, lv.String())
		case "trace_id", "span_id", "request_id":
			return a
		}
	}
	return redactAttr(a)
}

func traceIDs(ctx context.Context) (string, string) {
	if ctx == nil {
		return "", ""
	}
	sc := trace.SpanContextFromContext(ctx)
	var traceID, spanID string
	if sc.HasTraceID() {
		traceID = sc.TraceID().String()
	}
	if sc.HasSpanID() {
		spanID = sc.SpanID().String()
	}
	return traceID, spanID
}

func requestIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}
