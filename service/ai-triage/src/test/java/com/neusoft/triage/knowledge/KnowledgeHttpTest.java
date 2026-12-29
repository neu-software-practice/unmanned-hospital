package com.neusoft.triage.knowledge;

import static org.hamcrest.Matchers.hasItem;
import static org.hamcrest.Matchers.not;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.put;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import com.fasterxml.jackson.databind.ObjectMapper;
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
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;
import org.springframework.jdbc.support.JdbcTransactionManager;
import org.springframework.test.context.ActiveProfiles;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.ResultActions;
import org.springframework.test.web.servlet.request.MockHttpServletRequestBuilder;

@WebMvcTest(controllers = KnowledgeController.class, properties = "triage.internal-token=knowledge-fixture")
@Import({KnowledgeService.class, KnowledgeHttpTest.Database.class})
@ActiveProfiles("demo")
class KnowledgeHttpTest {
    private static final String PATIENT = "/v1/ai-triage/knowledge";
    private static final String ADMIN = "/v1/admin/knowledge";
    private static final String DRAFT = """
            {"category":"EXAM_PREPARATION","question":"演示检查前需要做什么？",
             "answer":"检查前请核对检查单。","campus":"院区甲","exam_name":"演示检查",
             "source_title":"演示检查须知","source_note":"演示检查科室确认。"}
            """;

    @Autowired private MockMvc http;
    @Autowired private ObjectMapper json;
    @Autowired private JdbcClient jdbc;

    @Test
    void returnsPublishedDemoSourcesAndAsksForExamForGenericFastingQuery() throws Exception {
        http.perform(get(PATIENT).headers(patient()).queryParam("q", "几点开门？"))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.request_id").value("knowledge-test"))
                .andExpect(jsonPath("$.data.items.length()").value(1))
                .andExpect(jsonPath("$.data.items[0].source_title").value("本地演示医院 24 小时测试开放说明"))
                .andExpect(jsonPath("$.data.items[0].answer")
                        .value("本地演示医院临时实行 24 小时开放，全天均可进行预约当日报到。此设置仅用于测试。"))
                .andExpect(jsonPath("$.data.items[0].demo").value(true));
        http.perform(get(PATIENT).headers(patient()).queryParam("q", "这里没有对应说明"))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.items").isEmpty());
        http.perform(get(PATIENT).headers(patient()).queryParam("q", "检查前要不要空腹？"))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.items").isEmpty());
        http.perform(get(PATIENT).headers(patient()).queryParam("q", "CT 前要空腹吗？")
                        .queryParam("category", "EXAM_PREPARATION"))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.items[0].exam_name").value("CT"));
        http.perform(get(PATIENT).headers(patient()).queryParam("q", "门诊楼怎么走"))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.data.items[0].navigation_location_id").value("lobby"));
        var missing = jdbc.sql("""
                SELECT result_count, matched FROM ai_triage_knowledge_queries WHERE query_text = :query
                """).param("query", "这里没有对应说明")
                .query((row, index) -> new int[]{row.getInt("result_count"), row.getBoolean("matched") ? 1 : 0})
                .single();
        org.junit.jupiter.api.Assertions.assertArrayEquals(new int[]{0, 0}, missing);
        org.junit.jupiter.api.Assertions.assertEquals(1, jdbc.sql("""
                SELECT COUNT(*) FROM ai_triage_knowledge_queries
                 WHERE query_text = :query AND result_count > 0 AND matched = TRUE
                """).param("query", "几点开门？").query(Integer.class).single());
        http.perform(get(ADMIN).headers(patient())).andExpect(status().isUnauthorized());
    }

    @Test
    void adminPublishesDraftAndPatientsKeepSeeingOldVersionUntilReplacementIsPublished() throws Exception {
        String id = createDraft();

        http.perform(get(PATIENT).headers(patient())).andExpect(jsonPath("$.data.items[*].id", not(hasItem(id))));
        send(post(ADMIN + "/" + id + "/publish"), doctor(), version(1)).andExpect(status().isUnauthorized());
        send(post(ADMIN + "/" + id + "/publish"), admin(), version(1)).andExpect(status().isOk())
                .andExpect(jsonPath("$.data.status").value("PUBLISHED"))
                .andExpect(jsonPath("$.data.published_version").value(1));
        send(post(ADMIN + "/" + id + "/publish"), admin(), version(1)).andExpect(status().isConflict());

        var replacement = (com.fasterxml.jackson.databind.node.ObjectNode) json.readTree(DRAFT);
        replacement.put("version", 1).put("answer", "请先与检查科室确认新版检查单。");
        send(put(ADMIN + "/" + id + "/draft"), admin(), replacement.toString())
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.version").value(2))
                .andExpect(jsonPath("$.data.published_version").value(1));
        send(put(ADMIN + "/" + id + "/draft"), admin(), replacement.toString()).andExpect(status().isConflict());
        send(post(ADMIN + "/" + id + "/publish"), admin(), version(1)).andExpect(status().isConflict());
        http.perform(get(PATIENT).headers(patient()).queryParam("q", "演示检查前需要做什么"))
                .andExpect(jsonPath("$.data.items[?(@.id == '" + id + "')].version", hasItem(1)));
        send(post(PATIENT + "/" + id + "/feedback"), patient(), feedback(2, true, "测试"))
                .andExpect(status().isNotFound());
        send(post(ADMIN + "/" + id + "/publish"), admin(), version(2)).andExpect(status().isOk());
        http.perform(get(PATIENT).headers(patient()).queryParam("q", "演示检查前需要做什么"))
                .andExpect(jsonPath("$.data.items[?(@.id == '" + id + "')].version", hasItem(2)));

        send(post(PATIENT + "/" + id + "/feedback"), patient(), feedback(1, true, "测试"))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.recorded").value(true));
        send(post(PATIENT + "/" + id + "/feedback"), patient(), feedback(1, false, "来源需要更新"))
                .andExpect(status().isOk());
        http.perform(get(ADMIN + "/" + id + "/feedback").headers(admin()))
                .andExpect(jsonPath("$.data.items.length()").value(1))
                .andExpect(jsonPath("$.data.items[0].version").value(1))
                .andExpect(jsonPath("$.data.items[0].helpful").value(false))
                .andExpect(jsonPath("$.data.items[0].patient_id").doesNotExist());
    }

    @Test
    void resumesLegacyReviewStatusesAsEditableAndPublishableDrafts() throws Exception {
        for (String legacyStatus : new String[]{"PENDING_REVIEW", "APPROVED", "REJECTED"}) {
            String id = createDraft();
            jdbc.sql("""
                    UPDATE ai_triage_knowledge_versions SET status = :status, reviewed_by = 'DOC_TEST'
                     WHERE article_id = :id AND version_no = 1
                    """).param("status", legacyStatus).param("id", id).update();
            http.perform(get(ADMIN).headers(admin()))
                    .andExpect(jsonPath("$.data.items[?(@.id == '" + id + "')].status", hasItem("DRAFT")));

            if ("APPROVED".equals(legacyStatus)) {
                var replacement = (com.fasterxml.jackson.databind.node.ObjectNode) json.readTree(DRAFT);
                replacement.put("version", 1).put("answer", "管理员已核对的新版说明。");
                send(put(ADMIN + "/" + id + "/draft"), admin(), replacement.toString())
                        .andExpect(status().isOk()).andExpect(jsonPath("$.data.version").value(2))
                        .andExpect(jsonPath("$.data.status").value("DRAFT"));
            } else {
                send(post(ADMIN + "/" + id + "/publish"), admin(), version(1))
                        .andExpect(status().isOk()).andExpect(jsonPath("$.data.published_version").value(1));
            }
        }
    }

    @Test
    void requiresASourceToPublish() throws Exception {
        String id = createDraft();
        jdbc.sql("""
                UPDATE ai_triage_knowledge_versions SET source_note = NULL
                 WHERE article_id = :id AND version_no = 1
                """).param("id", id).update();
        send(post(ADMIN + "/" + id + "/publish"), admin(), version(1)).andExpect(status().isBadRequest());
        http.perform(get(PATIENT).headers(patient())).andExpect(jsonPath("$.data.items[*].id", not(hasItem(id))));
    }

    private String createDraft() throws Exception {
        String response = send(post(ADMIN), admin(), DRAFT).andExpect(status().isOk())
                .andExpect(jsonPath("$.data.status").value("DRAFT"))
                .andExpect(jsonPath("$.data.version").value(1))
                .andExpect(jsonPath("$.data.reviewed_by").doesNotExist())
                .andReturn().getResponse().getContentAsString();
        return json.readTree(response).path("data").path("id").asText();
    }

    private ResultActions send(MockHttpServletRequestBuilder request, HttpHeaders headers, String body) throws Exception {
        return http.perform(request.headers(headers).contentType("application/json").content(body));
    }

    private String version(int version) {
        return json.createObjectNode().put("version", version).toString();
    }

    private String feedback(int version, boolean helpful, String reason) {
        return json.createObjectNode().put("version", version).put("helpful", helpful).put("reason", reason).toString();
    }

    private static HttpHeaders patient() {
        return identity("X-Patient-ID", "PTEST");
    }

    private static HttpHeaders admin() {
        return identity("X-Schedule-Admin-ID", "test.editor");
    }

    private static HttpHeaders doctor() {
        return identity("X-Doctor-ID", "DOC_TEST");
    }

    private static HttpHeaders identity(String header, String value) {
        var headers = new HttpHeaders();
        headers.set("X-Triage-Token", "knowledge-fixture");
        headers.set("X-Request-ID", "knowledge-test");
        headers.set(header, value);
        return headers;
    }

    @TestConfiguration
    static class Database {
        @Bean
        DataSource knowledgeDataSource() throws IOException {
            var source = new JdbcDataSource();
            source.setURL("jdbc:h2:mem:knowledge-http;MODE=MySQL;DB_CLOSE_DELAY=-1");
            String schema = new ClassPathResource("knowledge-schema.sql").getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" DEFAULT CHARACTER SET utf8mb4", "");
            new ResourceDatabasePopulator(new ByteArrayResource(schema.getBytes(StandardCharsets.UTF_8)),
                    new ClassPathResource("knowledge-query-schema.sql"),
                    new ClassPathResource("knowledge-demo-data.sql")).execute(source);
            return source;
        }

        @Bean
        JdbcClient knowledgeJdbc(DataSource source) {
            return JdbcClient.create(source);
        }

        @Bean
        JdbcTransactionManager knowledgeTransactionManager(DataSource source) {
            return new JdbcTransactionManager(source);
        }
    }
}
