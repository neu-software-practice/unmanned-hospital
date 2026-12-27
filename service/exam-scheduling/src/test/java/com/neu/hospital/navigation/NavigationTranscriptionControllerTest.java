package com.neu.hospital.navigation;

import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.WebMvcTest;
import org.springframework.mock.web.MockMultipartFile;
import org.springframework.test.context.ContextConfiguration;
import org.springframework.test.context.bean.override.mockito.MockitoBean;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.web.server.ResponseStatusException;
import org.springframework.http.HttpStatus;
import static org.mockito.Mockito.*;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.multipart;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.*;

@WebMvcTest(controllers=NavigationTranscriptionController.class,properties="app.internal-token=navigation-test")
@ContextConfiguration(classes=NavigationTranscriptionController.class)
class NavigationTranscriptionControllerTest {
    @Autowired MockMvc http;
    @MockitoBean NavigationTranscriptionService speech;
    private MockMultipartFile file() { return new MockMultipartFile("file","voice.mp3","audio/mpeg",new byte[]{'I','D','3',0}); }
    @Test void returnsNavigationTranscriptWithExistingEnvelope() throws Exception {
        when(speech.transcribe(any())).thenReturn(new NavigationTranscriptionService.Transcript("CT检查"));
        http.perform(multipart("/v1/ai-triage/navigation/transcriptions").file(file())
                .header("X-Patient-Id","P10001").header("X-Internal-Token","navigation-test").header("X-Request-ID","voice-check"))
                .andExpect(status().isOk()).andExpect(jsonPath("$.code").value(0))
                .andExpect(jsonPath("$.request_id").value("voice-check")).andExpect(jsonPath("$.data.text").value("CT检查"));
    }
    @Test void rejectsUntrustedCallBeforeRecognition() throws Exception {
        http.perform(multipart("/v1/ai-triage/navigation/transcriptions").file(file())
                .header("X-Patient-Id","P10001").header("X-Internal-Token","forged"))
                .andExpect(status().isUnauthorized()).andExpect(jsonPath("$.code").value(40101));
        verifyNoInteractions(speech);
    }
    @Test void mapsUnavailableTo50301WithoutChangingSharedErrorHandling() throws Exception {
        when(speech.transcribe(any())).thenThrow(new ResponseStatusException(HttpStatus.SERVICE_UNAVAILABLE,"导航识别服务未配置"));
        http.perform(multipart("/v1/ai-triage/navigation/transcriptions").file(file())
                .header("X-Patient-Id","P10001").header("X-Internal-Token","navigation-test"))
                .andExpect(status().isServiceUnavailable()).andExpect(jsonPath("$.code").value(50301));
    }
}
