package com.neusoft.triage.queue;

import com.neusoft.triage.ApiException;
import java.time.Clock;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.Comparator;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.regex.Pattern;
import org.springframework.context.ApplicationEventPublisher;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Isolation;
import org.springframework.transaction.annotation.Transactional;

@Service
class CallQueueService {
    private static final Pattern APPOINTMENT_ID = Pattern.compile("[A-Za-z0-9_.-]{1,64}");
    private static final Pattern REQUEST_ID = Pattern.compile("[A-Za-z0-9_.:-]{1,128}");
    private static final Clock CLOCK = Clock.system(ZoneId.of("Asia/Shanghai"));
    private static final int ESTIMATED_MINUTES_PER_PATIENT = 5;
    private static final Map<String, String> DOCTOR_ROOMS = Map.of(
            "DOC_001", "demo-1-10",
            "DOC_004", "demo-1-11",
            "DOC_DEMO_021", "demo-1-17");

    record QueueView(String appointmentId, String queueNo, String currentNo, int aheadCount,
                     int estimatedMinutes, String queueStatus, Long calledAtMs,
                     String locationId, String locationName) {}

    record QueueList(List<QueueView> items) {}

    private record AppointmentRow(String appointmentId, String patientId, String doctorId,
                                  LocalDate visitDate, String timeSlot, String status,
                                  Long checkedInAtMs, String visitStatus) {}

    private record EntryRow(String appointmentId, String doctorId, LocalDate visitDate, String timeSlot,
                            String queueNo, long queueOrder, String queueState, Long calledAtMs,
                            String visitStatus) {}

    private record CheckedIn(String appointmentId, String timeSlot, long checkedInAtMs) {}

    private record ExistingEntry(String appointmentId, String timeSlot, String queueNo, long queueOrder) {}

    private record Room(String locationId, String locationName) {}

    private final JdbcClient jdbc;
    private final ApplicationEventPublisher events;

    CallQueueService(JdbcClient jdbc, ApplicationEventPublisher events) {
        this.jdbc = jdbc;
        this.events = events;
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public QueueView patientQueue(String patientId, String appointmentId) {
        AppointmentRow appointment = findAppointment(appointmentId);
        if (appointment == null || !appointment.patientId().equals(patientId)) {
            throw new ApiException(40401, "预约不存在");
        }
        if (!"BOOKED".equals(appointment.status())) {
            throw new ApiException(40901, "预约已取消，暂无叫号信息");
        }
        if (appointment.checkedInAtMs() == null) {
            throw new ApiException(40901, "预约尚未报到，暂无叫号信息");
        }
        lockDoctorDay(appointment.doctorId(), appointment.visitDate());
        materialize(appointment.doctorId(), appointment.visitDate());
        return view(appointment);
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public QueueList doctorQueue(String doctorId) {
        LocalDate today = LocalDate.now(CLOCK);
        lockDoctorDay(doctorId, today);
        materialize(doctorId, today);
        List<EntryRow> day = dayEntries(doctorId, today);
        Room room = resolveRoom(doctorId);
        List<QueueView> items = day.stream()
                .map(entry -> buildView(entry, slotEntries(day, entry.timeSlot()), day, room))
                .toList();
        return new QueueList(items);
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public QueueView call(String doctorId, String appointmentId) {
        AppointmentRow appointment = doctorAppointment(doctorId, appointmentId);
        LocalDate today = LocalDate.now(CLOCK);
        requireCheckedInToday(appointment, today);
        lockDoctorDay(doctorId, today);
        materialize(doctorId, today);
        List<EntryRow> day = dayEntries(doctorId, today);
        EntryRow self = entryOf(day, appointmentId);
        String status = deriveStatus(self);
        if ("COMPLETED".equals(status) || "IN_PROGRESS".equals(status)) {
            throw new ApiException(40901, "该患者已开始或完成就诊，无法叫号");
        }
        if ("SKIPPED".equals(status)) {
            throw new ApiException(40901, "该患者已过号，请先重新排入队列");
        }
        long now = CLOCK.millis();
        if ("CALLED".equals(status)) {
            jdbc.sql("""
                    UPDATE ai_triage_call_queue_entries
                       SET called_at_ms = :now, updated_at_ms = :now
                     WHERE appointment_id = :appointment
                    """).param("now", now).param("appointment", appointmentId).update();
            QueueView result = view(appointment);
            events.publishEvent(new CallNotificationService.CallEvent(result, appointment.patientId()));
            return result;
        }
        boolean anotherCalled = day.stream()
                .anyMatch(entry -> !entry.appointmentId().equals(appointmentId)
                        && "CALLED".equals(deriveStatus(entry)));
        if (anotherCalled) {
            throw new ApiException(40901, "请先过号或开始接诊当前叫号患者");
        }
        jdbc.sql("""
                UPDATE ai_triage_call_queue_entries
                   SET status = 'CALLED', called_at_ms = :now, skipped_at_ms = NULL, updated_at_ms = :now
                 WHERE appointment_id = :appointment
                """).param("now", now).param("appointment", appointmentId).update();
        QueueView result = view(appointment);
        events.publishEvent(new CallNotificationService.CallEvent(result, appointment.patientId()));
        return result;
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public QueueView skip(String doctorId, String appointmentId) {
        AppointmentRow appointment = doctorAppointment(doctorId, appointmentId);
        LocalDate today = LocalDate.now(CLOCK);
        requireCheckedInToday(appointment, today);
        lockDoctorDay(doctorId, today);
        materialize(doctorId, today);
        List<EntryRow> day = dayEntries(doctorId, today);
        EntryRow self = entryOf(day, appointmentId);
        String status = deriveStatus(self);
        if ("SKIPPED".equals(status)) {
            return view(appointment);
        }
        if ("COMPLETED".equals(status) || "IN_PROGRESS".equals(status)) {
            throw new ApiException(40901, "已开始或完成就诊的患者无法过号");
        }
        if (!"CALLED".equals(status)) {
            throw new ApiException(40901, "请先叫号再办理过号");
        }
        long now = CLOCK.millis();
        long order = nextSlotOrder(doctorId, today, self.timeSlot());
        jdbc.sql("""
                UPDATE ai_triage_call_queue_entries
                   SET status = 'SKIPPED', queue_order = :queueOrder, skipped_at_ms = :now, updated_at_ms = :now
                 WHERE appointment_id = :appointment
                """).param("queueOrder", order).param("now", now).param("appointment", appointmentId).update();
        return view(appointment);
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public QueueView requeue(String doctorId, String appointmentId) {
        AppointmentRow appointment = doctorAppointment(doctorId, appointmentId);
        LocalDate today = LocalDate.now(CLOCK);
        requireCheckedInToday(appointment, today);
        lockDoctorDay(doctorId, today);
        materialize(doctorId, today);
        List<EntryRow> day = dayEntries(doctorId, today);
        EntryRow self = entryOf(day, appointmentId);
        String status = deriveStatus(self);
        if ("WAITING".equals(status)) {
            return view(appointment);
        }
        if ("COMPLETED".equals(status) || "IN_PROGRESS".equals(status)) {
            throw new ApiException(40901, "已开始或完成就诊的患者无法重新排队");
        }
        if ("CALLED".equals(status)) {
            throw new ApiException(40901, "已叫号患者无需重新排队");
        }
        long now = CLOCK.millis();
        long order = nextSlotOrder(doctorId, today, self.timeSlot());
        jdbc.sql("""
                UPDATE ai_triage_call_queue_entries
                   SET status = 'WAITING', queue_order = :queueOrder, called_at_ms = NULL,
                       skipped_at_ms = NULL, updated_at_ms = :now
                 WHERE appointment_id = :appointment
                """).param("queueOrder", order).param("now", now).param("appointment", appointmentId).update();
        return view(appointment);
    }

    @Transactional(isolation = Isolation.READ_COMMITTED)
    public QueueView callNext(String doctorId, String requestId) {
        if (requestId == null || !REQUEST_ID.matcher(requestId).matches()) {
            throw new ApiException(40001, "请提供有效的 X-Request-ID");
        }
        LocalDate today = LocalDate.now(CLOCK);
        lockDoctorDay(doctorId, today);
        String recorded = jdbc.sql("""
                SELECT appointment_id FROM ai_triage_call_next_requests
                 WHERE doctor_id = :doctor AND request_id = :request
                """).param("doctor", doctorId).param("request", requestId)
                .query(String.class).optional().orElse(null);
        if (recorded != null) {
            AppointmentRow appointment = findAppointment(recorded);
            if (appointment != null) {
                return view(appointment);
            }
        }
        materialize(doctorId, today);
        List<EntryRow> day = dayEntries(doctorId, today);
        boolean anotherCalled = day.stream().anyMatch(entry -> "CALLED".equals(deriveStatus(entry)));
        if (anotherCalled) {
            throw new ApiException(40901, "请先过号或开始接诊当前叫号患者");
        }
        EntryRow next = day.stream()
                .filter(entry -> "WAITING".equals(deriveStatus(entry)))
                .min(Comparator.comparingInt((EntryRow entry) -> "AM".equals(entry.timeSlot()) ? 0 : 1)
                        .thenComparingLong(EntryRow::queueOrder)
                        .thenComparing(EntryRow::queueNo))
                .orElseThrow(() -> new ApiException(40401, "当前没有候诊患者"));
        long now = CLOCK.millis();
        jdbc.sql("""
                UPDATE ai_triage_call_queue_entries
                   SET status = 'CALLED', called_at_ms = :now, skipped_at_ms = NULL, updated_at_ms = :now
                 WHERE appointment_id = :appointment
                """).param("now", now).param("appointment", next.appointmentId()).update();
        jdbc.sql("""
                INSERT INTO ai_triage_call_next_requests (doctor_id, request_id, appointment_id, created_at_ms)
                VALUES (:doctor, :request, :appointment, :now)
                """).param("doctor", doctorId).param("request", requestId)
                .param("appointment", next.appointmentId()).param("now", now).update();
        AppointmentRow appointment = findAppointment(next.appointmentId());
        QueueView result = view(appointment);
        events.publishEvent(new CallNotificationService.CallEvent(result, appointment.patientId()));
        return result;
    }

    private AppointmentRow findAppointment(String appointmentId) {
        if (appointmentId == null || !APPOINTMENT_ID.matcher(appointmentId).matches()) {
            throw new ApiException(40001, "预约编号格式错误");
        }
        return jdbc.sql("""
                SELECT a.appointment_id, a.patient_id, s.doctor_id, s.visit_date, s.time_slot, a.status,
                       v.checked_in_at_ms, v.status AS visit_status
                  FROM ai_triage_appointments a
                  JOIN ai_triage_slots s ON s.slot_id = a.slot_id
                  LEFT JOIN ai_triage_appointment_visits v ON v.appointment_id = a.appointment_id
                 WHERE a.appointment_id = :appointment
                """).param("appointment", appointmentId)
                .query((rs, row) -> new AppointmentRow(rs.getString("appointment_id"), rs.getString("patient_id"),
                        rs.getString("doctor_id"), rs.getObject("visit_date", LocalDate.class),
                        rs.getString("time_slot"), rs.getString("status"),
                        rs.getObject("checked_in_at_ms", Long.class), rs.getString("visit_status")))
                .optional().orElse(null);
    }

    private AppointmentRow doctorAppointment(String doctorId, String appointmentId) {
        AppointmentRow appointment = findAppointment(appointmentId);
        if (appointment == null || !appointment.doctorId().equals(doctorId)) {
            throw new ApiException(40401, "预约不存在");
        }
        return appointment;
    }

    private static void requireCheckedInToday(AppointmentRow appointment, LocalDate today) {
        if (!"BOOKED".equals(appointment.status()) || appointment.checkedInAtMs() == null
                || !today.equals(appointment.visitDate())) {
            throw new ApiException(40901, "仅今日已报到患者可以叫号");
        }
    }

    private void lockDoctorDay(String doctorId, LocalDate date) {
        jdbc.sql("""
                INSERT INTO ai_triage_call_queue_locks (doctor_id, visit_date)
                VALUES (:doctor, :date)
                ON DUPLICATE KEY UPDATE doctor_id = doctor_id
                """).param("doctor", doctorId).param("date", date).update();
        jdbc.sql("""
                SELECT doctor_id FROM ai_triage_call_queue_locks
                 WHERE doctor_id = :doctor AND visit_date = :date FOR UPDATE
                """).param("doctor", doctorId).param("date", date).query(String.class).single();
    }

    private void materialize(String doctorId, LocalDate date) {
        List<CheckedIn> checkedIn = jdbc.sql("""
                SELECT a.appointment_id, s.time_slot, v.checked_in_at_ms
                  FROM ai_triage_appointments a
                  JOIN ai_triage_slots s ON s.slot_id = a.slot_id
                  JOIN ai_triage_appointment_visits v ON v.appointment_id = a.appointment_id
                 WHERE s.doctor_id = :doctor AND s.visit_date = :date
                   AND a.status = 'BOOKED' AND v.checked_in_at_ms IS NOT NULL
                 ORDER BY s.time_slot, v.checked_in_at_ms, a.appointment_id
                """).param("doctor", doctorId).param("date", date)
                .query((rs, row) -> new CheckedIn(rs.getString("appointment_id"),
                        rs.getString("time_slot"), rs.getLong("checked_in_at_ms"))).list();
        if (checkedIn.isEmpty()) {
            return;
        }
        List<ExistingEntry> existing = jdbc.sql("""
                SELECT appointment_id, time_slot, queue_no, queue_order
                  FROM ai_triage_call_queue_entries
                 WHERE doctor_id = :doctor AND visit_date = :date
                """).param("doctor", doctorId).param("date", date)
                .query((rs, row) -> new ExistingEntry(rs.getString("appointment_id"),
                        rs.getString("time_slot"), rs.getString("queue_no"), rs.getLong("queue_order"))).list();
        Set<String> known = new HashSet<>();
        Map<String, Integer> nextNumber = new HashMap<>();
        Map<String, Long> nextOrder = new HashMap<>();
        for (ExistingEntry entry : existing) {
            known.add(entry.appointmentId());
            nextNumber.merge(entry.timeSlot(), queueNumberValue(entry.timeSlot(), entry.queueNo()), Math::max);
            nextOrder.merge(entry.timeSlot(), entry.queueOrder(), Math::max);
        }
        long now = CLOCK.millis();
        for (CheckedIn candidate : checkedIn) {
            if (!known.add(candidate.appointmentId())) {
                continue;
            }
            int number = nextNumber.getOrDefault(candidate.timeSlot(), 0) + 1;
            nextNumber.put(candidate.timeSlot(), number);
            long order = nextOrder.getOrDefault(candidate.timeSlot(), 0L) + 1;
            nextOrder.put(candidate.timeSlot(), order);
            jdbc.sql("""
                    INSERT INTO ai_triage_call_queue_entries
                        (appointment_id, doctor_id, visit_date, time_slot, queue_no, queue_order,
                         status, updated_at_ms)
                    VALUES (:appointment, :doctor, :date, :slot, :number, :queueOrder, 'WAITING', :now)
                    """)
                    .param("appointment", candidate.appointmentId()).param("doctor", doctorId)
                    .param("date", date).param("slot", candidate.timeSlot())
                    .param("number", formatQueueNo(candidate.timeSlot(), number))
                    .param("queueOrder", order).param("now", now).update();
        }
    }

    private long nextSlotOrder(String doctorId, LocalDate date, String timeSlot) {
        return jdbc.sql("""
                SELECT COALESCE(MAX(queue_order), 0) FROM ai_triage_call_queue_entries
                 WHERE doctor_id = :doctor AND visit_date = :date AND time_slot = :slot
                """).param("doctor", doctorId).param("date", date).param("slot", timeSlot)
                .query(Long.class).single() + 1;
    }

    private List<EntryRow> dayEntries(String doctorId, LocalDate date) {
        return jdbc.sql("""
                SELECT e.appointment_id, e.doctor_id, e.visit_date, e.time_slot, e.queue_no, e.queue_order,
                       e.status AS queue_state, e.called_at_ms, v.status AS visit_status
                  FROM ai_triage_call_queue_entries e
                  JOIN ai_triage_appointments a ON a.appointment_id = e.appointment_id AND a.status = 'BOOKED'
                  LEFT JOIN ai_triage_appointment_visits v ON v.appointment_id = e.appointment_id
                 WHERE e.doctor_id = :doctor AND e.visit_date = :date
                 ORDER BY CASE WHEN e.time_slot = 'AM' THEN 0 ELSE 1 END, e.queue_order, e.queue_no
                """).param("doctor", doctorId).param("date", date)
                .query((rs, row) -> new EntryRow(rs.getString("appointment_id"), rs.getString("doctor_id"),
                        rs.getObject("visit_date", LocalDate.class), rs.getString("time_slot"),
                        rs.getString("queue_no"), rs.getLong("queue_order"), rs.getString("queue_state"),
                        rs.getObject("called_at_ms", Long.class), rs.getString("visit_status")))
                .list();
    }

    private QueueView view(AppointmentRow appointment) {
        List<EntryRow> day = dayEntries(appointment.doctorId(), appointment.visitDate());
        EntryRow self = entryOf(day, appointment.appointmentId());
        Room room = resolveRoom(appointment.doctorId());
        return buildView(self, slotEntries(day, self.timeSlot()), day, room);
    }

    private static EntryRow entryOf(List<EntryRow> day, String appointmentId) {
        return day.stream().filter(entry -> entry.appointmentId().equals(appointmentId))
                .findFirst().orElseThrow(() -> new ApiException(40901, "预约尚未报到，暂无叫号信息"));
    }

    private static List<EntryRow> slotEntries(List<EntryRow> day, String timeSlot) {
        return day.stream().filter(entry -> entry.timeSlot().equals(timeSlot)).toList();
    }

    private static QueueView buildView(EntryRow self, List<EntryRow> slot, List<EntryRow> day, Room room) {
        String status = deriveStatus(self);
        EntryRow current = day.stream().filter(entry -> "CALLED".equals(deriveStatus(entry)))
                .findFirst().orElse(null);
        String currentNo = current == null ? null : current.queueNo();
        if ("CALLED".equals(status)) {
            currentNo = self.queueNo();
        }
        int ahead = 0;
        if ("WAITING".equals(status)) {
            for (EntryRow entry : slot) {
                if (entry.queueOrder() < self.queueOrder()) {
                    String aheadStatus = deriveStatus(entry);
                    if ("WAITING".equals(aheadStatus) || "CALLED".equals(aheadStatus)
                            || "IN_PROGRESS".equals(aheadStatus)) {
                        ahead++;
                    }
                }
            }
        }
        int estimated = "WAITING".equals(status) ? ahead * ESTIMATED_MINUTES_PER_PATIENT : 0;
        return new QueueView(self.appointmentId(), self.queueNo(), currentNo, ahead, estimated, status,
                self.calledAtMs(), room.locationId(), room.locationName());
    }

    private static String deriveStatus(EntryRow entry) {
        if ("COMPLETED".equals(entry.visitStatus())) {
            return "COMPLETED";
        }
        if ("IN_PROGRESS".equals(entry.visitStatus())) {
            return "IN_PROGRESS";
        }
        if ("CALLED".equals(entry.queueState())) {
            return "CALLED";
        }
        if ("SKIPPED".equals(entry.queueState())) {
            return "SKIPPED";
        }
        return "WAITING";
    }

    private Room resolveRoom(String doctorId) {
        String locationId = DOCTOR_ROOMS.get(doctorId);
        if (locationId == null) {
            return new Room(null, null);
        }
        String name = jdbc.sql("SELECT name FROM ai_triage_navigation_locations WHERE location_id = :location")
                .param("location", locationId).query(String.class).optional().orElse(null);
        return name == null ? new Room(null, null) : new Room(locationId, name);
    }

    private static String formatQueueNo(String timeSlot, int number) {
        return slotPrefix(timeSlot) + String.format("%03d", number);
    }

    private static int queueNumberValue(String timeSlot, String queueNo) {
        String prefix = slotPrefix(timeSlot);
        if (queueNo == null || !queueNo.startsWith(prefix)) {
            return 0;
        }
        try {
            return Integer.parseInt(queueNo.substring(prefix.length()));
        } catch (NumberFormatException invalid) {
            return 0;
        }
    }

    private static String slotPrefix(String timeSlot) {
        return "AM".equals(timeSlot) ? "A" : "P";
    }
}
