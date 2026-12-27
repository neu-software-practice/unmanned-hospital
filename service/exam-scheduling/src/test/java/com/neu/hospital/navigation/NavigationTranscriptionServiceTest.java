package com.neu.hospital.navigation;

import com.sun.net.httpserver.HttpServer;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.concurrent.atomic.AtomicReference;
import org.junit.jupiter.api.*;
import org.springframework.web.server.ResponseStatusException;
import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;
import com.fasterxml.jackson.databind.ObjectMapper;
import java.util.Base64;
import java.util.List;

class NavigationTranscriptionServiceTest {
    private static HttpServer server;
    private static final byte[] MP3 = {'I','D','3',0};
    private static final byte[] WEBM = java.util.HexFormat.of().parseHex("1a45dfa39f4286810142f7810142f2810442f381084282847765626d42878104");
    private static final AtomicReference<byte[]> received = new AtomicReference<>();
    private static final AtomicReference<String> contentType = new AtomicReference<>();
    private static final AtomicReference<String> authorization = new AtomicReference<>();
    private static final AtomicReference<String> response = new AtomicReference<>();
    private static final AtomicInteger status = new AtomicInteger(200);
    private static final AtomicInteger calls = new AtomicInteger();
    private final NavigationDirectory directory = mock(NavigationDirectory.class);

    @BeforeAll static void start() throws Exception {
        server = HttpServer.create(new InetSocketAddress("127.0.0.1",0),0);
        server.createContext("/speech", exchange -> {
            try (exchange) {
                calls.incrementAndGet();
                received.set(exchange.getRequestBody().readAllBytes());
                contentType.set(exchange.getRequestHeaders().getFirst("Content-Type"));
                authorization.set(exchange.getRequestHeaders().getFirst("Authorization"));
                byte[] body = response.get().getBytes(StandardCharsets.UTF_8);
                exchange.getResponseHeaders().add("Content-Type","application/json");
                exchange.sendResponseHeaders(status.get(),body.length);
                exchange.getResponseBody().write(body);
            }
        });
        server.start();
    }
    @AfterAll static void stop() { if (server != null) server.stop(0); }
    @BeforeEach void reset() {
        status.set(200); calls.set(0); response.set("{\"text\":\" 采血处 \"}");
        when(directory.locations()).thenReturn(new NavigationDirectory.Directory(List.of(
                new NavigationDirectory.Location("blood","采血处",1,0,0,List.of("抽血","验血"),List.of("裁许处")),
                new NavigationDirectory.Location("ultrasound","超声检查",2,0,0,List.of("彩超","B超"),List.of())
        ),"v1"));
    }
    private NavigationTranscriptionService service(String model) {
        return new NavigationTranscriptionService("http://127.0.0.1:"+server.getAddress().getPort()+"/speech","fixture-key",model,directory);
    }
    @Test void cloudflareReceivesBinaryAndItsEnvelopeIsUnwrapped() {
        response.set("{\"success\":true,\"result\":{\"text\":\" 我要去采血处 \"}}");
        assertEquals("我要去采血处",service("@cf/openai/whisper").transcribe(MP3).text());
        assertArrayEquals(MP3,received.get());
        assertEquals("application/octet-stream",contentType.get());
        assertEquals("Bearer fixture-key",authorization.get());
    }
    @Test void openAiCompatibleProvidersKeepMultipartContract() {
        assertEquals("采血处",service("whisper-1").transcribe(MP3).text());
        String body = new String(received.get(),StandardCharsets.UTF_8);
        assertTrue(contentType.get().startsWith("multipart/form-data;boundary="));
        assertTrue(body.contains("filename=\"navigation.mp3\""));
        assertTrue(body.contains("name=\"language\""));
        assertTrue(body.contains("\r\n\r\nzh\r\n"));
    }
    @Test void acceptsDeveloperToolsWebmWithMp3FilenameAndForwardsOriginalBytes() {
        response.set("{\"success\":true,\"result\":{\"text\":\"采血处\"}}");
        assertEquals("采血处",service("@cf/openai/whisper").transcribe(WEBM).text());
        assertArrayEquals(WEBM,received.get());
        assertEquals("application/octet-stream",contentType.get());
    }
    @Test void compatibleProviderGetsWebmFilenameAndContentType() {
        assertEquals("采血处",service("whisper-1").transcribe(WEBM).text());
        String body = new String(received.get(),StandardCharsets.ISO_8859_1);
        assertTrue(body.contains("filename=\"navigation.webm\""));
        assertTrue(body.contains("Content-Type: audio/webm"));
    }
    @Test void rejectsArbitraryEbmlAndOversizedWebmBeforeCallingProvider() {
        byte[] unknown = WEBM.clone(); unknown[23] = 'x';
        byte[] oversized = java.util.Arrays.copyOf(WEBM,2*1024*1024+1);
        for (byte[] bytes : new byte[][]{unknown,oversized}) {
            assertEquals(400,assertThrows(ResponseStatusException.class,()->service("@cf/openai/whisper").transcribe(bytes)).getStatusCode().value());
        }
        assertEquals(0,calls.get());
    }
    @Test void undecodableAudioReturnsActionableErrorWithoutUpstreamBody() {
        status.set(400);response.set("{\"error\":\"private upstream details\"}");
        var error = assertThrows(ResponseStatusException.class,()->service("@cf/openai/whisper").transcribe(WEBM));
        assertEquals(400,error.getStatusCode().value());
        assertTrue(error.getReason().contains("无法解析"));
        assertFalse(error.getReason().contains("private"));
    }
    @Test void invalidRecordingsNeverReachProvider() {
        for (byte[] bytes : new byte[][]{new byte[0],new byte[]{0,1,2,3},new byte[2*1024*1024+1]}) {
            assertEquals(400,assertThrows(ResponseStatusException.class,()->service("whisper-1").transcribe(bytes)).getStatusCode().value());
        }
        assertEquals(0,calls.get());
    }
    @Test void absentProviderReturnsExplicitUnavailable() {
        var service = new NavigationTranscriptionService("","","whisper-1",directory);
        assertEquals(503,assertThrows(ResponseStatusException.class,()->service.transcribe(MP3)).getStatusCode().value());
    }
    @Test void authenticationErrorsDoNotExposeProviderBody() {
        status.set(403); response.set("{\"secret\":\"upstream credentials\"}");
        var error = assertThrows(ResponseStatusException.class,()->service("@cf/openai/whisper").transcribe(MP3));
        assertEquals(503,error.getStatusCode().value());
        assertTrue(error.getReason().contains("鉴权失败"));
        assertFalse(error.getMessage().contains("credentials"));
    }
    @Test void emptyAndInvalidCloudflareResultsAreRejected() {
        response.set("{\"success\":false,\"result\":null}");
        assertEquals(503,assertThrows(ResponseStatusException.class,()->service("@cf/openai/whisper").transcribe(MP3)).getStatusCode().value());
        response.set("{\"success\":true,\"result\":{\"text\":\" \"}}");
        assertEquals(400,assertThrows(ResponseStatusException.class,()->service("@cf/openai/whisper").transcribe(MP3)).getStatusCode().value());
    }
    @Test void responseLengthUsesCodePoints() {
        response.set("{\"text\":\""+"医".repeat(801)+"\"}");
        assertEquals(800,service("whisper-1").transcribe(MP3).text().length());
    }
    @Test void turboUsesChineseJsonAudioAndLiveHospitalVocabulary() throws Exception {
        response.set("{\"success\":true,\"result\":{\"text\":\"我在采血处想去做超声检查\"}}");
        assertEquals("我在采血处想去做超声检查",service("@cf/openai/whisper-large-v3-turbo").transcribe(WEBM).text());
        assertEquals("application/json",contentType.get());
        var json = new ObjectMapper().readTree(received.get());
        assertArrayEquals(WEBM,Base64.getDecoder().decode(json.get("audio").asText()));
        assertEquals("zh",json.get("language").asText());
        assertEquals("transcribe",json.get("task").asText());
        assertFalse(json.get("condition_on_previous_text").asBoolean());
        String prompt = json.get("initial_prompt").asText();
        assertTrue(prompt.contains("简体中文"));
        assertTrue(prompt.contains("采血处") && prompt.contains("超声检查") && prompt.contains("抽血") && prompt.contains("彩超"));
        assertFalse(prompt.contains("裁许处"));
        verify(directory).locations();
    }
    @Test void turboPromptUpdatesWithDirectoryAndStaysBounded() throws Exception {
        when(directory.locations()).thenReturn(new NavigationDirectory.Directory(List.of(
                new NavigationDirectory.Location("new","新楼服务台",1,0,0,List.of("新楼问询"),List.of()),
                new NavigationDirectory.Location("long","长".repeat(500),1,0,0)
        ),"v2"));
        response.set("{\"success\":true,\"result\":{\"text\":\"新楼服务台\"}}");
        service("@cf/openai/whisper-large-v3-turbo").transcribe(MP3);
        String prompt = new ObjectMapper().readTree(received.get()).get("initial_prompt").asText();
        assertTrue(prompt.contains("新楼服务台") && prompt.contains("新楼问询"));
        assertFalse(prompt.contains("采血处"));
        assertTrue(prompt.length() <= 360);
    }
}
