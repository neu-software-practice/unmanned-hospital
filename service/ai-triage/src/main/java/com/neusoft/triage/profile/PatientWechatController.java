package com.neusoft.triage.profile;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RestController;

@RestController
class PatientWechatController {
    private final PatientWechatBinding binding;

    PatientWechatController(PatientWechatBinding binding) {
        this.binding = binding;
    }

    record CodeRequest(String code) {}
    record LinkResult(boolean linked) {}
    record LoginResult(String patientId) {}

    @GetMapping("/v1/ai-triage/profile/wechat")
    PatientWechatBinding.Status status(@RequestHeader("X-Patient-ID") String patientId) {
        return binding.status(patientId);
    }

    @PostMapping("/v1/ai-triage/profile/wechat")
    LinkResult bind(@RequestHeader("X-Patient-ID") String patientId, @RequestBody CodeRequest request) {
        binding.bind(patientId, request.code());
        return new LinkResult(true);
    }

    @PostMapping("/internal/wechat/login")
    LoginResult login(@RequestBody CodeRequest request) {
        return new LoginResult(binding.login(request.code()));
    }
}
