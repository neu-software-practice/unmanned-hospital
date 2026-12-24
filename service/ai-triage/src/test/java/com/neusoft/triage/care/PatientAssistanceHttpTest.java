package com.neusoft.triage.care;

import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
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
import org.springframework.core.io.ClassPathResource;
import org.springframework.http.HttpHeaders;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;
import org.springframework.jdbc.support.JdbcTransactionManager;
import org.springframework.test.context.ActiveProfiles;
import org.springframework.test.web.servlet.MockMvc;

@WebMvcTest(controllers = PatientAssistanceController.class, properties = "triage.internal-token=assistance-fixture")
@Import({PatientAssistanceHttpTest.Database.class})
@ActiveProfiles("demo")
class PatientAssistanceHttpTest {
    @Autowired private MockMvc http;
    @Autowired private ObjectMapper json;

    @Test
    void patientCanSubmitAndListOwnAssistanceRequests() throws Exception {
        var body = json.createObjectNode().put("question", "我不知道检查报告在哪里查看")
                .put("conversation_summary", "患者搜索过报告领取，未找到适合的说明").toString();
        var response = http.perform(post("/v1/ai-triage/assistance").headers(patient())
                        .contentType("application/json").content(body))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.id").isNotEmpty())
                .andExpect(jsonPath("$.data.status").value("SUBMITTED"))
                .andExpect(jsonPath("$.data.question").value("我不知道检查报告在哪里查看"))
                .andReturn().getResponse().getContentAsString();
        String requestId = json.readTree(response).path("data").path("id").asText();

        http.perform(get("/v1/ai-triage/assistance").headers(patient()))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.items[0].id").value(requestId))
                .andExpect(jsonPath("$.data.items[0].status").value("SUBMITTED"));
        http.perform(get("/v1/ai-triage/assistance").headers(otherPatient()))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.items").isEmpty());
    }

    @Test
    void questionIsRequiredAndSummaryIsOptional() throws Exception {
        http.perform(post("/v1/ai-triage/assistance").headers(patient()).contentType("application/json")
                        .content("{\"question\":\" \"}"))
                .andExpect(status().isBadRequest()).andExpect(jsonPath("$.msg").value("请填写需要人工协助的问题"));
    }

    private static HttpHeaders patient() { return identity("P10001"); }
    private static HttpHeaders otherPatient() { return identity("P10002"); }
    private static HttpHeaders identity(String patient) {
        var headers = new HttpHeaders();
        headers.set("X-Triage-Token", "assistance-fixture");
        headers.set("X-Request-ID", "assistance-test");
        headers.set("X-Patient-ID", patient);
        return headers;
    }

    @TestConfiguration
    static class Database {
        @Bean DataSource assistanceDataSource() throws IOException {
            var source = new JdbcDataSource();
            source.setURL("jdbc:h2:mem:assistance-http;MODE=MySQL;DB_CLOSE_DELAY=-1");
            String schema = new ClassPathResource("assistance-schema.sql").getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" DEFAULT CHARACTER SET utf8mb4", "");
            new ResourceDatabasePopulator(new org.springframework.core.io.ByteArrayResource(schema.getBytes(StandardCharsets.UTF_8)))
                    .execute(source);
            return source;
        }
        @Bean JdbcClient assistanceJdbc(DataSource source) { return JdbcClient.create(source); }
        @Bean JdbcTransactionManager assistanceTransactionManager(DataSource source) { return new JdbcTransactionManager(source); }
    }
}
