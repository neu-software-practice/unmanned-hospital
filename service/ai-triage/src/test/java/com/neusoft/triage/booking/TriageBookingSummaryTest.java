package com.neusoft.triage.booking;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.time.LocalDate;
import java.time.ZoneId;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.dao.DataIntegrityViolationException;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.test.context.junit.jupiter.SpringJUnitConfig;

@SpringJUnitConfig(BookingServiceTest.DatabaseConfiguration.class)
class TriageBookingSummaryTest {
    @Autowired
    private BookingService booking;

    @Autowired
    private JdbcClient jdbc;

    @Test
    void reservationAndConfirmedComplaintCommitTogetherAndRetriesDoNotOverwrite() {
        jdbc.sql("""
                INSERT INTO ai_triage_slots (slot_id, doctor_id, doctor_name, department,
                                             visit_date, time_slot, capacity, published)
                VALUES ('SLOT_SUMMARY', 'DOC_SUMMARY', '医生甲', '皮肤科', :date, 'AM', 1, TRUE)
                """)
                .param("date", LocalDate.now(ZoneId.of("Asia/Shanghai"))).update();

        assertThatThrownBy(() -> booking.bookFromTriage("P10001", "SLOT_SUMMARY", "SES_FAIL", null))
                .isInstanceOf(DataIntegrityViolationException.class);
        assertThat(booking.availableSlots("DOC_SUMMARY", null, null))
                .extracting(BookingService.Slot::remaining).containsExactly(1);

        var confirmed = booking.bookFromTriage("P10001", "SLOT_SUMMARY", "SES_OK", "手背发痒");
        assertThat(booking.bookFromTriage("P10001", "SLOT_SUMMARY", "SES_OK", "重试时不同的内容"))
                .isEqualTo(confirmed);
        assertThat(jdbc.sql("""
                SELECT triage_summary FROM ai_triage_appointment_summaries WHERE appointment_id = :id
                """).param("id", confirmed.appointmentId()).query(String.class).single())
                .isEqualTo("手背发痒");
    }
}
