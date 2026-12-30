package com.neusoft.triage.assist;

import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import com.neusoft.triage.ApiException;
import com.neusoft.triage.ModelTimeouts;
import com.neusoft.triage.agent.TriageChatModel;
import java.io.IOException;
import java.io.OutputStream;
import java.util.HashSet;
import java.util.List;
import java.util.Set;
import java.util.regex.Pattern;
import org.springframework.http.MediaType;
import org.springframework.http.ResponseEntity;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.servlet.mvc.method.annotation.StreamingResponseBody;

import static com.neusoft.triage.assist.DoctorAssistService.checkedText;

@RestController
class NoteCompletionController {
    private static final List<String> FIELDS = List.of("chief_complaint", "present_illness", "past_history",
            "physical_examination", "diagnosis", "treatment");
    private static final Pattern PRESCRIBING = Pattern.compile(
            "药|处方|服用|口服|外用|滴注|输液|注射|剂量|毫克|毫升|胶囊|抗生素|抗菌|抗病毒|\\d|[a-zA-Z]|每日|每次|疗程|治疗方案|手术|开具|加量|减量|停用|改用");
    private static final Pattern NUMBER = Pattern.compile("[0-9]+(?:\\.[0-9]+)?");
    private final DoctorAssistService access;
    private final JdbcClient jdbc;
    private final ObjectMapper json;
    private final TriageChatModel model;

    NoteCompletionController(DoctorAssistService access, JdbcClient jdbc, ObjectMapper json, TriageChatModel model) {
        this.access = access;
        this.jdbc = jdbc;
        this.json = json;
        this.model = model;
    }

    @PostMapping(value = "/v1/ai-triage/doctor/encounters/{id}/completions", produces = "application/x-ndjson")
    ResponseEntity<StreamingResponseBody> complete(@RequestHeader("X-Doctor-ID") String doctor, @PathVariable String id,
                                   @RequestBody ObjectNode request) {
        var version = request.path("version");
        if (!version.isIntegralNumber() || !version.canConvertToLong() || version.longValue() < 0
                || !request.path("fields").isObject()) throw new ApiException(40001, "请提供病历及版本");
        long revision = version.longValue();
        var owner = access.activeEncounter(doctor, id, revision);
        var sources = json.createObjectNode();
        for (String field : FIELDS) {
            sources.put(field, owner.redact(DoctorAssistService.checkedRawText(request.path("fields").get(field), 2000)));
        }
        String requested = request.path("active_field").asText("");
        String active = FIELDS.contains(requested) ? requested : "";

        jdbc.sql("""
                SELECT s.triage_summary FROM ai_triage_appointment_summaries s
                JOIN ai_triage_encounters e ON e.appointment_id=s.appointment_id
                WHERE e.encounter_id=:id AND e.doctor_id=:doctor
                """).param("id", id).param("doctor", doctor).query(String.class).optional()
                .filter(summary -> summary.length() <= 4000)
                .ifPresent(summary -> sources.put("triage", owner.redact(summary)));
        var reports = jdbc.sql("""
                SELECT name, summary FROM ai_triage_exam_orders
                WHERE encounter_id=:id AND status='REVIEWED' AND summary IS NOT NULL
                ORDER BY reviewed_at_ms DESC, exam_id LIMIT 5
                """).param("id", id)
                .query((r, i) -> r.getString("name") + "：" + r.getString("summary")).list();
        for (int i = 0; i < reports.size(); i++) {
            String report = reports.get(i);
            if (report.length() <= 1000) sources.put("report_" + i, owner.redact(report));
        }
        String history = history(request, owner);
        if (!history.isEmpty() && !history.contains("[隐去]")) sources.put("profile", history);
        return ResponseEntity.ok().contentType(MediaType.APPLICATION_NDJSON).body(out -> {
            Runnable check = () -> access.activeEncounter(doctor, id, revision);
            try {
                check.run();
                // The booking service stores the original chief complaint. Offer short
                // verbatim entries immediately, without waiting for provider inference.
                String complaint = sources.path("triage").asText("").strip();
                boolean direct = !complaint.isBlank() && complaint.length() <= 80
                        && !complaint.contains("[隐去]") && sources.path("chief_complaint").asText().isEmpty();
                if (direct) send(out, candidate("chief_complaint", complaint, "triage", complaint));
                if (sources.has("profile") && sources.path("past_history").asText().isEmpty()) {
                    send(out, candidate("past_history", history, "profile", history));
                }
                if (!sources.path("triage").asText().isBlank() || !reports.isEmpty()
                        || FIELDS.stream().anyMatch(f -> !sources.path(f).asText().isBlank())) {
                    stream(out, NotePrompt.plan(sources, active, direct), sources, check, owner);
                }
                check.run();
                send(out, json.createObjectNode().put("done", true));
            } catch (RuntimeException failure) {
                // Never expose exception text, which can contain provider inputs.
                send(out, json.createObjectNode().put("error",
                        failure instanceof ApiException a && a.code() == 40901 ? "stale"
                        : ModelTimeouts.timedOut(failure) ? "timeout" : "unavailable"));
            }
        });
    }

    private String history(ObjectNode request, DoctorAssistService.Context owner) {
        var parts = new java.util.ArrayList<String>();
        for (String key : List.of("chronic_diseases", "allergies")) {
            var rows = request.path(key);
            if (rows.isMissingNode()) continue;
            if (!rows.isArray() || rows.size() > 20) throw new ApiException(40001, "档案格式错误");
            var values = new java.util.ArrayList<String>();
            for (var row : rows) {
                String text = owner.redact(checkedText(row, 100));
                if (!text.isEmpty()) values.add(text);
            }
            if (!values.isEmpty()) parts.add((key.equals("allergies") ? "过敏史：" : "慢性病：") + String.join("、", values));
        }
        String result = String.join("；", parts);
        return result.length() > 2000 ? "" : result;
    }

    private record Completion(OutputStream out, NotePrompt plan, ObjectNode sources, Runnable check,
                              DoctorAssistService.Context owner, Set<String> seen) {}

    private void stream(OutputStream out, NotePrompt plan, ObjectNode sources, Runnable check,
                        DoctorAssistService.Context owner) throws IOException {
        var response = new Completion(out, plan, sources, check, owner, new HashSet<>());
        StringBuilder buffer = new StringBuilder();
        try (var chunks = model.streamNote(plan.messages(sources), plan.maxTokens())) {
            var iterator = chunks.iterator();
            int length = 0;
            while (iterator.hasNext()) {
                String chunk = iterator.next();
                length += chunk.length();
                if (length > 12000) throw new ApiException(50301, "返回内容过长");
                buffer.append(chunk);
                int end;
                while ((end = buffer.indexOf("\n")) >= 0) {
                    // Some providers wrap the response in an array, sometimes pretty-printed.
                    if (buffer.substring(0, end).stripLeading().startsWith("[")) break;
                    emitLine(response, buffer.substring(0, end));
                    buffer.delete(0, end + 1);
                }
            }
            if (length == 0) throw new ApiException(50301, "病历补全未返回内容");
            emitLine(response, buffer.toString());
        }
    }

    private void emitLine(Completion response, String line) throws IOException {
        if (line.isBlank() || line.strip().equals("[]") || line.strip().startsWith("```")) return;
        JsonNode row;
        try {
            row = json.readTree(line);
        } catch (JsonProcessingException invalid) {
            throw new ApiException(50301, "补全格式错误");
        }
        if (row.isArray()) {
            for (var item : row) emitCandidate(response, item);
        } else {
            emitCandidate(response, row);
        }
    }

    private void emitCandidate(Completion response, JsonNode row) throws IOException {
        var sources = response.sources();
        var plan = response.plan();
        String field = row.path("field").asText("");
        String source = row.path("source").asText("");
        String quote = row.path("quote").asText("").strip();
        String before = sources.path(field).asText("");
        String text = plan.assemble(row, field, before);
        if (!FIELDS.contains(field) || response.seen().contains(field) || text.isEmpty() || text.length() > 2000
                || !validClinicalEdit(field, source, text, before, sources)
                || !text.equals(response.owner().redact(text)) || text.equals(before) || quote.length() < 2 || quote.length() > 1000
                || !sources.path(source).asText("").contains(quote) || text.contains("[隐去]")
                || source.startsWith("report_") && (!field.equals("present_illness") || !text.contains(quote))
                || source.equals("profile") && !field.equals("past_history")) return;
        if (field.equals("past_history")) {
            if (sources.has("profile")) {
                if (!source.equals("profile") || !field.equals(plan.append())) return;
                String addition = text.substring(before.length()).replaceFirst("^[，；、\\s]+", "");
                if (!List.of(sources.path("profile").asText().split("；")).contains(addition)
                        || !quote.contains(addition)) return;
            } else if (!source.equals("past_history") && !source.equals("triage")) return;
        }
        var numbers = NUMBER.matcher(text);
        var allowed = NUMBER.matcher(before + " " + quote).results().map(m -> m.group()).toList();
        while (numbers.find()) if (!allowed.contains(numbers.group())) return;
        response.check().run();
        response.seen().add(field);
        var suggestion = candidate(field, text, source, quote);
        if (field.equals("treatment")) suggestion.put("kind", "education");
        send(response.out(), suggestion);
    }

    private static boolean validClinicalEdit(String field, String source, String text, String before, ObjectNode sources) {
        if (field.equals("treatment")) {
            String diagnosis = sources.path("diagnosis").asText("").strip();
            if (!source.equals("diagnosis") || diagnosis.length() < 2 || diagnosis.contains("[隐去]")
                    || !text.startsWith(before)) return false;
            String addition = text.substring(before.length()).strip();
            return addition.length() >= 5 && addition.length() <= 240 && !PRESCRIBING.matcher(addition).find();
        }
        if (field.equals("physical_examination") || field.equals("diagnosis")) {
            // No new findings, qualifiers, units or changes to decimal points.
            String separators = "[，、；。\\n ]";
            return field.equals(source) && !before.isBlank()
                    && text.replaceAll(separators, "").equals(before.replaceAll(separators, ""));
        }
        return !source.equals("diagnosis") && !source.equals("treatment") && !source.equals("physical_examination");
    }

    private ObjectNode candidate(String field, String text, String source, String quote) {
        return json.createObjectNode().put("field", field).put("text", text).put("source", source).put("quote", quote);
    }

    private void send(OutputStream out, ObjectNode event) throws IOException {
        out.write(json.writeValueAsBytes(event));
        out.write('\n');
        out.flush();
    }
}
