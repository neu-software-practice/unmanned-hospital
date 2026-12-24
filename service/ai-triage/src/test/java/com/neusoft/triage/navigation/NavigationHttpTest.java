package com.neusoft.triage.navigation;

import static org.hamcrest.Matchers.closeTo;
import static org.hamcrest.Matchers.nullValue;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import javax.sql.DataSource;
import org.h2.jdbcx.JdbcDataSource;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.WebMvcTest;
import org.springframework.boot.test.context.TestConfiguration;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Import;
import org.springframework.core.io.ByteArrayResource;
import org.springframework.core.io.ClassPathResource;
import org.springframework.http.HttpHeaders;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;
import org.springframework.jdbc.support.JdbcTransactionManager;
import org.springframework.test.web.servlet.MockMvc;

@WebMvcTest(controllers = NavigationController.class, properties = "triage.internal-token=navigation-fixture")
@Import({NavigationService.class, NavigationHttpTest.Database.class})
class NavigationHttpTest {
    private static final String NAVIGATION = "/v1/ai-triage/navigation";
    private static final String PAIR = """
            {"from_location_id":"entrance","to_location_id":"ct"}
            """;

    @Autowired private MockMvc http;

    @Test
    void listsLocationsInMatrixOrderAndReturnsCachedPairCosts() throws Exception {
        http.perform(get(NAVIGATION + "/locations").headers(patient()))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.request_id").value("navigation-test"))
                .andExpect(jsonPath("$.data[0].location_id").value("ct"))
                .andExpect(jsonPath("$.data[0].position.y").value(11))
                .andExpect(jsonPath("$.data[0].floor").value(3))
                .andExpect(jsonPath("$.data[0].node_id").value("C"))
                .andExpect(jsonPath("$.data[0].department").value(nullValue()));
        http.perform(get(NAVIGATION + "/cost-matrix").headers(patient()))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.location_ids[0]").value("ct"))
                .andExpect(jsonPath("$.data.location_ids[1]").value("entrance"))
                .andExpect(jsonPath("$.data.distance_m[0][1]").value(nullValue()))
                .andExpect(jsonPath("$.data.distance_m[1][0]").value(13.0))
                .andExpect(jsonPath("$.data.estimated_time_s[1][0]").value(20.0))
                .andExpect(jsonPath("$.data.updated_at_ms").value(1234));
        http.perform(post(NAVIGATION + "/travel-cost").headers(patient()).contentType("application/json").content(PAIR))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.calculation_version").value("test-v1"))
                .andExpect(jsonPath("$.data.distance_m").value(13.0))
                .andExpect(jsonPath("$.data.estimated_time_s").value(20.0));
    }

    @Test
    void optimizesOneObjectiveAndReportsBothCostsForTheChosenRoute() throws Exception {
        http.perform(post(NAVIGATION + "/path").headers(patient()).contentType("application/json").content(PAIR))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.objective").value("TIME"))
                .andExpect(jsonPath("$.data.distance_m").value(22.0))
                .andExpect(jsonPath("$.data.estimated_time_s").value(20.0))
                .andExpect(jsonPath("$.data.path[1].node_id").value("C"));
        http.perform(post(NAVIGATION + "/path").headers(patient()).contentType("application/json")
                        .content("""
                                {"from_location_id":"entrance","to_location_id":"ct","objective":"DISTANCE"}
                                """))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.objective").value("DISTANCE"))
                .andExpect(jsonPath("$.data.distance_m").value(13.0))
                .andExpect(jsonPath("$.data.estimated_time_s").value(closeTo(34.333, 0.001), Double.class))
                .andExpect(jsonPath("$.data.path[1].node_id").value("L1"))
                .andExpect(jsonPath("$.data.path[2].floor").value(2))
                .andExpect(jsonPath("$.data.path[3].node_id").value("C"));
    }

    @Test
    void handlesSameLocationDisabledEdgesInvalidParametersAndMissingIdentity() throws Exception {
        http.perform(post(NAVIGATION + "/path").headers(patient()).contentType("application/json")
                        .content("""
                                {"from_location_id":"ct","to_location_id":"ct"}
                                """))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.distance_m").value(0.0))
                .andExpect(jsonPath("$.data.path.length()").value(1));
        http.perform(post(NAVIGATION + "/path").headers(patient()).contentType("application/json")
                        .content("""
                                {"from_location_id":"ct","to_location_id":"entrance"}
                                """))
                .andExpect(status().isNotFound()).andExpect(jsonPath("$.code").value(40401));
        http.perform(post(NAVIGATION + "/path").headers(patient()).contentType("application/json")
                        .content("""
                                {"from_location_id":"entrance","to_location_id":"ct","objective":"PRICE"}
                                """))
                .andExpect(status().isBadRequest()).andExpect(jsonPath("$.code").value(40001));
        http.perform(get(NAVIGATION + "/locations").header("X-Triage-Token", "navigation-fixture"))
                .andExpect(status().isUnauthorized()).andExpect(jsonPath("$.code").value(40101));
    }

    private static HttpHeaders patient() {
        var headers = new HttpHeaders();
        headers.set("X-Triage-Token", "navigation-fixture");
        headers.set("X-Patient-ID", "P1");
        headers.set("X-Request-ID", "navigation-test");
        return headers;
    }

    @TestConfiguration
    static class Database {
        @Bean
        DataSource navigationDatabase() throws IOException {
            var data = new JdbcDataSource();
            data.setURL("jdbc:h2:mem:navigation-http;MODE=MySQL;DB_CLOSE_DELAY=-1");
            String schema = new ClassPathResource("navigation-schema.sql").getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" ENGINE=InnoDB DEFAULT CHARACTER SET utf8mb4", "")
                    .replace("enabled IN (0,1)", "enabled IN (FALSE, TRUE)");
            new ResourceDatabasePopulator(new ByteArrayResource(schema.getBytes(StandardCharsets.UTF_8))).execute(data);
            var sql = new JdbcTemplate(data);
            sql.update("""
                    INSERT INTO ai_triage_navigation_nodes (node_id, floor, x, y, z, node_type) VALUES
                         ('A', 1, 0, 0, 0, 'CORRIDOR'), ('L1', 1, 0, 0, 2, 'ELEVATOR'),
                         ('L2', 2, 0, 6, 2, 'ELEVATOR'), ('C', 3, 0, 11, 2, 'ROOM_ENTRANCE')
                    """);
            sql.update("""
                    INSERT INTO ai_triage_navigation_locations
                        (location_id, name, zone_code, location_type, position_type, node_id) VALUES
                        ('entrance', '入口', 'WEST', 'ENTRANCE', 'DOORWAY', 'A'),
                        ('ct', 'CT室', 'WEST', 'EXAM', 'DOORWAY', 'C')
                    """);
            sql.update("""
                    INSERT INTO ai_triage_navigation_edges
                        (edge_id, from_node_id, to_node_id, distance_m, base_time_s, edge_type, enabled) VALUES
                        ('1', 'A', 'L1', 2, 2, 'WALK', TRUE), ('2', 'L1', 'L2', 6, 4, 'ELEVATOR', TRUE),
                        ('3', 'L2', 'C', 5, 3.333, 'ELEVATOR', TRUE), ('4', 'A', 'C', 22, 20, 'STAIRS', TRUE),
                        ('5', 'C', 'A', 22, 20, 'STAIRS', FALSE)
                    """);
            sql.update("""
                    INSERT INTO ai_triage_navigation_costs
                        (from_location_id, to_location_id, distance_m, estimated_time_s, calculation_version, updated_at_ms)
                    VALUES ('entrance', 'ct', 13, 20, 'test-v1', 1234)
                    """);
            return data;
        }

        @Bean
        JdbcClient jdbcClient(DataSource database) {
            return JdbcClient.create(database);
        }

        @Bean
        JdbcTransactionManager transactionManager(DataSource database) {
            return new JdbcTransactionManager(database);
        }
    }
}
