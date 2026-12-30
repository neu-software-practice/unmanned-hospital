package com.neusoft.triage.agent;

import com.neusoft.triage.ApiException;
import java.io.IOException;
import java.net.URI;
import java.net.http.HttpClient;
import java.util.Base64;
import java.util.Map;
import java.time.Duration;
import java.util.Arrays;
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
    private static final String CLOUDFLARE_WHISPER = "@cf/openai/whisper";
    private static final String CLOUDFLARE_WHISPER_TURBO = "@cf/openai/whisper-large-v3-turbo";
    private static final RecordingFormat MP3 = new RecordingFormat("triage.mp3", MediaType.parseMediaType("audio/mpeg"));
    private static final RecordingFormat WEBM = new RecordingFormat("triage.webm", MediaType.parseMediaType("audio/webm"));
    private static final byte[] EBML_HEADER_ID = {0x1a, 0x45, (byte) 0xdf, (byte) 0xa3};
    private static final byte[] WEBM_DOC_TYPE = {0x42, (byte) 0x82, (byte) 0x84, 'w', 'e', 'b', 'm'};
    private static final int HEADER_SCAN_LIMIT = 128;
    private final RestClient client;
    private final URI endpoint;
    private final String apiKey;
    private final String model;

    record Transcript(String text) {}
    private record CloudflareResponse(boolean success, Transcript result) {}
    private record RecordingFormat(String filename, MediaType mediaType) {}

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
            throw new ApiException(40001, "请提供大小在 2 MiB 以内的 MP3 或 WebM 录音");
        }
        byte[] audio = recording.getBytes();
        RecordingFormat format = detectFormat(audio);
        if (endpoint == null) {
            throw new ApiException(50301, "语音识别暂不可用，可以继续打字");
        }

        var body = new MultipartBodyBuilder();
        body.part("file", new ByteArrayResource(audio), format.mediaType()).filename(format.filename());
        body.part("model", model);
        body.part("language", "zh");
        Transcript result;
        try {
            var request = client.post().uri(endpoint).headers(headers -> {
                if (!apiKey.isBlank()) {
                    headers.setBearerAuth(apiKey);
                }
            });
            if (CLOUDFLARE_WHISPER_TURBO.equals(model)) {
                CloudflareResponse response = request.contentType(MediaType.APPLICATION_JSON)
                        .body(Map.of("audio", Base64.getEncoder().encodeToString(audio),
                                "language", "zh", "task", "transcribe",
                                "initial_prompt", "简体中文普通话。患者描述身体不舒服的部位、症状和持续时间。",
                                "condition_on_previous_text", false))
                        .retrieve().body(CloudflareResponse.class);
                result = response != null && response.success() ? response.result() : null;
            } else if (CLOUDFLARE_WHISPER.equals(model)) {
                CloudflareResponse response = request.contentType(MediaType.APPLICATION_OCTET_STREAM)
                        .body(audio).retrieve().body(CloudflareResponse.class);
                result = response != null && response.success() ? response.result() : null;
            } else {
                result = request.contentType(MediaType.MULTIPART_FORM_DATA)
                        .body(body.build()).retrieve().body(Transcript.class);
            }
        } catch (RestClientException error) {
            throw new ApiException(50301, "语音识别暂不可用，可以重试或继续打字");
        }
        if (result == null || result.text() == null || result.text().isBlank()) {
            throw new ApiException(40001, "没有识别到语音，请重新录制或继续打字");
        }
        String text = result.text().strip();
        return new Transcript(text.substring(0, text.offsetByCodePoints(0, Math.min(text.codePointCount(0, text.length()), 800))));
    }

    private static RecordingFormat detectFormat(byte[] audio) {
        if (looksLikeMp3(audio)) {
            return MP3;
        }
        if (looksLikeWebm(audio)) {
            return WEBM;
        }
        throw new ApiException(40001, "录音格式无效，请重新录制或继续打字");
    }

    private static boolean looksLikeMp3(byte[] audio) {
        if (audio.length < 4) {
            return false;
        }
        boolean tagged = audio[0] == 'I' && audio[1] == 'D' && audio[2] == '3';
        boolean frame = (audio[0] & 0xff) == 0xff && (audio[1] & 0xe6) == 0xe2;
        return tagged || frame;
    }

    private static boolean looksLikeWebm(byte[] audio) {
        if (audio.length < EBML_HEADER_ID.length + 1 + WEBM_DOC_TYPE.length
                || !Arrays.equals(audio, 0, EBML_HEADER_ID.length, EBML_HEADER_ID, 0, EBML_HEADER_ID.length)) {
            return false;
        }
        // WebM uses the EBML container, which is also used by Matroska. Check the DocType.
        int end = Math.min(audio.length, HEADER_SCAN_LIMIT);
        for (int offset = EBML_HEADER_ID.length + 1; offset <= end - WEBM_DOC_TYPE.length; offset++) {
            if (Arrays.equals(audio, offset, offset + WEBM_DOC_TYPE.length, WEBM_DOC_TYPE, 0, WEBM_DOC_TYPE.length)) {
                return true;
            }
        }
        return false;
    }
}
