package com.neusoft.triage.agent;

import com.neusoft.triage.ApiException;
import java.io.IOException;
import java.net.URI;
import java.net.http.HttpClient;
import java.time.Duration;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.core.io.ByteArrayResource;
import org.springframework.http.MediaType;
import org.springframework.http.client.JdkClientHttpRequestFactory;
import org.springframework.http.client.MultipartBodyBuilder;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestPart;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.client.RestClient;
import org.springframework.web.client.RestClientException;
import org.springframework.web.multipart.MultipartFile;

@RestController
class TranscriptionController {
    private static final int MAX_BYTES = 2 * 1024 * 1024;
    private static final MediaType MPEG = MediaType.parseMediaType("audio/mpeg");
    private final RestClient client;
    private final URI endpoint;
    private final String apiKey;
    private final String model;

    record Transcript(String text) {}

    TranscriptionController(@Value("${TRIAGE_STT_URL:}") String url,
                            @Value("${TRIAGE_STT_API_KEY:}") String apiKey,
                            @Value("${TRIAGE_STT_MODEL:whisper-1}") String model) {
        this.endpoint = url.isBlank() ? null : URI.create(url.strip());
        if (endpoint != null && (!("http".equals(endpoint.getScheme()) || "https".equals(endpoint.getScheme()))
                || endpoint.getHost() == null || endpoint.getUserInfo() != null || endpoint.getFragment() != null)) {
            throw new IllegalArgumentException("TRIAGE_STT_URL must be an HTTP(S) transcription endpoint");
        }
        this.apiKey = apiKey;
        this.model = model;
        var factory = new JdkClientHttpRequestFactory(
                HttpClient.newBuilder().connectTimeout(Duration.ofSeconds(3)).build());
        factory.setReadTimeout(Duration.ofSeconds(24));
        this.client = RestClient.builder().requestFactory(factory).build();
    }

    @PostMapping(path = "/v1/ai-triage/transcriptions", consumes = MediaType.MULTIPART_FORM_DATA_VALUE)
    Transcript transcribe(@RequestPart("file") MultipartFile recording) throws IOException {
        if (recording.isEmpty() || recording.getSize() > MAX_BYTES) {
            throw new ApiException(40001, "请提供大小在 2 MiB 以内的 MP3 录音");
        }
        byte[] audio = recording.getBytes();
        if (!looksLikeMp3(audio)) {
            throw new ApiException(40001, "录音格式无效，请重新录制或继续打字");
        }
        if (endpoint == null) {
            throw new ApiException(50301, "语音识别暂不可用，可以继续打字");
        }

        var body = new MultipartBodyBuilder();
        body.part("file", new ByteArrayResource(audio), MPEG).filename("triage.mp3");
        body.part("model", model);
        body.part("language", "zh");
        Transcript result;
        try {
            result = client.post().uri(endpoint).headers(headers -> {
                if (!apiKey.isBlank()) {
                    headers.setBearerAuth(apiKey);
                }
            }).contentType(MediaType.MULTIPART_FORM_DATA).body(body.build()).retrieve().body(Transcript.class);
        } catch (RestClientException error) {
            throw new ApiException(50301, "语音识别暂不可用，可以重试或继续打字");
        }
        if (result == null || result.text() == null || result.text().isBlank()) {
            throw new ApiException(40001, "没有识别到语音，请重新录制或继续打字");
        }
        String text = result.text().strip();
        return new Transcript(text.substring(0, text.offsetByCodePoints(0, Math.min(text.codePointCount(0, text.length()), 800))));
    }

    private boolean looksLikeMp3(byte[] audio) {
        if (audio.length < 4) {
            return false;
        }
        boolean tagged = audio[0] == 'I' && audio[1] == 'D' && audio[2] == '3';
        boolean frame = (audio[0] & 0xff) == 0xff && (audio[1] & 0xe6) == 0xe2;
        return tagged || frame;
    }
}
