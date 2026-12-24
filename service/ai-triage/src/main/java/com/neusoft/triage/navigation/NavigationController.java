package com.neusoft.triage.navigation;

import java.util.List;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/v1/ai-triage/navigation")
class NavigationController {
    record LocationPair(String fromLocationId, String toLocationId) {}
    record PathRequest(String fromLocationId, String toLocationId, NavigationService.Objective objective) {}

    private final NavigationService navigation;

    NavigationController(NavigationService navigation) {
        this.navigation = navigation;
    }

    @GetMapping({"/locations", "/clinic-locations"})
    List<NavigationService.Location> locations() {
        return navigation.locations();
    }

    @GetMapping("/cost-matrix")
    NavigationService.CostMatrix costMatrix() {
        return navigation.costMatrix();
    }

    @PostMapping("/travel-cost")
    NavigationService.TravelCost travelCost(@RequestBody LocationPair request) {
        return navigation.travelCost(request.fromLocationId(), request.toLocationId());
    }

    @PostMapping("/path")
    NavigationService.PathResult path(@RequestBody PathRequest request) {
        return navigation.path(request.fromLocationId(), request.toLocationId(), request.objective());
    }
}
