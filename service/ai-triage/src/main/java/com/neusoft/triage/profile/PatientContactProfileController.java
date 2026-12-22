package com.neusoft.triage.profile;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PutMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/v1/ai-triage/profile")
class PatientContactProfileController {
    private final PatientContactProfile profiles;

    PatientContactProfileController(PatientContactProfile profiles) {
        this.profiles = profiles;
    }

    record ProfileResponse(PatientContactProfile.Details profile) {}

    @GetMapping
    ProfileResponse read(@RequestHeader("X-Patient-ID") String patientId) {
        return new ProfileResponse(profiles.read(patientId));
    }

    @PutMapping
    ProfileResponse save(@RequestHeader("X-Patient-ID") String patientId,
                         @RequestBody PatientContactProfile.Details update) {
        return new ProfileResponse(profiles.save(patientId, update));
    }
}
