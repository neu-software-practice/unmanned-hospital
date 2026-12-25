package com.neusoft.triage.knowledge;

import static org.hamcrest.Matchers.hasItem;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.put;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.multipart;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.neusoft.triage.agent.TriageChatModel;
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
import org.springframework.mock.web.MockMultipartFile;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.jdbc.datasource.init.ResourceDatabasePopulator;
import org.springframework.jdbc.support.JdbcTransactionManager;
import org.springframework.test.context.ActiveProfiles;
import org.springframework.test.context.bean.override.mockito.MockitoBean;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.ResultActions;
import org.springframework.test.web.servlet.request.MockHttpServletRequestBuilder;

@WebMvcTest(controllers = MedicineKnowledgeController.class, properties = "triage.internal-token=medicine-knowledge-fixture")
@Import({MedicineKnowledgeService.class, MedicineQuestionService.class, MedicineKnowledgeHttpTest.Database.class})
@ActiveProfiles("demo")
class MedicineKnowledgeHttpTest {
    private static final String PATIENT = "/v1/ai-triage/medicines";
    private static final String ADMIN = "/v1/admin/medicine-knowledge";
    private static final String DRAFT = """
            {"generic_name":"演示药品甲","brand_names":["演示品牌"],"aliases":["演示别名"],
             "ingredient":"测试成分，仅用于接口测试","strength":"测试规格","dosage_form":"胶囊",
             "route":"口服","common_uses":["测试用途"],"directions":"测试用法用量，不用于实际用药。",
             "pediatric_guidance":"仅凭年龄无法判断，具体剂量未核实，请核对当前体重。","contraindications":"测试禁忌",
             "adverse_reactions":"测试不良反应",
             "precautions":"测试注意事项","storage":"测试储存说明","interaction_notes":"测试相互作用说明",
             "source_title":"测试资料来源","source_note":"仅用于接口测试。"}
            """;

    @Autowired private MockMvc http;
    @Autowired private ObjectMapper json;
    @MockitoBean private TriageChatModel model;

    @Test
    void onlyPublishedKnowledgeIsVisibleToPatientsAndSearchUsesMedicineNames() throws Exception {
        var created = send(post(ADMIN), admin(), DRAFT).andExpect(status().isOk())
                .andExpect(jsonPath("$.data.status").value("DRAFT"))
                .andReturn().getResponse().getContentAsString();
        String id = json.readTree(created).path("data").path("id").asText();

        http.perform(get(PATIENT).headers(patient()).queryParam("q", "演示品牌"))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.items").isEmpty());
        send(post(ADMIN + "/" + id + "/publish"), admin(), version(1)).andExpect(status().isOk())
                .andExpect(jsonPath("$.data.published_version").value(1));

        http.perform(get(PATIENT).headers(patient()).queryParam("q", "演示品牌"))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.items[*].id", hasItem(id)))
                .andExpect(jsonPath("$.data.items[0].directions").value("测试用法用量，不用于实际用药。"));
        http.perform(get(PATIENT + "/" + id).headers(patient()))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.generic_name").value("演示药品甲"))
                .andExpect(jsonPath("$.data.adverse_reactions").value("测试不良反应"));
        send(post(PATIENT + "/questions"), patient(), question(id, "这个药是治疗什么的？"))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.answer_status").value("ANSWERED"))
                .andExpect(jsonPath("$.data.answer").value("测试用途"))
                .andExpect(jsonPath("$.data.sources[0].title").value("测试资料来源"));
        send(post(PATIENT + "/questions"), patient(), question(id, "有什么副作用？"))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.answer_status").value("ANSWERED"))
                .andExpect(jsonPath("$.data.answer").value("测试不良反应"));
        for (String prompt : java.util.List.of("5 岁孩子能不能使用？", "宝宝５岁怎么吃？", "5岁怎么吃？")) {
            send(post(PATIENT + "/questions"), patient(), question(id, prompt))
                    .andExpect(status().isOk()).andExpect(jsonPath("$.data.answer_status").value("INSUFFICIENT_EVIDENCE"))
                    .andExpect(jsonPath("$.data.answer", org.hamcrest.Matchers.containsString("当前体重")));
        }

        var replacement = (com.fasterxml.jackson.databind.node.ObjectNode) json.readTree(DRAFT);
        replacement.put("version", 1).put("directions", "修订中的用法用量，不用于实际用药。");
        send(put(ADMIN + "/" + id + "/draft"), admin(), replacement.toString())
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.version").value(2));
        http.perform(get(PATIENT + "/" + id).headers(patient()))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.version").value(1));
        send(put(ADMIN + "/" + id + "/draft"), admin(), replacement.toString()).andExpect(status().isConflict());
    }

    @Test
    void requiresDirectionsAndSource() throws Exception {
        var invalid = (com.fasterxml.jackson.databind.node.ObjectNode) json.readTree(DRAFT).deepCopy();
        invalid.put("directions", " ").put("source_note", " ");
        send(post(ADMIN), admin(), invalid.toString()).andExpect(status().isBadRequest())
                .andExpect(jsonPath("$.msg").value("请填写用法用量"));
    }

    @Test
    void rejectsRoleConfusion() throws Exception {
        http.perform(get(ADMIN).headers(patient())).andExpect(status().isUnauthorized());
        http.perform(get(PATIENT).headers(admin())).andExpect(status().isUnauthorized());
    }

    @Test
    void importsCsvAsAdminDrafts() throws Exception {
        var file = new MockMultipartFile("file", "medicines.csv", "text/csv",
                "generic_name,directions,source_title,source_note\n批量药品,按来源使用,批量资料,测试来源说明\n".getBytes(StandardCharsets.UTF_8));
        http.perform(multipart(ADMIN + "/import").file(file).headers(admin()))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.imported").value(1))
                .andExpect(jsonPath("$.data.failed").value(0));
    }

    private ResultActions send(MockHttpServletRequestBuilder request, HttpHeaders headers, String body) throws Exception {
        return http.perform(request.headers(headers).contentType("application/json").content(body));
    }

    private String version(int version) {
        return json.createObjectNode().put("version", version).toString();
    }

    private String question(String id, String question) {
        var input = json.createObjectNode();
        input.putArray("medicine_ids").add(id);
        input.put("question", question);
        return input.toString();
    }

    private static HttpHeaders patient() {
        return identity("X-Patient-ID", "PTEST");
    }

    private static HttpHeaders admin() {
        return identity("X-Schedule-Admin-ID", "test.editor");
    }

    private static HttpHeaders identity(String header, String value) {
        var headers = new HttpHeaders();
        headers.set("X-Triage-Token", "medicine-knowledge-fixture");
        headers.set("X-Request-ID", "medicine-knowledge-test");
        headers.set(header, value);
        return headers;
    }

    @TestConfiguration
    static class Database {
        @Bean
        DataSource medicineKnowledgeDataSource() throws IOException {
            var source = new JdbcDataSource();
            source.setURL("jdbc:h2:mem:medicine-knowledge-http;MODE=MySQL;DB_CLOSE_DELAY=-1");
            String schema = new ClassPathResource("medicine-knowledge-schema.sql").getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" DEFAULT CHARACTER SET utf8mb4", "");
            new ResourceDatabasePopulator(new ByteArrayResource(schema.getBytes(StandardCharsets.UTF_8))).execute(source);
            return source;
        }

        @Bean
        JdbcClient medicineKnowledgeJdbc(DataSource source) {
            return JdbcClient.create(source);
        }

        @Bean
        JdbcTransactionManager medicineKnowledgeTransactionManager(DataSource source) {
            return new JdbcTransactionManager(source);
        }
    }
}
