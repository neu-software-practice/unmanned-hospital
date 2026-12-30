package com.neusoft.triage.schedule;

import static org.assertj.core.api.Assertions.assertThat;
import java.time.LocalDate;
import java.util.UUID;
import org.h2.jdbcx.JdbcDataSource;
import org.junit.jupiter.api.Test;
import org.springframework.jdbc.core.simple.JdbcClient;

class ScheduleResourcesControllerTest {
    @Test
    void countsPublishedSlotsWithoutRequiringPublishedWeeklyDrafts() {
        var db = new JdbcDataSource();
        db.setURL("jdbc:h2:mem:resources-" + UUID.randomUUID() + ";DB_CLOSE_DELAY=-1");
        var jdbc = JdbcClient.create(db);
        jdbc.sql("CREATE TABLE ai_triage_slots (doctor_id VARCHAR, department VARCHAR, visit_date DATE, capacity INT, published BOOLEAN)").update();
        jdbc.sql("""
                INSERT INTO ai_triage_slots VALUES
                ('A','内科','2026-12-29',5,TRUE), ('A','内科','2026-12-29',7,TRUE),
                ('B','外科','2026-12-29',4,TRUE), ('C','儿科','2026-12-29',20,FALSE),
                ('D','儿科','2026-12-30',30,TRUE)
                """).update();
        var controller = new ScheduleResourcesController(jdbc);
        assertThat(controller.resources("admin", LocalDate.of(2026,12,29)))
                .isEqualTo(new ScheduleResourcesController.Resources(LocalDate.of(2026,12,29), 2, 16, 2));
        assertThat(controller.resources("admin", LocalDate.of(2026,12,28)).capacity()).isZero();
    }
}
