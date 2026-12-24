package com.neusoft.triage.booking;

import java.time.LocalDate;
import java.util.List;
import org.springframework.format.annotation.DateTimeFormat;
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
@RequestMapping("/v1/ai-triage")
class BookingController {
    private final BookingService booking;

    BookingController(BookingService booking) {
        this.booking = booking;
    }

    record SlotList(List<BookingService.Slot> slots) {}

    record AppointmentList(List<BookingService.Appointment> appointments) {}

    record CreateAppointment(String slotId) {}

    record VisitUpdate(String status) {}

    @GetMapping("/slots")
    SlotList availableSlots(@RequestParam(name = "doctor_id", required = false) String doctorId,
                            @RequestParam(required = false) String department,
                            @RequestParam(required = false) @DateTimeFormat(iso = DateTimeFormat.ISO.DATE) LocalDate date) {
        return new SlotList(booking.availableSlots(doctorId, department, date));
    }

    @PostMapping("/appointments")
    BookingService.Appointment create(@RequestHeader("X-Patient-ID") String patientId,
                                      @RequestHeader("X-Request-ID") String requestId,
                                      @RequestBody CreateAppointment request) {
        return booking.book(patientId, request.slotId(), requestId);
    }

    @GetMapping("/appointments")
    AppointmentList list(@RequestHeader("X-Patient-ID") String patientId,
                         @RequestParam(required = false) String status,
                         @RequestParam(defaultValue = "20") int limit,
                         @RequestParam(defaultValue = "0") int offset) {
        return new AppointmentList(booking.list(patientId, status, limit, offset));
    }

    @GetMapping("/appointments/{id}")
    BookingService.Appointment detail(@RequestHeader("X-Patient-ID") String patientId, @PathVariable String id) {
        return booking.detail(patientId, id);
    }

    @PostMapping("/appointments/{id}/cancel")
    BookingService.Appointment cancel(@RequestHeader("X-Patient-ID") String patientId, @PathVariable String id) {
        return booking.cancel(patientId, id);
    }

    @PostMapping("/appointments/{id}/check-in")
    BookingService.Appointment checkIn(@RequestHeader("X-Patient-ID") String patientId, @PathVariable String id) {
        return booking.checkIn(patientId, id);
    }

    @GetMapping("/doctor/appointments")
    BookingService.DoctorQueue doctorAppointments(
            @RequestHeader("X-Doctor-ID") String doctorId,
            @RequestParam(required = false) String scope,
            @RequestParam(required = false) @DateTimeFormat(iso = DateTimeFormat.ISO.DATE) LocalDate date,
            @RequestParam(name = "time_slot", required = false) String timeSlot,
            @RequestParam(name = "waiting_only", defaultValue = "false") boolean waitingOnly,
            @RequestParam(required = false) Integer limit,
            @RequestParam(defaultValue = "0") int offset) {
        int pageSize = limit == null ? (scope == null ? 20 : 50) : limit;
        return booking.doctorQueue(doctorId, scope, date, timeSlot, waitingOnly, pageSize, offset);
    }

    @PutMapping("/doctor/appointments/{id}/visit-status")
    BookingService.Appointment updateVisit(@RequestHeader("X-Doctor-ID") String doctorId, @PathVariable String id,
                                          @RequestBody VisitUpdate request) {
        return booking.updateVisit(doctorId, id, request.status());
    }
}
