package com.neusoft.triage.schedule;

import com.neusoft.triage.ApiException;
import com.neusoft.triage.agent.ScheduleRuleInterpreter.Doctor;
import com.neusoft.triage.schedule.ScheduleRules.Assignment;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.time.LocalDate;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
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
    private record ExistingSlot(String id, SlotKey key, String department, String name, boolean published) {}
    record CombinedDepartment(String department, List<Doctor> doctors, List<Assignment> shifts) {}
    private record TargetSlot(String department, String name, int capacity) {}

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
                SELECT slot_id, doctor_id, visit_date, time_slot, department, doctor_name, published FROM ai_triage_slots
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

    @Transactional(propagation = Propagation.MANDATORY)
    public void publishCombined(LocalDate week, LocalDate today, List<CombinedDepartment> departments) {
        Set<String> participatingDepartments = new HashSet<>();
        Map<SlotKey, TargetSlot> targets = new HashMap<>();
        for (CombinedDepartment department : departments) {
            participatingDepartments.add(department.department());
            Map<String, String> names = department.doctors().stream()
                    .collect(Collectors.toMap(Doctor::doctorId, Doctor::name));
            for (Assignment shift : department.shifts()) {
                SlotKey key = new SlotKey(shift);
                String name = names.get(key.doctorId());
                if (name == null || targets.putIfAbsent(key,
                        new TargetSlot(department.department(), name, shift.capacity())) != null) {
                    throw new ApiException(40901, "联合排班含重复时段或缺少医生资料，请重新生成");
                }
            }
        }

        LocalDate start = week.isAfter(today) ? week : today;
        List<ExistingSlot> existingSlots = jdbc.sql("""
                SELECT slot_id, doctor_id, visit_date, time_slot, department, doctor_name, published
                  FROM ai_triage_slots
                 WHERE visit_date BETWEEN :start AND :end
                 ORDER BY doctor_id, visit_date, time_slot FOR UPDATE
                """).param("start", start).param("end", week.plusDays(6))
                .query(SchedulePublisher::readSlot).list();
        Map<SlotKey, ExistingSlot> existingByKey = new HashMap<>();
        for (ExistingSlot slot : existingSlots) {
            existingByKey.put(slot.key(), slot);
        }

        for (var target : targets.entrySet()) {
            ExistingSlot existing = existingByKey.get(target.getKey());
            if (existing == null) {
                continue;
            }
            TargetSlot replacement = target.getValue();
            int booked = bookedCount(existing.id());
            if (existing.published() && !existing.department().equals(replacement.department())
                    && !participatingDepartments.contains(existing.department())) {
                throw new ApiException(40901, label(target.getKey(), replacement.name())
                        + "已在未选入联合计划的「" + existing.department() + "」出诊");
            }
            if (!existing.department().equals(replacement.department()) && booked > 0) {
                throw new ApiException(40901, label(target.getKey(), replacement.name())
                        + "已有患者预约，不能跨科室调班");
            }
            if (replacement.capacity() < booked) {
                throw new ApiException(40901, label(target.getKey(), replacement.name())
                        + "已有 " + booked + " 人预约，号源不可少于该数量");
            }
        }

        for (ExistingSlot existing : existingSlots) {
            if (!existing.published() || !participatingDepartments.contains(existing.department())
                    || targets.containsKey(existing.key())) {
                continue;
            }
            if (bookedCount(existing.id()) > 0) {
                throw new ApiException(40901, label(existing.key(), existing.name())
                        + "已有患者预约，不能取消该时段");
            }
        }

        for (var target : targets.entrySet()) {
            ExistingSlot existing = existingByKey.get(target.getKey());
            TargetSlot replacement = target.getValue();
            if (existing == null) {
                insertSlot(target.getKey(), replacement);
            } else {
                jdbc.sql("""
                        UPDATE ai_triage_slots
                           SET department = :department, doctor_name = :name, capacity = :capacity, published = TRUE
                         WHERE slot_id = :id
                        """).param("department", replacement.department()).param("name", replacement.name())
                        .param("capacity", replacement.capacity()).param("id", existing.id()).update();
            }
        }
        for (ExistingSlot existing : existingSlots) {
            if (existing.published() && participatingDepartments.contains(existing.department())
                    && !targets.containsKey(existing.key())) {
                jdbc.sql("UPDATE ai_triage_slots SET published = FALSE WHERE slot_id = :id")
                        .param("id", existing.id()).update();
            }
        }
    }

    private void saveSlot(SlotKey key, String department, String name, int capacity) {
        var slot = jdbc.sql("""
                SELECT slot_id, doctor_id, visit_date, time_slot, department, doctor_name, published FROM ai_triage_slots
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

    private void insertSlot(SlotKey key, TargetSlot target) {
        try {
            jdbc.sql("""
                    INSERT INTO ai_triage_slots
                        (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
                    VALUES (:id, :doctor, :name, :department, :date, :period, :capacity, TRUE)
                    """).param("id", "SLOT_" + UUID.randomUUID()).param("doctor", key.doctorId())
                    .param("name", target.name()).param("department", target.department()).param("date", key.date())
                    .param("period", key.timeSlot()).param("capacity", target.capacity()).update();
        } catch (DuplicateKeyException error) {
            throw new ApiException(40901, label(key, target.name()) + "已有排班，请刷新后重试");
        }
    }

    private static ExistingSlot readSlot(ResultSet row, int index) throws SQLException {
        var key = new SlotKey(row.getString("doctor_id"), row.getObject("visit_date", LocalDate.class), row.getString("time_slot"));
        return new ExistingSlot(row.getString("slot_id"), key, row.getString("department"), row.getString("doctor_name"),
                row.getBoolean("published"));
    }

    private static String label(SlotKey slot, String name) {
        return slot.date() + ("AM".equals(slot.timeSlot()) ? " 上午 " : " 下午 ") + name;
    }
}
