package com.neusoft.triage.agent;

import com.neusoft.triage.ApiException;
import com.neusoft.triage.ModelTimeouts;
import java.net.http.HttpClient;
import java.io.IOException;
import java.net.HttpURLConnection;
import java.util.concurrent.TimeoutException;
import reactor.core.publisher.Mono;
import java.util.List;
import java.util.Map;
import java.util.stream.Stream;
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
import org.springframework.web.client.DefaultResponseErrorHandler;
import org.springframework.web.client.RestClient;
import org.springframework.web.reactive.function.client.WebClient;

@Component
public class TriageChatModel {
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
        var factory = new SimpleClientHttpRequestFactory() {
            @Override
            protected void prepareConnection(HttpURLConnection connection, String method) throws IOException {
                super.prepareConnection(connection, method);
                // Never mutate the shared factory while another request is in flight.
                connection.setReadTimeout(ModelTimeouts.readMillis());
            }
        };
        factory.setConnectTimeout(ModelTimeouts.CONNECT);
        // The OpenAI-compatible relay serves SSE over HTTP/1.1 and rejects h2c upgrades.
        var streamClient = HttpClient.newBuilder().version(HttpClient.Version.HTTP_1_1)
                .connectTimeout(ModelTimeouts.CONNECT).build();
        String origin = baseUrl.replaceAll("/+$", "").replaceFirst("/v1$", "");
        this.model = OpenAiChatModel.builder()
                .openAiApi(OpenAiApi.builder().baseUrl(origin)
                        // Keep HTTP 408/504 distinguishable from generic provider failures.
                        .responseErrorHandler(new DefaultResponseErrorHandler())
                        .webClientBuilder(WebClient.builder().clientConnector(new JdkClientHttpConnector(streamClient)))
                        .apiKey(apiKey).restClientBuilder(RestClient.builder().requestFactory(factory)).build())
                .retryTemplate(RetryTemplate.builder().maxAttempts(1).build())
                .build();
    }

    AssistantMessage chat(List<Message> messages, ToolCallback callback, boolean requireTool) {
        return chat(messages, callback, requireTool, 480,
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
                .timeout(ModelTimeouts.STREAM_IDLE)
                .takeUntilOther(Mono.delay(ModelTimeouts.STREAM_TOTAL)
                        .flatMap(ignored -> Mono.error(new TimeoutException("Note completion deadline exceeded"))))
                .toStream(8);
    }

    public String assistDoctor(List<Message> messages) {
        return chat(messages, null, false, 1600, true,
                "AI 助手尚未配置，请继续手动填写", "AI 助手暂不可用，请稍后重试或继续手动填写").getText();
    }

    String extractScheduleRules(List<Message> messages) {
        return chat(messages, null, false, 3500,
                "智能排班尚未配置模型", "智能排班模型暂未返回结果，请稍后重试").getText();
    }

    String extractCombinedScheduleRules(List<Message> messages) {
        return chat(messages, null, false, 6500,
                "智能排班尚未配置模型", "联合排班模型暂未返回结果，请稍后重试").getText();
    }

    public String medicationChat(List<Message> messages) {
        return chat(messages, null, false, 650,
                "用药问答尚未配置模型", "用药问答服务暂时不可用，请稍后重试").getText();
    }

    AssistantMessage scheduleChat(List<Message> messages, ToolCallback callback, boolean requireTool) {
        return chat(messages, callback, requireTool, 480,
                "智能排班尚未配置模型", "智能排班模型暂未返回结果，请稍后重试");
    }

    private AssistantMessage chat(List<Message> messages, ToolCallback callback, boolean requireTool,
                                  int maxTokens, String unconfigured, String unavailable) {
        return chat(messages, callback, requireTool, maxTokens, false, unconfigured, unavailable);
    }

    private AssistantMessage chat(List<Message> messages, ToolCallback callback, boolean requireTool,
                                  int maxTokens, boolean structuredNote, String unconfigured, String unavailable) {
        if (model == null) {
            throw new ApiException(50301, unconfigured);
        }
        var settings = OpenAiChatOptions.builder().model(modelName).temperature(0.2).maxTokens(maxTokens)
                .internalToolExecutionEnabled(false);
        // Keep the structured answer within its output budget, as for streaming note completion.
        if (structuredNote && modelName.contains("deepseek-v4")) settings.reasoningEffort("none");
        if (callback != null) {
            settings.toolCallbacks(callback);
            if (requireTool) {
                settings.toolChoice(Map.of("type", "function",
                        "function", Map.of("name", callback.getToolDefinition().name())));
            }
        }
        try {
            var answer = model.call(new Prompt(messages, settings.build())).getResult();
            if (answer != null && answer.getOutput() != null) {
                return answer.getOutput();
            }
        } catch (RuntimeException error) {
            if (ModelTimeouts.timedOut(error)) {
                throw new ApiException(50401, "AI 生成超时，请稍后重试");
            }
            // Provider errors can contain request text. Only expose a generic availability error.
            throw new ApiException(50301, unavailable);
        }
        throw new ApiException(50301, unavailable);
    }
}
