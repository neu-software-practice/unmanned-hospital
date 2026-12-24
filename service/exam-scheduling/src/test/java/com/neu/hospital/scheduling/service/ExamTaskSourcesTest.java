package com.neu.hospital.scheduling.service;

import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertFalse;

class ExamTaskSourcesTest {
    @Test
    void nullSourceIsNotDemo() {
        assertFalse(ExamTaskSources.isDemo(null));
    }
}
