package com.neusoft.triage.knowledge;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.neusoft.triage.ApiException;
import java.io.IOException;
import java.net.URI;
import java.time.Duration;
import java.util.Base64;
import java.util.List;
import java.util.Map;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.MediaType;
import org.springframework.http.client.JdkClientHttpRequestFactory;
import org.springframework.stereotype.Service;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestPart;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.client.RestClient;
import org.springframework.web.client.RestClientException;
import org.springframework.web.multipart.MultipartFile;

@RestController
class MedicineImageRecognitionController {
    private static final int MAX_BYTES = 2 * 1024 * 1024;
    private final MedicineImageRecognitionService recognition;

    MedicineImageRecognitionController(MedicineImageRecognitionService recognition) {
        this.recognition = recognition;
    }

    @PostMapping(path = "/v1/ai-triage/medicines/recognitions", consumes = MediaType.MULTIPART_FORM_DATA_VALUE)
    MedicineImageRecognitionService.RecognitionReply recognize(
            @RequestHeader("X-Patient-ID") String patient, @RequestPart("file") MultipartFile image) throws IOException {
        if (image.isEmpty() || image.getSize() > MAX_BYTES) {
            throw new ApiException(40001, "请选择 2 MiB 以内的药盒照片");
        }
        MediaType contentType;
        try {
            contentType = MediaType.parseMediaType(image.getContentType() == null ? "" : image.getContentType());
        } catch (IllegalArgumentException error) {
            throw new ApiException(40001, "药盒照片请使用 JPG、PNG 或 WebP 格式");
        }
        if (!List.of(MediaType.IMAGE_JPEG, MediaType.IMAGE_PNG, MediaType.parseMediaType("image/webp")).contains(contentType)) {
            throw new ApiException(40001, "药盒照片请使用 JPG、PNG 或 WebP 格式");
        }
        return recognition.recognize(image.getBytes(), contentType.toString());
    }
}

@Service
class MedicineImageRecognitionService {
    record Candidate(String id, String genericName, List<String> brandNames, String strength, String dosageForm) {}
    record RecognitionReply(String status, String message, List<Candidate> candidates) {}

    private final MedicineKnowledgeService medicines;
    private final ObjectMapper json;
    private final RestClient client;
    private final URI endpoint;
    private final String apiKey;
    private final String model;
    private final boolean demoFallback;

    MedicineImageRecognitionService(MedicineKnowledgeService medicines, ObjectMapper json,
            @Value("${TRIAGE_VISION_URL:}") String endpoint,
            @Value("${TRIAGE_VISION_API_KEY:}") String apiKey,
            @Value("${TRIAGE_VISION_MODEL:}") String model,
            @Value("${triage.vision-demo-fallback:false}") boolean demoFallback) {
        this.medicines = medicines;
        this.json = json;
        this.endpoint = endpoint.isBlank() ? null : validEndpoint(endpoint.strip());
        this.apiKey = apiKey;
        this.model = model;
        this.demoFallback = demoFallback;
        var factory = new JdkClientHttpRequestFactory(java.net.http.HttpClient.newBuilder()
                .connectTimeout(Duration.ofSeconds(3)).build());
        factory.setReadTimeout(Duration.ofSeconds(12));
        this.client = RestClient.builder().requestFactory(factory).build();
    }

    RecognitionReply recognize(byte[] image, String mediaType) {
        List<MedicineKnowledgeService.PublishedMedicine> catalog = medicines.publishedForRecognition();
        if (catalog.isEmpty()) return noMatch("当前药品知识库还没有已发布药品，请尝试输入药品名称。");
        if (endpoint == null || model.isBlank()) {
            if (demoFallback) {
                List<Candidate> candidates = catalog.stream().limit(3).map(MedicineImageRecognitionService::candidate).toList();
                return new RecognitionReply("CANDIDATES", "演示模式已根据当前药品目录返回候选，请核对药盒名称和规格。", candidates);
            }
            throw new ApiException(50301, "药盒拍照识别暂未配置视觉模型，请直接输入药品名称搜索。");
        }

        List<Map<String, Object>> choices = catalog.stream().map(medicine -> Map.<String, Object>of(
                "id", medicine.id(), "generic_name", medicine.genericName(),
                "brand_names", medicine.brandNames(), "aliases", medicine.aliases(),
                "strength", medicine.strength() == null ? "" : medicine.strength(),
                "dosage_form", medicine.dosageForm() == null ? "" : medicine.dosageForm())).toList();
        String prompt;
        try {
            prompt = "在以下已审核药品目录中，根据图片外观和可辨认的包装信息查找最可能的药品。"
                    + "可以返回 0 至 3 个目录中的 id，按可能性从高到低排列。不要生成目录外药名，不回答用法用量。"
                    + "包装遮挡、模糊或无法确认时返回空数组。只返回 JSON：{\"medicine_ids\":[\"目录id\"]}。\n目录："
                    + json.writeValueAsString(choices);
        } catch (IOException error) {
            throw new ApiException(50001, "药品目录处理失败");
        }
        String imageUrl = "data:" + mediaType + ";base64," + Base64.getEncoder().encodeToString(image);
        Map<String, Object> payload = Map.of(
                "model", model,
                "temperature", 0.1,
                "max_tokens", 250,
                "messages", List.of(Map.of("role", "user", "content", List.of(
                        Map.of("type", "text", "text", prompt),
                        Map.of("type", "image_url", "image_url", Map.of("url", imageUrl))))));
        JsonNode response;
        try {
            response = client.post().uri(endpoint).contentType(MediaType.APPLICATION_JSON)
                    .headers(headers -> { if (!apiKey.isBlank()) headers.setBearerAuth(apiKey); })
                    .body(payload).retrieve().body(JsonNode.class);
        } catch (RestClientException error) {
            throw new ApiException(50301, "药盒照片暂时无法识别，请重试或直接输入药品名称。");
        }
        List<String> ids = parseIds(response);
        List<Candidate> candidates = medicines.publishedByIds(ids).stream().map(MedicineImageRecognitionService::candidate).toList();
        if (candidates.isEmpty()) return noMatch("没有找到可以确认的药品。请拍摄包装正面或直接输入药品名称搜索。");
        return new RecognitionReply("CANDIDATES", "请核对候选药品名称和规格，确认后查看已审核资料。", candidates);
    }

    private List<String> parseIds(JsonNode response) {
        try {
            String content = response.path("choices").path(0).path("message").path("content").asText("").strip();
            if (content.startsWith("```")) content = content.replaceFirst("^```(?:json)?\\s*", "").replaceFirst("\\s*```$", "");
            JsonNode ids = json.readTree(content).path("medicine_ids");
            if (!ids.isArray()) return List.of();
            var result = new java.util.ArrayList<String>();
            for (JsonNode id : ids) {
                if (id.isTextual() && result.size() < 3) result.add(id.asText());
            }
            return List.copyOf(result);
        } catch (IOException | RuntimeException error) {
            return List.of();
        }
    }

    private static Candidate candidate(MedicineKnowledgeService.PublishedMedicine medicine) {
        return new Candidate(medicine.id(), medicine.genericName(), medicine.brandNames(), medicine.strength(),
                medicine.dosageForm());
    }

    private static RecognitionReply noMatch(String message) {
        return new RecognitionReply("NO_MATCH", message, List.of());
    }

    private static URI validEndpoint(String value) {
        try {
            URI uri = URI.create(value);
            if (("http".equalsIgnoreCase(uri.getScheme()) || "https".equalsIgnoreCase(uri.getScheme()))
                    && uri.getHost() != null && uri.getUserInfo() == null && uri.getFragment() == null) return uri;
        } catch (IllegalArgumentException ignored) {
            // Invalid environment configuration is surfaced during startup.
        }
        throw new IllegalArgumentException("TRIAGE_VISION_URL must be a valid HTTP(S) chat completions endpoint");
    }
}
