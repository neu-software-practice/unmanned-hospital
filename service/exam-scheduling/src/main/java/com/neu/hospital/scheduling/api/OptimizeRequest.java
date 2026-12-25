
package com.neu.hospital.scheduling.api;

import com.fasterxml.jackson.annotation.JsonProperty;
import jakarta.validation.constraints.NotBlank;
import jakarta.validation.constraints.PositiveOrZero;
import java.util.List;

public record OptimizeRequest(
        @NotBlank String current_location,
        Weights weights,
        List<Precedence> hard_precedence
) {
    public record Weights(
            @JsonProperty("wait")
            @PositiveOrZero Double waitWeight,

            @JsonProperty("walk")
            @PositiveOrZero Double walk,

            @JsonProperty("exam")
            @PositiveOrZero Double exam
    ) {
        public double waitValue() {
            return waitWeight == null ? 1.0 : waitWeight;
        }

        public double walkValue() {
            return walk == null ? 1.0 : walk;
        }

        public double examValue() {
            return exam == null ? 0.0 : exam;
        }
    }

    public record Precedence(
            @NotBlank String before_task_id,
            @NotBlank String after_task_id
    ) {}

    public double alpha() {
        return weights == null ? 1.0 : weights.waitValue();
    }

    public double beta() {
        return weights == null ? 1.0 : weights.walkValue();
    }

    public double gamma() {
        return weights == null ? 0.0 : weights.examValue();
    }
}
