package obs

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// LatencyBuckets is the shared latency histogram bucket layout in seconds.
var LatencyBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5}

const (
	routeUnmatched = "unmatched"
	labelUnknown   = "unknown"
)

var (
	processUp = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "hospital_process_up",
		Help: "Indicates that the hospital service process is up.",
	})
	httpRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "hospital_http_requests_total",
		Help: "Total HTTP requests handled by the gateway.",
	}, []string{"route", "code"})
	httpDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "hospital_http_request_duration_seconds",
		Help:    "HTTP request duration in seconds.",
		Buckets: LatencyBuckets,
	}, []string{"route", "code"})
	rpcDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "hospital_rpc_duration_seconds",
		Help:    "Kitex RPC handler duration in seconds.",
		Buckets: LatencyBuckets,
	}, []string{"service", "method", "biz_code"})
	rateLimitRejected = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "hospital_ratelimit_rejected_total",
		Help: "Gateway requests rejected by rate limiting or bulkhead.",
	}, []string{"scope"})
	pharmacyBreakerOpen = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "hospital_pharmacy_cache_breaker_open",
		Help: "1 when the pharmacy Redis read circuit breaker is open, 0 otherwise.",
	})
	pharmacyCacheQueries = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "hospital_pharmacy_cache_queries_total",
		Help: "Pharmacy Redis mirror query outcomes.",
	}, []string{"result"})
	pharmacyWarmupTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "hospital_pharmacy_warmup_total",
		Help: "Pharmacy Redis cache warmup executions by outcome.",
	}, []string{"result"})
	kafkaDLQTotal = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "hospital_kafka_dlq_total",
		Help: "Total Kafka messages routed to consult.events.dlq.",
	})
	medicalRecordAssistantJobsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "hospital_medicalrecordassistant_jobs_total",
		Help: "Medical record assistant background jobs processed by kind and outcome.",
	}, []string{"kind", "outcome"})
	inpatientOutboxBacklog = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "hospital_inpatient_outbox_events",
		Help: "Current inpatient outbox events by status.",
	}, []string{"status"})
	inpatientOutboxDeliveries = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "hospital_inpatient_outbox_delivery_total",
		Help: "Inpatient outbox delivery attempts by outcome.",
	}, []string{"outcome"})
	medicalRecordAgentTasksTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "hospital_medicalrecordagent_tasks_total",
		Help: "Medical record agent task transitions by kind and state.",
	}, []string{"kind", "state"})
	medicalRecordAgentReviewsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "hospital_medicalrecordagent_reviews_total",
		Help: "Medical record agent independent reviews by risk and decision.",
	}, []string{"risk", "decision"})
	medicalRecordAgentDeadLettersTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "hospital_medicalrecordagent_dead_letters_total",
		Help: "Medical record agent terminal failures by error code.",
	}, []string{"error_code"})
	medicalRecordAgentOperationsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "hospital_medicalrecordagent_operations_total",
		Help: "Medical record agent control, escalation, retry, and reconciliation outcomes.",
	}, []string{"operation", "outcome"})
)

func init() {
	processUp.Set(1)
	prometheus.MustRegister(
		processUp,
		httpRequests,
		httpDuration,
		rpcDuration,
		rateLimitRejected,
		pharmacyBreakerOpen,
		pharmacyCacheQueries,
		pharmacyWarmupTotal,
		kafkaDLQTotal,
		medicalRecordAssistantJobsTotal,
		inpatientOutboxBacklog,
		inpatientOutboxDeliveries,
		medicalRecordAgentTasksTotal,
		medicalRecordAgentReviewsTotal,
		medicalRecordAgentDeadLettersTotal,
		medicalRecordAgentOperationsTotal,
	)
	for _, kind := range []string{"document_generation", "quality_ai", "export"} {
		for _, outcome := range []string{
			"ready", "error", "model_disabled", "model_failed", "self_qc_forbidden",
		} {
			medicalRecordAssistantJobsTotal.WithLabelValues(kind, outcome)
		}
	}
}

// SetInpatientOutboxBacklog updates the current count for an outbox status.
func SetInpatientOutboxBacklog(status string, count int) {
	inpatientOutboxBacklog.WithLabelValues(label(status)).Set(float64(count))
}

// AddInpatientOutboxDelivery increments an outbox delivery outcome.
func AddInpatientOutboxDelivery(outcome string) {
	inpatientOutboxDeliveries.WithLabelValues(label(outcome)).Inc()
}

// Handler serves Prometheus metrics including Go runtime, process, DB pool, and hospital metrics.
func Handler() http.Handler {
	return promhttp.Handler()
}

// RegisterDBStats exports database/sql pool stats for db under dbName.
func RegisterDBStats(dbName string, db *sql.DB) {
	if db == nil {
		return
	}
	err := prometheus.Register(collectors.NewDBStatsCollector(db, label(dbName)))
	var already prometheus.AlreadyRegisteredError
	if err != nil && !errors.As(err, &already) {
		panic(err)
	}
}

// ObserveHTTP records a gateway HTTP request count and duration.
func ObserveHTTP(route, code string, elapsed time.Duration) {
	if route == "" {
		route = routeUnmatched
	}
	httpRequests.WithLabelValues(route, label(code)).Inc()
	httpDuration.WithLabelValues(route, label(code)).Observe(seconds(elapsed))
}

// ObserveRPC records a Kitex RPC handler duration and business error code.
func ObserveRPC(service, method string, bizCode int32, elapsed time.Duration) {
	rpcDuration.WithLabelValues(label(service), label(method), strconv.FormatInt(int64(bizCode), 10)).Observe(seconds(elapsed))
}

// AddRateLimitRejected increments the gateway rate-limit rejection counter.
func AddRateLimitRejected(scope string) {
	rateLimitRejected.WithLabelValues(label(scope)).Inc()
}

// SetPharmacyBreakerOpen updates the pharmacy circuit-breaker open gauge.
func SetPharmacyBreakerOpen(open bool) {
	if open {
		pharmacyBreakerOpen.Set(1)
		return
	}
	pharmacyBreakerOpen.Set(0)
}

// AddPharmacyCacheQuery records a pharmacy Redis cache lookup outcome.
func AddPharmacyCacheQuery(result string) {
	pharmacyCacheQueries.WithLabelValues(label(result)).Inc()
}

// AddPharmacyWarmup records a pharmacy cache warmup execution outcome.
func AddPharmacyWarmup(result string) {
	pharmacyWarmupTotal.WithLabelValues(label(result)).Inc()
}

// AddKafkaDLQ increments hospital_kafka_dlq_total for Prometheus alerting.
func AddKafkaDLQ() {
	kafkaDLQTotal.Inc()
}

// AddMedicalRecordAssistantJob records a medical-record-assistant background worker outcome.
func AddMedicalRecordAssistantJob(kind, outcome string) {
	medicalRecordAssistantJobsTotal.WithLabelValues(label(kind), label(outcome)).Inc()
}

func AddMedicalRecordAgentTask(kind, state string) {
	medicalRecordAgentTasksTotal.WithLabelValues(label(kind), label(state)).Inc()
}

func AddMedicalRecordAgentReview(risk, decision string) {
	medicalRecordAgentReviewsTotal.WithLabelValues(label(risk), label(decision)).Inc()
}

func AddMedicalRecordAgentDeadLetter(errorCode string) {
	medicalRecordAgentDeadLettersTotal.WithLabelValues(label(errorCode)).Inc()
}

func AddMedicalRecordAgentOperation(operation, outcome string) {
	medicalRecordAgentOperationsTotal.WithLabelValues(
		label(operation), label(outcome),
	).Inc()
}

func label(v string) string {
	if v == "" {
		return labelUnknown
	}
	return v
}

func seconds(d time.Duration) float64 {
	if d < 0 {
		return 0
	}
	return d.Seconds()
}
