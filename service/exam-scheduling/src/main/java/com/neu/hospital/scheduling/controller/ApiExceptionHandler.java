package com.neu.hospital.scheduling.controller;

import com.neu.hospital.scheduling.api.ApiEnvelope;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.MethodArgumentNotValidException;
import org.springframework.web.bind.annotation.*;
import org.springframework.web.server.ResponseStatusException;
import java.util.UUID;

@RestControllerAdvice
public class ApiExceptionHandler {
    @ExceptionHandler({IllegalArgumentException.class,MethodArgumentNotValidException.class})
    public ResponseEntity<ApiEnvelope<Void>> badRequest(Exception e){return ResponseEntity.badRequest().body(ApiEnvelope.error(40001,e.getMessage()==null?"invalid request":e.getMessage(),rid()));}
    @ExceptionHandler({IllegalStateException.class})
    public ResponseEntity<ApiEnvelope<Void>> conflict(IllegalStateException e){return ResponseEntity.status(409).body(ApiEnvelope.error(40901,e.getMessage(),rid()));}
    @ExceptionHandler({java.util.NoSuchElementException.class})
    public ResponseEntity<ApiEnvelope<Void>> missing(Exception e){return ResponseEntity.status(404).body(ApiEnvelope.error(40401,e.getMessage(),rid()));}
    @ExceptionHandler(ResponseStatusException.class)
    public ResponseEntity<ApiEnvelope<Void>> status(ResponseStatusException e){int code=e.getStatusCode().value()==401?40101:40001;return ResponseEntity.status(e.getStatusCode()).body(ApiEnvelope.error(code,e.getReason()==null?"request failed":e.getReason(),rid()));}
    @ExceptionHandler(Exception.class)
    public ResponseEntity<ApiEnvelope<Void>> internal(Exception e){return ResponseEntity.internalServerError().body(ApiEnvelope.error(50001,"internal server error",rid()));}
    private String rid(){return "req-"+UUID.randomUUID();}
}
