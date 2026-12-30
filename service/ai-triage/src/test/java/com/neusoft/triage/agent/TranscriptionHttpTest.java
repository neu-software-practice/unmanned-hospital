package com.neusoft.triage.agent;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.multipart;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import com.neusoft.triage.ApiException;
import com.sun.net.httpserver.HttpServer;
import java.io.IOException;
import java.io.UncheckedIOException;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.Base64;
import java.util.HexFormat;
import java.util.concurrent.atomic.AtomicReference;
import org.junit.jupiter.api.AfterAll;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.WebMvcTest;
import org.springframework.mock.web.MockMultipartFile;
import org.springframework.test.context.DynamicPropertyRegistry;
import org.springframework.test.context.DynamicPropertySource;
import org.springframework.test.web.servlet.MockMvc;

@WebMvcTest(controllers = TranscriptionController.class, properties = "triage.internal-token=audio-fixture")
class TranscriptionHttpTest {
    private static final String PATH = "/v1/ai-triage/transcriptions";
    private static final byte[] MP3 = {'I', 'D', '3', 0};
    private static final byte[] WEBM_HEADER = HexFormat.of().parseHex(
            "1a45dfa39f4286810142f7810142f2810442f381084282847765626d4287810442858102");
    private static final byte[] MATROSKA_HEADER = HexFormat.of().parseHex(
            "1a45dfa3a34286810142f7810142f2810442f381084282886d6174726f736b614287810442858102");
    private static final AtomicReference<String> PROVIDER_BODY = new AtomicReference<>();
    private static HttpServer provider;

    @Autowired private MockMvc http;

    @DynamicPropertySource
    static void configureProvider(DynamicPropertyRegistry registry) {
        try {
            provider = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
        } catch (IOException error) {
            throw new UncheckedIOException(error);
        }
        provider.createContext("/transcriptions", exchange -> {
            try (exchange) {
                PROVIDER_BODY.set(new String(exchange.getRequestBody().readAllBytes(), StandardCharsets.UTF_8));
                var body = "{\"text\":\"  咳嗽三天。  \"}".getBytes(StandardCharsets.UTF_8);
                exchange.getResponseHeaders().add("Content-Type", "application/json");
                exchange.sendResponseHeaders(200, body.length);
                exchange.getResponseBody().write(body);
            }
        });
        provider.start();
        registry.add("TRIAGE_STT_URL", () -> "http://127.0.0.1:" + provider.getAddress().getPort() + "/transcriptions");
        registry.add("TRIAGE_STT_MODEL", () -> "fixture-model");
        registry.add("TRIAGE_STT_API_KEY", () -> "");
    }

    @AfterAll
    static void stopProvider() {
        if (provider != null) {
            provider.stop(0);
        }
    }

    @Test
    void sendsMp3AndMandarinLanguageToTheProviderAndReturnsEditableText() throws Exception {
        http.perform(multipart(PATH).file(recording(MP3)).header("X-Patient-ID", "P10001")
                        .header("X-Request-ID", "transcription-test").header("X-Triage-Token", "audio-fixture"))
                .andExpect(status().isOk()).andExpect(jsonPath("$.request_id").value("transcription-test"))
                .andExpect(jsonPath("$.data.text").value("咳嗽三天。"));
        assertThat(PROVIDER_BODY.get()).contains("name=\"file\"", "filename=\"triage.mp3\"", "audio/mpeg",
                "name=\"language\"", "\r\n\r\nzh\r\n", "name=\"model\"", "fixture-model");
    }

    @Test
    void detectsWebmWithMp3UploadMetadataAndCorrectsTheProviderRequest() throws Exception {
        http.perform(multipart(PATH).file(recording(WEBM_HEADER)).header("X-Patient-ID", "P10001")
                        .header("X-Request-ID", "transcription-webm").header("X-Triage-Token", "audio-fixture"))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.text").value("咳嗽三天。"));
        assertThat(PROVIDER_BODY.get()).contains("name=\"file\"", "filename=\"triage.webm\"", "audio/webm");
    }

    @Test
    void sendsCloudflareWhisperTurboJsonUsingOnlyTriageSpeechSettings() throws Exception {
        var cloudflare = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
        var contentType = new AtomicReference<String>();
        var requestBody = new AtomicReference<String>();
        cloudflare.createContext("/run/@cf/openai/whisper-large-v3-turbo", exchange -> {
            try (exchange) {
                contentType.set(exchange.getRequestHeaders().getFirst("Content-Type"));
                requestBody.set(new String(exchange.getRequestBody().readAllBytes(), StandardCharsets.UTF_8));
                byte[] response = "{\"success\":true,\"result\":{\"text\":\"咳嗽三天。\"}}"
                        .getBytes(StandardCharsets.UTF_8);
                exchange.getResponseHeaders().set("Content-Type", "application/json");
                exchange.sendResponseHeaders(200, response.length);
                exchange.getResponseBody().write(response);
            }
        });
        cloudflare.start();
        try {
            String url = "http://127.0.0.1:" + cloudflare.getAddress().getPort()
                    + "/run/@cf/openai/whisper-large-v3-turbo";
            var controller = new TranscriptionController(url, "triage-fixture-key",
                    "@cf/openai/whisper-large-v3-turbo");

            assertThat(controller.transcribe(recording(MP3)).text()).isEqualTo("咳嗽三天。");
            assertThat(contentType.get()).startsWith("application/json");
            var json = new com.fasterxml.jackson.databind.ObjectMapper().readTree(requestBody.get());
            assertThat(json.path("audio").asText()).isEqualTo(Base64.getEncoder().encodeToString(MP3));
            assertThat(json.path("language").asText()).isEqualTo("zh");
            assertThat(json.path("task").asText()).isEqualTo("transcribe");
            assertThat(json.path("condition_on_previous_text").asBoolean()).isFalse();
        } finally {
            cloudflare.stop(0);
        }
    }

    @Test
    void rejectsMissingIdentityAndInvalidAudio() throws Exception {
        http.perform(multipart(PATH).file(recording(MP3)).header("X-Request-ID", "transcription-test")
                        .header("X-Triage-Token", "audio-fixture"))
                .andExpect(status().isUnauthorized());
        http.perform(multipart(PATH).file(recording(new byte[]{0, 1, 2, 3})).header("X-Patient-ID", "P10001")
                        .header("X-Request-ID", "transcription-test").header("X-Triage-Token", "audio-fixture"))
                .andExpect(status().isBadRequest()).andExpect(jsonPath("$.code").value(40001));
        http.perform(multipart(PATH).file(recording(MATROSKA_HEADER)).header("X-Patient-ID", "P10001")
                        .header("X-Request-ID", "transcription-test").header("X-Triage-Token", "audio-fixture"))
                .andExpect(status().isBadRequest()).andExpect(jsonPath("$.code").value(40001));
    }

    @Test
    void reportsUnavailableWhenNoSpeechProviderIsConfigured() {
        var controller = new TranscriptionController("", "", "fixture-model");
        assertThatThrownBy(() -> controller.transcribe(recording(MP3)))
                .isInstanceOfSatisfying(ApiException.class, error -> assertThat(error.code()).isEqualTo(50301));
    }

    private static MockMultipartFile recording(byte[] bytes) {
        return new MockMultipartFile("file", "input.mp3", "audio/mpeg", bytes);
    }
}
