package com.neusoft.triage.lab;

import com.neusoft.triage.ApiException;
import com.neusoft.triage.booking.EncounterSignGuard;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Isolation;
import org.springframework.transaction.annotation.Transactional;

@Service
class ExaminationService implements EncounterSignGuard {
    // The laboratory demo has its own price list and simulated receipts. It never debits a wallet.
    record Item(String code, String name, long priceCents) {}
    static final List<Item> CATALOG = List.of(
            new Item("CBC", "血常规", 2000),
            new Item("URINE", "尿常规", 1500),
            new Item("GLU", "血糖", 800),
            new Item("CRP", "C 反应蛋白", 3000),
            new Item("LIVER", "肝功能", 6000),
            new Item("RENAL", "肾功能", 4000),
            new Item("CT", "CT 检查", 15000),
            new Item("US", "超声检查", 8000));

    record Exam(String examId, String encounterId, String appointmentId, String patientId,
                String doctorId, String doctorName, String department, String code, String name,
                long priceCents, String note, String status, long createdAtMs, String receiptNo,
                Long paidAtMs, Long acceptedAtMs, Long calledAtMs, Long performedAtMs,
                Long publishedAtMs, Long reviewedAtMs, Long cancelledAtMs, String summary,
                String reportText, String labId) {}
    record Page(List<Exam> items, long total) {}

    private static final String FIELDS = "SELECT x.*, e.appointment_id, a.patient_id, e.doctor_id, "
            + "e.doctor_name, e.department, s.called_at_ms, s.performed_at_ms ";
    private static final String FROM = """
              FROM ai_triage_exam_orders x
              JOIN ai_triage_encounters e ON x.encounter_id = e.encounter_id
              JOIN ai_triage_appointments a ON a.appointment_id = e.appointment_id
              LEFT JOIN ai_triage_lab_states s ON s.exam_id = x.exam_id
             WHERE
            """;
    private static final String DETAIL = FIELDS + FROM + " x.exam_id = :id";
    private final JdbcClient jdbc;
    private final LabOutbox outbox;

    ExaminationService(JdbcClient jdbc, LabOutbox outbox) {
        this.jdbc = jdbc;
        this.outbox = outbox;
    }

    private static Exam read(ResultSet rs, int index) throws SQLException {
        Long performedAt = rs.getObject("performed_at_ms", Long.class);
        String storedStatus = rs.getString("status");
        String status = "ACCEPTED".equals(storedStatus) && performedAt != null ? "PERFORMED" : storedStatus;
        return new Exam(rs.getString("exam_id"), rs.getString("encounter_id"), rs.getString("appointment_id"),
                rs.getString("patient_id"), rs.getString("doctor_id"), rs.getString("doctor_name"),
                rs.getString("department"), rs.getString("code"), rs.getString("name"), rs.getLong("price_cents"),
                rs.getString("note"), status, rs.getLong("created_at_ms"), rs.getString("receipt_no"),
                rs.getObject("paid_at_ms", Long.class), rs.getObject("accepted_at_ms", Long.class),
                rs.getObject("called_at_ms", Long.class), performedAt,
                rs.getObject("published_at_ms", Long.class), rs.getObject("reviewed_at_ms", Long.class),
                rs.getObject("cancelled_at_ms", Long.class), rs.getString("summary"), rs.getString("report_text"),
                rs.getString("lab_id"));
    }

    private Page page(String filter, Map<String, ?> params, int limit, int offset) {
        if (limit < 1 || limit > 100 || offset < 0) {
            throw new ApiException(40001, "分页参数无效");
        }
        var rows = jdbc.sql(FIELDS + FROM + filter + " ORDER BY x.created_at_ms DESC, x.exam_id LIMIT :limit OFFSET :offset")
                .params(params).param("limit", limit).param("offset", offset).query(ExaminationService::read).list();
        long total = jdbc.sql("SELECT COUNT(*) " + FROM + filter).params(params).query(Long.class).single();
        return new Page(rows, total);
    }

    Page visit(String doctor, String visit, int limit, int offset) {
        jdbc.sql("SELECT 1 FROM ai_triage_encounters WHERE encounter_id=:visit AND doctor_id=:doctor")
                .param("visit", visit).param("doctor", doctor).query(Integer.class).optional()
                .orElseThrow(() -> new ApiException(40401, "门诊就诊记录不存在"));
        return page("e.doctor_id=:doctor AND x.encounter_id=:visit", Map.of("doctor", doctor, "visit", visit), limit, offset);
    }

    Page doctorQueue(String doctor, String status, int limit, int offset) {
        if ("ALL".equals(status)) {
            return page("e.doctor_id=:doctor", Map.of("doctor", doctor), limit, offset);
        }
        if (!"PUBLISHED".equals(status)) {
            throw new ApiException(40001, "不支持的回诊队列");
        }
        return page("e.doctor_id=:doctor AND x.status='PUBLISHED'", Map.of("doctor", doctor), limit, offset);
    }

    Page patientOrders(String patient, String visit, int limit, int offset) {
        if (visit == null || visit.isEmpty()) {
            return page("a.patient_id=:patient", Map.of("patient", patient), limit, offset);
        }
        return page("a.patient_id=:patient AND x.encounter_id=:visit", Map.of("patient", patient, "visit", visit), limit, offset);
    }

    Page labQueue(String operator, String status, int limit, int offset) {
        String filter = "(x.status='PAID' OR x.lab_id=:operator)";
        var params = new HashMap<String, String>();
        params.put("operator", operator);
        switch (status) {
            case "ALL" -> { }
            case "HISTORY" -> filter += " AND x.status IN ('PUBLISHED','REVIEWED')";
            case "PERFORMED" -> filter += " AND x.status='ACCEPTED' AND s.performed_at_ms IS NOT NULL";
            case "ACCEPTED" -> filter += " AND x.status='ACCEPTED' AND s.performed_at_ms IS NULL";
            case "PAID", "PUBLISHED", "REVIEWED" -> {
                filter += " AND x.status=:status";
                params.put("status", status);
            }
            default -> throw new ApiException(40001, "不支持的检验队列");
        }
        return page(filter, params, limit, offset);
    }

    Exam patientExam(String patient, String id) {
        return jdbc.sql(DETAIL + " AND a.patient_id=:patient").param("id", id).param("patient", patient)
                .query(ExaminationService::read).optional().orElseThrow(ExaminationService::notFound);
    }

    private Exam exam(String id) {
        return jdbc.sql(DETAIL).param("id", id).query(ExaminationService::read)
                .optional().orElseThrow(ExaminationService::notFound);
    }

    private static ApiException notFound() {
        return new ApiException(40401, "检查申请不存在");
    }

    // Both ordering and signing serialize on the encounter, so neither can pass a stale guard.
    @Override
    public void check(String encounterId) {
        if (jdbc.sql("""
                SELECT COUNT(*) FROM ai_triage_exam_orders
                 WHERE encounter_id=:id AND status NOT IN ('REVIEWED','CANCELLED')
                """).param("id", encounterId).query(Long.class).single() > 0) {
            throw new ApiException(40901, "请先完成检查并查看报告，或撤销未缴费的检查申请");
        }
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Exam order(String doctor, String visit, String request, String code, String comment) {
        var item = CATALOG.stream().filter(i -> i.code().equals(code)).findFirst()
                .orElseThrow(() -> new ApiException(40001, "请选择有效的检查项目"));
        String note = comment == null ? "" : text(comment, 500, false);
        boolean signed = jdbc.sql("""
                SELECT signed_at_ms IS NOT NULL FROM ai_triage_encounters
                 WHERE encounter_id=:visit AND doctor_id=:doctor FOR UPDATE
                """).param("visit", visit).param("doctor", doctor).query(Boolean.class).optional()
                .orElseThrow(() -> new ApiException(40401, "门诊就诊记录不存在"));
        var previous = jdbc.sql(FIELDS + FROM + " x.encounter_id=:visit AND x.request_id=:request")
                .param("visit", visit).param("request", request).query(ExaminationService::read).optional();
        if (previous.isPresent()) {
            var row = previous.get();
            if (!code.equals(row.code()) || !note.equals(row.note())) {
                throw new ApiException(40901, "请求编号已用于另一份检查申请");
            }
            return row;
        }
        if (signed) {
            throw new ApiException(40901, "就诊已结束，不能追加检查");
        }
        if (jdbc.sql("""
                SELECT COUNT(*) FROM ai_triage_exam_orders
                 WHERE encounter_id=:visit AND code=:code AND status NOT IN ('CANCELLED','REVIEWED')
                """).param("visit", visit).param("code", code).query(Long.class).single() > 0) {
            throw new ApiException(40901, "该检查项目已有未完成的申请");
        }
        String id = "EXAM_" + UUID.randomUUID();
        jdbc.sql("""
                INSERT INTO ai_triage_exam_orders
                    (exam_id, encounter_id, request_id, code, name, price_cents, note, status, created_at_ms)
                VALUES (:id, :visit, :request, :code, :name, :price, :note, 'UNPAID', :now)
                """).param("id", id).param("visit", visit).param("request", request).param("code", code)
                .param("name", item.name()).param("price", item.priceCents()).param("note", note)
                .param("now", System.currentTimeMillis()).update();
        return exam(id);
    }

    private static String text(String value, int max, boolean required) {
        if (value == null || (required && value.isBlank()) || value.codePointCount(0, value.length()) > max) {
            throw new ApiException(40001, "请核对检查申请或报告内容");
        }
        return value.strip();
    }

    private Exam lock(String id) {
        jdbc.sql("SELECT exam_id FROM ai_triage_exam_orders WHERE exam_id=:id FOR UPDATE").param("id", id)
                .query(String.class).optional().orElseThrow(ExaminationService::notFound);
        return exam(id);
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Exam cancel(String doctor, String id) {
        var order = lock(id);
        if (!doctor.equals(order.doctorId())) throw notFound();
        if ("CANCELLED".equals(order.status())) return order;
        if (!"UNPAID".equals(order.status())) throw new ApiException(40901, "仅能撤销未缴费的检查申请");
        jdbc.sql("UPDATE ai_triage_exam_orders SET status='CANCELLED', cancelled_at_ms=:now WHERE exam_id=:id")
                .param("now", System.currentTimeMillis()).param("id", id).update();
        return exam(id);
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Exam simulatePayment(String patient, String id) {
        var order = lock(id);
        if (!patient.equals(order.patientId())) throw notFound();
        if (order.receiptNo() != null) {
            if ("PAID".equals(order.status())) outbox.ensurePayment(order, System.currentTimeMillis());
            return exam(id);
        }
        if (!"UNPAID".equals(order.status())) throw new ApiException(40901, "该申请不能缴费");
        long now = System.currentTimeMillis();
        jdbc.sql("""
                UPDATE ai_triage_exam_orders
                   SET status='PAID', paid_at_ms=:now, receipt_no=:receipt WHERE exam_id=:id
                """).param("now", now).param("receipt", "SIM_" + UUID.randomUUID())
                .param("id", id).update();
        var paid = exam(id);
        outbox.payment(paid, now);
        return paid;
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Exam call(String operator, String id) {
        var order = lock(id);
        if (!"PAID".equals(order.status())) {
            throw new ApiException(40901, "仅能呼叫当前已缴费且待采样的检查申请");
        }
        writeCalled(id, System.currentTimeMillis());
        return exam(id);
    }

    private void writeCalled(String id, long calledAt) {
        int changed = jdbc.sql("""
                UPDATE ai_triage_lab_states SET called_at_ms=:called WHERE exam_id=:id
                """).param("called", calledAt).param("id", id).update();
        if (changed == 0) {
            jdbc.sql("""
                    INSERT INTO ai_triage_lab_states (exam_id, called_at_ms, performed_at_ms)
                    VALUES (:id, :called, NULL)
                    """).param("called", calledAt).param("id", id).update();
        }
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Exam accept(String operator, String id) {
        var order = lock(id);
        if (operator.equals(order.labId())) {
            if ("ACCEPTED".equals(order.status())) outbox.inService(order, order.acceptedAtMs());
            return order;
        }
        if (!"PAID".equals(order.status())) throw new ApiException(40901, "仅能受理已缴费且尚未受理的申请");
        long now = System.currentTimeMillis();
        jdbc.sql("UPDATE ai_triage_exam_orders SET status='ACCEPTED', accepted_at_ms=:now, lab_id=:operator WHERE exam_id=:id")
                .param("now", now).param("operator", operator).param("id", id).update();
        var accepted = exam(id);
        outbox.inService(accepted, now);
        return accepted;
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Exam perform(String operator, String id) {
        var order = lock(id);
        if (!operator.equals(order.labId())) throw notFound();
        if (order.performedAtMs() != null) return order;
        if (!"ACCEPTED".equals(order.status()) && !"PUBLISHED".equals(order.status())
                && !"REVIEWED".equals(order.status())) {
            throw new ApiException(40901, "仅能完成已受理检查的采样");
        }
        long performedAt = "PUBLISHED".equals(order.status()) || "REVIEWED".equals(order.status())
                ? (order.publishedAtMs() == null ? System.currentTimeMillis() : order.publishedAtMs())
                : System.currentTimeMillis();
        writePerformed(id, performedAt);
        var performed = exam(id);
        outbox.completed(performed, performedAt);
        return performed;
    }

    private void writePerformed(String id, long performedAt) {
        int changed = jdbc.sql("""
                UPDATE ai_triage_lab_states SET performed_at_ms=:performed WHERE exam_id=:id
                """).param("performed", performedAt).param("id", id).update();
        if (changed == 0) {
            jdbc.sql("""
                    INSERT INTO ai_triage_lab_states (exam_id, called_at_ms, performed_at_ms)
                    VALUES (:id, NULL, :performed)
                    """).param("performed", performedAt).param("id", id).update();
        }
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Exam publish(String operator, String id, String summary, String reportText) {
        var order = lock(id);
        if (!operator.equals(order.labId())) throw notFound();
        String conclusion = text(summary, 2000, true);
        String report = text(reportText, 4000, true);
        if (order.publishedAtMs() != null && conclusion.equals(order.summary()) && report.equals(order.reportText())) {
            if (order.performedAtMs() == null) {
                long completedAt = order.publishedAtMs();
                writePerformed(id, completedAt);
                outbox.completed(exam(id), completedAt);
            }
            return exam(id);
        }
        if (!"ACCEPTED".equals(order.status()) && !"PERFORMED".equals(order.status())) {
            throw new ApiException(40901, "报告已发布或申请尚未受理");
        }
        long now = System.currentTimeMillis();
        long performedAt = order.performedAtMs() == null ? now : order.performedAtMs();
        if (order.performedAtMs() == null) writePerformed(id, performedAt);
        jdbc.sql("""
                UPDATE ai_triage_exam_orders
                   SET status='PUBLISHED', published_at_ms=:now, summary=:summary, report_text=:report WHERE exam_id=:id
                """).param("now", now).param("summary", conclusion).param("report", report)
                .param("id", id).update();
        var published = exam(id);
        outbox.completed(published, performedAt);
        return published;
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Exam review(String doctor, String id) {
        var order = lock(id);
        if (!doctor.equals(order.doctorId())) throw notFound();
        if ("REVIEWED".equals(order.status())) return order;
        if (!"PUBLISHED".equals(order.status())) throw new ApiException(40901, "报告尚未发布，不能确认阅览");
        jdbc.sql("UPDATE ai_triage_exam_orders SET status='REVIEWED', reviewed_at_ms=:now WHERE exam_id=:id")
                .param("now", System.currentTimeMillis()).param("id", id).update();
        return exam(id);
    }
}
