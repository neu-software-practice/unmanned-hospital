package com.neusoft.triage.lab;

import com.neusoft.triage.ApiException;
import com.neusoft.triage.booking.EncounterSignGuard;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.Optional;
import java.util.UUID;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Isolation;
import org.springframework.transaction.annotation.Transactional;

@Service
class ExaminationService implements EncounterSignGuard {
    // One catalog for clinic orders, consultation advice and patient confirmation.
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
                String reportText, String labId, String orderNo, String billingStatus,
                String journeyStatus, Long journeyCompletedAtMs) {}
    record Page(List<Exam> items, long total) {}
    record Task(String examId, String patientId, String encounterId, String leaseId,
                String orderNo, String name, long priceCents, String action, boolean autoPayEligible) {}
    record Ack(String examId, String leaseId, String orderNo, String status, Long paidAtMs) {
        Ack {
            if (orderNo != null && orderNo.isBlank()) orderNo = null;
            if (paidAtMs != null && paidAtMs == 0) paidAtMs = null;
        }
    }
    record Claim(Task task) {}

    private record Settlement(String orderNo, String billingStatus,
                              boolean refundRequested, boolean cancelRequested, boolean terminal,
                              String leaseId, Long leaseUntilMs, int attempts, long availableAtMs,
                              Long paidAtMs, boolean autoPayEligible) {}

    private static final String FIELDS = "SELECT x.*, e.appointment_id, COALESCE(a.patient_id, o.patient_id) AS patient_id, e.doctor_id, "
            + "e.doctor_name, e.department, s.called_at_ms, s.performed_at_ms, "
            + "t.order_no AS billing_order_no, t.billing_status AS billing_status, "
            + "CASE WHEN j.status IN ('COMPLETED','CANCELLED') THEN j.status "
            + "WHEN EXISTS (SELECT 1 FROM ai_triage_exam_queue_entries q WHERE q.task_id=j.task_id "
            + "AND q.status IN ('WAITING','IN_SERVICE')) THEN 'WAITING' ELSE j.status END AS journey_status, "
            + "j.completed_at_ms AS journey_completed_at_ms ";
    private static final String FROM = """
              FROM ai_triage_exam_orders x
              JOIN ai_triage_encounters e ON x.encounter_id = e.encounter_id
              LEFT JOIN ai_triage_appointments a ON a.appointment_id = e.appointment_id
              LEFT JOIN ai_triage_online_exam_visits o ON o.encounter_id = e.encounter_id AND e.appointment_id IS NULL
              LEFT JOIN ai_triage_lab_states s ON s.exam_id = x.exam_id
              LEFT JOIN ai_triage_exam_settlements t ON t.exam_id = x.exam_id
              LEFT JOIN ai_triage_exam_tasks j ON j.task_id=x.exam_id
                   AND j.patient_id=a.patient_id AND j.source_system='outpatient'
             WHERE
            """;
    private static final String DETAIL = FIELDS + FROM + " x.exam_id = :id";
    private static final long LEASE_MS = 30_000;
    private static final List<String> BILLING_STATUSES = List.of(
            "UNPAID", "FAILED", "PAYING", "PAID", "REFUNDING", "REFUNDED", "CANCELLED");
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
                rs.getString("lab_id"), rs.getString("billing_order_no"), rs.getString("billing_status"),
                rs.getString("journey_status"), rs.getObject("journey_completed_at_ms", Long.class));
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
            return page("COALESCE(a.patient_id, o.patient_id)=:patient", Map.of("patient", patient), limit, offset);
        }
        return page("COALESCE(a.patient_id, o.patient_id)=:patient AND x.encounter_id=:visit", Map.of("patient", patient, "visit", visit), limit, offset);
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
        return jdbc.sql(DETAIL + " AND COALESCE(a.patient_id, o.patient_id)=:patient").param("id", id).param("patient", patient)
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
                 WHERE encounter_id=:visit AND doctor_id=:doctor AND appointment_id IS NOT NULL FOR UPDATE
                """).param("visit", visit).param("doctor", doctor).query(Boolean.class).optional()
                .orElseThrow(() -> new ApiException(40401, "门诊就诊记录不存在"));
        return create(visit, request, item, note, signed, true);
    }

    record OnlineAdvice(String sessionId, int turnNo, String patientId, String doctorId, String doctorName,
                        List<String> names, String code, long priceCents) {}
    record OnlineOptions(int turnNo, List<Item> items, List<Exam> orders) {}

    // Only the gateway can supply the verified snapshot. A quote never creates
    // an encounter. The same turn and code always refer to the same order.
    @Transactional(isolation = Isolation.READ_COMMITTED)
    public OnlineOptions online(OnlineAdvice input) {
        if (input == null || input.sessionId() == null || !input.sessionId().matches("SES_[a-zA-Z0-9_-]{1,60}")
                || input.turnNo() < 1 || input.patientId() == null || input.patientId().isBlank()
                || input.names() == null || input.names().isEmpty()) {
            throw new ApiException(40001, "检查建议无效");
        }
        var items = CATALOG.stream().filter(i -> input.names().contains(i.name())).toList();
        String visit = "ENC_ON_" + UUID.nameUUIDFromBytes((input.sessionId() + ":" + input.turnNo())
                .getBytes(java.nio.charset.StandardCharsets.UTF_8));
        if (input.code() != null && !input.code().isEmpty()) {
            if (input.doctorId() == null || input.doctorId().isBlank() || input.doctorName() == null
                    || input.doctorName().isBlank()) throw new ApiException(40901, "须由接诊医生审核");
            var item = items.stream().filter(i -> i.code().equals(input.code())).findFirst()
                    .orElseThrow(() -> new ApiException(40001, "项目不在本轮医生建议中"));
            if (item.priceCents() != input.priceCents()) throw new ApiException(40901, "价格已变更，请重新确认");
            jdbc.sql("""
                    INSERT INTO ai_triage_encounters
                    (encounter_id, appointment_id, doctor_id, doctor_name, department, started_at_ms,
                     chief_complaint, present_illness, past_history, physical_examination, diagnosis, treatment)
                    VALUES (:visit, NULL, :doctor, :name, '在线问诊', :now, '', '', '', '', '', '')
                    ON DUPLICATE KEY UPDATE encounter_id=encounter_id
                    """).param("visit", visit).param("doctor", input.doctorId()).param("name", input.doctorName())
                    .param("now", System.currentTimeMillis()).update();
            jdbc.sql("""
                    INSERT INTO ai_triage_online_exam_visits (encounter_id, session_id, turn_no, patient_id)
                    VALUES (:visit, :session, :turn, :patient)
                    ON DUPLICATE KEY UPDATE encounter_id=encounter_id
                    """).param("visit", visit).param("session", input.sessionId()).param("turn", input.turnNo())
                    .param("patient", input.patientId()).update();
            jdbc.sql("""
                    SELECT 1 FROM ai_triage_online_exam_visits o JOIN ai_triage_encounters e ON e.encounter_id=o.encounter_id
                    WHERE o.encounter_id=:visit AND o.session_id=:session AND o.turn_no=:turn
                    AND o.patient_id=:patient AND e.doctor_id=:doctor AND e.appointment_id IS NULL FOR UPDATE
                    """).param("visit", visit).param("session", input.sessionId()).param("turn", input.turnNo())
                    .param("patient", input.patientId()).param("doctor", input.doctorId())
                    .query(Integer.class).optional().orElseThrow(ExaminationService::notFound);
            create(visit, "online:" + item.code(), item, "", false, false);
        }
        return new OnlineOptions(input.turnNo(), items, patientOrders(input.patientId(), visit, 100, 0).items());
    }

    private Exam create(String visit, String request, Item item, String note, boolean signed, boolean autoPay) {
        String code = item.code();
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
        long now = System.currentTimeMillis();
        jdbc.sql("""
                INSERT INTO ai_triage_exam_orders
                    (exam_id, encounter_id, request_id, code, name, price_cents, note, status, created_at_ms)
                VALUES (:id, :visit, :request, :code, :name, :price, :note, 'UNPAID', :now)
                """).param("id", id).param("visit", visit).param("request", request).param("code", code)
                .param("name", item.name()).param("price", item.priceCents()).param("note", note)
                .param("now", now).update();
        jdbc.sql("""
                INSERT INTO ai_triage_exam_settlements
                    (exam_id, action, auto_pay_eligible, available_at_ms, created_at_ms, updated_at_ms)
                VALUES (:id, 'SYNC', :autoPay, :now, :now, :now)
                """).param("id", id).param("autoPay", autoPay).param("now", now).update();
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
        long now = System.currentTimeMillis();
        var settlement = settlement(id).orElse(null);
        if (settlement != null && "PAID".equals(settlement.billingStatus())
                && !settlement.refundRequested()) {
            finishPaid(order, settlement.orderNo(), settlement.paidAtMs(), now);
            return exam(id);
        }
        if (settlement != null && settlement.orderNo() != null) {
            jdbc.sql("""
                    UPDATE ai_triage_exam_settlements
                       SET cancel_requested=TRUE, action='CANCEL', available_at_ms=:now, updated_at_ms=:now
                     WHERE exam_id=:id
                    """).param("now", now).param("id", id).update();
            return exam(id);
        }
        if (settlement != null && (settlement.attempts() > 0 || settlement.leaseUntilMs() != null)) {
            throw new ApiException(40901, "检查缴费正在处理，请稍后重试");
        }
        jdbc.sql("UPDATE ai_triage_exam_orders SET status='CANCELLED', cancelled_at_ms=:now WHERE exam_id=:id")
                .param("now", now).param("id", id).update();
        if (settlement != null) {
            jdbc.sql("""
                    UPDATE ai_triage_exam_settlements
                       SET action=NULL, cancel_requested=FALSE, refund_requested=FALSE,
                           terminal=TRUE, lease_until_ms=NULL, updated_at_ms=:now
                     WHERE exam_id=:id
                    """).param("now", now).param("id", id).update();
        }
        return exam(id);
    }

    public Exam simulatePayment(String patient, String id) {
        patientExam(patient, id);
        throw new ApiException(40901, "请通过统一支付订单缴费");
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Task claim() {
        long now = System.currentTimeMillis();
        var due = jdbc.sql("""
                SELECT t.exam_id
                  FROM ai_triage_exam_settlements t
                  JOIN ai_triage_exam_orders x ON x.exam_id=t.exam_id
                 WHERE t.terminal=FALSE AND t.available_at_ms<=:now
                   AND (t.lease_until_ms IS NULL OR t.lease_until_ms<=:now)
                   AND x.receipt_no IS NULL
                   AND (x.status='UNPAID'
                        OR (x.status='PAID' AND t.refund_requested=TRUE
                            AND t.order_no IS NOT NULL AND t.order_no<>''
                            AND SUBSTRING(t.order_no, 1, 4)<>'SIM_'))
                 ORDER BY t.available_at_ms, t.exam_id LIMIT 20
                """).param("now", now).query(String.class).list();
        for (String id : due) {
            var task = claimLocked(id, false, now);
            if (task != null) return task;
        }
        var legacy = jdbc.sql("""
                SELECT x.exam_id
                  FROM ai_triage_exam_orders x
                  LEFT JOIN ai_triage_exam_settlements t ON t.exam_id=x.exam_id
                 WHERE t.exam_id IS NULL AND x.status='UNPAID' AND x.receipt_no IS NULL
                 ORDER BY x.created_at_ms, x.exam_id LIMIT 20
                """).query(String.class).list();
        for (String id : legacy) {
            var task = claimLocked(id, false, now);
            if (task != null) return task;
        }
        return null;
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Task claim(String examId, String patientId, String doctorId) {
        if (examId == null || examId.isBlank() || (patientId == null) == (doctorId == null)) {
            throw new ApiException(40001, "请指定检查申请和患者或医生身份");
        }
        var order = lock(examId);
        if (patientId != null && !patientId.equals(order.patientId())) throw notFound();
        if (doctorId != null && !doctorId.equals(order.doctorId())) throw notFound();
        return claimOwnedLocked(order, true, System.currentTimeMillis());
    }

    private Task claimLocked(String id, boolean ignoreDelay, long now) {
        return claimOwnedLocked(lock(id), ignoreDelay, now);
    }

    private Task claimOwnedLocked(Exam order, boolean ignoreDelay, long now) {
        boolean unpaid = "UNPAID".equals(order.status());
        boolean paid = "PAID".equals(order.status());
        if ((!unpaid && !paid) || order.receiptNo() != null) return null;
        var settlement = settlement(order.examId()).orElseGet(() -> {
            insertSettlement(order.examId(), now);
            return settlement(order.examId()).orElseThrow();
        });
        if (settlement.terminal()) return null;
        if (!ignoreDelay && settlement.availableAtMs() > now) return null;
        if (settlement.leaseUntilMs() != null && settlement.leaseUntilMs() > now) return null;
        boolean refund = settlement.refundRequested()
                && settlement.orderNo() != null && !settlement.orderNo().isBlank()
                && !settlement.orderNo().startsWith("SIM_");
        if (paid && !refund) return null;
        if ("PAID".equals(settlement.billingStatus()) && !settlement.refundRequested()) {
            finishPaid(order, settlement.orderNo(), settlement.paidAtMs(), now);
            return null;
        }
        if (("REFUNDED".equals(settlement.billingStatus()) || "CANCELLED".equals(settlement.billingStatus()))
                && !settlement.refundRequested()) {
            finishCancelled(order, "REFUNDED".equals(settlement.billingStatus()), now);
            return null;
        }
        String action = refund ? "REFUND"
                : settlement.cancelRequested() && settlement.orderNo() != null
                ? ("PAYING".equals(settlement.billingStatus()) ? "SYNC" : "CANCEL") : "SYNC";
        String lease = UUID.randomUUID().toString();
        jdbc.sql("""
                UPDATE ai_triage_exam_settlements
                   SET action=:action, lease_id=:lease, lease_until_ms=:expires,
                       attempts=attempts+1, available_at_ms=:now, updated_at_ms=:now
                 WHERE exam_id=:id
                """).param("action", action).param("lease", lease).param("expires", now + LEASE_MS)
                .param("now", now).param("id", order.examId()).update();
        return new Task(order.examId(), order.patientId(), order.encounterId(), lease,
                settlement.orderNo(), order.name(), order.priceCents(), action, settlement.autoPayEligible());
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public void refund(String examId, String patientId, String orderNo) {
        if (examId == null || examId.isBlank() || patientId == null || patientId.isBlank()
                || orderNo == null || orderNo.isBlank() || orderNo.length() > 64) {
            throw new ApiException(40001, "无效的检查退款申请");
        }
        var order = lock(examId);
        if (!patientId.equals(order.patientId())) throw notFound();
        var settlement = settlement(examId).orElseThrow(() -> new ApiException(40901, "该检查申请尚未绑定支付订单"));
        if (!orderNo.equals(settlement.orderNo())) {
            throw new ApiException(40901, "检查申请与支付订单不匹配");
        }
        if (orderNo.startsWith("SIM_")) {
            throw new ApiException(40901, "模拟支付订单不能发起退款");
        }
        if ("REFUNDED".equals(settlement.billingStatus())) return;
        if (order.acceptedAtMs() != null || !"PAID".equals(order.status())) {
            throw new ApiException(40901, "仅未受理的已支付检查申请可以退款");
        }
        if (!settlement.refundRequested() && !"PAID".equals(settlement.billingStatus())
                && !"REFUNDING".equals(settlement.billingStatus())) {
            throw new ApiException(40901, "检查申请尚未支付");
        }
        long now = System.currentTimeMillis();
        jdbc.sql("""
                UPDATE ai_triage_exam_settlements
                   SET refund_requested=TRUE, action='REFUND', terminal=FALSE,
                       available_at_ms=:now, updated_at_ms=:now
                 WHERE exam_id=:id
                """).param("now", now).param("id", examId).update();
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public void acknowledge(Ack ack) {
        if (ack == null || ack.examId() == null || ack.examId().isBlank()
                || ack.leaseId() == null || ack.leaseId().isBlank() || ack.leaseId().length() > 64
                || !BILLING_STATUSES.contains(ack.status()) && !"RETRY".equals(ack.status())
                || ack.orderNo() != null && (ack.orderNo().isBlank() || ack.orderNo().length() > 64)
                || ack.paidAtMs() != null && ack.paidAtMs() < 0) {
            throw new ApiException(40001, "无效的检查结算回执");
        }
        long now = System.currentTimeMillis();
        var order = lock(ack.examId());
        var settlement = settlement(ack.examId())
                .orElseThrow(() -> new ApiException(40401, "检查结算任务不存在"));
        String orderNo = bindOrderNo(settlement.orderNo(), ack.orderNo());
        boolean sameOutcome = Objects.equals(settlement.billingStatus(), ack.status())
                && (ack.orderNo() == null || Objects.equals(settlement.orderNo(), ack.orderNo()));
        if (!Objects.equals(settlement.leaseId(), ack.leaseId())) {
            if (sameOutcome && !"RETRY".equals(ack.status())) return;
            throw new ApiException(40901, "检查结算租约不匹配");
        }
        if (settlement.leaseUntilMs() == null) {
            if ("RETRY".equals(ack.status()) || sameOutcome) return;
            throw new ApiException(40901, "检查结算回执已处理");
        }
        if (settlement.leaseUntilMs() <= now) {
            throw new ApiException(40901, "检查结算租约已过期");
        }
        long next = now + retryDelay(settlement.attempts());
        if ("RETRY".equals(ack.status())) {
            jdbc.sql("""
                    UPDATE ai_triage_exam_settlements
                       SET order_no=:order_no, lease_until_ms=NULL, available_at_ms=:next, updated_at_ms=:now
                     WHERE exam_id=:id
                    """).param("order_no", orderNo).param("next", next).param("now", now)
                    .param("id", ack.examId()).update();
            return;
        }
        if (orderNo == null && List.of("PAID", "REFUNDING", "REFUNDED").contains(ack.status())) {
            throw new ApiException(40001, "支付状态缺少订单号");
        }
        switch (ack.status()) {
            case "PAID" -> {
                if (settlement.refundRequested()) {
                    jdbc.sql("""
                            UPDATE ai_triage_exam_settlements
                               SET order_no=:order_no, billing_status='PAID', action='REFUND',
                                   terminal=FALSE, lease_until_ms=NULL, available_at_ms=:next,
                                   paid_at_ms=COALESCE(:paid, paid_at_ms), updated_at_ms=:now
                             WHERE exam_id=:id
                            """).param("order_no", orderNo).param("next", next)
                            .param("paid", ack.paidAtMs()).param("now", now).param("id", ack.examId()).update();
                } else {
                    finishPaid(order, orderNo,
                            ack.paidAtMs() == null ? now : ack.paidAtMs(), now);
                }
            }
            case "REFUNDING" -> jdbc.sql("""
                    UPDATE ai_triage_exam_settlements
                       SET order_no=:order_no, billing_status='REFUNDING', refund_requested=TRUE,
                           action='REFUND', terminal=FALSE, lease_until_ms=NULL,
                           available_at_ms=:next, updated_at_ms=:now
                     WHERE exam_id=:id
                    """).param("order_no", orderNo).param("next", next).param("now", now)
                    .param("id", ack.examId()).update();
            case "REFUNDED" -> {
                jdbc.sql("""
                        UPDATE ai_triage_exam_settlements
                           SET order_no=:order_no, billing_status='REFUNDED', refund_requested=FALSE,
                               cancel_requested=FALSE, action=NULL, terminal=TRUE,
                               lease_until_ms=NULL, updated_at_ms=:now
                         WHERE exam_id=:id
                        """).param("order_no", orderNo).param("now", now)
                        .param("id", ack.examId()).update();
                finishCancelled(order, true, now);
            }
            case "CANCELLED" -> {
                if (settlement.refundRequested()) {
                    jdbc.sql("""
                            UPDATE ai_triage_exam_settlements
                               SET order_no=:order_no, billing_status='CANCELLED', action='REFUND',
                                   terminal=FALSE, lease_until_ms=NULL, available_at_ms=:next,
                                   updated_at_ms=:now
                             WHERE exam_id=:id
                            """).param("order_no", orderNo).param("next", next).param("now", now)
                            .param("id", ack.examId()).update();
                } else {
                    jdbc.sql("""
                            UPDATE ai_triage_exam_settlements
                               SET order_no=:order_no, billing_status='CANCELLED', cancel_requested=FALSE,
                                   action=NULL, terminal=TRUE, lease_until_ms=NULL, updated_at_ms=:now
                             WHERE exam_id=:id
                            """).param("order_no", orderNo).param("now", now)
                            .param("id", ack.examId()).update();
                    finishCancelled(order, false, now);
                }
            }
            default -> {
                String action = settlement.refundRequested() ? "REFUND"
                        : settlement.cancelRequested() && orderNo != null
                        ? ("PAYING".equals(ack.status()) ? "SYNC" : "CANCEL") : "SYNC";
                jdbc.sql("""
                        UPDATE ai_triage_exam_settlements
                           SET order_no=:order_no, billing_status=:status, action=:action,
                               terminal=FALSE, lease_until_ms=NULL, available_at_ms=:next,
                               updated_at_ms=:now
                         WHERE exam_id=:id
                        """).param("order_no", orderNo).param("status", ack.status())
                        .param("action", action).param("next", next).param("now", now)
                        .param("id", ack.examId()).update();
            }
        }
    }

    private static String bindOrderNo(String current, String incoming) {
        if (incoming != null && current != null && !incoming.equals(current)) {
            throw new ApiException(40901, "支付订单号不匹配");
        }
        return current == null ? incoming : current;
    }

    private static long retryDelay(int attempts) {
        return Math.min(60_000L, 3_000L << Math.min(Math.max(attempts - 1, 0), 5));
    }

    private void finishPaid(Exam order, String orderNo, Long paidAt, long now) {
        long paid = paidAt == null ? now : paidAt;
        jdbc.sql("""
                UPDATE ai_triage_exam_settlements
                   SET order_no=:order_no, billing_status='PAID', action=NULL,
                       cancel_requested=FALSE, refund_requested=FALSE, terminal=TRUE,
                       lease_until_ms=NULL, paid_at_ms=:paid, updated_at_ms=:now
                 WHERE exam_id=:id
                """).param("order_no", orderNo).param("paid", paid).param("now", now)
                .param("id", order.examId()).update();
        if ("UNPAID".equals(order.status())) {
            jdbc.sql("""
                    UPDATE ai_triage_exam_orders SET status='PAID', paid_at_ms=:paid WHERE exam_id=:id
                    """).param("paid", paid).param("id", order.examId()).update();
            outbox.payment(exam(order.examId()), paid);
        }
    }

    private void finishCancelled(Exam order, boolean notifyOutbox, long now) {
        if (List.of("UNPAID", "PAID").contains(order.status())) {
            jdbc.sql("""
                    UPDATE ai_triage_exam_orders
                       SET status='CANCELLED', cancelled_at_ms=:now
                     WHERE exam_id=:id
                    """).param("now", now).param("id", order.examId()).update();
            if (notifyOutbox) outbox.cancelled(exam(order.examId()), now);
        }
    }

    private boolean refundPending(String examId) {
        return jdbc.sql("""
                SELECT COUNT(*) FROM ai_triage_exam_settlements
                 WHERE exam_id=:id AND (refund_requested=TRUE OR action='REFUND'
                   OR billing_status IN ('REFUNDING','REFUNDED'))
                """).param("id", examId).query(Long.class).single() > 0;
    }

    private void insertSettlement(String examId, long now) {
        // Backfilled historical UNPAID examinations keep the schema default FALSE so
        // they are never auto-deducted; the patient can still pay the order actively.
        jdbc.sql("""
                INSERT INTO ai_triage_exam_settlements
                    (exam_id, action, available_at_ms, created_at_ms, updated_at_ms)
                VALUES (:id, 'SYNC', :now, :now, :now)
                """).param("id", examId).param("now", now).update();
    }

    private Optional<Settlement> settlement(String examId) {
        return jdbc.sql("""
                SELECT exam_id, order_no, billing_status, refund_requested, cancel_requested,
                       terminal, lease_id, lease_until_ms, attempts, available_at_ms, paid_at_ms,
                       auto_pay_eligible
                  FROM ai_triage_exam_settlements WHERE exam_id=:id
                """).param("id", examId).query((rs, index) -> new Settlement(
                rs.getString("order_no"), rs.getString("billing_status"),
                rs.getBoolean("refund_requested"), rs.getBoolean("cancel_requested"), rs.getBoolean("terminal"),
                rs.getString("lease_id"), rs.getObject("lease_until_ms", Long.class), rs.getInt("attempts"),
                rs.getLong("available_at_ms"), rs.getObject("paid_at_ms", Long.class),
                rs.getBoolean("auto_pay_eligible"))).optional();
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Exam call(String operator, String id) {
        var order = lock(id);
        if (refundPending(id)) throw new ApiException(40901, "检查申请正在退款，不能叫号");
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
        if (refundPending(id)) throw new ApiException(40901, "检查申请正在退款，不能受理");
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
