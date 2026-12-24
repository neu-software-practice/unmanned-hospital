package com.neusoft.triage.booking;

import com.fasterxml.jackson.databind.node.ObjectNode;
import com.neusoft.triage.ApiException;
import com.neusoft.triage.booking.EncounterService.Encounter;
import com.neusoft.triage.booking.EncounterService.Edit;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.PutMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/v1/ai-triage/doctor")
class EncounterController {
    private static final String DOCTOR = "X-Doctor-ID";
    private final BookingService booking;
    private final EncounterService encounters;

    EncounterController(BookingService booking, EncounterService encounters) {
        this.booking = booking;
        this.encounters = encounters;
    }

    @GetMapping("/appointments")
    BookingService.DoctorQueue queue(@RequestHeader(DOCTOR) String doctor,
                                     @RequestParam(defaultValue = "today") String scope,
                                     @RequestParam(defaultValue = "50") int limit,
                                     @RequestParam(defaultValue = "0") int offset) {
        return booking.doctorQueue(doctor, scope, limit, offset);
    }

    @PostMapping("/appointments/{id}/start")
    Encounter start(@RequestHeader(DOCTOR) String doctor, @PathVariable String id) {
        var appointment = booking.updateVisit(doctor, id, "IN_PROGRESS");
        return encounters.detail(doctor, appointment.encounterId());
    }

    @GetMapping("/encounters/{id}")
    Encounter detail(@RequestHeader(DOCTOR) String doctor, @PathVariable String id) {
        return encounters.detail(doctor, id);
    }

    @PutMapping("/encounters/{id}/draft")
    Encounter draft(@RequestHeader(DOCTOR) String doctor, @PathVariable String id, @RequestBody ObjectNode body) {
        return encounters.draft(doctor, id, Edit.parse(body, true));
    }

    @PostMapping("/encounters/{id}/sign")
    Encounter sign(@RequestHeader(DOCTOR) String doctor, @PathVariable String id, @RequestBody ObjectNode body) {
        return encounters.sign(doctor, id, Edit.parse(body, false));
    }

    @PostMapping("/encounters/{id}/withdraw")
    Encounter withdraw(@RequestHeader(DOCTOR) String doctor, @PathVariable String id, @RequestBody ObjectNode body) {
        return encounters.withdraw(doctor, id, EncounterService.Withdraw.parse(body));
    }

    @PostMapping("/encounters/{id}/reissue")
    Encounter reissue(@RequestHeader(DOCTOR) String doctor, @PathVariable String id, @RequestBody ObjectNode body) {
        var rx = Prescription.parse(body.get("prescription"));
        if (rx == null || body.size() != 2) {
            throw new ApiException(40001, "重新开方需要已核价的处方和病历版本");
        }
        return encounters.reissue(doctor, id, EncounterService.versionOf(body), rx);
    }
}
