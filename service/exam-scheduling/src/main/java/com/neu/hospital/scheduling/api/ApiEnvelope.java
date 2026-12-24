package com.neu.hospital.scheduling.api;

public record ApiEnvelope<T>(int code, String msg, String request_id, T data) {
    public static <T> ApiEnvelope<T> ok(T data, String requestId) { return new ApiEnvelope<>(0, "ok", requestId, data); }
    public static ApiEnvelope<Void> error(int code, String msg, String requestId) { return new ApiEnvelope<>(code, msg, requestId, null); }
}
