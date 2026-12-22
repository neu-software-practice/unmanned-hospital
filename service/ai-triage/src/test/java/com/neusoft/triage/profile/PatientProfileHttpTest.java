package com.neusoft.triage.profile;

import static org.mockito.Mockito.verifyNoInteractions;
import static org.mockito.Mockito.when;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.put;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.util.UUID;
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
import org.springframework.test.context.bean.override.mockito.MockitoBean;
import org.springframework.test.web.servlet.MockMvc;

@WebMvcTest(controllers = {PatientContactProfileController.class, PatientWechatController.class},
        properties = "triage.internal-token=profile-fixture")
@Import({PatientContactProfile.class, PatientWechatBinding.class, PatientProfileHttpTest.Database.class})
class PatientProfileHttpTest {
    private static final String PROFILE = "/v1/ai-triage/profile";
    private static final String WECHAT = PROFILE + "/wechat";
    private static final String LOGIN = "/internal/wechat/login";

    @Autowired
    private MockMvc http;
    @MockitoBean
    private WechatCodeExchange exchange;

    @Test
    void profileReturnsOnlyTheAuthenticatedPatientsSavedValues() throws Exception {
        http.perform(get(PROFILE).headers(gateway("P1")))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.profile.display_name").value(""));
        http.perform(put(PROFILE).headers(gateway("P1")).contentType("application/json")
                        .content("""
                                {"patient_id":"P2","display_name":" 张三 ","phone":"010 12345678",
                                 "avatar_media_id":"IMG_TEST"}
                                """))
                .andExpect(status().isOk()).andExpect(jsonPath("$.request_id").value("profile-test"))
                .andExpect(jsonPath("$.data.profile.display_name").value("张三"));
        http.perform(get(PROFILE).headers(gateway("P1")))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.profile.phone").value("010 12345678"))
                .andExpect(jsonPath("$.data.profile.avatar_media_id").value("IMG_TEST"));
        http.perform(get(PROFILE).headers(gateway("P2")))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.profile.phone").value(""));
    }

    @Test
    void validatesAvatarIdAndRequiresAllFields() throws Exception {
        http.perform(put(PROFILE).headers(gateway("P1")).contentType("application/json")
                        .content("{\"display_name\":\"张三\",\"phone\":\"\"}"))
                .andExpect(status().isBadRequest()).andExpect(jsonPath("$.code").value(40001));
        http.perform(put(PROFILE).headers(gateway("P1")).contentType("application/json")
                        .content("{\"display_name\":\"张三\",\"phone\":\"\",\"avatar_media_id\":\"https://example.com/x\"}"))
                .andExpect(status().isBadRequest()).andExpect(jsonPath("$.code").value(40001));
    }

    @Test
    void unauthenticatedInternalRequestsCannotReachTheExchange() throws Exception {
        http.perform(post(LOGIN).header("X-Request-ID", "profile-test")
                        .contentType("application/json").content("{\"code\":\"code1\"}"))
                .andExpect(status().isUnauthorized());
        http.perform(post(LOGIN + ";ignored=x").header("X-Request-ID", "profile-test")
                        .contentType("application/json").content("{\"code\":\"code1\"}"))
                .andExpect(status().isUnauthorized());
        verifyNoInteractions(exchange);
    }

    @Test
    void wechatRequiresAnExistingLinkAndCannotReassignIt() throws Exception {
        when(exchange.enabled()).thenReturn(true);
        when(exchange.appId()).thenReturn("wxfixture");
        when(exchange.exchange("code1")).thenReturn("fixture-wechat-subject");
        when(exchange.exchange("code2")).thenReturn("different-wechat-subject");

        http.perform(post(LOGIN).headers(gateway(null)).contentType("application/json")
                        .content("{\"code\":\"code1\"}"))
                .andExpect(status().isUnauthorized()).andExpect(jsonPath("$.code").value(40101));
        http.perform(get(WECHAT).headers(gateway("P3")))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.linked").value(false));
        for (int attempt = 0; attempt < 2; attempt++) {
            http.perform(post(WECHAT).headers(gateway("P3")).contentType("application/json")
                            .content("{\"code\":\"code1\"}"))
                    .andExpect(status().isOk()).andExpect(jsonPath("$.data.linked").value(true));
        }
        http.perform(post(WECHAT).headers(gateway("P4")).contentType("application/json")
                        .content("{\"code\":\"code1\"}"))
                .andExpect(status().isConflict()).andExpect(jsonPath("$.code").value(40901));
        http.perform(post(WECHAT).headers(gateway("P3")).contentType("application/json")
                        .content("{\"code\":\"code2\"}"))
                .andExpect(status().isConflict()).andExpect(jsonPath("$.code").value(40901));
        http.perform(post(LOGIN).headers(gateway(null)).contentType("application/json")
                        .content("{\"code\":\"code1\"}"))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.patient_id").value("P3"));
    }

    private static HttpHeaders gateway(String patientId) {
        var headers = new HttpHeaders();
        headers.set("X-Triage-Token", "profile-fixture");
        headers.set("X-Request-ID", "profile-test");
        if (patientId != null) {
            headers.set("X-Patient-ID", patientId);
        }
        return headers;
    }

    @TestConfiguration
    static class Database {
        @Bean
        JdbcClient jdbc() throws IOException {
            var database = new JdbcDataSource();
            database.setURL("jdbc:h2:mem:profile-" + UUID.randomUUID() + ";MODE=MySQL;DB_CLOSE_DELAY=-1");
            String schema = new ClassPathResource("schema.sql").getContentAsString(StandardCharsets.UTF_8)
                    .replace(" CHARACTER SET ascii COLLATE ascii_bin", "")
                    .replace(" DEFAULT CHARACTER SET utf8mb4", "");
            new ResourceDatabasePopulator(new ByteArrayResource(schema.getBytes(StandardCharsets.UTF_8)))
                    .execute(database);
            return JdbcClient.create(database);
        }
    }
}
