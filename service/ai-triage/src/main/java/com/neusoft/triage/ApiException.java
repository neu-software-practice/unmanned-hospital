package com.neusoft.triage;

public final class ApiException extends RuntimeException {
    private final int code;

    public ApiException(int code, String message) {
        super(message);
        this.code = code;
    }

    public int code() {
        return code;
    }

    int status() {
        return switch (code) {
            case 40001 -> 400;
            case 40101 -> 401;
            case 40401 -> 404;
            case 40901 -> 409;
            case 42901 -> 429;
            case 50301 -> 503;
            case 50401 -> 504;
            default -> 500;
        };
    }
}
