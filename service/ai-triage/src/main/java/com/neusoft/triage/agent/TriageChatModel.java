package com.neusoft.triage.agent;

import com.neusoft.triage.ApiException;
import java.net.http.HttpClient;
import java.time.Duration;
import java.util.List;
import java.util.Map;
import java.util.stream.Stream;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.ai.chat.messages.AssistantMessage;
import org.springframework.ai.chat.messages.Message;
import org.springframework.ai.chat.prompt.Prompt;
import org.springframework.ai.openai.OpenAiChatModel;
import org.springframework.ai.openai.OpenAiChatOptions;
import org.springframework.ai.openai.api.OpenAiApi;
import org.springframework.ai.tool.ToolCallback;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.client.SimpleClientHttpRequestFactory;
import org.springframework.http.client.reactive.JdkClientHttpConnector;
import org.springframework.retry.support.RetryTemplate;
import org.springframework.stereotype.Component;
import org.springframework.web.client.RestClient;
import org.springframework.web.client.RestClientResponseException;
import org.springframework.web.reactive.function.client.WebClient;

@Component
public class TriageChatModel {
    private static final Logger log = LoggerFactory.getLogger(TriageChatModel.class);
    private final OpenAiChatModel model;
    private final String modelName;

    TriageChatModel(@Value("${TRIAGE_LLM_API_KEY:}") String apiKey,
                    @Value("${TRIAGE_LLM_BASE_URL:https://api.deepseek.com}") String baseUrl,
                    @Value("${TRIAGE_LLM_MODEL:deepseek-chat}") String modelName) {
        this.modelName = modelName;
        if (apiKey.isBlank()) {
            this.model = null;
            return;
        }
        var factory = new SimpleClientHttpRequestFactory();
        factory.setConnectTimeout(1500);
        factory.setReadTimeout(15000);
        // The OpenAI-compatible relay serves SSE over HTTP/1.1 and rejects h2c upgrades.
        var streamClient = HttpClient.newBuilder().version(HttpClient.Version.HTTP_1_1)
                .connectTimeout(Duration.ofMillis(1500)).build();
        String origin = baseUrl.replaceAll("/+$", "").replaceFirst("/v1$", "");
        this.model = OpenAiChatModel.builder()
                .openAiApi(OpenAiApi.builder().baseUrl(origin)
                        .webClientBuilder(WebClient.builder().clientConnector(new JdkClientHttpConnector(streamClient)))
                        .apiKey(apiKey).restClientBuilder(RestClient.builder().requestFactory(factory)).build())
                .retryTemplate(RetryTemplate.builder().maxAttempts(1).build())
                .build();
    }

    AssistantMessage chat(List<Message> messages, ToolCallback callback, boolean requireTool) {
        return chat("triage_chat", messages, callback, requireTool, 480,
                "AI 导诊尚未配置模型，请使用手动挂号", "AI 导诊暂未返回结果，请重试或使用手动挂号");
    }

    public Stream<String> streamNote(List<Message> messages, int maxTokens) {
        if (model == null) throw new ApiException(50301, "病历补全尚未配置");
        var options = OpenAiChatOptions.builder().model(modelName).maxTokens(maxTokens)
                .internalToolExecutionEnabled(false);
        if (modelName.contains("deepseek-v4")) options.reasoningEffort("none");
        return model.stream(new Prompt(messages, options.build()))
                .filter(r -> r.getResult() != null && r.getResult().getOutput() != null)
                .mapNotNull(r -> r.getResult().getOutput().getText())
                .filter(s -> !s.isEmpty())
                .timeout(Duration.ofSeconds(20))
                .toStream(8);
    }

    public String assistDoctor(List<Message> messages) {
        return chat("doctor_assist", messages, null, false, 1600,
                "门诊助手尚未配置，请手动填写病历", "门诊助手暂不可用，请手动填写病历").getText();
    }

    String extractScheduleRules(List<Message> messages) {
        return chat("schedule_rule_interpretation", messages, null, false, 3500,
                "智能排班尚未配置模型", "智能排班模型暂未返回结果，请稍后重试").getText();
    }

    String extractCombinedScheduleRules(List<Message> messages) {
        return chat("combined_schedule_rule_interpretation", messages, null, false, 6500,
                "智能排班尚未配置模型", "联合排班模型暂未返回结果，请稍后重试").getText();
    }

    public String medicationChat(List<Message> messages) {
        return chat("medication_chat", messages, null, false, 650,
                "用药问答尚未配置模型", "用药问答服务暂时不可用，请稍后重试").getText();
    }

    AssistantMessage scheduleChat(List<Message> messages, ToolCallback callback, boolean requireTool) {
        return chat(callback == null ? "schedule_agent_summary" : "schedule_agent_tool_call",
                messages, callback, requireTool, 480,
                "智能排班尚未配置模型", "智能排班模型暂未返回结果，请稍后重试");
    }

    private AssistantMessage chat(String operation, List<Message> messages, ToolCallback callback, boolean requireTool,
                                  int maxTokens, String unconfigured, String unavailable) {
        if (model == null) {
            throw new ApiException(50301, unconfigured);
        }
        var settings = OpenAiChatOptions.builder().model(modelName).temperature(0.2).maxTokens(maxTokens)
                .internalToolExecutionEnabled(false);
        if (callback != null) {
            settings.toolCallbacks(callback);
            if (requireTool) {
                settings.toolChoice(Map.of("type", "function",
                        "function", Map.of("name", callback.getToolDefinition().name())));
            }
        }
        long started = System.nanoTime();
        try {
            var answer = model.call(new Prompt(messages, settings.build())).getResult();
            if (answer != null && answer.getOutput() != null) {
                return answer.getOutput();
            }
            log.warn("Model request returned no output: operation={}, model={}, duration_ms={}",
                    operation, modelName, elapsedMillis(started));
        } catch (RuntimeException error) {
            Throwable root = rootCause(error);
            Integer status = providerStatus(error);
            log.warn("Model request failed: operation={}, model={}, duration_ms={}, error_type={}, root_type={}, provider_status={}",
                    operation, modelName, elapsedMillis(started), error.getClass().getSimpleName(),
                    root.getClass().getSimpleName(), status);
            // Provider errors can contain request text. Only expose a generic availability error.
            throw new ApiException(50301, unavailable);
        }
        throw new ApiException(50301, unavailable);
    }

    private static long elapsedMillis(long started) {
        return Duration.ofNanos(System.nanoTime() - started).toMillis();
    }

    private static Throwable rootCause(Throwable error) {
        Throwable root = error;
        while (root.getCause() != null && root.getCause() != root) {
            root = root.getCause();
        }
        return root;
    }

    private static Integer providerStatus(Throwable error) {
        for (Throwable cause = error; cause != null; cause = cause.getCause()) {
            if (cause instanceof RestClientResponseException response) {
                return response.getStatusCode().value();
            }
        }
        return null;
    }
}
