package com.neusoft.triage.agent;

import static org.assertj.core.api.Assertions.assertThat;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.sun.net.httpserver.HttpServer;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.List;
import org.junit.jupiter.api.Test;
import org.springframework.ai.chat.messages.UserMessage;

class NoteStreamTest {
    @Test
    void readsOpenAiDeltaEventsInOrder() throws Exception {
        var server = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
        server.createContext("/v1/chat/completions", exchange -> {
            try (exchange) {
                var request = new ObjectMapper().readTree(exchange.getRequestBody());
                exchange.getResponseHeaders().set("Content-Type", "text/event-stream");
                boolean supported = request.path("stream").asBoolean()
                        && request.path("reasoning_effort").asText().equals("none")
                        && (!request.hasNonNull("temperature") || request.path("temperature").asDouble() > 0.1)
                        && exchange.getRequestHeaders().getFirst("Upgrade") == null;
                exchange.sendResponseHeaders(supported ? 200 : 400, 0);
                for (String text : List.of("患者", "主诉")) {
                    String event = "data: {\"id\":\"test\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"demo\","
                            + "\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"" + text + "\"}}]}\n\n";
                    exchange.getResponseBody().write(event.getBytes(StandardCharsets.UTF_8));
                    exchange.getResponseBody().flush();
                }
                exchange.getResponseBody().write("data: [DONE]\n\n".getBytes(StandardCharsets.UTF_8));
            }
        });
        server.start();
        try {
            var model = new TriageChatModel("dummy", "http://127.0.0.1:" + server.getAddress().getPort(), "deepseek-v4-test");
            try (var stream = model.streamNote(List.of(new UserMessage("测试")), 384)) {
                assertThat(String.join("", stream.toList())).isEqualTo("患者主诉");
            }
        } finally {
            server.stop(0);
        }
    }
}
