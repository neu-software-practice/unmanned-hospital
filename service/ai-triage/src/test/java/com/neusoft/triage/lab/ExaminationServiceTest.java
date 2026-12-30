package com.neusoft.triage.lab;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.PropertyNamingStrategies;
import com.neusoft.triage.ApiException;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.List;
import java.util.UUID;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.core.io.ByteArrayResource;
import org.springframework.core.io.ClassPathResource;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.DriverManagerDataSource;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;

class ExaminationServiceTest {
    private final String patient = "P_" + UUID.randomUUID();
    private final String doctor = "DOC_" + UUID.randomUUID();
    private final String operator = "LAB_" + UUID.randomUUID();
    private DriverManagerDataSource database;
    private JdbcClient jdbc;
    private ObjectMapper json;
    private ExaminationService exams;
    private String appointment;
    private String visit;

    @BeforeEach
    void setUp() throws IOException {
        database = new DriverManagerDataSource(
                "jdbc:h2:mem:lab-" + UUID.randomUUID()
                        + ";MODE=MySQL;DB_CLOSE_DELAY=-1;LOCK_TIMEOUT=5000", "sa", "");
        // Running the lab migration twice models an existing installation starting up again.
        runSql("schema.sql");
        runSql("lab-schema.sql");
        runSqlText("""
                CREATE TABLE ai_triage_navigation_nodes (
                    node_id VARCHAR(64) PRIMARY KEY,
                    floor INT NOT NULL,
                    x DOUBLE NOT NULL,
                    y DOUBLE NOT NULL,
                    z DOUBLE NOT NULL,
                    node_type VARCHAR(32) NOT NULL
                );
                CREATE TABLE ai_triage_navigation_locations (
                    location_id VARCHAR(64) PRIMARY KEY,
                    name VARCHAR(100) NOT NULL,
                    department VARCHAR(100),
                    zone_code VARCHAR(32) NOT NULL,
                    location_type VARCHAR(32) NOT NULL,
                    position_type VARCHAR(32) NOT NULL,
                    node_id VARCHAR(64) NOT NULL,
                    CONSTRAINT fk_test_nav_location_node FOREIGN KEY (node_id)
                        REFERENCES ai_triage_navigation_nodes (node_id)
                );
                """);
        runSql("exam-scheduling-schema.sql");
        runSql("lab-mapping-migration.sql");
        runSql("lab-schema.sql");
        runSql("lab-mapping-migration.sql");
        jdbc = JdbcClient.create(database);
        json = new ObjectMapper().setPropertyNamingStrategy(PropertyNamingStrategies.SNAKE_CASE);
        exams = new ExaminationService(jdbc, new LabOutbox(jdbc, json));

        String slot = "SLOT_" + UUID.randomUUID();
        appointment = "APPT_" + UUID.randomUUID();
        visit = "VISIT_" + UUID.randomUUID();
        jdbc.sql("""
                INSERT INTO ai_triage_slots
                    (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
                VALUES (:slot, :doctor, '医生甲', '全科', :day, 'AM', 10, TRUE)
                """).param("slot", slot).param("doctor", doctor)
                .param("day", LocalDate.now(ZoneId.of("Asia/Shanghai"))).update();
        jdbc.sql("""
                INSERT INTO ai_triage_appointments
                    (appointment_id, patient_id, slot_id, status, created_at_ms)
                VALUES (:appointment, :patient, :slot, 'BOOKED', 1000)
                """).param("appointment", appointment).param("patient", patient)
                .param("slot", slot).update();
        jdbc.sql("""
                INSERT INTO ai_triage_encounters
                    (encounter_id, appointment_id, doctor_id, doctor_name, department, started_at_ms,
                     version, chief_complaint, present_illness, past_history, physical_examination,
                     diagnosis, treatment)
                VALUES (:visit, :appointment, :doctor, '医生甲', '全科', 2000, 0,
                        '', '', '', '', '', '')
                """).param("visit", visit).param("appointment", appointment)
                .param("doctor", doctor).update();
    }

    @Test
    void patientReadsNavigationCompletionWithoutChangingClinicalStatus() {
        var order = exams.order(doctor, visit, "journey-status", "CBC", "");
        insertTask(order.examId(), order.examId(), "outpatient", "CBC", "COMPLETED");
        var detail = exams.patientExam(patient, order.examId());
        assertThat(detail.status()).isEqualTo("UNPAID");
        assertThat(detail.journeyStatus()).isEqualTo("COMPLETED");
        assertThat(detail.journeyCompletedAtMs()).isEqualTo(5000L);
        assertThat(exams.patientOrders(patient, visit, 20, 0).items().get(0).journeyStatus())
                .isEqualTo("COMPLETED");
        assertThat(exams.patientOrders("OTHER", null, 20, 0).items()).isEmpty();
    }

    @Test
    void onlineOrdersRequireConfirmationAndReuseLabWorkflowWithoutAnAppointment() {
        var names = List.of("血常规", "外院项目");
        var quote = exams.online(new ExaminationService.OnlineAdvice("SES_test", 2, patient, null, null, names, "", 0));
        assertThat(quote.items()).extracting(ExaminationService.Item::code).containsExactly("CBC");
        assertThat(quote.orders()).isEmpty();
        assertThatThrownBy(() -> exams.online(new ExaminationService.OnlineAdvice(
                "SES_test", 2, patient, null, null, names, "CBC", 2000))).isInstanceOf(ApiException.class);
        assertThatThrownBy(() -> exams.online(new ExaminationService.OnlineAdvice(
                "SES_test", 2, patient, doctor, "医生", names, "CBC", 1))).isInstanceOf(ApiException.class);
        assertThatThrownBy(() -> exams.online(new ExaminationService.OnlineAdvice(
                "SES_test", 2, patient, doctor, "医生", names, "CT", 15000))).isInstanceOf(ApiException.class);
        var input = new ExaminationService.OnlineAdvice("SES_test", 2, patient, doctor, "医生", names, "CBC", 2000);
        var row = exams.online(input).orders().get(0);
        assertThat(row.appointmentId()).isNull();
        assertThat(row.status()).isEqualTo("UNPAID");
        assertThat(exams.online(input).orders()).containsExactly(row);
        assertThatThrownBy(() -> exams.patientExam("other", row.examId())).isInstanceOf(ApiException.class);
        assertThatThrownBy(() -> exams.order(doctor, row.encounterId(), "fake", "CT", "")).isInstanceOf(ApiException.class);
        var task = exams.claim(row.examId(), patient, null);
        assertThat(task.autoPayEligible()).isFalse();
        exams.acknowledge(new ExaminationService.Ack(row.examId(), task.leaseId(), "ORD_" + row.examId(), "PAID", 2500L));
        exams.accept(operator, row.examId());
        exams.publish(operator, row.examId(), "结果摘要", "报告正文");
        assertThat(exams.online(input).orders().get(0).summary()).isEqualTo("结果摘要");
        assertThat(exams.review(doctor, row.examId()).status()).isEqualTo("REVIEWED");
    }

    @Test
    void paymentCallAcceptPerformAndPublishUseOrderedOutbox() throws Exception {
        var ct = exams.order(doctor, visit, UUID.randomUUID().toString(), "CT", "胸部");
        var us = exams.order(doctor, visit, UUID.randomUUID().toString(), "US", "腹部");
        assertThat(ct.priceCents()).isEqualTo(15000);
        assertThat(us.priceCents()).isEqualTo(8000);

        assertThatThrownBy(() -> exams.call(operator, ct.examId()))
                .isInstanceOf(ApiException.class);
        var paymentTask = exams.claim(ct.examId(), patient, null);
        assertThat(paymentTask.action()).isEqualTo("SYNC");
        assertThat(paymentTask.orderNo()).isNull();
        assertThat(paymentTask.autoPayEligible()).isTrue();
        assertThat(jdbc.sql("SELECT auto_pay_eligible FROM ai_triage_exam_settlements WHERE exam_id=:id")
                .param("id", ct.examId()).query(Boolean.class).single()).isTrue();
        exams.acknowledge(new ExaminationService.Ack(ct.examId(), paymentTask.leaseId(),
                "ORD_" + ct.examId(), "PAID", 2500L));
        var paid = exams.patientExam(patient, ct.examId());
        assertThat(paid.status()).isEqualTo("PAID");
        assertThat(paid.orderNo()).isEqualTo("ORD_" + ct.examId());
        assertThat(paid.billingStatus()).isEqualTo("PAID");
        assertThat(paid.calledAtMs()).isNull();
        assertThat(outboxRows(ct.examId())).singleElement().satisfies(row -> {
            assertThat(row.path("event_seq").asInt()).isEqualTo(10);
            assertThat(row.path("event_type").asText()).isEqualTo("TASK_SYNC");
            assertThat(row.path("status").asText()).isEqualTo("PENDING");
        });
        JsonNode payment = payload(ct.examId(), 10);
        assertThat(payment.path("source_system").asText()).isEqualTo("outpatient");
        JsonNode task = payment.path("tasks").get(0);
        assertThat(task.path("task_id").asText()).isEqualTo(ct.examId());
        assertThat(task.path("patient_id").asText()).isEqualTo(patient);
        assertThat(task.path("source_patient_id").asText()).isEqualTo(patient);
        assertThat(task.path("source_order_id").asText()).isEqualTo(visit);
        assertThat(task.path("source_order_item_id").asText()).isEqualTo(ct.examId());
        assertThat(task.path("source_registration_id").asText()).isEqualTo(ct.appointmentId());
        assertThat(task.path("exam_item_id").asText()).isEqualTo("CT");
        assertThat(task.path("status").asText()).isEqualTo("PENDING");
        assertThat(task.path("completed_at_ms").isNull()).isTrue();

        var called = exams.call(operator, ct.examId());
        assertThat(called.status()).isEqualTo("PAID");
        assertThat(called.calledAtMs()).isNotNull();
        assertThat(exams.patientExam(patient, ct.examId()).calledAtMs()).isNotNull();

        var accepted = exams.accept(operator, ct.examId());
        assertThat(accepted.status()).isEqualTo("ACCEPTED");
        assertThat(accepted.labId()).isEqualTo(operator);
        JsonNode inService = payload(ct.examId(), 20);
        assertThat(inService.path("status").asText()).isEqualTo("IN_SERVICE");
        assertThat(inService.path("location_id").asText()).isEqualTo("ct");
        assertThat(inService.path("queue_entry_id").asText())
                .isEqualTo(LabOutbox.queueEntryId(ct.examId()));
        assertThat(inService.path("service_started_at_ms").asLong()).isEqualTo(accepted.acceptedAtMs());
        assertThat(inService.path("service_ended_at_ms").isNull()).isTrue();
        assertThat(exams.labQueue(operator, "ACCEPTED", 10, 0).items())
                .extracting(ExaminationService.Exam::examId).contains(ct.examId());

        var performed = exams.perform(operator, ct.examId());
        assertThat(performed.status()).isEqualTo("PERFORMED");
        assertThat(performed.performedAtMs()).isNotNull();
        assertThat(exams.labQueue(operator, "ACCEPTED", 10, 0).items())
                .extracting(ExaminationService.Exam::examId).doesNotContain(ct.examId());
        assertThat(exams.labQueue(operator, "PERFORMED", 10, 0).items())
                .extracting(ExaminationService.Exam::examId).contains(ct.examId());
        JsonNode completedTask = payload(ct.examId(), 30);
        assertThat(completedTask.path("tasks").get(0).path("status").asText()).isEqualTo("COMPLETED");
        assertThat(completedTask.path("tasks").get(0).path("completed_at_ms").asLong())
                .isEqualTo(performed.performedAtMs());
        JsonNode completedQueue = payload(ct.examId(), 40);
        assertThat(completedQueue.path("status").asText()).isEqualTo("COMPLETED");
        assertThat(completedQueue.path("service_ended_at_ms").asLong())
                .isEqualTo(performed.performedAtMs());
        assertThat(outboxRows(ct.examId())).extracting(row -> row.path("event_seq").asInt())
                .containsExactly(10, 20, 30, 40);

        exams.acknowledge(new ExaminationService.Ack(ct.examId(), paymentTask.leaseId(),
                "ORD_" + ct.examId(), "PAID", 2500L));
        assertThat(exams.patientExam(patient, ct.examId()).status()).isEqualTo("PERFORMED");
        assertThat(outboxRows(ct.examId())).hasSize(4);
        var published = exams.publish(operator, ct.examId(), "正常", "未见异常");
        assertThat(published.status()).isEqualTo("PUBLISHED");
        assertThat(exams.review(doctor, ct.examId()).status()).isEqualTo("REVIEWED");
    }

    @Test
    void directPublishBackfillsSamplingAndHistoricalPerformOnlyBackfillsOnce() throws Exception {
        var direct = exams.order(doctor, visit, UUID.randomUUID().toString(), "CBC", "");
        pay(direct.examId());
        exams.accept(operator, direct.examId());
        var published = exams.publish(operator, direct.examId(), "正常", "未见异常");
        assertThat(published.status()).isEqualTo("PUBLISHED");
        assertThat(published.performedAtMs()).isNotNull();
        assertThat(outboxRows(direct.examId())).extracting(row -> row.path("event_seq").asInt())
                .containsExactly(10, 20, 30, 40);
        assertThat(exams.perform(operator, direct.examId()).status()).isEqualTo("PUBLISHED");
        assertThat(outboxRows(direct.examId())).hasSize(4);

        var legacy = exams.order(doctor, visit, UUID.randomUUID().toString(), "US", "");
        pay(legacy.examId());
        var accepted = exams.accept(operator, legacy.examId());
        long legacyPublishedAt = accepted.acceptedAtMs() + 1000;
        jdbc.sql("""
                UPDATE ai_triage_exam_orders
                   SET status='PUBLISHED', published_at_ms=:published, summary='历史', report_text='历史报告'
                 WHERE exam_id=:id
                """).param("published", legacyPublishedAt).param("id", legacy.examId()).update();
        var backfilled = exams.perform(operator, legacy.examId());
        assertThat(backfilled.status()).isEqualTo("PUBLISHED");
        assertThat(backfilled.performedAtMs()).isEqualTo(legacyPublishedAt);
        assertThat(payload(legacy.examId(), 40).path("location_id").asText())
                .isEqualTo("ultrasound");
        assertThat(payload(legacy.examId(), 10).path("tasks").get(0).path("exam_item_id").asText())
                .isEqualTo("US");
    }

    @Test
    void everyExamCodeIsPassedToSchedulingUnchanged() {
        for (String code : List.of("CBC", "URINE", "GLU", "CRP", "LIVER", "RENAL", "CT", "US")) {
            assertThat(LabOutbox.examItemId(code)).isEqualTo(code);
        }
    }

    @Test
    void refundIsRepeatableBlocksServiceAndCancelsOnlyAfterBillingConfirmation() throws Exception {
        var order = exams.order(doctor, visit, UUID.randomUUID().toString(), "US", "腹部");
        pay(order.examId());
        String orderNo = "ORD_" + order.examId();

        exams.refund(order.examId(), patient, orderNo);
        exams.refund(order.examId(), patient, orderNo);
        assertThat(exams.patientExam(patient, order.examId()).status()).isEqualTo("PAID");
        assertThatThrownBy(() -> exams.call(operator, order.examId())).isInstanceOf(ApiException.class);
        assertThatThrownBy(() -> exams.accept(operator, order.examId())).isInstanceOf(ApiException.class);

        var refund = exams.claim(order.examId(), patient, null);
        assertThat(refund.action()).isEqualTo("REFUND");
        assertThat(refund.orderNo()).isEqualTo(orderNo);
        exams.acknowledge(new ExaminationService.Ack(order.examId(), refund.leaseId(), orderNo,
                "REFUNDING", null));
        assertThat(exams.patientExam(patient, order.examId()).status()).isEqualTo("PAID");

        var confirming = exams.claim(order.examId(), patient, null);
        assertThat(confirming.action()).isEqualTo("REFUND");
        exams.acknowledge(new ExaminationService.Ack(order.examId(), confirming.leaseId(), orderNo,
                "REFUNDED", null));
        var refunded = exams.patientExam(patient, order.examId());
        assertThat(refunded.status()).isEqualTo("CANCELLED");
        assertThat(refunded.billingStatus()).isEqualTo("REFUNDED");
        assertThat(outboxRows(order.examId())).extracting(row -> row.path("event_seq").asInt())
                .containsExactly(10, 50);
        exams.refund(order.examId(), patient, orderNo);

        var reopened = exams.order(doctor, visit, UUID.randomUUID().toString(), "US", "复查");
        assertThat(reopened.status()).isEqualTo("UNPAID");
    }

    @Test
    void doctorCancelWaitsForBoundOrderButPaymentWinsTheRace() throws Exception {
        var order = exams.order(doctor, visit, UUID.randomUUID().toString(), "CBC", "");
        var create = exams.claim(order.examId(), patient, null);
        String orderNo = "ORD_" + order.examId();
        exams.acknowledge(new ExaminationService.Ack(order.examId(), create.leaseId(), orderNo,
                "UNPAID", null));

        assertThat(exams.cancel(doctor, order.examId()).status()).isEqualTo("UNPAID");
        var cancel = exams.claim(order.examId(), patient, null);
        assertThat(cancel.action()).isEqualTo("CANCEL");
        exams.acknowledge(new ExaminationService.Ack(order.examId(), cancel.leaseId(), orderNo,
                "PAYING", null));
        var recovery = exams.claim(order.examId(), patient, null);
        assertThat(recovery.action()).isEqualTo("SYNC");
        exams.acknowledge(new ExaminationService.Ack(order.examId(), recovery.leaseId(), orderNo,
                "PAID", 2600L));
        var paid = exams.patientExam(patient, order.examId());
        assertThat(paid.status()).isEqualTo("PAID");
        assertThat(paid.billingStatus()).isEqualTo("PAID");
        assertThat(exams.claim(order.examId(), patient, null)).isNull();
        assertThat(outboxRows(order.examId())).extracting(row -> row.path("event_seq").asInt())
                .containsExactly(10);
    }

    @Test
    void doctorCannotRaceDirectCancelWithAnUnboundCreationLease() throws Exception {
        var order = exams.order(doctor, visit, UUID.randomUUID().toString(), "GLU", "");
        var create = exams.claim(order.examId(), patient, null);
        assertThatThrownBy(() -> exams.cancel(doctor, order.examId()))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("稍后重试");
        exams.acknowledge(new ExaminationService.Ack(order.examId(), create.leaseId(), "",
                "RETRY", 0L));
        assertThatThrownBy(() -> exams.cancel(doctor, order.examId()))
                .isInstanceOf(ApiException.class);
    }

    @Test
    void unpaidAndRetryAcksReleaseTheLeaseForBoundedPolling() throws Exception {
        var order = exams.order(doctor, visit, UUID.randomUUID().toString(), "CRP", "");
        var first = exams.claim(order.examId(), patient, null);
        String orderNo = "ORD_" + order.examId();
        exams.acknowledge(new ExaminationService.Ack(order.examId(), first.leaseId(), orderNo,
                "UNPAID", null));
        assertThat(exams.claim()).isNull();

        jdbc.sql("UPDATE ai_triage_exam_settlements SET available_at_ms=0 WHERE exam_id=:id")
                .param("id", order.examId()).update();
        var retry = exams.claim();
        assertThat(retry.action()).isEqualTo("SYNC");
        assertThat(retry.orderNo()).isEqualTo(orderNo);
        exams.acknowledge(new ExaminationService.Ack(order.examId(), retry.leaseId(), orderNo,
                "RETRY", null));
        assertThat(exams.claim()).isNull();

        jdbc.sql("UPDATE ai_triage_exam_settlements SET available_at_ms=0 WHERE exam_id=:id")
                .param("id", order.examId()).update();
        var failed = exams.claim();
        var failedAck = new ExaminationService.Ack(order.examId(), failed.leaseId(), orderNo,
                "FAILED", null);
        exams.acknowledge(failedAck);
        exams.acknowledge(failedAck);
        assertThat(exams.patientExam(patient, order.examId()).billingStatus()).isEqualTo("FAILED");
        assertThat(exams.claim()).isNull();
    }

    @Test
    void legacyUnpaidIsBackfilledButHistoricalSimReceiptIsReadOnly() throws Exception {
        String legacy = insertOrder("CT");
        var backfilled = exams.claim();
        assertThat(backfilled).isNotNull();
        assertThat(backfilled.autoPayEligible()).isFalse();
        assertThat(jdbc.sql("SELECT COUNT(*) FROM ai_triage_exam_settlements WHERE exam_id=:id")
                .param("id", legacy).query(Long.class).single()).isEqualTo(1);
        assertThat(jdbc.sql("SELECT auto_pay_eligible FROM ai_triage_exam_settlements WHERE exam_id=:id")
                .param("id", legacy).query(Boolean.class).single()).isFalse();

        String historical = insertOrder("US");
        jdbc.sql("""
                UPDATE ai_triage_exam_orders
                   SET status='PAID', receipt_no=:receipt, paid_at_ms=1000
                 WHERE exam_id=:id
                """).param("receipt", "SIM_" + historical).param("id", historical).update();
        assertThat(exams.claim(historical, patient, null)).isNull();
        assertThat(jdbc.sql("SELECT COUNT(*) FROM ai_triage_exam_settlements WHERE exam_id=:id")
                .param("id", historical).query(Long.class).single()).isZero();
    }

    @Test
    void specifiedClaimsEnforcePatientAndDoctorOwnership() {
        var order = exams.order(doctor, visit, UUID.randomUUID().toString(), "CBC", "");
        assertThatThrownBy(() -> exams.claim(order.examId(), "P_OTHER", null))
                .isInstanceOf(ApiException.class);
        assertThatThrownBy(() -> exams.claim(order.examId(), null, "DOC_OTHER"))
                .isInstanceOf(ApiException.class);
        assertThat(exams.claim(order.examId(), null, doctor).action()).isEqualTo("SYNC");
    }

    @Test
    void expiredLeaseCanBeReclaimedWhileLateAcknowledgementIsRejected() {
        var order = exams.order(doctor, visit, UUID.randomUUID().toString(), "RENAL", "");
        var first = exams.claim(order.examId(), patient, null);
        jdbc.sql("UPDATE ai_triage_exam_settlements SET lease_until_ms=0 WHERE exam_id=:id")
                .param("id", order.examId()).update();
        var second = exams.claim(order.examId(), patient, null);
        assertThat(second.leaseId()).isNotEqualTo(first.leaseId());
        assertThatThrownBy(() -> exams.acknowledge(new ExaminationService.Ack(
                order.examId(), first.leaseId(), "ORD_" + order.examId(), "PAID", 2500L)))
                .isInstanceOf(ApiException.class);
        exams.acknowledge(new ExaminationService.Ack(order.examId(), second.leaseId(),
                "ORD_" + order.examId(), "UNPAID", null));
        assertThat(exams.patientExam(patient, order.examId()).billingStatus()).isEqualTo("UNPAID");
    }

    @Test
    void legacyMappingMigrationIsTargetedAndIdempotent() throws Exception {
        String pendingCt = insertOrder("CT");
        String pendingUs = insertOrder("US");
        String completedCt = insertOrder("CT");
        String mismatchedOrder = insertOrder("CBC");
        String manualSource = insertOrder("CT");

        insertTask(pendingCt, pendingCt, "outpatient", "ct", "PENDING");
        insertTask(pendingUs, pendingUs, "outpatient", "ultrasound", "PENDING");
        insertTask(completedCt, completedCt, "outpatient", "ct", "COMPLETED");
        insertTask(mismatchedOrder, mismatchedOrder, "outpatient", "ct", "PENDING");
        insertTask(manualSource, manualSource, "manual", "ct", "PENDING");

        insertOutbox("EVT_CT_PENDING", pendingCt, 10,
                legacyTaskPayload(pendingCt, "ct"), "PENDING");
        insertOutbox("EVT_CT_RETRY", pendingCt, 30,
                legacyTaskPayload(pendingCt, "ct"), "RETRY");
        insertOutbox("EVT_CT_SENT", pendingCt, 40,
                legacyTaskPayload(pendingCt, "ct"), "SENT");
        insertOutbox("EVT_CT_PROCESSING", pendingCt, 50,
                legacyTaskPayload(pendingCt, "ct"), "PROCESSING");
        insertOutbox("EVT_US_PENDING", pendingUs, 10,
                legacyTaskPayload(pendingUs, "ultrasound"), "PENDING");
        insertOutbox("EVT_MISMATCH", mismatchedOrder, 10,
                legacyTaskPayload(mismatchedOrder, "ct"), "PENDING");

        String node = "NODE_" + UUID.randomUUID();
        String location = "LOC_" + UUID.randomUUID();
        jdbc.sql("""
                INSERT INTO ai_triage_navigation_nodes
                    (node_id, floor, x, y, z, node_type)
                VALUES (:node, 1, 0, 0, 0, 'ROOM')
                """).param("node", node).update();
        jdbc.sql("""
                INSERT INTO ai_triage_navigation_locations
                    (location_id, name, zone_code, location_type, position_type, node_id)
                VALUES (:location, 'CT室', 'A', 'ROOM', 'POINT', :node)
                """).param("location", location).param("node", node).update();
        jdbc.sql("""
                INSERT INTO ai_triage_exam_room_configs
                    (location_id, operating_status, active_service_count, updated_at_ms)
                VALUES (:location, 'CLOSED', 0, 0)
                """).param("location", location).update();
        jdbc.sql("""
                INSERT INTO ai_triage_exam_item_locations
                    (source_system, exam_item_id, location_id, estimated_service_s, enabled)
                VALUES ('outpatient', 'ct', :location, 300, TRUE)
                """).param("location", location).update();

        runSql("lab-mapping-migration.sql");
        runSql("lab-mapping-migration.sql");

        assertThat(taskItem(pendingCt)).isEqualTo("CT");
        assertThat(taskItem(pendingUs)).isEqualTo("US");
        assertThat(taskItem(completedCt)).isEqualTo("ct");
        assertThat(taskItem(mismatchedOrder)).isEqualTo("ct");
        assertThat(taskItem(manualSource)).isEqualTo("ct");
        assertThat(payload(pendingCt, 10).path("tasks").get(0)
                .path("exam_item_id").asText()).isEqualTo("CT");
        assertThat(payload(pendingCt, 30).path("tasks").get(0)
                .path("exam_item_id").asText()).isEqualTo("CT");
        assertThat(payload(pendingCt, 40).path("tasks").get(0)
                .path("exam_item_id").asText()).isEqualTo("ct");
        assertThat(payload(pendingCt, 50).path("tasks").get(0)
                .path("exam_item_id").asText()).isEqualTo("ct");
        assertThat(payload(pendingUs, 10).path("tasks").get(0)
                .path("exam_item_id").asText()).isEqualTo("US");
        assertThat(payload(mismatchedOrder, 10).path("tasks").get(0)
                .path("exam_item_id").asText()).isEqualTo("ct");
        assertThat(jdbc.sql("""
                SELECT exam_item_id FROM ai_triage_exam_item_locations
                 WHERE source_system='outpatient' AND location_id=:location
                """).param("location", location).query(String.class).single()).isEqualTo("ct");
    }

    private List<JsonNode> outboxRows(String examId) throws Exception {
        return jdbc.sql("""
                SELECT event_seq, event_type, status, payload
                  FROM ai_triage_lab_outbox WHERE exam_id=:id ORDER BY event_seq
                """).param("id", examId).query((rs, index) -> {
                    try {
                        return json.readTree("{\"event_seq\":" + rs.getInt("event_seq")
                                + ",\"event_type\":\"" + rs.getString("event_type")
                                + "\",\"status\":\"" + rs.getString("status") + "\"}");
                    } catch (Exception error) {
                        throw new IllegalStateException(error);
                    }
                }).list();
    }

    private void pay(String examId) {
        var task = exams.claim(examId, patient, null);
        exams.acknowledge(new ExaminationService.Ack(examId, task.leaseId(),
                "ORD_" + examId, "PAID", 2500L));
    }

    private JsonNode payload(String examId, int sequence) throws Exception {
        String payload = jdbc.sql("""
                SELECT payload FROM ai_triage_lab_outbox
                 WHERE exam_id=:id AND event_seq=:sequence
                """).param("id", examId).param("sequence", sequence)
                .query(String.class).single();
        return json.readTree(payload);
    }

    private void runSql(String file) throws IOException {
        String sql = new ClassPathResource(file).getContentAsString(StandardCharsets.UTF_8)
                .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                .replace(" DEFAULT CHARACTER SET utf8mb4", "")
                .replace("enabled IN (0,1)", "enabled IN (FALSE, TRUE)")
                .replace(" STORED", "");
        runSqlText(sql);
    }

    private void runSqlText(String sql) {
        new ResourceDatabasePopulator(new ByteArrayResource(sql.getBytes(StandardCharsets.UTF_8)))
                .execute(database);
    }

    private void insertTask(String taskId, String sourceOrderItemId, String sourceSystem,
                            String examItemId, String status) {
        String completedAt = "COMPLETED".equals(status) ? "5000" : "NULL";
        jdbc.sql("""
                INSERT INTO ai_triage_exam_tasks
                    (task_id, patient_id, source_system, source_patient_id, source_order_id,
                     source_order_item_id, source_registration_id, exam_item_id, status,
                     ordered_at_ms, completed_at_ms, synced_at_ms)
                VALUES (:task, :patient, :source, :patient, :visit, :sourceItem, :appointment,
                        :item, :status, 3000, %s, 4000)
                """.formatted(completedAt))
                .param("task", taskId).param("patient", patient).param("source", sourceSystem)
                .param("visit", visit).param("sourceItem", sourceOrderItemId)
                .param("appointment", appointment).param("item", examItemId).param("status", status)
                .update();
    }

    private String insertOrder(String code) {
        String examId = "EXAM_" + UUID.randomUUID();
        jdbc.sql("""
                INSERT INTO ai_triage_exam_orders
                    (exam_id, encounter_id, request_id, code, name, price_cents, note,
                     status, created_at_ms)
                VALUES (:exam, :visit, :request, :code, :name, 10000, '', 'UNPAID', 1000)
                """).param("exam", examId).param("visit", visit)
                .param("request", UUID.randomUUID().toString()).param("code", code)
                .param("name", code + "检查").update();
        return examId;
    }

    private String taskItem(String taskId) {
        return jdbc.sql("SELECT exam_item_id FROM ai_triage_exam_tasks WHERE task_id=:id")
                .param("id", taskId).query(String.class).single();
    }

    private void insertOutbox(String eventId, String examId, int sequence,
                              String payload, String status) {
        jdbc.sql("""
                INSERT INTO ai_triage_lab_outbox
                    (event_id, exam_id, event_seq, event_type, payload, status, attempts,
                     available_at_ms, created_at_ms)
                VALUES (:event, :exam, :sequence, 'TASK_SYNC', :payload, :status, 0, 0, 0)
                """).param("event", eventId).param("exam", examId).param("sequence", sequence)
                .param("payload", payload).param("status", status).update();
    }

    private String legacyTaskPayload(String examId, String examItemId) throws Exception {
        var task = new LabOutbox.Task(examId, patient, patient, visit, examId, appointment,
                examItemId, "PENDING", 3000, null);
        return json.writeValueAsString(new LabOutbox.TaskSync(LabOutbox.SOURCE_SYSTEM, List.of(task)));
    }
}
