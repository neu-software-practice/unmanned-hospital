package com.neusoft.triage;

import jakarta.servlet.FilterChain;
import jakarta.servlet.ServletException;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.servlet.http.HttpServletResponse;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.UUID;
import java.util.regex.Pattern;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.core.MethodParameter;
import org.springframework.http.MediaType;
import org.springframework.http.ResponseEntity;
import org.springframework.http.converter.HttpMessageConverter;
import org.springframework.http.converter.HttpMessageNotReadableException;
import org.springframework.http.server.ServerHttpRequest;
import org.springframework.http.server.ServerHttpResponse;
import org.springframework.stereotype.Component;
import org.springframework.web.bind.ServletRequestBindingException;
import org.springframework.web.bind.annotation.ExceptionHandler;
import org.springframework.web.bind.annotation.RestControllerAdvice;
import org.springframework.web.filter.OncePerRequestFilter;
import org.springframework.web.multipart.MultipartException;
import org.springframework.web.method.annotation.MethodArgumentTypeMismatchException;
import org.springframework.web.servlet.mvc.method.annotation.ResponseBodyAdvice;

@RestControllerAdvice
class PatientHttpApi implements ResponseBodyAdvice<Object> {
    static final String PREFIX = "/v1/ai-triage/";
    static final String SCHEDULES = "/v1/admin/schedules";
    static final String WECHAT_LOGIN = "/internal/wechat/login";
    static final String PATIENT_ID = "X-Patient-ID";
    static final String DOCTOR_ID = "X-Doctor-ID";
    static final String LAB_ID = "X-Lab-ID";
    static final String SCHEDULE_ADMIN_ID = "X-Schedule-Admin-ID";
    static final String REQUEST_ID = "X-Request-ID";
    private static final Logger log = LoggerFactory.getLogger(PatientHttpApi.class);

    record Body(int code, String msg, String requestId, Object data) {}

    @Override
    public boolean supports(MethodParameter returnType, Class<? extends HttpMessageConverter<?>> converterType) {
        return true;
    }

    @Override
    public Object beforeBodyWrite(Object body, MethodParameter returnType, MediaType contentType,
                                  Class<? extends HttpMessageConverter<?>> converterType,
                                  ServerHttpRequest request, ServerHttpResponse response) {
        String path = request.getURI().getPath();
        if ((!path.startsWith(PREFIX) && !path.equals("/internal/online/assist")
                && !isServicePath(path) && !isAdminPath(path)) || body instanceof Body) {
            return body;
        }
        return new Body(0, "ok", request.getHeaders().getFirst(REQUEST_ID), body);
    }

    static boolean isServicePath(String path) {
        return path.equals(WECHAT_LOGIN) || path.equals("/internal/outpatient/claim")
                || path.equals("/internal/outpatient/ack")
                || path.equals("/internal/outpatient/exams/online")
                || path.equals("/internal/outpatient/exams/claim")
                || path.equals("/internal/outpatient/exams/ack")
                || path.equals("/internal/outpatient/exams/refund");
    }

    static boolean isAdminPath(String path) {
        return path.equals(SCHEDULES) || path.startsWith(SCHEDULES + "/")
                || path.equals("/v1/admin/knowledge") || path.startsWith("/v1/admin/knowledge/")
                || path.equals("/v1/admin/medicine-knowledge") || path.startsWith("/v1/admin/medicine-knowledge/")
                || path.equals("/v1/admin/exam-rooms")
                || path.equals("/v1/admin/navigation-places") || path.startsWith("/v1/admin/navigation-places/")
                || path.equals("/v1/admin/qa-quality") || path.startsWith("/v1/admin/qa-quality/");
    }

    @ExceptionHandler(ApiException.class)
    ResponseEntity<Body> businessError(ApiException error, HttpServletRequest request) {
        return ResponseEntity.status(error.status())
                .body(new Body(error.code(), error.getMessage(), request.getHeader(REQUEST_ID), null));
    }

    @ExceptionHandler({HttpMessageNotReadableException.class, ServletRequestBindingException.class,
            MethodArgumentTypeMismatchException.class, MultipartException.class})
    ResponseEntity<Body> invalidInput(HttpServletRequest request) {
        return businessError(new ApiException(40001, "请求参数格式错误"), request);
    }

    @ExceptionHandler(Exception.class)
    ResponseEntity<Body> systemError(Exception error, HttpServletRequest request) {
        log.error("Unexpected triage request failure; request_id={}, type={}",
                request.getHeader(REQUEST_ID), error.getClass().getSimpleName());
        return businessError(new ApiException(50001, "导诊服务处理失败"), request);
    }
}

@Component
class GatewayIdentityFilter extends OncePerRequestFilter {
    private static final Pattern IDENTITY = Pattern.compile("[A-Za-z0-9_-]{1,64}");
    private static final Pattern SCHEDULE_ADMIN = Pattern.compile("[A-Za-z0-9_.-]{1,64}");
    private static final Pattern REQUEST = Pattern.compile("[A-Za-z0-9_.:-]{1,128}");
    private final ObjectMapper json;
    private final byte[] internalToken;

    GatewayIdentityFilter(ObjectMapper json, @Value("${triage.internal-token}") String internalToken) {
        if (internalToken.isBlank()) {
            throw new IllegalArgumentException("TRIAGE_INTERNAL_TOKEN must be set");
        }
        this.json = json;
        this.internalToken = internalToken.getBytes(StandardCharsets.UTF_8);
    }

    @Override
    protected boolean shouldNotFilter(HttpServletRequest request) {
        return switch (request.getRequestURI()) {
            case "/livez", "/readyz", "/metrics" -> true;
            default -> false;
        };
    }

    @Override
    protected void doFilterInternal(HttpServletRequest request, HttpServletResponse response, FilterChain filterChain)
            throws ServletException, IOException {
        String token = request.getHeader("X-Triage-Token");
        String path = request.getRequestURI();
        boolean adminRoute = PatientHttpApi.isAdminPath(path);
        String identityHeader = PatientHttpApi.PATIENT_ID;
        if (adminRoute) {
            identityHeader = PatientHttpApi.SCHEDULE_ADMIN_ID;
        } else if (path.startsWith(PatientHttpApi.PREFIX + "lab/")) {
            identityHeader = PatientHttpApi.LAB_ID;
        } else if (path.startsWith(PatientHttpApi.PREFIX + "doctor/")) {
            identityHeader = PatientHttpApi.DOCTOR_ID;
        }
        String identity = request.getHeader(identityHeader);
        String id = request.getHeader(PatientHttpApi.REQUEST_ID);
        boolean validId = id != null && REQUEST.matcher(id).matches();
        boolean identityRequired = !PatientHttpApi.isServicePath(path);
        Pattern identityPattern = adminRoute ? SCHEDULE_ADMIN : IDENTITY;
        if (token == null || !MessageDigest.isEqual(internalToken, token.getBytes(StandardCharsets.UTF_8))
                || (identityRequired && (identity == null || !identityPattern.matcher(identity).matches()))) {
            reject(response, 401, 40101, "请通过业务网关登录", validId ? id : UUID.randomUUID().toString());
            return;
        }
        if (!validId) {
            reject(response, 400, 40001, "请求编号格式错误", UUID.randomUUID().toString());
            return;
        }
        response.setHeader(PatientHttpApi.REQUEST_ID, id);
        filterChain.doFilter(request, response);
    }

    private void reject(HttpServletResponse response, int status, int code, String msg, String id) throws IOException {
        response.setStatus(status);
        response.setContentType(MediaType.APPLICATION_JSON_VALUE);
        response.setHeader(PatientHttpApi.REQUEST_ID, id);
        json.writeValue(response.getOutputStream(), new PatientHttpApi.Body(code, msg, id, null));
    }
}
