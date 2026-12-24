package com.neusoft.triage.quality;

import com.neusoft.triage.ApiException;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.regex.Pattern;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;

@Service
class QaQualityService {
    private static final ZoneId ZONE = ZoneId.of("Asia/Shanghai");
    private static final Pattern PUNCTUATION_AND_SPACE = Pattern.compile("[\\p{P}\\p{Z}\\s]");

    record Period(LocalDate from, LocalDate to) {}
    record Summary(long totalQuestions, long unresolvedQuestions, double unresolvedRate,
                   long assistanceRequests, long triageRecommendations) {}
    record QuestionItem(String question, long count, long lastSeenAtMs, String source) {}
    record AssistanceTrendItem(LocalDate date, long count) {}
    record DepartmentRecommendation(String department, long recommendationCount, long bookingCount,
                                    long completedVisitCount, long patientFeedbackCount,
                                    Double patientSuitableRate, long doctorFeedbackCount,
                                    Double doctorSuitableRate) {}
    record Overview(Period period, Summary summary, List<QuestionItem> commonQuestions,
                    List<QuestionItem> unresolvedQuestions, List<AssistanceTrendItem> assistanceTrend,
                    List<DepartmentRecommendation> departmentRecommendations) {}

    private final JdbcClient jdbc;

    QaQualityService(JdbcClient jdbc) {
        this.jdbc = jdbc;
    }

    Overview overview(String fromValue, String toValue) {
        LocalDate from = parseDate(fromValue);
        LocalDate to = parseDate(toValue);
        if (!to.isAfter(from) || to.toEpochDay() - from.toEpochDay() > 93) {
            throw new ApiException(40001, "请选择有效日期范围，最多查询 93 天");
        }
        long fromMs = from.atStartOfDay(ZONE).toInstant().toEpochMilli();
        long toMs = to.atStartOfDay(ZONE).toInstant().toEpochMilli();

        List<QuestionItem> questions = questions(fromMs, toMs);
        List<QuestionItem> unresolved = unresolved(fromMs, toMs);
        long total = count("""
                SELECT (SELECT COUNT(*) FROM ai_triage_knowledge_queries WHERE created_at_ms >= :from AND created_at_ms < :to)
                     + (SELECT COUNT(*) FROM ai_triage_health_chat WHERE created_at_ms >= :from AND created_at_ms < :to)
                """, fromMs, toMs);
        long unresolvedCount = count("""
                SELECT COUNT(*) FROM ai_triage_knowledge_queries
                 WHERE matched = FALSE AND created_at_ms >= :from AND created_at_ms < :to
                """, fromMs, toMs);
        long assistanceCount = count("""
                SELECT COUNT(*) FROM ai_triage_patient_assistance_requests
                 WHERE created_at_ms >= :from AND created_at_ms < :to
                """, fromMs, toMs);
        long recommendationCount = count("""
                SELECT COUNT(*) FROM ai_triage_recommendations
                 WHERE created_at_ms >= :from AND created_at_ms < :to
                """, fromMs, toMs);
        return new Overview(new Period(from, to),
                new Summary(total, unresolvedCount, total == 0 ? 0 : (double) unresolvedCount / total,
                        assistanceCount, recommendationCount), questions, unresolved,
                assistanceTrend(from, to, fromMs, toMs), departments(fromMs, toMs));
    }

    private List<QuestionItem> questions(long from, long to) {
        Map<String, QuestionAggregate> grouped = new LinkedHashMap<>();
        jdbc.sql("""
                SELECT query_text AS question, COUNT(*) AS question_count, MAX(created_at_ms) AS last_seen
                  FROM ai_triage_knowledge_queries
                 WHERE created_at_ms >= :from AND created_at_ms < :to
                 GROUP BY question
                """).param("from", from).param("to", to).query((row, index) -> readAggregate(row, index)).list()
                .forEach(row -> add(grouped, row, "就医帮助"));
        jdbc.sql("""
                SELECT question, COUNT(*) AS question_count, MAX(created_at_ms) AS last_seen
                  FROM ai_triage_health_chat
                 WHERE created_at_ms >= :from AND created_at_ms < :to
                 GROUP BY question
                """).param("from", from).param("to", to).query((row, index) -> readAggregate(row, index)).list()
                .forEach(row -> add(grouped, row, "健康问答"));
        return grouped.values().stream().map(QuestionAggregate::toItem)
                .sorted((left, right) -> Long.compare(right.count(), left.count()))
                .limit(20).toList();
    }

    private List<QuestionItem> unresolved(long from, long to) {
        return jdbc.sql("""
                SELECT query_text AS question, COUNT(*) AS question_count, MAX(created_at_ms) AS last_seen
                  FROM ai_triage_knowledge_queries
                 WHERE matched = FALSE AND created_at_ms >= :from AND created_at_ms < :to
                 GROUP BY query_text
                 ORDER BY question_count DESC, last_seen DESC
                 LIMIT 20
                """).param("from", from).param("to", to).query((row, index) -> readAggregate(row, index)).list()
                .stream().map(row -> new QuestionItem(row.question(), row.count(), row.lastSeenAtMs(), "就医帮助"))
                .toList();
    }

    private List<AssistanceTrendItem> assistanceTrend(LocalDate from, LocalDate to, long fromMs, long toMs) {
        Map<LocalDate, Long> daily = new LinkedHashMap<>();
        jdbc.sql("""
                SELECT created_at_ms, COUNT(*) AS request_count
                  FROM ai_triage_patient_assistance_requests
                 WHERE created_at_ms >= :from AND created_at_ms < :to
                 GROUP BY created_at_ms
                """).param("from", fromMs).param("to", toMs)
                .query((row, index) -> Map.entry(LocalDate.ofInstant(
                        java.time.Instant.ofEpochMilli(row.getLong("created_at_ms")), ZONE), row.getLong("request_count"))).list()
                .forEach(item -> daily.merge(item.getKey(), item.getValue(), Long::sum));
        List<AssistanceTrendItem> result = new ArrayList<>();
        for (LocalDate date = from; date.isBefore(to); date = date.plusDays(1)) {
            result.add(new AssistanceTrendItem(date, daily.getOrDefault(date, 0L)));
        }
        return result;
    }

    private List<DepartmentRecommendation> departments(long from, long to) {
        return jdbc.sql("""
                SELECT r.department,
                       COUNT(*) AS recommendation_count,
                       SUM(CASE WHEN a.appointment_id IS NOT NULL THEN 1 ELSE 0 END) AS booking_count,
                       SUM(CASE WHEN v.status = 'COMPLETED' THEN 1 ELSE 0 END) AS completed_visit_count,
                       COALESCE(SUM(f.patient_feedback_count), 0) AS patient_feedback_count,
                       COALESCE(SUM(f.patient_suitable_count), 0) AS patient_suitable_count,
                       COALESCE(SUM(f.doctor_feedback_count), 0) AS doctor_feedback_count,
                       COALESCE(SUM(f.doctor_suitable_count), 0) AS doctor_suitable_count
                  FROM ai_triage_recommendations r
                  LEFT JOIN ai_triage_appointments a ON a.appointment_id = r.appointment_id
                  LEFT JOIN ai_triage_appointment_visits v ON v.appointment_id = a.appointment_id
                  LEFT JOIN (
                      SELECT recommendation_id,
                             SUM(CASE WHEN actor_role = 'PATIENT' THEN 1 ELSE 0 END) AS patient_feedback_count,
                             SUM(CASE WHEN actor_role = 'PATIENT' AND suitable = TRUE THEN 1 ELSE 0 END) AS patient_suitable_count,
                             SUM(CASE WHEN actor_role = 'DOCTOR' THEN 1 ELSE 0 END) AS doctor_feedback_count,
                             SUM(CASE WHEN actor_role = 'DOCTOR' AND suitable = TRUE THEN 1 ELSE 0 END) AS doctor_suitable_count
                        FROM ai_triage_recommendation_feedback
                       GROUP BY recommendation_id
                  ) f ON f.recommendation_id = r.recommendation_id
                 WHERE r.created_at_ms >= :from AND r.created_at_ms < :to
                 GROUP BY r.department
                 ORDER BY recommendation_count DESC, r.department
                """).param("from", from).param("to", to).query((row, index) -> {
                    long patientFeedback = row.getLong("patient_feedback_count");
                    long doctorFeedback = row.getLong("doctor_feedback_count");
                    return new DepartmentRecommendation(row.getString("department"),
                            row.getLong("recommendation_count"), row.getLong("booking_count"),
                            row.getLong("completed_visit_count"), patientFeedback,
                            rate(row.getLong("patient_suitable_count"), patientFeedback), doctorFeedback,
                            rate(row.getLong("doctor_suitable_count"), doctorFeedback));
                }).list();
    }

    private long count(String sql, long from, long to) {
        return jdbc.sql(sql).param("from", from).param("to", to).query(Long.class).single();
    }

    private static Double rate(long suitable, long total) {
        return total == 0 ? null : (double) suitable / total;
    }

    private static AggregateRow readAggregate(ResultSet row, int index) throws SQLException {
        return new AggregateRow(row.getString("question"), row.getLong("question_count"), row.getLong("last_seen"));
    }

    private static void add(Map<String, QuestionAggregate> grouped, AggregateRow row, String source) {
        String key = PUNCTUATION_AND_SPACE.matcher(row.question().toLowerCase(Locale.ROOT)).replaceAll("");
        if (key.isEmpty()) return;
        grouped.compute(key, (unused, current) -> {
            if (current == null) return new QuestionAggregate(row.question(), row.count(), row.lastSeenAtMs(), source);
            current.count += row.count();
            current.lastSeenAtMs = Math.max(current.lastSeenAtMs, row.lastSeenAtMs());
            if (!current.source.contains(source)) current.source += "、" + source;
            return current;
        });
    }

    private static LocalDate parseDate(String value) {
        try {
            return LocalDate.parse(value);
        } catch (RuntimeException ignored) {
            throw new ApiException(40001, "日期格式应为 YYYY-MM-DD");
        }
    }

    private record AggregateRow(String question, long count, long lastSeenAtMs) {}

    private static final class QuestionAggregate {
        private final String question;
        private long count;
        private long lastSeenAtMs;
        private String source;

        private QuestionAggregate(String question, long count, long lastSeenAtMs, String source) {
            this.question = question;
            this.count = count;
            this.lastSeenAtMs = lastSeenAtMs;
            this.source = source;
        }

        private QuestionItem toItem() {
            return new QuestionItem(question, count, lastSeenAtMs, source);
        }
    }
}
