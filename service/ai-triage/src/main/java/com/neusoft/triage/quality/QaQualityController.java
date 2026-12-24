package com.neusoft.triage.quality;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

@RestController
class QaQualityController {
    private final QaQualityService quality;

    QaQualityController(QaQualityService quality) {
        this.quality = quality;
    }

    @GetMapping("/v1/admin/qa-quality/overview")
    QaQualityService.Overview overview(@RequestHeader("X-Schedule-Admin-ID") String admin,
            @RequestParam String from, @RequestParam String to) {
        return quality.overview(from, to);
    }
}
