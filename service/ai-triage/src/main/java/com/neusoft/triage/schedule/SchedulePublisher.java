package com.neusoft.triage.schedule;

import com.neusoft.triage.ApiException;
import com.neusoft.triage.agent.ScheduleRuleInterpreter.Doctor;
import com.neusoft.triage.schedule.ScheduleRules.Assignment;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.time.LocalDate;
import java.util.HashSet;
import java.util.List;
import java.util.Set;
import java.util.UUID;
import java.util.stream.Collectors;
import org.springframework.dao.DuplicateKeyException;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Component;
import org.springframework.transaction.annotation.Propagation;
import org.springframework.transaction.annotation.Transactional;

@Component
class SchedulePublisher {
    private record SlotKey(String doctorId, LocalDate date, String timeSlot) {
        SlotKey(Assignment shift) { this(shift.doctorId(), shift.date(), shift.timeSlot()); }
    }
    private record ExistingSlot(String id, SlotKey key, String department, String name) {}

    private final JdbcClient jdbc;

    SchedulePublisher(JdbcClient jdbc) {
        this.jdbc = jdbc;
    }

    @Transactional(propagation = Propagation.MANDATORY)
    public void publish(LocalDate week, String department, LocalDate today, List<Doctor> doctors, List<Assignment> shifts) {
        var names = doctors.stream().collect(Collectors.toMap(Doctor::doctorId, Doctor::name));
        Set<SlotKey> scheduled = new HashSet<>();
        for (Assignment shift : shifts) {
            var key = new SlotKey(shift);
            scheduled.add(key);
            saveSlot(key, department, names.get(key.doctorId()), shift.capacity());
        }

        var current = jdbc.sql("""
                SELECT slot_id, doctor_id, visit_date, time_slot, department, doctor_name FROM ai_triage_slots
                 WHERE department = :department AND visit_date BETWEEN :start AND :end AND published = TRUE
                 ORDER BY doctor_id, visit_date, time_slot FOR UPDATE
                """).param("department", department).param("start", week.isAfter(today) ? week : today)
                .param("end", week.plusDays(6)).query(SchedulePublisher::readSlot).list();
        for (ExistingSlot slot : current) {
            if (scheduled.contains(slot.key())) {
                continue;
            }
            if (bookedCount(slot.id()) > 0) {
                throw new ApiException(40901, label(slot.key(), slot.name()) + "已有患者预约，不能取消该时段");
            }
            jdbc.sql("UPDATE ai_triage_slots SET published = FALSE WHERE slot_id = :id")
                    .param("id", slot.id()).update();
        }
    }

    private void saveSlot(SlotKey key, String department, String name, int capacity) {
        var slot = jdbc.sql("""
                SELECT slot_id, doctor_id, visit_date, time_slot, department, doctor_name FROM ai_triage_slots
                 WHERE doctor_id = :doctor AND visit_date = :date AND time_slot = :period FOR UPDATE
                """).param("doctor", key.doctorId()).param("date", key.date()).param("period", key.timeSlot())
                .query(SchedulePublisher::readSlot).optional();
        if (slot.isEmpty()) {
            try {
                jdbc.sql("""
                        INSERT INTO ai_triage_slots (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
                        VALUES (:id, :doctor, :name, :department, :date, :period, :capacity, TRUE)
                        """).param("id", "SLOT_" + UUID.randomUUID()).param("doctor", key.doctorId())
                        .param("name", name).param("department", department).param("date", key.date())
                        .param("period", key.timeSlot()).param("capacity", capacity).update();
            } catch (DuplicateKeyException error) {
                throw new ApiException(40901, label(key, name) + "已有排班，请刷新后重试");
            }
            return;
        }
        ExistingSlot existing = slot.get();
        if (!existing.department().equals(department)) {
            throw new ApiException(40901, label(key, name) + "已安排在「" + existing.department() + "」");
        }
        int booked = bookedCount(existing.id());
        if (capacity < booked) {
            throw new ApiException(40901, label(key, name) + "已有 " + booked + " 人预约，号源不可少于该数量");
        }
        jdbc.sql("""
                UPDATE ai_triage_slots SET capacity = :capacity, doctor_name = :name, published = TRUE WHERE slot_id = :id
                """).param("capacity", capacity).param("name", name).param("id", existing.id()).update();
    }

    private int bookedCount(String slotId) {
        return jdbc.sql("SELECT COUNT(*) FROM ai_triage_appointments WHERE slot_id = :id AND status = 'BOOKED'")
                .param("id", slotId).query(Integer.class).single();
    }

    private static ExistingSlot readSlot(ResultSet row, int index) throws SQLException {
        var key = new SlotKey(row.getString("doctor_id"), row.getObject("visit_date", LocalDate.class), row.getString("time_slot"));
        return new ExistingSlot(row.getString("slot_id"), key, row.getString("department"), row.getString("doctor_name"));
    }

    private static String label(SlotKey slot, String name) {
        return slot.date() + ("AM".equals(slot.timeSlot()) ? " 上午 " : " 下午 ") + name;
    }
}
