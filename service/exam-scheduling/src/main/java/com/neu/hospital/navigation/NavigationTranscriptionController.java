package com.neu.hospital.navigation;

import com.neu.hospital.scheduling.api.ApiEnvelope;
import java.io.IOException;
import java.util.UUID;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.*;
import org.springframework.web.multipart.MultipartFile;
import org.springframework.web.server.ResponseStatusException;

@RestController
public class NavigationTranscriptionController {
    private final NavigationTranscriptionService speech;
    private final String token;

    public NavigationTranscriptionController(NavigationTranscriptionService speech, @Value("${app.internal-token}") String token) {
        this.speech = speech;
        this.token = token;
    }

    @PostMapping(path="/v1/ai-triage/navigation/transcriptions", consumes=MediaType.MULTIPART_FORM_DATA_VALUE)
    public ApiEnvelope<NavigationTranscriptionService.Transcript> transcribe(@RequestPart("file") MultipartFile file,
            @RequestHeader("X-Patient-Id") String patient, @RequestHeader("X-Internal-Token") String supplied,
            @RequestHeader(value="X-Request-ID", required=false) String requestId) throws IOException {
        if (!token.equals(supplied) || patient.isBlank()) throw new ResponseStatusException(HttpStatus.UNAUTHORIZED);
        return ApiEnvelope.ok(speech.transcribe(file.getBytes()), requestId == null ? UUID.randomUUID().toString() : requestId);
    }

    @ExceptionHandler(ResponseStatusException.class)
    public ResponseEntity<ApiEnvelope<Void>> status(ResponseStatusException error) {
        int status = error.getStatusCode().value();
        return ResponseEntity.status(status).body(ApiEnvelope.error(status * 100 + 1,
                error.getReason() == null ? "导航语音请求失败" : error.getReason(), UUID.randomUUID().toString()));
    }
}
