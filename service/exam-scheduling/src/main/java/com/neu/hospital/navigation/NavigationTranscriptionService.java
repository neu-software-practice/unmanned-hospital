package com.neu.hospital.navigation;

import java.net.URI;
import java.net.http.HttpClient;
import java.time.Duration;
import java.nio.charset.StandardCharsets;
import java.util.Base64;
import java.util.LinkedHashSet;
import java.util.Map;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.core.io.ByteArrayResource;
import org.springframework.http.HttpStatus;
import org.springframework.http.HttpEntity;
import org.springframework.http.HttpHeaders;
import org.springframework.http.MediaType;
import org.springframework.http.client.JdkClientHttpRequestFactory;
import org.springframework.stereotype.Service;
import org.springframework.util.LinkedMultiValueMap;
import org.springframework.web.client.RestClient;
import org.springframework.web.client.RestClientException;
import org.springframework.web.client.RestClientResponseException;
import org.springframework.web.server.ResponseStatusException;

/** Navigation speech stays independent of the existing AI triage transcription service. */
@Service
public class NavigationTranscriptionService {
    public record Transcript(String text) {}
    private record CloudflareResponse(boolean success, Transcript result) {}
    private final RestClient client;
    private final URI endpoint;
    private final String apiKey;
    private final String model;
    private final boolean cloudflare;
    private final boolean cloudflareTurbo;
    private final NavigationDirectory directory;

    public NavigationTranscriptionService(@Value("${NAVIGATION_STT_URL:}") String url,
            @Value("${NAVIGATION_STT_API_KEY:}") String apiKey,
            @Value("${NAVIGATION_STT_MODEL:whisper-1}") String model, NavigationDirectory directory) {
        this.endpoint = url.isBlank() ? null : URI.create(url.strip());
        if (endpoint != null && (!("https".equals(endpoint.getScheme()) || "http".equals(endpoint.getScheme()))
                || endpoint.getHost() == null || endpoint.getUserInfo() != null
                || endpoint.getRawQuery() != null || endpoint.getFragment() != null)) {
            throw new IllegalArgumentException("NAVIGATION_STT_URL must be an HTTP(S) transcription endpoint");
        }
        this.apiKey = apiKey;
        this.model = model;
        this.cloudflareTurbo = "@cf/openai/whisper-large-v3-turbo".equals(model);
        this.cloudflare = "@cf/openai/whisper".equals(model) || cloudflareTurbo;
        this.directory = directory;
        var factory = new JdkClientHttpRequestFactory(HttpClient.newBuilder()
                .connectTimeout(Duration.ofSeconds(3)).followRedirects(HttpClient.Redirect.NEVER).build());
        factory.setReadTimeout(Duration.ofSeconds(24));
        this.client = RestClient.builder().requestFactory(factory).build();
    }

    public Transcript transcribe(byte[] audio) {
        boolean webm = isWebm(audio);
        boolean mp3 = audio.length >= 4 && ((audio[0] == 'I' && audio[1] == 'D' && audio[2] == '3')
                || ((audio[0] & 0xff) == 0xff && (audio[1] & 0xe6) == 0xe2));
        if (audio.length > 2 * 1024 * 1024 || !(mp3 || webm)) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "请提供2 MiB以内的MP3或WebM录音，请检查麦克风后重新录制。");
        }
        if (endpoint == null) {
            throw unavailable("导航语音识别服务尚未配置，请手动选择地点。");
        }
        // Read catalog before contacting the provider; no DB transaction spans the network call.
        String prompt = cloudflareTurbo ? recognitionPrompt() : "";
        Transcript transcript;
        try {
            var request = client.post().uri(endpoint).headers(headers -> {
                if (!apiKey.isBlank()) headers.setBearerAuth(apiKey);
            });
            if (cloudflare) {
                var result = (cloudflareTurbo
                        ? request.contentType(MediaType.APPLICATION_JSON).body(Map.of(
                            "audio", Base64.getEncoder().encodeToString(audio),
                            "language", "zh", "task", "transcribe", "initial_prompt", prompt,
                            "condition_on_previous_text", false))
                        : request.contentType(MediaType.APPLICATION_OCTET_STREAM).body(audio))
                        .retrieve().body(CloudflareResponse.class);
                transcript = result != null && result.success() ? result.result() : null;
            } else {
                var body = new LinkedMultiValueMap<String,Object>();
                var fileHeaders = new HttpHeaders();
                fileHeaders.setContentType(MediaType.parseMediaType(webm ? "audio/webm" : "audio/mpeg"));
                var file = new ByteArrayResource(audio) {
                    @Override public String getFilename() { return webm ? "navigation.webm" : "navigation.mp3"; }
                };
                body.add("file", new HttpEntity<>(file,fileHeaders));
                body.add("model", model);
                body.add("language", "zh");
                transcript = request.contentType(MediaType.MULTIPART_FORM_DATA).body(body)
                        .retrieve().body(Transcript.class);
            }
        } catch (RestClientResponseException error) {
            int status = error.getStatusCode().value();
            if (status == 401 || status == 403) throw unavailable("导航语音识别鉴权失败，请检查识别服务密钥和账户权限。");
            if (status == 429) throw unavailable("导航语音识别请求过多或额度不足，请稍后重试。");
            if (status == 400 || status == 415 || status == 422) {
                throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "识别服务无法解析这段录音，请检查麦克风后重新录制。");
            }
            throw unavailable("导航语音识别服务暂不可用，请重试或手动选择地点。");
        } catch (RestClientException error) {
            throw unavailable("导航语音识别服务连接失败，请重试或手动选择地点。");
        }
        if (transcript == null) throw unavailable("导航语音识别返回无效，请检查接口与模型配置。");
        if (transcript.text() == null || transcript.text().isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "没有识别到清晰语音，请重新录制。");
        }
        String text = transcript.text().strip();
        int end = text.offsetByCodePoints(0, Math.min(text.codePointCount(0, text.length()), 800));
        return new Transcript(text.substring(0, end));
    }

    private ResponseStatusException unavailable(String message) {
        return new ResponseStatusException(HttpStatus.SERVICE_UNAVAILABLE, message);
    }

    private String recognitionPrompt() {
        var locations = directory.locations().locations();
        var terms = new LinkedHashSet<String>();
        // Put established public destinations first so a short prompt keeps common vocabulary.
        for (var location : locations) {
            if (!location.aliases().isEmpty()) {
                terms.add(location.name());
                terms.addAll(location.aliases());
            }
        }
        for (var location : locations) terms.add(location.name());
        var prompt = new StringBuilder("院内导航，普通话，简体中文。医院地点及常用说法：");
        for (String term : terms) {
            if (term == null || term.isBlank()) continue;
            if (prompt.length() + term.length() + 1 > 360) break;
            prompt.append(term).append('、');
        }
        // Confirmed misrecognitions deliberately stay out of the recognition vocabulary.
        return prompt.toString();
    }

    private boolean isWebm(byte[] audio) {
        if (audio.length < 12 || audio[0] != 0x1a || audio[1] != 0x45 || audio[2] != (byte)0xdf || audio[3] != (byte)0xa3) return false;
        // The developer tools may write WebM into a file named .mp3. Require its EBML DocType,
        // rather than trusting the extension or accepting arbitrary Matroska uploads.
        byte[] docType = "webm".getBytes(StandardCharsets.US_ASCII);
        for (int i = 4; i + 7 <= Math.min(audio.length, 256); i++) {
            if (audio[i] == 0x42 && audio[i+1] == (byte)0x82 && audio[i+2] == (byte)0x84
                    && audio[i+3] == docType[0] && audio[i+4] == docType[1]
                    && audio[i+5] == docType[2] && audio[i+6] == docType[3]) return true;
        }
        return false;
    }
}
