package com.neusoft.triage.booking;

import com.neusoft.triage.ApiException;
import java.time.Clock;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.List;
import java.util.UUID;
import java.util.regex.Pattern;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Isolation;
import org.springframework.transaction.annotation.Transactional;

@Service
public class BookingService {
    private static final Pattern REQUEST_ID = Pattern.compile("[A-Za-z0-9_.:-]{1,128}");
    private static final Clock CLOCK = Clock.system(ZoneId.of("Asia/Shanghai"));
    private static final String APPOINTMENTS = """
            SELECT a.appointment_id, a.patient_id, a.slot_id, s.doctor_id, s.doctor_name, s.department,
                   s.visit_date, s.time_slot, a.status, a.created_at_ms
              FROM ai_triage_appointments a
              JOIN ai_triage_slots s ON s.slot_id = a.slot_id
             WHERE a.patient_id = :patientId
            """;

    private final JdbcClient jdbc;

    public BookingService(JdbcClient jdbc) {
        this.jdbc = jdbc;
    }

    public record Slot(String slotId, String doctorId, String doctorName, String department,
                       LocalDate date, String timeSlot, int capacity, int remaining) {}

    public record Appointment(String appointmentId, String patientId, String slotId, String doctorId,
                              String doctorName, String department, LocalDate date, String timeSlot,
                              String status, long createdAtMs) {}

    private record LockedSlot(LocalDate date, int capacity, boolean published) {}

    private record BookingRequest(String slotId, String appointmentId) {}

    public List<Slot> availableSlots(String doctorId, String department, LocalDate date) {
        LocalDate today = LocalDate.now(CLOCK);
        if (date != null && (date.isBefore(today) || date.isAfter(today.plusDays(60)))) {
            throw new ApiException(40001, "请选择未来 60 天内的就诊日期");
        }
        return jdbc.sql("""
                SELECT * FROM (
                    SELECT s.slot_id, s.doctor_id, s.doctor_name, s.department, s.visit_date,
                           s.time_slot, s.capacity, s.capacity - (
                               SELECT COUNT(*) FROM ai_triage_appointments a
                                WHERE a.slot_id = s.slot_id AND a.status = 'BOOKED'
                           ) AS remaining
                      FROM ai_triage_slots s
                     WHERE s.published = TRUE AND s.visit_date BETWEEN :from AND :through
                       AND (:doctorId IS NULL OR s.doctor_id = :doctorId)
                       AND (:department IS NULL OR s.department = :department)
                ) slots
                 WHERE remaining > 0
                 ORDER BY visit_date, time_slot, doctor_name, slot_id
                """)
                .param("doctorId", doctorId)
                .param("department", department)
                .param("from", date == null ? today : date)
                .param("through", date == null ? today.plusDays(6) : date)
                .query((rs, row) -> new Slot(rs.getString("slot_id"), rs.getString("doctor_id"),
                        rs.getString("doctor_name"), rs.getString("department"),
                        rs.getObject("visit_date", LocalDate.class), rs.getString("time_slot"),
                        rs.getInt("capacity"), rs.getInt("remaining")))
                .list();
    }

    public List<String> departments() {
        return jdbc.sql("""
                SELECT DISTINCT department FROM ai_triage_slots
                 WHERE published = TRUE AND visit_date >= :today
                 ORDER BY department
                """)
                .param("today", LocalDate.now(CLOCK))
                .query(String.class)
                .list();
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Appointment book(String patientId, String slotId, String requestId) {
        if (requestId == null || !REQUEST_ID.matcher(requestId).matches()) {
            throw new ApiException(40001, "请提供有效的 X-Request-ID");
        }
        return reserveSlot(patientId, slotId, "manual:" + requestId);
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Appointment bookFromTriage(String patientId, String slotId, String sessionId) {
        return reserveSlot(patientId, slotId, "triage:" + sessionId);
    }

    private Appointment reserveSlot(String patientId, String slotId, String requestKey) {
        if (slotId == null || slotId.isBlank() || slotId.length() > 64) {
            throw new ApiException(40001, "请选择有效的号源");
        }
        String appointmentId = "APPT_" + UUID.randomUUID();

        // Lock this request before the slot so concurrent retries serialize even for different slots.
        jdbc.sql("""
                INSERT INTO ai_triage_booking_requests (patient_id, request_id, slot_id, appointment_id)
                VALUES (:patientId, :requestKey, :slotId, :appointmentId)
                ON DUPLICATE KEY UPDATE request_id = request_id
                """)
                .param("patientId", patientId)
                .param("requestKey", requestKey)
                .param("slotId", slotId)
                .param("appointmentId", appointmentId)
                .update();
        BookingRequest request = jdbc.sql("""
                SELECT slot_id, appointment_id FROM ai_triage_booking_requests
                 WHERE patient_id = :patientId AND request_id = :requestKey
                """)
                .param("patientId", patientId)
                .param("requestKey", requestKey)
                .query((rs, row) -> new BookingRequest(rs.getString("slot_id"), rs.getString("appointment_id")))
                .single();
        if (!request.slotId().equals(slotId)) {
            throw new ApiException(40901, "本次请求已用于另一个预约时段");
        }
        if (!request.appointmentId().equals(appointmentId)) {
            return detail(patientId, request.appointmentId());
        }

        LockedSlot slot = lockSlot(slotId);
        if (!slot.published() || slot.date().isBefore(LocalDate.now(CLOCK))) {
            throw new ApiException(40401, "号源已停诊或过期，请重新选择");
        }
        if (bookedCount(slotId) >= slot.capacity()) {
            throw new ApiException(40901, "该时段已约满，请重新选择");
        }
        boolean alreadyBooked = jdbc.sql("""
                SELECT EXISTS (
                    SELECT 1 FROM ai_triage_appointments
                     WHERE patient_id = :patientId AND slot_id = :slotId AND status = 'BOOKED'
                )
                """)
                .param("patientId", patientId)
                .param("slotId", slotId)
                .query(Boolean.class)
                .single();
        if (alreadyBooked) {
            throw new ApiException(40901, "该时段已有您的预约");
        }
        jdbc.sql("""
                INSERT INTO ai_triage_appointments (appointment_id, patient_id, slot_id, status, created_at_ms)
                VALUES (:appointmentId, :patientId, :slotId, 'BOOKED', :createdAt)
                """)
                .param("appointmentId", appointmentId)
                .param("patientId", patientId)
                .param("slotId", slotId)
                .param("createdAt", CLOCK.millis())
                .update();
        return detail(patientId, appointmentId);
    }

    public List<Appointment> list(String patientId, int limit, int offset) {
        if (limit < 1 || limit > 100 || offset < 0) {
            throw new ApiException(40001, "分页参数无效");
        }
        return jdbc.sql(APPOINTMENTS + " ORDER BY a.created_at_ms DESC, a.appointment_id DESC LIMIT :limit OFFSET :offset")
                .param("patientId", patientId)
                .param("limit", limit)
                .param("offset", offset)
                .query(BookingService::mapAppointment)
                .list();
    }

    public Appointment detail(String patientId, String id) {
        return jdbc.sql(APPOINTMENTS + " AND a.appointment_id = :id")
                .param("patientId", patientId)
                .param("id", id)
                .query(BookingService::mapAppointment)
                .optional()
                .orElseThrow(() -> new ApiException(40401, "预约不存在"));
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Appointment cancel(String patientId, String id) {
        Appointment appointment = detail(patientId, id);
        if ("CANCELLED".equals(appointment.status())) {
            return appointment;
        }
        lockSlot(appointment.slotId());
        jdbc.sql("""
                UPDATE ai_triage_appointments SET status = 'CANCELLED'
                 WHERE patient_id = :patientId AND appointment_id = :id AND status = 'BOOKED'
                """)
                .param("patientId", patientId)
                .param("id", id)
                .update();
        return detail(patientId, id);
    }

    private LockedSlot lockSlot(String slotId) {
        return jdbc.sql("""
                SELECT visit_date, capacity, published FROM ai_triage_slots WHERE slot_id = :slotId FOR UPDATE
                """)
                .param("slotId", slotId)
                .query((rs, row) -> new LockedSlot(rs.getObject("visit_date", LocalDate.class),
                        rs.getInt("capacity"), rs.getBoolean("published")))
                .optional()
                .orElseThrow(() -> new ApiException(40401, "号源不存在"));
    }

    private int bookedCount(String slotId) {
        return jdbc.sql("""
                SELECT COUNT(*) FROM ai_triage_appointments WHERE slot_id = :slotId AND status = 'BOOKED'
                """)
                .param("slotId", slotId)
                .query(Integer.class)
                .single();
    }

    private static Appointment mapAppointment(java.sql.ResultSet rs, int row) throws java.sql.SQLException {
        return new Appointment(rs.getString("appointment_id"), rs.getString("patient_id"),
                rs.getString("slot_id"), rs.getString("doctor_id"), rs.getString("doctor_name"),
                rs.getString("department"), rs.getObject("visit_date", LocalDate.class),
                rs.getString("time_slot"), rs.getString("status"), rs.getLong("created_at_ms"));
    }
}
