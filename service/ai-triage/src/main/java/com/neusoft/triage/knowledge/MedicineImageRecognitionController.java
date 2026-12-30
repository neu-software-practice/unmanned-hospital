package com.neusoft.triage.knowledge;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.neusoft.triage.ApiException;
import com.neusoft.triage.ModelTimeouts;
import java.io.IOException;
import java.net.URI;
import java.time.Duration;
import java.util.Base64;
import java.util.List;
import java.util.Map;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.core.io.ByteArrayResource;
import org.springframework.http.MediaType;
import org.springframework.http.client.JdkClientHttpRequestFactory;
import org.springframework.http.client.MultipartBodyBuilder;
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
    private final URI ocrEndpoint;
    private final String apiKey;
    private final String model;

    MedicineImageRecognitionService(MedicineKnowledgeService medicines, ObjectMapper json,
            @Value("${TRIAGE_VISION_URL:}") String endpoint,
            @Value("${TRIAGE_VISION_API_KEY:}") String apiKey,
            @Value("${TRIAGE_VISION_MODEL:}") String model,
            @Value("${TRIAGE_MEDICINE_OCR_URL:}") String ocrEndpoint) {
        this.medicines = medicines;
        this.json = json;
        this.endpoint = endpoint.isBlank() ? null : validEndpoint(endpoint.strip(), "TRIAGE_VISION_URL");
        this.ocrEndpoint = ocrEndpoint.isBlank() ? null : validEndpoint(ocrEndpoint.strip(), "TRIAGE_MEDICINE_OCR_URL");
        this.apiKey = apiKey;
        this.model = model;
        var factory = new JdkClientHttpRequestFactory(java.net.http.HttpClient.newBuilder()
                .connectTimeout(Duration.ofSeconds(3)).build());
        factory.setReadTimeout(ModelTimeouts.READ);
        this.client = RestClient.builder().requestFactory(factory).build();
    }

    RecognitionReply recognize(byte[] image, String mediaType) {
        if (ocrEndpoint != null) return recognizePackageText(image, mediaType);
        if (endpoint == null || model.isBlank()) {
            throw new ApiException(50301, "药盒拍照识别暂未配置，请直接输入药品名称搜索。");
        }
        List<MedicineKnowledgeService.PublishedMedicine> catalog = medicines.publishedForRecognition();
        if (catalog.isEmpty()) return noMatch("当前药品知识库还没有已发布药品，请尝试输入药品名称。");

        List<Map<String, Object>> choices = catalog.stream().map(medicine -> Map.<String, Object>of(
                "id", medicine.id(), "generic_name", medicine.genericName(),
                "brand_names", medicine.brandNames(), "aliases", medicine.aliases(),
                "strength", medicine.strength() == null ? "" : medicine.strength(),
                "dosage_form", medicine.dosageForm() == null ? "" : medicine.dosageForm())).toList();
        String prompt;
        try {
            prompt = "在以下已审核药品目录中，根据图片外观和可辨认的包装信息查找最可能的药品。"
                    + "可以返回 0 至 3 个目录中的 id，按可能性从高到低排列。不要生成目录外药名，不回答用法用量。"
                    + "药名、商品名、剂型或规格不符以及无法确认时返回空数组。只返回 JSON：{\"medicine_ids\":[\"目录id\"]}。\n目录："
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
            if (ModelTimeouts.timedOut(error)) throw new ApiException(50401, "药盒识别超时，请重试或直接输入药品名称");
            throw new ApiException(50301, "药盒照片暂时无法识别，请重试或直接输入药品名称。");
        }
        List<String> ids = parseIds(response);
        List<Candidate> candidates = medicines.publishedByIds(ids).stream().map(MedicineImageRecognitionService::candidate).toList();
        if (candidates.isEmpty()) return noMatch("没有找到可以确认的药品。请拍摄包装正面或直接输入药品名称搜索。");
        return new RecognitionReply("CANDIDATES", "请核对候选药品名称和规格，确认后查看已审核资料。", candidates);
    }

    private RecognitionReply recognizePackageText(byte[] image, String mediaType) {
        var body = new MultipartBodyBuilder();
        body.part("file", new ByteArrayResource(image), MediaType.parseMediaType(mediaType)).filename("package");
        JsonNode response;
        try {
            response = client.post().uri(ocrEndpoint).contentType(MediaType.MULTIPART_FORM_DATA)
                    .body(body.build()).retrieve().body(JsonNode.class);
        } catch (org.springframework.web.client.HttpClientErrorException.BadRequest error) {
            throw new ApiException(40001, "药盒照片无法读取，请换一张 JPG、PNG 或 WebP 图片。");
        } catch (RestClientException error) {
            if (ModelTimeouts.timedOut(error)) throw new ApiException(50401, "药盒识别超时，请重试或直接输入药品名称");
            throw new ApiException(50301, "药盒照片暂时无法识别，请重试或直接输入药品名称。");
        }
        if (response == null || !response.path("lines").isArray()) {
            throw new ApiException(50301, "药盒照片暂时无法识别，请重试或直接输入药品名称。");
        }
        List<String> lines = java.util.stream.StreamSupport.stream(response.path("lines").spliterator(), false)
                .filter(JsonNode::isTextual).map(JsonNode::asText).toList();
        var label = new MedicinePackageText(lines);
        List<Candidate> candidates = medicines.publishedForRecognition().stream().filter(label::matches)
                .limit(3).map(MedicineImageRecognitionService::candidate).toList();
        if (!candidates.isEmpty()) {
            return new RecognitionReply("CANDIDATES", "请核对候选药品的名称、剂型和规格，确认后查看已审核资料。", candidates);
        }
        return noMatch(label.medicineName()
                .map(name -> "照片上读到「" + name + "」，未找到可确认的对应药品资料。")
                .orElse("未能确认药品名称、剂型和规格，请拍摄清晰的包装正面。"));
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

    private static URI validEndpoint(String value, String setting) {
        try {
            URI uri = URI.create(value);
            if (("http".equalsIgnoreCase(uri.getScheme()) || "https".equalsIgnoreCase(uri.getScheme()))
                    && uri.getHost() != null && uri.getUserInfo() == null && uri.getFragment() == null) return uri;
        } catch (IllegalArgumentException ignored) {
            // Invalid environment configuration is surfaced during startup.
        }
        throw new IllegalArgumentException(setting + " must be a valid HTTP(S) endpoint");
    }
}
