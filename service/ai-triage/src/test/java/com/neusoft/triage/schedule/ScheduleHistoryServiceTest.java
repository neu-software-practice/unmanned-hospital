package com.neusoft.triage.schedule;

import static org.assertj.core.api.Assertions.assertThat;

import java.time.LocalDate;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.embedded.EmbeddedDatabaseBuilder;
import org.springframework.jdbc.datasource.embedded.EmbeddedDatabaseType;

class ScheduleHistoryServiceTest {
    private static final LocalDate TARGET_WEEK = LocalDate.of(2026, 12, 21);

    private JdbcClient jdbc;
    private ScheduleHistoryService service;

    @BeforeEach
    void setUp() {
        jdbc = JdbcClient.create(new EmbeddedDatabaseBuilder().generateUniqueName(true)
                .setType(EmbeddedDatabaseType.H2).build());
        jdbc.sql("""
                CREATE TABLE ai_triage_slots (
                    slot_id VARCHAR(64) PRIMARY KEY, doctor_id VARCHAR(64), doctor_name VARCHAR(100),
                    department VARCHAR(100), visit_date DATE, time_slot VARCHAR(2), capacity INT,
                    published BOOLEAN)
                """).update();
        jdbc.sql("""
                CREATE TABLE ai_triage_appointments (
                    appointment_id VARCHAR(64) PRIMARY KEY, slot_id VARCHAR(64), status VARCHAR(10))
                """).update();
        jdbc.sql("""
                CREATE TABLE ai_triage_appointment_visits (
                    appointment_id VARCHAR(64) PRIMARY KEY, status VARCHAR(16), checked_in_at_ms BIGINT)
                """).update();
        jdbc.sql("""
                CREATE TABLE ai_triage_encounters (
                    encounter_id VARCHAR(64) PRIMARY KEY, appointment_id VARCHAR(64))
                """).update();
        service = new ScheduleHistoryService(jdbc);
    }

    @Test
    void analyzesDemandAndProducesHighAndLowUtilizationRecommendations() {
        insertSlot("HIGH", "DOC_HIGH", "高峰医生", "皮肤科", "AM", 10);
        insertSlot("LOW_A", "DOC_LOW_A", "低峰医生甲", "内科", "PM", 10);
        insertSlot("LOW_B", "DOC_LOW_B", "低峰医生乙", "内科", "PM", 10);
        for (int index = 1; index <= 10; index++) {
            insertAppointment("HIGH_" + index, "HIGH", index == 10 ? "CANCELLED" : "BOOKED", index <= 7);
        }
        insertAppointment("LOW_1", "LOW_A", "BOOKED", true);
        insertAppointment("LOW_2", "LOW_B", "BOOKED", false);

        var analysis = service.analyze(TARGET_WEEK, 1);

        assertThat(analysis.from()).isEqualTo(LocalDate.of(2026, 12, 14));
        assertThat(analysis.to()).isEqualTo(LocalDate.of(2026, 12, 20));
        assertThat(analysis.scheduledCapacity()).isEqualTo(30);
        assertThat(analysis.booked()).isEqualTo(11);
        assertThat(analysis.attended()).isEqualTo(8);
        assertThat(analysis.cancelled()).isEqualTo(1);
        assertThat(analysis.recommendations()).extracting(ScheduleHistoryService.Recommendation::level)
                .containsExactly("HIGH", "LOW");
        assertThat(analysis.recommendations()).filteredOn(item -> item.level().equals("HIGH"))
                .singleElement().satisfies(item -> {
                    assertThat(item.department()).isEqualTo("皮肤科");
                    assertThat(item.currentDoctors()).isEqualTo(1);
                    assertThat(item.recommendedDoctors()).isEqualTo(2);
                });
        assertThat(analysis.recommendations()).filteredOn(item -> item.level().equals("LOW"))
                .singleElement().satisfies(item -> {
                    assertThat(item.department()).isEqualTo("内科");
                    assertThat(item.currentDoctors()).isEqualTo(2);
                    assertThat(item.recommendedDoctors()).isEqualTo(1);
                });
        assertThat(service.doctorAttendedLoads(analysis))
                .containsEntry("DOC_HIGH", 7).containsEntry("DOC_LOW_A", 1).containsEntry("DOC_LOW_B", 0);
    }

    private void insertSlot(String id, String doctorId, String doctorName, String department,
                            String timeSlot, int capacity) {
        jdbc.sql("""
                INSERT INTO ai_triage_slots
                    (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
                VALUES (:id, :doctorId, :doctorName, :department, :date, :timeSlot, :capacity, TRUE)
                """).param("id", id).param("doctorId", doctorId).param("doctorName", doctorName)
                .param("department", department).param("date", LocalDate.of(2026, 12, 14))
                .param("timeSlot", timeSlot).param("capacity", capacity).update();
    }

    private void insertAppointment(String id, String slotId, String status, boolean attended) {
        jdbc.sql("INSERT INTO ai_triage_appointments (appointment_id, slot_id, status) VALUES (?, ?, ?)")
                .params(id, slotId, status).update();
        if (attended) {
            jdbc.sql("""
                    INSERT INTO ai_triage_appointment_visits (appointment_id, status, checked_in_at_ms)
                    VALUES (?, 'COMPLETED', 1)
                    """).param(id).update();
        }
    }
}
