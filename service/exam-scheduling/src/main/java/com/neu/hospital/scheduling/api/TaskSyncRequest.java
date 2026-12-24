package com.neu.hospital.scheduling.api;

import jakarta.validation.Valid;
import jakarta.validation.constraints.NotBlank;
import jakarta.validation.constraints.NotEmpty;
import jakarta.validation.constraints.NotNull;
import java.util.List;

public record TaskSyncRequest(@NotBlank String source_system, @NotEmpty @Valid List<Task> tasks) {
    public record Task(@NotBlank String task_id, @NotBlank String patient_id,
                       @NotBlank String source_patient_id, String source_order_id,
                       @NotBlank String source_order_item_id, String source_registration_id,
                       @NotBlank String exam_item_id, @NotBlank String status,
                       @NotNull Long ordered_at_ms, Long completed_at_ms) {}
}
