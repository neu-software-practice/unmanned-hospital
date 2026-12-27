package com.neusoft.triage.queue;

import com.neusoft.triage.ApiException;
import java.io.IOException;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.CopyOnWriteArrayList;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.scheduling.annotation.Scheduled;
import org.springframework.transaction.event.TransactionalEventListener;
import org.springframework.stereotype.Service;
import org.springframework.web.servlet.mvc.method.annotation.SseEmitter;

@Service
class CallNotificationService {
    record CallEvent(CallQueueService.QueueView queue, String patientId) {}
    private final JdbcClient jdbc;
    private final ConcurrentHashMap<String, CopyOnWriteArrayList<SseEmitter>> listeners = new ConcurrentHashMap<>();

    CallNotificationService(JdbcClient jdbc) {
        this.jdbc = jdbc;
    }

    SseEmitter subscribe(String patientId, String appointmentId) {
        Boolean ownsAppointment = jdbc.sql("""
                SELECT EXISTS(SELECT 1 FROM ai_triage_appointments
                               WHERE appointment_id = :appointment AND patient_id = :patient)
                """).param("appointment", appointmentId).param("patient", patientId).query(Boolean.class).single();
        if (!Boolean.TRUE.equals(ownsAppointment)) throw new ApiException(40401, "预约不存在");

        SseEmitter emitter = new SseEmitter(0L);
        String key = patientId + ":" + appointmentId;
        listeners.computeIfAbsent(key, ignored -> new CopyOnWriteArrayList<>()).add(emitter);
        emitter.onCompletion(() -> remove(key, emitter));
        emitter.onTimeout(() -> { remove(key, emitter); emitter.complete(); });
        emitter.onError(ignored -> remove(key, emitter));
        try {
            emitter.send(SseEmitter.event().name("ready").data("connected"));
        } catch (IOException error) {
            remove(key, emitter);
            emitter.completeWithError(error);
        }
        return emitter;
    }

    void called(CallQueueService.QueueView queue, String patientId) {
        if (queue == null) return;
        String key = patientId + ":" + queue.appointmentId();
        var subscribers = listeners.get(key);
        if (subscribers == null) return;
        for (SseEmitter emitter : subscribers) {
            try {
                emitter.send(SseEmitter.event().name("called").data(queue.appointmentId()));
            } catch (IOException error) {
                remove(key, emitter);
                emitter.completeWithError(error);
            }
        }
    }

    @TransactionalEventListener
    void afterCommit(CallEvent event) {
        called(event.queue(), event.patientId());
    }

    @Scheduled(fixedDelay = 15000)
    void keepAlive() {
        listeners.forEach((key, subscribers) -> subscribers.forEach(emitter -> {
            try {
                emitter.send(SseEmitter.event().comment("keepalive"));
            } catch (IOException error) {
                remove(key, emitter);
                emitter.completeWithError(error);
            }
        }));
    }

    private void remove(String key, SseEmitter emitter) {
        var subscribers = listeners.get(key);
        if (subscribers == null) return;
        subscribers.remove(emitter);
        if (subscribers.isEmpty()) listeners.remove(key, subscribers);
    }
}
