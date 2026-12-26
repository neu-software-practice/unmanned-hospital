package com.neusoft.triage.booking;

import java.time.Clock;
import java.time.ZoneId;
import org.springframework.boot.autoconfigure.condition.ConditionalOnMissingBean;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;

@Configuration
class BookingClockConfiguration {
    @Bean
    @ConditionalOnMissingBean(Clock.class)
    Clock hospitalClock() {
        return Clock.system(ZoneId.of("Asia/Shanghai"));
    }
}
