package com.neu.hospital.navigation;

import com.neu.hospital.scheduling.api.ApiEnvelope;
import org.springframework.web.bind.annotation.*;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.HttpStatus;
import org.springframework.web.server.ResponseStatusException;
import java.util.UUID;

@RestController
@RequestMapping("/v1/ai-triage/navigation")
public class NavigationController {
    private final NavigationService navigation;
    private final NavigationDirectory directory;
    private final String token;
    public NavigationController(NavigationService navigation, NavigationDirectory directory, @Value("${app.internal-token}") String token) {
        this.navigation = navigation; this.directory = directory; this.token = token;
    }

    @GetMapping("/locations")
    public ApiEnvelope<NavigationDirectory.Directory> locations(@RequestHeader("X-Patient-Id") String patient,
            @RequestHeader("X-Internal-Token") String supplied,
            @RequestHeader(value="X-Request-ID", required=false) String requestId) {
        if (!token.equals(supplied)) throw new ResponseStatusException(HttpStatus.UNAUTHORIZED);
        return ApiEnvelope.ok(directory.locations(), requestId == null ? UUID.randomUUID().toString() : requestId);
    }

    @GetMapping("/path")
    public ApiEnvelope<NavigationService.Route> path(@RequestHeader("X-Patient-Id") String patient,
            @RequestHeader("X-Internal-Token") String supplied,
            @RequestParam String from, @RequestParam String to,
            @RequestParam(required=false) String navigation_cost_version,
            @RequestParam(defaultValue="auto") String travel_mode,
            @RequestHeader(value="X-Request-ID", required=false) String requestId) {
        if (!token.equals(supplied)) throw new ResponseStatusException(HttpStatus.UNAUTHORIZED);
        return ApiEnvelope.ok(navigation.path(from, to, navigation_cost_version, travel_mode), requestId == null ? UUID.randomUUID().toString() : requestId);
    }
}
