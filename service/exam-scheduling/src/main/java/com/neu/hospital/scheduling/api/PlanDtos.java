package com.neu.hospital.scheduling.api;

import java.util.List;

public final class PlanDtos {
    private PlanDtos() {}
    public record PlanItem(int order, String task_id, String exam_item_id, String room_id,
                           long estimated_arrival_at_ms, int estimated_wait_s,
                           int estimated_service_s, Double distance_from_previous_m,
                           Double travel_time_from_previous_s, Long arrived_at_ms) {}
    public record Plan(String plan_id, int revision, String patient_id, String current_location,
                       String navigation_cost_version, String status, long generated_at_ms,
                       Double total_wait_s, Double total_walk_s, Double total_exam_s,
                       Double objective_value, List<PlanItem> exam_sequence) {}
    public record Arrival(String task_id, long arrived_at_ms) {}
}
