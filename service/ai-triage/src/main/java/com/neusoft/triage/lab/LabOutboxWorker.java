package com.neusoft.triage.lab;

import java.time.Duration;
import java.util.List;
import java.util.UUID;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.MediaType;
import org.springframework.http.client.SimpleClientHttpRequestFactory;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.scheduling.annotation.Scheduled;
import org.springframework.stereotype.Component;
import org.springframework.web.client.RestClient;

/** Delivers durable lab events outside SQL transactions and one order at a time. */
@Component
class LabOutboxWorker {
    private static final long LEASE_MS = 60_000;
    private static final long RETRY_BASE_MS = 1_000;
    private static final long RETRY_MAX_MS = 300_000;

    private record Event(String id, String examId, int sequence, String type, String payload, String lease) {}
    @FunctionalInterface
    interface Transport {
        void deliver(String type, String examId, String eventId, String payload);
    }

    private final JdbcClient jdbc;
    private final Transport transport;

    @Autowired
    LabOutboxWorker(JdbcClient jdbc,
                    @Value("${exam-scheduling.http-url:${EXAM_SCHEDULING_HTTP_URL:}}") String baseUrl,
                    @Value("${exam-scheduling.internal-token:${EXAM_SCHEDULING_INTERNAL_TOKEN:}}") String token) {
        this(jdbc, httpTransport(baseUrl, token));
    }

    LabOutboxWorker(JdbcClient jdbc, Transport transport) {
        this.jdbc = jdbc;
        this.transport = transport;
    }

    private static Transport httpTransport(String baseUrl, String token) {
        if (baseUrl == null || baseUrl.isBlank()) {
            return null;
        }
        SimpleClientHttpRequestFactory requests = new SimpleClientHttpRequestFactory();
        requests.setConnectTimeout(Duration.ofSeconds(3));
        requests.setReadTimeout(Duration.ofSeconds(5));
        return httpTransport(baseUrl, token, RestClient.builder().requestFactory(requests));
    }

    static Transport httpTransport(String baseUrl, String token, RestClient.Builder builder) {
        if (baseUrl == null || baseUrl.isBlank()) {
            return null;
        }
        RestClient http = builder.baseUrl(baseUrl.strip().replaceAll("/+$", "")).build();
        String internalToken = token == null ? "" : token;
        return (type, examId, eventId, payload) -> {
            var request = switch (type) {
                case "TASK_SYNC" -> http.post().uri("/internal/v1/ai-triage/exam-tasks/sync");
                case "QUEUE_UPDATE" -> http.put()
                        .uri("/internal/v1/ai-triage/exam-queues/{taskId}", examId);
                default -> throw new IllegalStateException("不支持的检查调度事件");
            };
            request.header("X-Internal-Token", internalToken).header("X-Request-ID", eventId)
                    .contentType(MediaType.APPLICATION_JSON).body(payload)
                    .retrieve().toBodilessEntity();
        };
    }

    @Scheduled(fixedDelayString = "${EXAM_SCHEDULING_WORKER_DELAY_MS:2000}")
    void scheduledDrain() {
        drain();
    }

    int drain() {
        if (transport == null) return 0;
        int delivered = 0;
        while (true) {
            Event event = claimNext();
            if (event == null) return delivered;
            deliver(event);
            delivered++;
        }
    }

    private Event claimNext() {
        long now = System.currentTimeMillis();
        List<Event> candidates = jdbc.sql("""
                SELECT o.event_id, o.exam_id, o.event_seq, o.event_type, o.payload
                  FROM ai_triage_lab_outbox o
                 WHERE o.available_at_ms <= :now
                   AND (o.status IN ('PENDING','RETRY')
                        OR (o.status='PROCESSING'
                            AND (o.lease_until_ms IS NULL OR o.lease_until_ms <= :now)))
                   AND NOT EXISTS (
                       SELECT 1 FROM ai_triage_lab_outbox p
                        WHERE p.exam_id=o.exam_id AND p.event_seq < o.event_seq
                          AND p.status <> 'SENT')
                 ORDER BY o.created_at_ms, o.exam_id, o.event_seq
                 LIMIT 20
                """).param("now", now).query((rs, index) -> new Event(
                        rs.getString("event_id"), rs.getString("exam_id"), rs.getInt("event_seq"),
                        rs.getString("event_type"), rs.getString("payload"), null)).list();
        String lease = "LEASE_" + UUID.randomUUID();
        for (Event candidate : candidates) {
            int claimed = jdbc.sql("""
                    UPDATE ai_triage_lab_outbox
                       SET status='PROCESSING', lease_id=:lease, lease_until_ms=:until,
                           last_error=NULL
                     WHERE event_id=:id AND available_at_ms <= :now
                       AND (status IN ('PENDING','RETRY')
                            OR (status='PROCESSING'
                                AND (lease_until_ms IS NULL OR lease_until_ms <= :now)))
                    """).param("lease", lease).param("until", now + LEASE_MS)
                    .param("id", candidate.id()).param("now", now).update();
            if (claimed == 1) {
                return new Event(candidate.id(), candidate.examId(), candidate.sequence(),
                        candidate.type(), candidate.payload(), lease);
            }
        }
        return null;
    }

    private void deliver(Event event) {
        try {
            transport.deliver(event.type(), event.examId(), event.id(), event.payload());
            markSent(event.id(), event.lease());
        } catch (RuntimeException error) {
            markRetry(event.id(), event.lease(), error);
        }
    }

    private void markSent(String id, String lease) {
        jdbc.sql("""
                UPDATE ai_triage_lab_outbox
                   SET status='SENT', sent_at_ms=:now, lease_id=NULL, lease_until_ms=NULL,
                       last_error=NULL
                 WHERE event_id=:id AND status='PROCESSING' AND lease_id=:lease
                """).param("now", System.currentTimeMillis()).param("id", id).param("lease", lease).update();
    }

    private void markRetry(String id, String lease, RuntimeException error) {
        long now = System.currentTimeMillis();
        List<Integer> attempts = jdbc.sql("""
                SELECT attempts FROM ai_triage_lab_outbox
                 WHERE event_id=:id AND status='PROCESSING' AND lease_id=:lease
                """).param("id", id).param("lease", lease).query(Integer.class).optional().stream().toList();
        if (attempts.isEmpty()) return;
        int next = attempts.get(0) + 1;
        long delay = Math.min(RETRY_MAX_MS, RETRY_BASE_MS << Math.min(next - 1, 8));
        String message = error.getClass().getSimpleName() + ": "
                + (error.getMessage() == null ? "" : error.getMessage());
        if (message.length() > 500) message = message.substring(0, 500);
        jdbc.sql("""
                UPDATE ai_triage_lab_outbox
                   SET status='RETRY', attempts=:attempts, available_at_ms=:available,
                       lease_id=NULL, lease_until_ms=NULL, last_error=:error
                 WHERE event_id=:id AND status='PROCESSING' AND lease_id=:lease
                """).param("attempts", next).param("available", now + delay)
                .param("error", message).param("id", id).param("lease", lease).update();
    }
}
