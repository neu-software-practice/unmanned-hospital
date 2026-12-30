package com.neusoft.triage;

import jakarta.servlet.http.HttpServletRequest;
import java.net.SocketTimeoutException;
import java.net.http.HttpTimeoutException;
import java.time.Duration;
import java.util.concurrent.TimeoutException;
import org.springframework.web.client.RestClientResponseException;
import org.springframework.web.context.request.RequestContextHolder;
import org.springframework.web.context.request.ServletRequestAttributes;

/** One budget across all model calls in an HTTP request, including tool follow-ups. */
public final class ModelTimeouts {
    private static final String DEADLINE = ModelTimeouts.class.getName() + ".deadline";
    private static final Duration REQUEST = Duration.ofSeconds(40);
    public static final Duration CONNECT = Duration.ofSeconds(2);
    public static final Duration READ = Duration.ofSeconds(33);
    public static final Duration STREAM_IDLE = Duration.ofSeconds(20);
    public static final Duration STREAM_TOTAL = Duration.ofSeconds(26);

    private ModelTimeouts() {}

    static void start(HttpServletRequest request) {
        request.setAttribute(DEADLINE, System.nanoTime() + REQUEST.toNanos());
    }

    public static int readMillis() throws SocketTimeoutException {
        long millis = READ.toMillis();
        if (RequestContextHolder.getRequestAttributes() instanceof ServletRequestAttributes attrs
                && attrs.getRequest().getAttribute(DEADLINE) instanceof Long deadline) {
            long remaining = Duration.ofNanos(deadline - System.nanoTime()).toMillis() - CONNECT.toMillis();
            if (remaining <= 0) throw new SocketTimeoutException("Model request deadline exceeded");
            millis = Math.min(millis, remaining);
        }
        return Math.toIntExact(millis);
    }

    public static boolean timedOut(Throwable error) {
        for (Throwable cause = error; cause != null; cause = cause.getCause()) {
            if (cause instanceof SocketTimeoutException || cause instanceof HttpTimeoutException
                    || cause instanceof TimeoutException) return true;
            if (cause instanceof RestClientResponseException response) {
                int status = response.getStatusCode().value();
                if (status == 408 || status == 504) return true;
            }
        }
        return false;
    }
}
