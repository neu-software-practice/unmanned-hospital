package com.neusoft.triage.booking;

import com.neusoft.triage.ApiException;
import java.time.Clock;
import java.time.LocalDate;
import java.time.LocalDateTime;
import java.time.LocalTime;
import java.util.List;
import java.util.Set;
import java.util.UUID;
import java.util.regex.Pattern;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Isolation;
import org.springframework.transaction.annotation.Transactional;

@Service
public class BookingService {
    private static final Pattern REQUEST_ID = Pattern.compile("[A-Za-z0-9_.:-]{1,128}");
    private static final Set<String> STATUSES = Set.of("BOOKED", "IN_PROGRESS", "COMPLETED", "CANCELLED");
    private static final String APPOINTMENT_FIELDS = """
            SELECT a.appointment_id, a.patient_id, a.slot_id, s.doctor_id, s.doctor_name, s.department,
                   s.visit_date, s.time_slot, COALESCE(v.status, a.status) AS status, a.created_at_ms,
                   v.checked_in_at_ms, e.encounter_id,
                   (SELECT fee_cents FROM ai_triage_registration_rates WHERE rate_code = 'STANDARD')
                       AS registration_fee_cents
            """;
    private static final String APPOINTMENT_TABLES = """
              FROM ai_triage_appointments a
              JOIN ai_triage_slots s ON s.slot_id = a.slot_id
              LEFT JOIN ai_triage_appointment_visits v ON v.appointment_id = a.appointment_id
              LEFT JOIN ai_triage_encounters e ON e.appointment_id = a.appointment_id
            """;
    private static final String APPOINTMENTS = APPOINTMENT_FIELDS + APPOINTMENT_TABLES;
    private static final String PATIENT_APPOINTMENTS = APPOINTMENTS + " WHERE a.patient_id = :patientId";

    private final JdbcClient jdbc;
    private final Clock clock;
    @Value("${hospital.temporary-24h-check-in-until-ms:0}")
    private long temporary24HourUntil;


    @Autowired
    public BookingService(JdbcClient jdbc, Clock clock) {
        this.jdbc = jdbc;
        this.clock = clock;
    }

    public record Slot(String slotId, String doctorId, String doctorName, String department,
                       LocalDate date, String timeSlot, int capacity, int remaining, Integer registrationFeeCents) {}

    public record Appointment(String appointmentId, String patientId, String slotId, String doctorId,
                              String doctorName, String department, LocalDate date, String timeSlot,
                              String status, long createdAtMs, Long checkedInAtMs, String encounterId,
                              Integer registrationFeeCents) {}

    private record LockedSlot(LocalDate date, String timeSlot, int capacity, boolean published) {}

    private record BookingRequest(String slotId, String appointmentId) {}

    public List<Slot> availableSlots(String doctorId, String department, LocalDate date) {
        LocalDateTime now = LocalDateTime.now(clock);
        LocalDate today = now.toLocalDate();
        if (date != null && (date.isBefore(today) || date.isAfter(today.plusDays(60)))) {
            throw new ApiException(40001, "请选择未来 60 天内的就诊日期");
        }
        return jdbc.sql("""
                SELECT * FROM (
                    SELECT s.slot_id, s.doctor_id, s.doctor_name, s.department, s.visit_date,
                           s.time_slot, s.capacity, s.capacity - (
                               SELECT COUNT(*) FROM ai_triage_appointments a
                                WHERE a.slot_id = s.slot_id AND a.status = 'BOOKED'
                           ) AS remaining,
                           (SELECT fee_cents FROM ai_triage_registration_rates WHERE rate_code = 'STANDARD')
                               AS registration_fee_cents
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
                .param("through", date == null ? today.plusDays(13) : date)
                .query((rs, row) -> new Slot(rs.getString("slot_id"), rs.getString("doctor_id"),
                        rs.getString("doctor_name"), rs.getString("department"),
                        rs.getObject("visit_date", LocalDate.class), rs.getString("time_slot"),
                        rs.getInt("capacity"), rs.getInt("remaining"),
                        rs.getObject("registration_fee_cents", Integer.class)))
                .list().stream()
                .filter(slot -> !slotExpired(slot.date(), slot.timeSlot(), now))
                .toList();
    }

    private boolean slotExpired(LocalDate date, String timeSlot, LocalDateTime now) {
        if ("PM".equals(timeSlot) && date.equals(now.toLocalDate()) && clock.millis() < temporary24HourUntil) {
            return false;
        }
        LocalTime end = "AM".equals(timeSlot) ? LocalTime.of(12, 0) : LocalTime.of(17, 0);
        return !now.isBefore(date.atTime(end));
    }

    public List<String> departments() {
        return jdbc.sql("""
                SELECT DISTINCT department FROM ai_triage_slots
                 WHERE published = TRUE AND visit_date >= :today
                 ORDER BY department
                """)
                .param("today", LocalDate.now(clock))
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
        return bookFromTriage(patientId, slotId, sessionId, null, null);
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Appointment bookFromTriage(String patientId, String slotId, String sessionId, String triageSummary) {
        Appointment appointment = reserveSlot(patientId, slotId, "triage:" + sessionId);
        saveTriageSummary(appointment.appointmentId(), triageSummary);
        return appointment;
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Appointment bookFromTriage(String patientId, String slotId, String sessionId,
                                      String triageSummary, String recommendationId) {
        Appointment appointment = reserveSlot(patientId, slotId, "triage:" + sessionId);
        if (triageSummary != null) {
            saveTriageSummary(appointment.appointmentId(), triageSummary);
        }
        if (recommendationId != null) {
            jdbc.sql("""
                    UPDATE ai_triage_recommendations
                       SET appointment_id = :appointment
                     WHERE recommendation_id = :id AND patient_id = :patient
                       AND (appointment_id IS NULL OR appointment_id = :appointment)
                    """).param("appointment", appointment.appointmentId()).param("id", recommendationId)
                    .param("patient", patientId).update();
        }
        return appointment;
    }

    private void saveTriageSummary(String appointmentId, String triageSummary) {
        jdbc.sql("""
                INSERT INTO ai_triage_appointment_summaries (appointment_id, triage_summary)
                VALUES (:appointmentId, :summary)
                ON DUPLICATE KEY UPDATE appointment_id = appointment_id
                """)
                .param("appointmentId", appointmentId)
                .param("summary", triageSummary)
                .update();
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
        if (!slot.published() || slotExpired(slot.date(), slot.timeSlot(), LocalDateTime.now(clock))) {
            throw new ApiException(40401, "号源已停诊或过期，请重新选择");
        }
        if (bookedCount(slotId) >= slot.capacity()) {
            throw new ApiException(40901, "该时段已约满，请重新选择");
        }
        boolean alreadyBooked = jdbc.sql("""
                SELECT EXISTS (
                    SELECT 1
                      FROM ai_triage_appointments a
                      LEFT JOIN ai_triage_appointment_visits v ON v.appointment_id = a.appointment_id
                     WHERE a.patient_id = :patientId AND a.slot_id = :slotId
                       AND a.status = 'BOOKED'
                       AND (v.status IS NULL OR v.status = 'IN_PROGRESS')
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
                .param("createdAt", clock.millis())
                .update();
        return detail(patientId, appointmentId);
    }

    public List<Appointment> list(String patientId, String status, int limit, int offset) {
        if (limit < 1 || limit > 100 || offset < 0 || (status != null && !STATUSES.contains(status))) {
            throw new ApiException(40001, "分页参数无效");
        }
        return jdbc.sql(PATIENT_APPOINTMENTS + """
                 AND (:status IS NULL OR COALESCE(v.status, a.status) = :status)
                 ORDER BY a.created_at_ms DESC, a.appointment_id DESC LIMIT :limit OFFSET :offset
                """)
                .param("patientId", patientId)
                .param("status", status)
                .param("limit", limit)
                .param("offset", offset)
                .query(BookingService::mapAppointment)
                .list();
    }

    public List<Appointment> doctorAppointments(String doctorId, LocalDate date, String timeSlot,
                                                boolean waitingOnly, int limit, int offset) {
        if (limit < 1 || limit > 100 || offset < 0) {
            throw new ApiException(40001, "分页参数无效");
        }
        if (timeSlot != null && !"AM".equals(timeSlot) && !"PM".equals(timeSlot)) {
            throw new ApiException(40001, "就诊时段必须为 AM 或 PM");
        }
        return jdbc.sql(APPOINTMENTS + """
                 WHERE s.doctor_id = :doctorId AND s.visit_date = :date
                   AND (:timeSlot IS NULL OR s.time_slot = :timeSlot)
                   AND a.status = 'BOOKED'
                   AND (:waitingOnly = FALSE OR (v.checked_in_at_ms IS NOT NULL AND v.status IS NULL))
                 ORDER BY s.time_slot,
                          CASE WHEN v.checked_in_at_ms IS NULL THEN 1 ELSE 0 END,
                          v.checked_in_at_ms, a.created_at_ms, a.appointment_id
                 LIMIT :limit OFFSET :offset
                """)
                .param("doctorId", doctorId)
                .param("date", date == null ? LocalDate.now(clock) : date)
                .param("timeSlot", timeSlot)
                .param("waitingOnly", waitingOnly)
                .param("limit", limit)
                .param("offset", offset)
                .query(BookingService::mapAppointment)
                .list();
    }

    public Appointment detail(String patientId, String id) {
        return jdbc.sql(PATIENT_APPOINTMENTS + " AND a.appointment_id = :id")
                .param("patientId", patientId)
                .param("id", id)
                .query(BookingService::mapAppointment)
                .optional()
                .orElseThrow(() -> new ApiException(40401, "预约不存在"));
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Appointment cancel(String patientId, String id) {
        lockSlot(detail(patientId, id).slotId());
        Appointment appointment = detail(patientId, id);
        if ("CANCELLED".equals(appointment.status())) {
            return appointment;
        }
        if (!"BOOKED".equals(appointment.status()) || appointment.checkedInAtMs() != null) {
            throw new ApiException(40901, "已报到或已就诊的预约无法取消");
        }
        jdbc.sql("""
                UPDATE ai_triage_appointments SET status = 'CANCELLED'
                 WHERE patient_id = :patientId AND appointment_id = :id AND status = 'BOOKED'
                """)
                .param("patientId", patientId)
                .param("id", id)
                .update();
        return detail(patientId, id);
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Appointment checkIn(String patientId, String id) {
        lockSlot(detail(patientId, id).slotId());
        Appointment appointment = detail(patientId, id);
        if (appointment.checkedInAtMs() != null) {
            return appointment;
        }
        if (!"BOOKED".equals(appointment.status()) || !appointment.date().equals(LocalDate.now(clock))) {
            throw new ApiException(40901, "仅可在就诊当天为待就诊预约报到");
        }
        String windowError = checkInWindowError(appointment.timeSlot(), LocalTime.now(clock), clock.millis(), temporary24HourUntil);
        if (windowError != null) {
            throw new ApiException(40901, windowError);
        }
        jdbc.sql("INSERT INTO ai_triage_appointment_visits (appointment_id, checked_in_at_ms) VALUES (:id, :now)")
                .param("id", id)
                .param("now", clock.millis())
                .update();
        return detail(patientId, id);
    }

    static String checkInWindowError(String timeSlot, LocalTime now) {
        return checkInWindowError(timeSlot, now, 0, 0);
    }

    static String checkInWindowError(String timeSlot, LocalTime now, long nowMs, long temporaryUntil) {
        if (("AM".equals(timeSlot) || "PM".equals(timeSlot)) && nowMs < temporaryUntil) return null;
        if ("AM".equals(timeSlot)) {
            if (now.isBefore(LocalTime.of(8, 0))) {
                return "医院尚未开放，开放时间为 08:00—17:00。本次报到窗口为 08:00—12:00。";
            }
            if (!now.isBefore(LocalTime.of(12, 0))) {
                return "已过上午报到窗口，请联系分诊台，不会自动改报下午。";
            }
            return null;
        }
        if ("PM".equals(timeSlot)) {
            if (now.isBefore(LocalTime.of(13, 30))) {
                return "本次预约为下午就诊，13:30 起可报到。";
            }
            if (!now.isBefore(LocalTime.of(17, 0))) {
                return "已结束新增自助报到，请联系分诊台确认能否接诊。";
            }
            return null;
        }
        return "预约时段无效，暂无法办理报到。";
    }

    public record DoctorQueue(List<Appointment> appointments, long total) {}

    public DoctorQueue doctorQueue(String doctorId, String scope, int limit, int offset) {
        return doctorQueue(doctorId, scope, null, null, false, limit, offset);
    }

    public DoctorQueue doctorQueue(String doctorId, String scope, LocalDate date, String timeSlot,
                                   boolean waitingOnly, int limit, int offset) {
        if (limit < 1 || limit > 100 || offset < 0) {
            throw new ApiException(40001, "分页参数无效");
        }
        if (timeSlot != null && !"AM".equals(timeSlot) && !"PM".equals(timeSlot)) {
            throw new ApiException(40001, "就诊时段必须为 AM 或 PM");
        }
        String normalizedScope = scope == null || scope.isBlank() ? "today" : scope;
        String condition = switch (normalizedScope) {
            case "today" -> "s.visit_date = :today";
            case "active" -> "v.status = 'IN_PROGRESS'";
            case "history" -> "v.status = 'COMPLETED'";
            default -> throw new ApiException(40001, "门诊列表范围无效");
        };
        String order = switch (normalizedScope) {
            case "history" -> "COALESCE(e.signed_at_ms, v.checked_in_at_ms) DESC, a.appointment_id";
            case "active" -> "v.checked_in_at_ms, a.appointment_id";
            default -> "s.time_slot, v.checked_in_at_ms IS NULL, v.checked_in_at_ms, a.created_at_ms, a.appointment_id";
        };
        var params = new java.util.HashMap<String, Object>();
        params.put("doctor", doctorId);
        if ("today".equals(normalizedScope)) {
            params.put("today", date == null ? LocalDate.now(clock) : date);
        } else if (date != null) {
            condition += " AND s.visit_date = :date";
            params.put("date", date);
        }
        if (timeSlot != null) {
            condition += " AND s.time_slot = :timeSlot";
            params.put("timeSlot", timeSlot);
        }
        if (waitingOnly && "today".equals(normalizedScope)) {
            condition += " AND v.checked_in_at_ms IS NOT NULL AND v.status IS NULL";
        }
        String from = APPOINTMENT_TABLES + " WHERE s.doctor_id = :doctor AND a.status = 'BOOKED' AND " + condition;
        long total = jdbc.sql("SELECT COUNT(*) " + from).params(params).query(Long.class).single();
        var rows = jdbc.sql(APPOINTMENT_FIELDS + from + " ORDER BY " + order + " LIMIT :limit OFFSET :offset")
                .params(params).param("limit", limit).param("offset", offset)
                .query(BookingService::mapAppointment).list();
        return new DoctorQueue(rows, total);
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public Appointment updateVisit(String doctorId, String id, String status) {
        if (!"IN_PROGRESS".equals(status) && !"COMPLETED".equals(status)) {
            throw new ApiException(40001, "无效的就诊状态");
        }
        lockSlot(doctorAppointment(doctorId, id).slotId());
        Appointment appointment = doctorAppointment(doctorId, id);
        // A legacy completion call may replay a signature, never create one.
        if ("COMPLETED".equals(status)) {
            if ("COMPLETED".equals(appointment.status()) && appointment.encounterId() != null) {
                return appointment;
            }
            throw new ApiException(40901, "请先签署门诊病历");
        }
        boolean resume = "IN_PROGRESS".equals(appointment.status());
        if (appointment.checkedInAtMs() == null || (!resume && (!"BOOKED".equals(appointment.status())
                || !appointment.date().equals(LocalDate.now(clock))))) {
            throw new ApiException(40901, "当前预约不能切换到该就诊状态");
        }
        if (appointment.encounterId() != null) {
            if (!resume) {
                jdbc.sql("UPDATE ai_triage_appointment_visits SET status = 'IN_PROGRESS' WHERE appointment_id = :id")
                        .param("id", id).update();
            }
            return doctorAppointment(doctorId, id);
        }
        // An in-progress visit from before the rollout can be resumed on a later day.
        jdbc.sql("""
                INSERT INTO ai_triage_encounters
                    (encounter_id, appointment_id, doctor_id, doctor_name, department, started_at_ms,
                     chief_complaint, present_illness, past_history, physical_examination, diagnosis, treatment)
                VALUES (:encounter, :appointment, :doctor, :name, :department, :started, '', '', '', '', '', '')
                """)
                .param("encounter", "ENC_" + UUID.randomUUID()).param("appointment", id)
                .param("doctor", doctorId).param("name", appointment.doctorName())
                .param("department", appointment.department()).param("started", clock.millis()).update();
        if (!resume) {
            jdbc.sql("UPDATE ai_triage_appointment_visits SET status = 'IN_PROGRESS' WHERE appointment_id = :id")
                    .param("id", id).update();
        }
        return doctorAppointment(doctorId, id);
    }

    private Appointment doctorAppointment(String doctorId, String id) {
        return jdbc.sql(APPOINTMENTS + " WHERE s.doctor_id = :doctorId AND a.appointment_id = :id")
                .param("doctorId", doctorId)
                .param("id", id)
                .query(BookingService::mapAppointment)
                .optional()
                .orElseThrow(() -> new ApiException(40401, "预约不存在"));
    }

    private LockedSlot lockSlot(String slotId) {
        return jdbc.sql("""
                SELECT visit_date, time_slot, capacity, published FROM ai_triage_slots WHERE slot_id = :slotId FOR UPDATE
                """)
                .param("slotId", slotId)
                .query((rs, row) -> new LockedSlot(rs.getObject("visit_date", LocalDate.class),
                        rs.getString("time_slot"), rs.getInt("capacity"), rs.getBoolean("published")))
                .optional()
                .orElseThrow(() -> new ApiException(40401, "号源不存在"));
    }

    private int bookedCount(String slotId) {
        return jdbc.sql("""
                SELECT COUNT(*)
                  FROM ai_triage_appointments a
                  LEFT JOIN ai_triage_appointment_visits v ON v.appointment_id = a.appointment_id
                 WHERE a.slot_id = :slotId AND a.status = 'BOOKED'
                   AND (v.status IS NULL OR v.status = 'IN_PROGRESS')
                """)
                .param("slotId", slotId)
                .query(Integer.class)
                .single();
    }

    private static Appointment mapAppointment(java.sql.ResultSet rs, int row) throws java.sql.SQLException {
        return new Appointment(rs.getString("appointment_id"), rs.getString("patient_id"),
                rs.getString("slot_id"), rs.getString("doctor_id"), rs.getString("doctor_name"),
                rs.getString("department"), rs.getObject("visit_date", LocalDate.class),
                rs.getString("time_slot"), rs.getString("status"), rs.getLong("created_at_ms"),
                rs.getObject("checked_in_at_ms", Long.class), rs.getString("encounter_id"),
                rs.getObject("registration_fee_cents", Integer.class));
    }
}
