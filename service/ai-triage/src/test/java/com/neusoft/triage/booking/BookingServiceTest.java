package com.neusoft.triage.booking;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import com.neusoft.triage.ApiException;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.time.LocalDate;
import java.time.ZoneId;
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

@SpringJUnitConfig(BookingServiceTest.DatabaseConfiguration.class)
class BookingServiceTest {
    private static final String MORNING_SLOT = "SLOT_TEST_AM";
    private static final String AFTERNOON_SLOT = "SLOT_TEST_PM";
    private static final String FIRST_PATIENT = "P10001";
    private static final String SECOND_PATIENT = "P10002";

    @Autowired
    private BookingService booking;

    @Autowired
    private JdbcClient jdbc;

    @BeforeEach
    void reset() {
        jdbc.sql("DELETE FROM ai_triage_appointment_visits").update();
        jdbc.sql("DELETE FROM ai_triage_booking_requests").update();
        jdbc.sql("DELETE FROM ai_triage_appointments").update();
        jdbc.sql("DELETE FROM ai_triage_slots").update();
        LocalDate date = LocalDate.now(ZoneId.of("Asia/Shanghai")).plusDays(1);
        insertSlot(MORNING_SLOT, date, "AM", true);
        insertSlot(AFTERNOON_SLOT, date, "PM", false);
    }

    @Test
    void bookingRetryAndCancellationKeepOneRecordAndReleaseCapacity() {
        assertThat(booking.availableSlots("DOC_002", "皮肤科", null))
                .extracting(BookingService.Slot::slotId).containsExactly(MORNING_SLOT);

        var first = booking.book(FIRST_PATIENT, MORNING_SLOT, "req-1");
        assertThat(booking.book(FIRST_PATIENT, MORNING_SLOT, "req-1")).isEqualTo(first);
        assertThat(booking.availableSlots(null, null, null)).isEmpty();
        assertThatThrownBy(() -> booking.book(FIRST_PATIENT, AFTERNOON_SLOT, "req-1"))
                .isInstanceOf(ApiException.class).hasMessage("本次请求已用于另一个预约时段");
        assertThatThrownBy(() -> booking.detail(SECOND_PATIENT, first.appointmentId()))
                .isInstanceOf(ApiException.class).hasMessage("预约不存在");

        var cancelled = booking.cancel(FIRST_PATIENT, first.appointmentId());
        assertThat(cancelled.status()).isEqualTo("CANCELLED");
        assertThat(booking.cancel(FIRST_PATIENT, first.appointmentId())).isEqualTo(cancelled);
        assertThat(booking.book(FIRST_PATIENT, MORNING_SLOT, "req-1")).isEqualTo(cancelled);
        assertThat(booking.list(FIRST_PATIENT, "CANCELLED", 20, 0)).containsExactly(cancelled);
        assertThat(booking.availableSlots(null, null, null))
                .extracting(BookingService.Slot::remaining).containsExactly(1);
        assertThat(booking.book(SECOND_PATIENT, MORNING_SLOT, "req-1").appointmentId())
                .isNotEqualTo(first.appointmentId());
    }

    @Test
    void manualRequestIdsCannotCollideWithTriageSessionKeys() {
        var manual = booking.book(FIRST_PATIENT, MORNING_SLOT, "triage:SES_TEST");
        booking.cancel(FIRST_PATIENT, manual.appointmentId());

        var triage = booking.bookFromTriage(FIRST_PATIENT, MORNING_SLOT, "SES_TEST");
        assertThat(triage.status()).isEqualTo("BOOKED");
        assertThat(triage.appointmentId()).isNotEqualTo(manual.appointmentId());
        assertThat(booking.bookFromTriage(FIRST_PATIENT, MORNING_SLOT, "SES_TEST")).isEqualTo(triage);
    }

    @Test
    void assignedDoctorAdvancesVisitAfterPatientChecksIn() {
        String today = "SLOT_TODAY";
        insertSlot(today, LocalDate.now(ZoneId.of("Asia/Shanghai")), "AM", true);
        var bookingToday = booking.book(FIRST_PATIENT, today, "today");
        var bookingTomorrow = booking.book(FIRST_PATIENT, MORNING_SLOT, "tomorrow");
        String id = bookingToday.appointmentId();
        assertThatThrownBy(() -> booking.checkIn(FIRST_PATIENT, bookingTomorrow.appointmentId()))
                .isInstanceOf(ApiException.class).hasMessage("仅可在就诊当天为待就诊预约报到");
        assertThatThrownBy(() -> booking.updateVisit("DOC_002", id, "IN_PROGRESS"))
                .isInstanceOf(ApiException.class).hasMessage("当前预约不能切换到该就诊状态");
        var checkedIn = booking.checkIn(FIRST_PATIENT, id);
        assertThat(checkedIn.checkedInAtMs()).isPositive();
        assertThat(booking.checkIn(FIRST_PATIENT, id)).isEqualTo(checkedIn);
        assertThatThrownBy(() -> booking.cancel(FIRST_PATIENT, id)).isInstanceOf(ApiException.class);
        assertThatThrownBy(() -> booking.updateVisit("DOC_003", id, "IN_PROGRESS"))
                .isInstanceOf(ApiException.class).hasMessage("预约不存在");
        assertThat(booking.updateVisit("DOC_002", id, "IN_PROGRESS").status()).isEqualTo("IN_PROGRESS");
        var completed = booking.updateVisit("DOC_002", id, "COMPLETED");
        assertThat(booking.list(FIRST_PATIENT, "COMPLETED", 20, 0)).containsExactly(completed);
        assertThat(booking.updateVisit("DOC_002", id, "COMPLETED")).isEqualTo(completed);
    }

    @Test
    void doctorQueueShowsCheckedInPatientsInFifoOrderAndRespectsDoctorAndPeriod() {
        LocalDate today = LocalDate.now(ZoneId.of("Asia/Shanghai"));
        insertSlot("SLOT_QUEUE_AM", today, "AM", true);
        insertSlot("SLOT_QUEUE_PM", today, "PM", true);
        jdbc.sql("UPDATE ai_triage_slots SET capacity = 4 WHERE slot_id = 'SLOT_QUEUE_AM'").update();
        var firstBooked = booking.book(FIRST_PATIENT, "SLOT_QUEUE_AM", "queue-first");
        var secondBooked = booking.book(SECOND_PATIENT, "SLOT_QUEUE_AM", "queue-second");
        var unchecked = booking.book("P10003", "SLOT_QUEUE_AM", "queue-third");
        var cancelled = booking.book("P10004", "SLOT_QUEUE_AM", "queue-fourth");
        booking.cancel(cancelled.patientId(), cancelled.appointmentId());
        var afternoon = booking.book(FIRST_PATIENT, "SLOT_QUEUE_PM", "queue-pm");
        booking.checkIn(afternoon.patientId(), afternoon.appointmentId());

        var firstArrival = booking.checkIn(SECOND_PATIENT, secondBooked.appointmentId());
        var secondArrival = booking.checkIn(FIRST_PATIENT, firstBooked.appointmentId());
        jdbc.sql("UPDATE ai_triage_appointment_visits SET checked_in_at_ms = :when WHERE appointment_id = :id")
                .param("when", firstArrival.checkedInAtMs() + 1).param("id", secondArrival.appointmentId()).update();

        assertThat(booking.doctorAppointments("DOC_002", null, "AM", true, 20, 0))
                .extracting(BookingService.Appointment::appointmentId)
                .containsExactly(secondBooked.appointmentId(), firstBooked.appointmentId());
        assertThat(booking.doctorAppointments("DOC_002", today, null, false, 20, 0))
                .extracting(BookingService.Appointment::appointmentId)
                .containsExactly(secondBooked.appointmentId(), firstBooked.appointmentId(), unchecked.appointmentId(),
                        afternoon.appointmentId());
        assertThat(booking.doctorAppointments("DOC_002", today, "AM", true, 1, 1))
                .extracting(BookingService.Appointment::appointmentId).containsExactly(firstBooked.appointmentId());
        assertThat(booking.doctorAppointments("DOC_003", today, null, false, 20, 0)).isEmpty();
        assertThat(booking.doctorAppointments("DOC_002", today.minusDays(1), null, false, 20, 0)).isEmpty();
        assertThatThrownBy(() -> booking.doctorAppointments("DOC_002", today, "EVENING", false, 20, 0))
                .isInstanceOf(ApiException.class);

        booking.updateVisit("DOC_002", secondBooked.appointmentId(), "IN_PROGRESS");
        assertThat(booking.doctorAppointments("DOC_002", today, "AM", true, 20, 0))
                .extracting(BookingService.Appointment::appointmentId).containsExactly(firstBooked.appointmentId());
    }

    @Test
    void simultaneousPatientsCannotBookTheSameLastSlot() throws Exception {
        var start = new CountDownLatch(1);
        var pool = Executors.newFixedThreadPool(2);
        try {
            var first = pool.submit(() -> tryBook(start, FIRST_PATIENT));
            var second = pool.submit(() -> tryBook(start, SECOND_PATIENT));
            start.countDown();

            assertThat(List.of(first.get(5, TimeUnit.SECONDS), second.get(5, TimeUnit.SECONDS)))
                    .containsExactlyInAnyOrder("BOOKED", "该时段已约满，请重新选择");
            assertThat(booking.availableSlots(null, null, null)).isEmpty();
        } finally {
            pool.shutdownNow();
        }
    }

    private String tryBook(CountDownLatch start, String patientId) throws InterruptedException {
        start.await();
        try {
            return booking.book(patientId, MORNING_SLOT, "same-across-patients").status();
        } catch (ApiException error) {
            return error.getMessage();
        }
    }

    private void insertSlot(String id, LocalDate date, String timeSlot, boolean published) {
        jdbc.sql("""
                INSERT INTO ai_triage_slots (slot_id, doctor_id, doctor_name, department,
                                             visit_date, time_slot, capacity, published)
                VALUES (:id, 'DOC_002', '李舒雅', '皮肤科', :date, :timeSlot, 1, :published)
                """)
                .param("id", id).param("date", date).param("timeSlot", timeSlot)
                .param("published", published).update();
    }

    @Configuration
    @EnableTransactionManagement
    static class DatabaseConfiguration {
        @Bean
        DataSource dataSource() throws IOException {
            var database = new JdbcDataSource();
            database.setURL("jdbc:h2:mem:booking-" + UUID.randomUUID() + ";MODE=MySQL;DB_CLOSE_DELAY=-1");
            String schema = new ClassPathResource("schema.sql").getContentAsString(StandardCharsets.UTF_8);
            // The H2 test uses the production schema apart from MySQL charset declarations.
            schema = schema.replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" DEFAULT CHARACTER SET utf8mb4", "");
            new ResourceDatabasePopulator(new ByteArrayResource(schema.getBytes(StandardCharsets.UTF_8)))
                    .execute(database);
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
        BookingService bookingService(JdbcClient jdbc) {
            return new BookingService(jdbc);
        }
    }
}
