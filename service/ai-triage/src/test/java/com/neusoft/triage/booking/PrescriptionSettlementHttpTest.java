package com.neusoft.triage.booking;

import static org.assertj.core.api.Assertions.assertThat;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.put;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ObjectNode;
import java.io.IOException;
import java.time.LocalDate;
import java.time.ZoneId;
import java.util.List;
import java.util.UUID;
import java.util.concurrent.CyclicBarrier;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;
import javax.sql.DataSource;
import org.junit.jupiter.api.BeforeAll;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.AutoConfigureMockMvc;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.context.annotation.Import;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.request.MockHttpServletRequestBuilder;

@SpringBootTest(properties = {
        "spring.datasource.url=jdbc:h2:mem:prescription;MODE=MySQL;LOCK_TIMEOUT=5000",
        "spring.datasource.username=sa", "spring.datasource.password=",
        "spring.sql.init.mode=never", "triage.internal-token=unit-fixture"
})
@AutoConfigureMockMvc
@Import(BookingTestClockConfiguration.class)
class PrescriptionSettlementHttpTest {
    private static final String ROOT = "/v1/ai-triage";
    private static final String RECORDS = ROOT + "/outpatient-records";
    private static final String CLAIM = "/internal/outpatient/claim";
    private static final String ACK = "/internal/outpatient/ack";
    private static final String TOKEN = "unit-fixture";
    private static final String PATIENT = "P10001";

    @Autowired private MockMvc http;
    @Autowired private ObjectMapper json;
    @Autowired private JdbcClient jdbc;
    @Autowired private BookingService booking;
    private final String doctor = "DOC_" + UUID.randomUUID();
    private final String rxId = "RX_" + UUID.randomUUID();
    private String encounter;
    private String path;
    private ObjectNode note;

    @BeforeAll
    static void schema(@Autowired DataSource db) throws IOException {
        OutpatientEncounterHttpTest.schema(db);
    }

    @BeforeEach
    void start() throws Exception {
        String slot = "SLOT_" + UUID.randomUUID();
        jdbc.sql("""
                INSERT INTO ai_triage_slots
                    (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
                VALUES (?, ?, '医生甲', '全科', ?, 'AM', 2, TRUE)
                """).params(slot, doctor, LocalDate.now(ZoneId.of("Asia/Shanghai"))).update();
        String appointment = booking.book(PATIENT, slot, UUID.randomUUID().toString()).appointmentId();
        ok(post(ROOT + "/appointments/" + appointment + "/check-in").header("X-Patient-ID", PATIENT));
        encounter = ok(post(ROOT + "/doctor/appointments/" + appointment + "/start")
                .header("X-Doctor-ID", doctor)).required("encounter_id").asText();
        path = ROOT + "/doctor/encounters/" + encounter;
        note = (ObjectNode) json.readTree("""
                {"version":0,"chief_complaint":"演示主诉","diagnosis":"测试诊断","treatment":"演示医嘱",
                 "prescription":{"prescription_id":"%s","total_amount_cents":246,
                  "items":[{"drug_id":9,"boxes":2,"drug_name":"测试药品","spec":"模拟规格",
                            "unit_price_cents":123,"dosage":"用量","frequency":"频次","duration":"疗程"}]}}
                """.formatted(rxId));
    }

    @Test
    void signedPrescriptionIsImmutableAndMatchesPatientRecordThroughSettlement() throws Exception {
        var signed = ok(sign());
        var rx = signed.required("prescription");
        assertThat(rx.required("status").asText()).isEqualTo("PENDING");
        assertThat(patientRx()).isEqualTo(rx);
        assertThat(rx.required("items")).isEqualTo(note.at("/prescription/items"));
        ((ObjectNode) note.required("prescription")).put("prescription_id", "RX_new_attempt");
        assertThat(ok(sign())).isEqualTo(signed);
        ((ObjectNode) note.at("/prescription/items/0")).put("duration", "篡改疗程");
        reject(sign(), 40901);
        ((ObjectNode) note.at("/prescription/items/0")).put("duration", "疗程");

        var task = claim();
        assertThat(task.required("patient_id").asText()).isEqualTo(PATIENT);
        assertThat(task.required("encounter_id").asText()).isEqualTo(encounter);
        assertThat(task.required("prescription_id").asText()).isEqualTo(rxId);
        assertThat(task.required("total_amount_cents").asLong()).isEqualTo(246);
        assertThat(task.required("items")).isEqualTo(rx.required("items"));
        assertThat(claim().isNull()).isTrue();

        var receipt = receipt(task, "ORDERED").put("order_no", "ORD_demo");
        ok(ack(receipt));
        ok(ack(receipt));
        reject(ack(receipt.put("order_no", "ORD_other")), 40901);
        var ordered = patientRx();
        assertThat(ordered.required("status").asText()).isEqualTo("ORDERED");
        assertThat(ordered.required("order_no").asText()).isEqualTo("ORD_demo");
        assertThat(ordered.required("items")).isEqualTo(rx.required("items"));
        assertThat(ok(sign()).required("prescription")).isEqualTo(ordered);
        assertThat(claim().isNull()).isTrue();
        var records = ok(get(RECORDS).header("X-Patient-ID", PATIENT)).required("items");
        assertThat(records).filteredOn(item -> encounter.equals(item.path("id").asText()))
                .extracting(item -> item.required("prescription")).containsExactly(ordered);
        reject(get(RECORDS + "/" + encounter).header("X-Patient-ID", "P_OTHER"), 40401);
    }

    @Test
    void concurrentWorkersCannotBothClaimTheSamePrescription() throws Exception {
        ok(sign());
        var barrier = new CyclicBarrier(2);
        var workers = Executors.newFixedThreadPool(2);
        try {
            var first = workers.submit(() -> { barrier.await(5, TimeUnit.SECONDS); return claim(); });
            var second = workers.submit(() -> { barrier.await(5, TimeUnit.SECONDS); return claim(); });
            var claims = List.of(first.get(10, TimeUnit.SECONDS), second.get(10, TimeUnit.SECONDS));
            var tasks = claims.stream().filter(task -> !task.isNull()).toList();
            assertThat(tasks).hasSize(1);
            var task = tasks.get(0);
            assertThat(task.required("prescription_id").asText()).isEqualTo(rxId);
            ok(ack(receipt(task, "ORDERED").put("order_no", "ORD_race")));
        } finally {
            workers.shutdownNow();
        }
    }

    @Test
    void retriesBackOffAndExpiredWorkersCannotReplaceNewerResults() throws Exception {
        ok(sign());
        var first = claim();
        var late = receipt(first, "ORDERED").put("order_no", "ORD_old");
        ok(ack(receipt(first, "RETRY")));
        reject(ack(late), 40901);
        assertThat(claim().isNull()).isTrue();
        assertThat(patientRx().required("status").asText()).isEqualTo("PENDING");
        expire();
        var second = claim();
        assertThat(second.required("lease_id")).isNotEqualTo(first.required("lease_id"));
        expire();
        var expired = receipt(second, "ORDERED").put("order_no", "ORD_expired");
        reject(ack(expired), 40901);
        var third = claim();
        reject(ack(expired), 40901);
        reject(ack(receipt(third, "FAILED")), 40001);
        var failure = receipt(third, "FAILED").put("error_message", "库存不足");
        ok(ack(failure));
        ok(ack(failure));
        reject(ack(expired), 40901);
        var failed = patientRx();
        assertThat(failed.required("status").asText()).isEqualTo("FAILED");
        assertThat(failed.required("error_message").asText()).isEqualTo("库存不足");
        assertThat(failed.path("order_no").asText("")).isEmpty();
        assertThat(ok(get(path).header("X-Doctor-ID", doctor)).required("prescription")).isEqualTo(failed);
        assertThat(claim().isNull()).isTrue();
    }

    @Test
    void serviceTokenProtectsClaimsAndAcknowledgementsEvenWithAUserIdentity() throws Exception {
        ok(sign());
        http.perform(post(CLAIM).header("X-Doctor-ID", doctor).header("X-Request-ID", "test"))
                .andExpect(status().isUnauthorized());
        http.perform(post(CLAIM).header("X-Triage-Token", TOKEN)).andExpect(status().isBadRequest());
        var receipt = receipt(claim(), "ORDERED").put("order_no", "ORD_demo");
        http.perform(ack(receipt).header("X-Patient-ID", PATIENT).header("X-Triage-Token", "bad")
                .header("X-Request-ID", "test")).andExpect(status().isUnauthorized());
        assertThat(patientRx().required("status").asText()).isEqualTo("PENDING");
        ok(ack(receipt));
    }

    @Test
    void malformedOrUnpricedItemsCannotSignOrQueueAnOrder() throws Exception {
        reject(put(path + "/draft").header("X-Doctor-ID", doctor)
                .contentType("application/json").content(json.writeValueAsBytes(note)), 40001);
        var rx = (ObjectNode) note.remove("prescription");
        note.set("rx_items", rx.required("items"));
        reject(sign(), 40001);
        note.remove("rx_items");
        note.set("prescription", rx);
        rx.put("total_amount_cents", 245);
        reject(sign(), 40001);
        rx.put("total_amount_cents", 492);
        var items = rx.withArray("items");
        items.add((JsonNode) items.get(0).deepCopy());
        reject(sign(), 40001);
        items.remove(1);
        ((ObjectNode) items.get(0)).put("unit_price_cents", Long.MAX_VALUE);
        reject(sign(), 40001);
        assertThat(ok(get(path).header("X-Doctor-ID", doctor)).required("version").asInt()).isZero();
        assertThat(claim().isNull()).isTrue();
    }

    @Test
    void publicationFailureRollsBackBothSigningAndAcknowledgement() throws Exception {
        note.put("treatment", "签署回滚测试");
        jdbc.sql("ALTER TABLE ai_triage_care_documents ADD CONSTRAINT no_rx CHECK (body NOT LIKE '%签署回滚测试%')").update();
        try {
            reject(sign(), 50001);
            assertThat(claim().isNull()).isTrue();
            assertThat(ok(get(path).header("X-Doctor-ID", doctor)).required("status").asText()).isEqualTo("IN_PROGRESS");
        } finally {
            jdbc.sql("ALTER TABLE ai_triage_care_documents DROP CONSTRAINT no_rx").update();
        }
        ok(sign());
        var delivery = receipt(claim(), "ORDERED").put("order_no", "ORD_rollback");
        jdbc.sql("ALTER TABLE ai_triage_care_documents ADD CONSTRAINT no_order CHECK (body NOT LIKE '%ORD_rollback%')").update();
        try {
            reject(ack(delivery), 50001);
            assertThat(patientRx().required("status").asText()).isEqualTo("PENDING");
            assertThat(ok(get(path).header("X-Doctor-ID", doctor)).at("/prescription/status").asText()).isEqualTo("PENDING");
        } finally {
            jdbc.sql("ALTER TABLE ai_triage_care_documents DROP CONSTRAINT no_order").update();
        }
        ok(ack(delivery));
        assertThat(patientRx().required("order_no").asText()).isEqualTo("ORD_rollback");
    }

    @Test
    void draftKeepsUnfinishedDirectionsPrivateUntilSignatureAndComparesItemsOnRetry() throws Exception {
        var draft = note.deepCopy();
        draft.set("rx_items", draft.remove("prescription").required("items"));
        ((ObjectNode) draft.at("/rx_items/0")).put("duration", "");
        var saved = ok(writeDraft(draft));
        assertThat(saved.path("rx_items")).isEqualTo(draft.path("rx_items"));
        assertThat(ok(writeDraft(draft))).isEqualTo(saved);
        assertThat(ok(get(path).header("X-Doctor-ID", doctor))).isEqualTo(saved);
        assertThat(claim().isNull()).isTrue();
        reject(get(RECORDS + "/" + encounter).header("X-Patient-ID", PATIENT), 40401);
        ((ObjectNode) draft.at("/rx_items/0")).put("boxes", 1);
        reject(writeDraft(draft), 40901);
        draft.put("version", 1).putArray("rx_items");
        assertThat(ok(writeDraft(draft)).required("rx_items").isEmpty()).isTrue();
        draft.put("version", 2).set("rx_items", note.at("/prescription/items"));
        ok(writeDraft(draft));
        note.put("version", 3);
        assertThat(ok(sign()).required("rx_items").isEmpty()).isTrue();
        assertThat(patientRx().required("items")).isEqualTo(draft.required("rx_items"));
        ok(ack(receipt(claim(), "ORDERED").put("order_no", "ORD_signed")));
    }

    @Test
    void withdrawalRequiresCorrectOwnerVersionAndFinalBillingReceipt() throws Exception {
        var withdrawal = json.createObjectNode().put("version", 1).put("prescription_id", rxId)
                .put("reason", "处方更正").put("order_no", "ORD_withdraw").put("order_status", "REFUNDED");
        var signed = ok(sign());
        reject(change("/withdraw", withdrawal), 40901);
        var task = claim();
        ok(ack(receipt(task, "ORDERED").put("order_no", "ORD_withdraw")));
        reject(post(path + "/withdraw").header("X-Doctor-ID", "DOC_OTHER")
                .contentType("application/json").content(json.writeValueAsBytes(withdrawal)), 40401);
        reject(change("/withdraw", withdrawal.deepCopy().put("reason", " ")), 40001);
        reject(change("/withdraw", withdrawal.deepCopy().put("reason", "字".repeat(201))), 40001);
        reject(change("/withdraw", withdrawal.deepCopy().put("version", 0)), 40901);
        reject(change("/withdraw", withdrawal.deepCopy().put("prescription_id", "RX_wrong")), 40901);
        reject(change("/withdraw", withdrawal.deepCopy().put("order_no", "ORD_wrong")), 40901);
        for (String state : List.of("UNPAID", "PAID", "PICKED_UP", "FAILED", "REFUNDING")) {
            reject(change("/withdraw", withdrawal.deepCopy().put("order_status", state)), 40901);
        }
        var before = patientRx();
        var withdrawn = ok(change("/withdraw", withdrawal));
        assertThat(withdrawn.required("version").asInt()).isEqualTo(2);
        assertThat(withdrawn.at("/prescription_history/0/prescription")).isEqualTo(before);
        assertThat(withdrawn.at("/prescription_history/0/reason").asText()).isEqualTo("处方更正");
        assertThat(withdrawn.required("signed_at_ms")).isEqualTo(signed.required("signed_at_ms"));
        assertThat(patientRx().isNull()).isTrue();
        withdrawal.put("order_no", "").put("order_status", "");
        assertThat(ok(change("/withdraw", withdrawal))).isEqualTo(withdrawn);
        reject(change("/withdraw", withdrawal.deepCopy().put("reason", "其他撤销理由")), 40901);
        reject(sign(), 40901);
        reject(ack(receipt(task, "ORDERED").put("order_no", "ORD_withdraw")), 40401);
    }

    @Test
    void failedOrderCanBeReplacedOnceAndBothAudiencesRetainWithdrawalHistory() throws Exception {
        var original = ok(sign());
        var replacement = json.createObjectNode().put("version", 1);
        var rx = ((ObjectNode) note.get("prescription")).deepCopy();
        replacement.set("prescription", rx);
        reject(change("/reissue", replacement), 40901);
        ok(ack(receipt(claim(), "FAILED").put("error_message", "库存不足")));
        var withdrawal = json.createObjectNode().put("version", 1).put("prescription_id", rxId)
                .put("reason", "缺货").put("order_status", "FAILED").put("order_no", "");
        ok(change("/withdraw", withdrawal));
        reject(change("/reissue", replacement), 40901);
        replacement.put("version", 2);
        reject(change("/reissue", replacement), 40901); // An archived ID must never be reused.
        String newId = "RX_" + UUID.randomUUID();
        rx.put("prescription_id", newId);
        ((ObjectNode) rx.at("/items/0")).put("drug_id", 8).put("drug_name", "其他演示药品");
        var reissued = ok(change("/reissue", replacement));
        assertThat(reissued.required("version").asInt()).isEqualTo(3);
        assertThat(reissued.required("signed_at_ms")).isEqualTo(original.required("signed_at_ms"));
        assertThat(reissued.required("prescription")).isEqualTo(patientRx());
        rx.put("prescription_id", "RX_differentAttempt");
        assertThat(ok(change("/reissue", replacement))).isEqualTo(reissued);
        ((ObjectNode) rx.at("/items/0")).put("frequency", "不同频次");
        reject(change("/reissue", replacement), 40901);
        reject(change("/withdraw", withdrawal), 40901);
        var delivery = claim();
        assertThat(delivery.required("prescription_id").asText()).isEqualTo(newId);
        assertThat(claim().isNull()).isTrue();
        ok(ack(receipt(delivery, "ORDERED").put("order_no", "ORD_next")));
        withdrawal.put("version", 3).put("prescription_id", newId).put("order_status", "CANCELLED")
                .put("order_no", "ORD_next").put("reason", "取消未支付订单");
        var history = ok(change("/withdraw", withdrawal)).required("prescription_history");
        assertThat(history).hasSize(2);
        assertThat(history.at("/0/prescription/prescription_id").asText()).isEqualTo(newId);
        assertThat(history.at("/1/prescription/error_message").asText()).isEqualTo("库存不足");
        var patient = ok(get(RECORDS + "/" + encounter).header("X-Patient-ID", PATIENT));
        assertThat(patient.required("prescription_history")).isEqualTo(history);
        assertThat(patient.required("treatment")).isEqualTo(original.required("treatment"));
        assertThat(patient.has("rx_items")).isFalse();
    }

    private MockHttpServletRequestBuilder writeDraft(ObjectNode body) throws IOException {
        return put(path + "/draft").header("X-Doctor-ID", doctor)
                .contentType("application/json").content(json.writeValueAsBytes(body));
    }

    private MockHttpServletRequestBuilder change(String action, ObjectNode body) throws IOException {
        return post(path + action).header("X-Doctor-ID", doctor)
                .contentType("application/json").content(json.writeValueAsBytes(body));
    }

    private void expire() {
        jdbc.sql("UPDATE ai_triage_prescription_outbox SET available_at_ms = 0 WHERE encounter_id = ?")
                .param(encounter).update();
    }

    private MockHttpServletRequestBuilder sign() throws IOException {
        return post(path + "/sign").header("X-Doctor-ID", doctor)
                .contentType("application/json").content(json.writeValueAsBytes(note));
    }

    private JsonNode patientRx() throws Exception {
        return ok(get(RECORDS + "/" + encounter).header("X-Patient-ID", PATIENT)).required("prescription");
    }

    private JsonNode claim() throws Exception {
        return ok(post(CLAIM)).required("task");
    }

    private ObjectNode receipt(JsonNode task, String status) {
        return json.createObjectNode().put("prescription_id", task.required("prescription_id").asText())
                .put("lease_id", task.required("lease_id").asText()).put("status", status);
    }

    private MockHttpServletRequestBuilder ack(ObjectNode receipt) throws IOException {
        return post(ACK).contentType("application/json").content(json.writeValueAsBytes(receipt));
    }

    private MockHttpServletRequestBuilder authenticated(MockHttpServletRequestBuilder request) {
        return request.header("X-Triage-Token", TOKEN).header("X-Request-ID", UUID.randomUUID().toString());
    }

    private JsonNode ok(MockHttpServletRequestBuilder request) throws Exception {
        var response = http.perform(authenticated(request)).andExpect(status().isOk())
                .andExpect(jsonPath("$.code").value(0)).andReturn().getResponse();
        return json.readTree(response.getContentAsByteArray()).required("data");
    }

    private void reject(MockHttpServletRequestBuilder request, int code) throws Exception {
        http.perform(authenticated(request)).andExpect(status().is(code / 100))
                .andExpect(jsonPath("$.code").value(code));
    }
}
