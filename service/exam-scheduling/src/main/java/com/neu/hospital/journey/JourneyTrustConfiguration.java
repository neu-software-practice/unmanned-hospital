package com.neu.hospital.journey;

import jakarta.servlet.http.*;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.context.annotation.Configuration;
import org.springframework.web.servlet.HandlerInterceptor;
import org.springframework.web.servlet.config.annotation.*;
import org.springframework.web.server.ResponseStatusException;
import org.springframework.http.HttpStatus;

@Configuration
public class JourneyTrustConfiguration implements WebMvcConfigurer {
    private final String token;
    public JourneyTrustConfiguration(@Value("${app.internal-token}") String token) { this.token=token; }
    @Override public void addInterceptors(InterceptorRegistry registry) {
        registry.addInterceptor(new HandlerInterceptor() {
            @Override public boolean preHandle(HttpServletRequest request,HttpServletResponse response,Object handler) {
                if(!token.equals(request.getHeader("X-Internal-Token"))) throw new ResponseStatusException(HttpStatus.UNAUTHORIZED,"trusted gateway required");
                return true;
            }
        }).addPathPatterns("/v1/ai-triage/journey", "/v1/ai-triage/journey/**", "/v1/ai-triage/exam-rooms/*/queue");
    }
}
