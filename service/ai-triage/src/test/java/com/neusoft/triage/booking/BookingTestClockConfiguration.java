package com.neusoft.triage.booking;

import java.time.Clock;
import java.time.LocalDate;
import java.time.LocalTime;
import java.time.ZoneId;
import org.springframework.boot.test.context.TestConfiguration;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Primary;

@TestConfiguration
public class BookingTestClockConfiguration {
    @Bean
    @Primary
    Clock bookingTestClock() {
        ZoneId zone = ZoneId.of("Asia/Shanghai");
        return Clock.fixed(LocalDate.now(zone).atTime(LocalTime.of(9, 0)).atZone(zone).toInstant(), zone);
    }
}
