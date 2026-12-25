package com.neu.hospital.scheduling.service;

import java.util.Set;

/** Source classification shared by scheduling, journey, and presentation paths. */
public final class ExamTaskSources {
    private static final Set<String> DEMO_SOURCES = Set.of("demo", "triage-demo");

    private ExamTaskSources() {}

    public static boolean isDemo(String sourceSystem) {
        return sourceSystem != null && DEMO_SOURCES.contains(sourceSystem);
    }

    public static boolean isFormal(String sourceSystem) {
        return sourceSystem != null && !isDemo(sourceSystem);
    }

    public static boolean isVisible(String sourceSystem, boolean demoEnabled, boolean hasFormalBusiness) {
        return !isDemo(sourceSystem) || (demoEnabled && !hasFormalBusiness);
    }
}
