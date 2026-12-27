package com.neusoft.triage.queue;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import com.neusoft.triage.ApiException;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.List;
import java.util.UUID;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;
import javax.sql.DataSource;
import org.h2.jdbcx.JdbcDataSource;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;
import org.springframework.core.io.ByteArrayResource;
import org.springframework.core.io.ClassPathResource;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;
import org.springframework.jdbc.support.JdbcTransactionManager;
import org.springframework.test.context.junit.jupiter.SpringJUnitConfig;
import org.springframework.transaction.annotation.EnableTransactionManagement;

@SpringJUnitConfig(CallQueueServiceTest.DatabaseConfiguration.class)
class CallQueueServiceTest {
    private static final LocalDate TODAY = LocalDate.now(ZoneId.of("Asia/Shanghai"));

    @Autowired private CallQueueService queue;
    @Autowired private JdbcClient jdbc;

    @BeforeEach
    void reset() {
        for (String table : List.of("call_next_requests", "call_queue_entries", "call_queue_locks",
                "encounters", "appointment_visits", "booking_requests", "appointments", "slots")) {
            jdbc.sql("DELETE FROM ai_triage_" + table).update();
        }
        insertSlot("SLOT_AM", "DOC_001", TODAY, "AM");
        insertSlot("SLOT_PM", "DOC_001", TODAY, "PM");
        insertSlot("SLOT_OTHER", "DOC_002", TODAY, "AM");
    }

    @Test
    void delayedGenerationKeepsCheckInOrderAndNumbersNewArrivalsLast() {
        insertAppointment("APPT_1", "P1", "SLOT_AM", 1_000L);
        insertAppointment("APPT_2", "P2", "SLOT_AM", 2_000L);

        // The later arrival requests first; the earlier check-in still owns A001.
        assertThat(queue.patientQueue("P2", "APPT_2").queueNo()).isEqualTo("A002");
        assertThat(queue.patientQueue("P1", "APPT_1").queueNo()).isEqualTo("A001");

        insertAppointment("APPT_3", "P3", "SLOT_AM", 3_000L);
        insertAppointment("APPT_4", "P4", "SLOT_AM", 3_000L);
        assertThat(queue.patientQueue("P4", "APPT_4").queueNo()).isEqualTo("A004");
        assertThat(queue.patientQueue("P3", "APPT_3").queueNo()).isEqualTo("A003");
        assertThat(queue.patientQueue("P1", "APPT_1").queueNo()).isEqualTo("A001");
    }

    @Test
    void concurrentQueueRequestsGenerateUniqueStableNumbers() throws Exception {
        int patients = 8;
        for (int i = 1; i <= patients; i++) {
            insertAppointment("APPT_" + i, "P" + i, "SLOT_AM", 1_000L * i);
        }
        var pool = Executors.newFixedThreadPool(patients);
        var start = new CountDownLatch(1);
        try {
            List<java.util.concurrent.Future<String>> futures = new ArrayList<>();
            for (int i = 1; i <= patients; i++) {
                int index = i;
                futures.add(pool.submit(() -> {
                    start.await();
                    return queue.patientQueue("P" + index, "APPT_" + index).queueNo();
                }));
            }
            start.countDown();
            for (int i = 1; i <= patients; i++) {
                assertThat(futures.get(i - 1).get(15, TimeUnit.SECONDS))
                        .isEqualTo(String.format("A%03d", i));
            }
        } finally {
            pool.shutdownNow();
        }
        assertThat(jdbc.sql("SELECT COUNT(*) FROM ai_triage_call_queue_entries")
                .query(Long.class).single()).isEqualTo(patients);
        assertThat(jdbc.sql("SELECT COUNT(DISTINCT queue_no) FROM ai_triage_call_queue_entries")
                .query(Long.class).single()).isEqualTo(patients);
    }

    @Test
    void concurrentCallNextCallsExactlyOnePatient() throws Exception {
        for (int i = 1; i <= 4; i++) {
            insertAppointment("APPT_" + i, "P" + i, "SLOT_AM", 1_000L * i);
        }
        var pool = Executors.newFixedThreadPool(4);
        var start = new CountDownLatch(1);
        try {
            List<java.util.concurrent.Future<String>> futures = new ArrayList<>();
            for (int i = 1; i <= 4; i++) {
                String requestId = "call-" + i;
                futures.add(pool.submit(() -> {
                    start.await();
                    try {
                        return queue.callNext("DOC_001", requestId).appointmentId();
                    } catch (ApiException conflict) {
                        return conflict.code() + ":" + conflict.getMessage();
                    }
                }));
            }
            start.countDown();
            List<String> results = new ArrayList<>();
            for (var future : futures) {
                results.add(future.get(15, TimeUnit.SECONDS));
            }
            assertThat(results).filteredOn("APPT_1"::equals).hasSize(1);
            assertThat(results).filteredOn(result -> result.startsWith("40901:")).hasSize(3);
        } finally {
            pool.shutdownNow();
        }
        assertThat(jdbc.sql("SELECT COUNT(*) FROM ai_triage_call_queue_entries WHERE status = 'CALLED'")
                .query(Long.class).single()).isEqualTo(1);
    }

    @Test
    void concurrentCallNextRetriesWithSameRequestIdCallOnce() throws Exception {
        insertAppointment("APPT_1", "P1", "SLOT_AM", 1_000L);
        insertAppointment("APPT_2", "P2", "SLOT_AM", 2_000L);
        var pool = Executors.newFixedThreadPool(4);
        var start = new CountDownLatch(1);
        try {
            List<java.util.concurrent.Future<String>> futures = new ArrayList<>();
            for (int i = 0; i < 4; i++) {
                futures.add(pool.submit(() -> {
                    start.await();
                    return queue.callNext("DOC_001", "same-request").appointmentId();
                }));
            }
            start.countDown();
            for (var future : futures) {
                assertThat(future.get(15, TimeUnit.SECONDS)).isEqualTo("APPT_1");
            }
        } finally {
            pool.shutdownNow();
        }
        assertThat(jdbc.sql("SELECT COUNT(*) FROM ai_triage_call_next_requests")
                .query(Long.class).single()).isEqualTo(1);
        assertThat(queue.patientQueue("P2", "APPT_2").queueStatus()).isEqualTo("WAITING");
    }

    @Test
    void skipRequeueMovesPatientToTailAndKeepsSingleCalledInvariant() {
        insertAppointment("APPT_1", "P1", "SLOT_AM", 1_000L);
        insertAppointment("APPT_2", "P2", "SLOT_AM", 2_000L);
        insertAppointment("APPT_3", "P3", "SLOT_AM", 3_000L);

        assertThat(queue.call("DOC_001", "APPT_1").queueStatus()).isEqualTo("CALLED");
        assertThatThrownBy(() -> queue.call("DOC_001", "APPT_2"))
                .isInstanceOf(ApiException.class).hasMessage("请先过号或开始接诊当前叫号患者");

        var skipped = queue.skip("DOC_001", "APPT_1");
        assertThat(skipped.queueStatus()).isEqualTo("SKIPPED");
        assertThat(skipped.aheadCount()).isZero();
        assertThat(skipped.currentNo()).isNull();

        assertThat(queue.callNext("DOC_001", "next-1").appointmentId()).isEqualTo("APPT_2");
        var requeued = queue.requeue("DOC_001", "APPT_1");
        assertThat(requeued.queueStatus()).isEqualTo("WAITING");
        assertThat(requeued.calledAtMs()).isNull();
        assertThat(requeued.aheadCount()).isEqualTo(2);
        assertThat(requeued.estimatedMinutes()).isEqualTo(10);

        jdbc.sql("UPDATE ai_triage_appointment_visits SET status = 'IN_PROGRESS' WHERE appointment_id = 'APPT_2'")
                .update();
        assertThat(queue.callNext("DOC_001", "next-2").appointmentId()).isEqualTo("APPT_3");
        jdbc.sql("UPDATE ai_triage_appointment_visits SET status = 'IN_PROGRESS' WHERE appointment_id = 'APPT_3'")
                .update();
        assertThat(queue.callNext("DOC_001", "next-3").appointmentId()).isEqualTo("APPT_1");
    }

    @Test
    void callNextPrefersMorningSlotAndReplaysWithoutDoubleCalling() {
        insertAppointment("APPT_PM", "P1", "SLOT_PM", 500L);
        insertAppointment("APPT_AM", "P2", "SLOT_AM", 9_000L);

        assertThat(queue.callNext("DOC_001", "req-1").appointmentId()).isEqualTo("APPT_AM");
        assertThat(queue.callNext("DOC_001", "req-1").appointmentId()).isEqualTo("APPT_AM");
        assertThatThrownBy(() -> queue.callNext("DOC_001", "req-2"))
                .isInstanceOf(ApiException.class).hasMessage("请先过号或开始接诊当前叫号患者");
        assertThat(queue.patientQueue("P1", "APPT_PM").queueStatus()).isEqualTo("WAITING");

        assertThatThrownBy(() -> queue.callNext("DOC_001", "bad id"))
                .isInstanceOf(ApiException.class).hasMessage("请提供有效的 X-Request-ID");
        assertThatThrownBy(() -> queue.patientQueue("P1", "APPT_AM"))
                .isInstanceOf(ApiException.class).hasMessage("预约不存在");
        assertThatThrownBy(() -> queue.call("DOC_002", "APPT_AM"))
                .isInstanceOf(ApiException.class).hasMessage("预约不存在");
    }

    private void insertSlot(String id, String doctorId, LocalDate date, String timeSlot) {
        jdbc.sql("""
                INSERT INTO ai_triage_slots (slot_id, doctor_id, doctor_name, department,
                                             visit_date, time_slot, capacity, published)
                VALUES (:id, :doctor, '医生', '科室', :date, :slot, 10, TRUE)
                """).param("id", id).param("doctor", doctorId).param("date", date)
                .param("slot", timeSlot).update();
    }

    private void insertAppointment(String id, String patient, String slot, long checkedInAtMs) {
        jdbc.sql("""
                INSERT INTO ai_triage_appointments (appointment_id, patient_id, slot_id, status, created_at_ms)
                VALUES (:id, :patient, :slot, 'BOOKED', 100)
                """).param("id", id).param("patient", patient).param("slot", slot).update();
        jdbc.sql("""
                INSERT INTO ai_triage_appointment_visits (appointment_id, checked_in_at_ms)
                VALUES (:id, :checkedIn)
                """).param("id", id).param("checkedIn", checkedInAtMs).update();
    }

    @Configuration
    @EnableTransactionManagement
    static class DatabaseConfiguration {
        @Bean
        DataSource dataSource() throws IOException {
            var database = new JdbcDataSource();
            database.setURL("jdbc:h2:mem:call-queue-" + UUID.randomUUID()
                    + ";MODE=MySQL;DB_CLOSE_DELAY=-1;LOCK_TIMEOUT=15000");
            for (String file : List.of("schema.sql", "navigation-schema.sql")) {
                String sql = new ClassPathResource(file).getContentAsString(StandardCharsets.UTF_8)
                        .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                        .replace(" ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4", "")
                        .replace(" DEFAULT CHARACTER SET utf8mb4", "")
                        .replace("enabled IN (0,1)", "enabled IN (FALSE, TRUE)")
                        .replace(" STORED", "");
                new ResourceDatabasePopulator(new ByteArrayResource(sql.getBytes(StandardCharsets.UTF_8)))
                        .execute(database);
            }
            return database;
        }

        @Bean
        JdbcTransactionManager transactionManager(DataSource dataSource) {
            return new JdbcTransactionManager(dataSource);
        }

        @Bean
        JdbcClient jdbc(DataSource dataSource) {
            return JdbcClient.create(dataSource);
        }

        @Bean
        CallQueueService callQueueService(JdbcClient jdbc, org.springframework.context.ApplicationEventPublisher events) {
            return new CallQueueService(jdbc, events);
        }
    }
}
