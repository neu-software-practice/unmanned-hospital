package com.neusoft.triage.agent;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import com.neusoft.triage.ApiException;
import com.neusoft.triage.ModelTimeouts;
import com.sun.net.httpserver.HttpServer;
import java.net.InetSocketAddress;
import java.net.SocketTimeoutException;
import java.util.List;
import java.util.concurrent.atomic.AtomicInteger;
import org.junit.jupiter.api.Test;
import org.springframework.ai.chat.messages.UserMessage;
import org.springframework.web.client.ResourceAccessException;

class ModelTimeoutTest {
    @Test
    void distinguishesModelTimeoutsWithoutRetryingOrLeakingTheResponse() throws Exception {
        var server = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
        var calls = new AtomicInteger();
        server.createContext("/v1/chat/completions", exchange -> {
            try (exchange) {
                exchange.getRequestBody().readAllBytes();
                exchange.sendResponseHeaders(calls.incrementAndGet() == 1 ? 504 : 503, 0);
                exchange.getResponseBody().write("private provider data".getBytes(java.nio.charset.StandardCharsets.UTF_8));
            }
        });
        server.start();
        try {
            var model = new TriageChatModel("dummy", "http://127.0.0.1:" + server.getAddress().getPort(), "demo");
            for (int expected : List.of(50401, 50301)) {
                assertThatThrownBy(() -> model.assistDoctor(List.of(new UserMessage("测试"))))
                        .isInstanceOfSatisfying(ApiException.class, error -> {
                            assertThat(error.code()).isEqualTo(expected);
                            assertThat(error.getMessage()).doesNotContain("private provider data");
                        });
            }
            assertThat(calls.get()).isEqualTo(2);
            assertThat(ModelTimeouts.timedOut(new ResourceAccessException("read", new SocketTimeoutException()))).isTrue();
        } finally {
            server.stop(0);
        }
    }
}
