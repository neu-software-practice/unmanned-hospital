package com.neusoft.triage.navigation;

import static org.assertj.core.api.Assertions.assertThat;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.put;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import javax.sql.DataSource;
import org.h2.jdbcx.JdbcDataSource;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.WebMvcTest;
import org.springframework.boot.test.context.TestConfiguration;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Import;
import org.springframework.core.io.ByteArrayResource;
import org.springframework.core.io.ClassPathResource;
import org.springframework.http.HttpHeaders;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;
import org.springframework.test.web.servlet.MockMvc;

@WebMvcTest(controllers = NavigationPlaceController.class, properties = "triage.internal-token=place-fixture")
@Import(NavigationPlaceHttpTest.Database.class)
class NavigationPlaceHttpTest {
    private static final String PUBLIC = "/v1/ai-triage/navigation/place-descriptions";
    private static final String ADMIN = "/v1/admin/navigation-places";
    @Autowired private MockMvc http;
    @Autowired private JdbcClient jdbc;
    @Autowired private DataSource db;

    @BeforeEach
    void seed() {
        jdbc.sql("DELETE FROM ai_triage_navigation_places").update();
        new ResourceDatabasePopulator(new ClassPathResource("navigation-place-demo-data.sql")).execute(db);
    }

    @Test
    void exposesDescriptionsForNavigationModelAndAreaIdsWithoutCreatingNavigationTables() throws Exception {
        http.perform(get(PUBLIC).headers(identity("X-Patient-ID", "P10001")))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.items").isArray());
        assertThat(jdbc.sql("SELECT description FROM ai_triage_navigation_places WHERE place_id='model:demo-2-32'")
                .query(String.class).single()).contains("医学影像质量检查");
        assertThat(jdbc.sql("SELECT COUNT(*) FROM ai_triage_navigation_places WHERE place_id LIKE 'area:%'")
                .query(Long.class).single()).isEqualTo(14L);
        assertThat(jdbc.sql("SELECT COUNT(*) FROM ai_triage_navigation_places WHERE place_id='ct'")
                .query(Long.class).single()).isEqualTo(1L);
    }

    @Test
    void adminUpdatesAreVersionedAndRerunningTheSeedPreservesStaffEdits() throws Exception {
        String id = jdbc.sql("SELECT place_id FROM ai_triage_navigation_places WHERE place_id='model:demo-2-32'")
                .query(String.class).single();
        String body = "{\"id\":\"" + id + "\",\"description\":\"已核对的地点用途\",\"version\":0}";
        http.perform(put(ADMIN).headers(identity("X-Schedule-Admin-ID", "editor"))
                        .contentType("application/json").content(body))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.updated").value(true));
        http.perform(put(ADMIN).headers(identity("X-Schedule-Admin-ID", "editor"))
                        .contentType("application/json").content(body)).andExpect(status().isConflict());
        new ResourceDatabasePopulator(new ClassPathResource("navigation-place-demo-data.sql")).execute(db);
        assertThat(jdbc.sql("SELECT description FROM ai_triage_navigation_places WHERE place_id=:id")
                .param("id", id).query(String.class).single()).isEqualTo("已核对的地点用途");
    }

    @Test
    void patientIdentityCannotEditAndInvalidOrMissingRecordsAreRejected() throws Exception {
        http.perform(put(ADMIN).headers(identity("X-Patient-ID", "P10001"))
                .contentType("application/json").content("{}")).andExpect(status().isUnauthorized());
        http.perform(put(ADMIN).headers(identity("X-Schedule-Admin-ID", "editor"))
                .contentType("application/json").content("{\"id\":\"ct\",\"version\":0}"))
                .andExpect(status().isBadRequest());
        http.perform(put(ADMIN).headers(identity("X-Schedule-Admin-ID", "editor"))
                .contentType("application/json").content("{\"id\":\"absent\",\"description\":\"介绍\",\"version\":0}"))
                .andExpect(status().isNotFound());
    }

    @Test
    void upgradeCopiesEditedModelContentAndPreservesExistingDestinationContent() {
        jdbc.sql("CREATE TABLE ai_triage_navigation_locations (location_id VARCHAR(100) PRIMARY KEY)").update();
        try {
            jdbc.sql("INSERT INTO ai_triage_navigation_locations VALUES ('demo-1-07')").update();
            jdbc.sql("DELETE FROM ai_triage_navigation_places WHERE place_id='demo-1-07'").update();
            jdbc.sql("UPDATE ai_triage_navigation_places SET description='管理员核对的服务台介绍',version=7 WHERE place_id='model:demo-1-07'").update();
            var upgrade = new ResourceDatabasePopulator(new ClassPathResource("navigation-place-upgrade.sql"));
            upgrade.execute(db);
            new ResourceDatabasePopulator(new ClassPathResource("navigation-place-demo-data.sql")).execute(db);
            assertThat(jdbc.sql("SELECT description FROM ai_triage_navigation_places WHERE place_id='demo-1-07'")
                    .query(String.class).single()).isEqualTo("管理员核对的服务台介绍");
            jdbc.sql("UPDATE ai_triage_navigation_places SET description='新入口已编辑',version=1 WHERE place_id='demo-1-07'").update();
            upgrade.execute(db);
            assertThat(jdbc.sql("SELECT description FROM ai_triage_navigation_places WHERE place_id='demo-1-07'")
                    .query(String.class).single()).isEqualTo("新入口已编辑");
            assertThat(jdbc.sql("SELECT version FROM ai_triage_navigation_places WHERE place_id='model:demo-1-07'")
                    .query(Long.class).single()).isEqualTo(7L);
        } finally {
            jdbc.sql("DROP TABLE ai_triage_navigation_locations").update();
        }
    }

    private static HttpHeaders identity(String name, String value) {
        var headers = new HttpHeaders();
        headers.set("X-Triage-Token", "place-fixture"); headers.set("X-Request-ID", "place-test");
        headers.set(name, value); return headers;
    }

    @TestConfiguration
    static class Database {
        @Bean DataSource placesDataSource() throws IOException {
            var source = new JdbcDataSource();
            source.setURL("jdbc:h2:mem:navigation-places;MODE=MySQL;DB_CLOSE_DELAY=-1");
            String schema = new ClassPathResource("navigation-place-schema.sql").getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "").replace(" DEFAULT CHARACTER SET utf8mb4", "");
            new ResourceDatabasePopulator(new ByteArrayResource(schema.getBytes(StandardCharsets.UTF_8))).execute(source);
            return source;
        }
        @Bean JdbcClient placesJdbc(DataSource source) { return JdbcClient.create(source); }
    }
}
