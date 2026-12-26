package com.neusoft.triage.booking;

import static org.assertj.core.api.Assertions.assertThat;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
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
        "spring.datasource.url=jdbc:h2:mem:labs;MODE=MySQL;LOCK_TIMEOUT=5000",
        "spring.datasource.username=sa", "spring.datasource.password=",
        "spring.sql.init.mode=never", "triage.internal-token=unit-fixture"
})
@AutoConfigureMockMvc
@Import(BookingTestClockConfiguration.class)
class ExamWorkflowHttpTest {
    private static final String ROOT = "/v1/ai-triage";
    private static final String DOCTOR = ROOT + "/doctor/exam-orders";
    private static final String PATIENT = ROOT + "/exam-orders";
    private static final String LAB = ROOT + "/lab/exam-orders";
    private static final String CBC = "{\"code\":\"CBC\",\"note\":\"演示\",\"price_cents\":1}";
    private static final String REPORT = "{\"summary\":\"示例结论\",\"report_text\":\"仅供联调\"}";
    private static final String SIGN = "{\"version\":0,\"chief_complaint\":\"演示\",\"diagnosis\":\"测试\",\"treatment\":\"仅供联调\"}";

    @Autowired private MockMvc http;
    @Autowired private ObjectMapper json;
    @Autowired private JdbcClient jdbc;
    @Autowired private BookingService bookings;
    private final String id = UUID.randomUUID().toString();
    private final String patient = "P" + id;
    private final String doctor = "DOC_" + id;
    private final String operator = "LAB_" + id;
    private String visit;
    private String path;

    @BeforeAll
    static void schema(@Autowired DataSource db) throws IOException {
        OutpatientEncounterHttpTest.schema(db);
    }

    @BeforeEach
    void start() throws Exception {
        String slot = "SLOT_" + id;
        jdbc.sql("""
                INSERT INTO ai_triage_slots
                    (slot_id, doctor_id, doctor_name, department, visit_date, time_slot, capacity, published)
                VALUES (?, ?, '医生甲', '全科', ?, 'AM', 2, TRUE)
                """).params(slot, doctor, LocalDate.now(ZoneId.of("Asia/Shanghai"))).update();
        String appointment = bookings.book(patient, slot, id).appointmentId();
        ok(patient, post(ROOT + "/appointments/" + appointment + "/check-in"));
        visit = ok(doctor, post(ROOT + "/doctor/appointments/" + appointment + "/start")).required("encounter_id").asText();
        path = ROOT + "/doctor/encounters/" + visit;
    }

    @Test
    void chargeAcceptPublishReviewAndResumeOnlyThisPatientAndDoctor() throws Exception {
        var catalog = ok(doctor, get(ROOT + "/doctor/exam-catalog")).at("/items/0");
        var order = ok(doctor, write(path + "/exams", CBC));
        assertThat(order.get("price_cents")).isEqualTo(catalog.get("price_cents"));
        assertThat(order.path("status").asText()).isEqualTo("UNPAID");
        String exam = "/" + order.required("exam_id").asText();
        assertThat(ok(patient, get(PATIENT).param("encounter_id", visit)).at("/items/0")).isEqualTo(order);
        assertThat(ok(doctor, get(path + "/exams")).at("/items/0")).isEqualTo(order);
        denied("P_OTHER", get(PATIENT + exam), 40401);
        denied("P_OTHER", post(PATIENT + exam + "/pay"), 40401);
        denied("DOC_OTHER", get(path + "/exams"), 40401);
        denied("DOC_OTHER", write(path + "/exams", CBC), 40401);
        denied(patient, post(LAB + exam + "/accept"), 40101);
        denied(operator, post(LAB + exam + "/accept"), 40901);
        denied(doctor, write(path + "/sign", SIGN), 40901);

        denied(patient, post(PATIENT + exam + "/pay"), 40901);
        String examId = order.required("exam_id").asText();
        var task = serviceOk(write("/internal/outpatient/exams/claim",
                "{\"exam_id\":\"" + examId + "\",\"patient_id\":\"" + patient + "\"}"))
                .required("task");
        assertThat(task.path("action").asText()).isEqualTo("SYNC");
        assertThat(task.path("auto_pay_eligible").asBoolean()).isTrue();
        serviceOk(write("/internal/outpatient/exams/ack", "{\"exam_id\":\"" + examId
                + "\",\"lease_id\":\"" + task.required("lease_id").asText()
                + "\",\"order_no\":\"ORD_" + examId
                + "\",\"status\":\"PAID\",\"paid_at_ms\":2500}"));
        var paid = ok(patient, get(PATIENT + exam));
        assertThat(paid.path("status").asText()).isEqualTo("PAID");
        assertThat(paid.path("order_no").asText()).isEqualTo("ORD_" + examId);
        assertThat(paid.path("billing_status").asText()).isEqualTo("PAID");
        denied(doctor, post(DOCTOR + exam + "/cancel"), 40901);
        var accepted = ok(operator, post(LAB + exam + "/accept"));
        assertThat(accepted.path("lab_id").asText()).isEqualTo(operator);
        assertThat(ok(operator, post(LAB + exam + "/accept"))).isEqualTo(accepted);
        assertThat(ok(operator, get(LAB).param("status", "ACCEPTED")).at("/items/0")).isEqualTo(accepted);
        denied("LAB_OTHER", write(LAB + exam + "/publish", REPORT), 40401);
        denied(operator, write(LAB + exam + "/publish", "{}"), 40001);
        denied(doctor, post(DOCTOR + exam + "/review"), 40901);
        var published = ok(operator, write(LAB + exam + "/publish", REPORT));
        assertThat(ok(operator, write(LAB + exam + "/publish", REPORT))).isEqualTo(published);
        denied(operator, write(LAB + exam + "/publish", REPORT.replace("联调", "修改")), 40901);
        assertThat(ok(patient, get(PATIENT + exam)).path("report_text").asText()).isEqualTo("仅供联调");
        assertThat(ok(doctor, get(DOCTOR)).at("/items/0/encounter_id").asText()).isEqualTo(visit);
        assertThat(ok("DOC_OTHER", get(DOCTOR)).path("total").asInt()).isZero();
        denied(doctor, write(path + "/sign", SIGN), 40901);
        denied("DOC_OTHER", post(DOCTOR + exam + "/review"), 40401);
        var reviewed = ok(doctor, post(DOCTOR + exam + "/review"));
        assertThat(reviewed.path("status").asText()).isEqualTo("REVIEWED");
        assertThat(ok(doctor, get(DOCTOR)).path("total").asInt()).isZero();
        assertThat(ok(operator, get(LAB).param("status", "HISTORY")).at("/items/0")).isEqualTo(reviewed);
        assertThat(ok(doctor, write(path + "/sign", SIGN)).path("status").asText()).isEqualTo("COMPLETED");
        denied(doctor, write(path + "/exams", CBC), 40901);
    }

    @Test
    void allOutstandingOrdersBlockSigningAndCannotBeDoubleOrderedOrPaidAfterCancellation() throws Exception {
        var a = ok(doctor, write(path + "/exams", CBC).header("X-Request-ID", id));
        assertThat(ok(doctor, write(path + "/exams", CBC).header("X-Request-ID", id))).isEqualTo(a);
        denied(doctor, write(path + "/exams", CBC.replace("CBC", "CRP")).header("X-Request-ID", id), 40901);
        denied(doctor, write(path + "/exams", CBC), 40901);
        denied(doctor, write(path + "/exams", "{\"code\":\"MISSING\"}"), 40001);
        var b = ok(doctor, write(path + "/exams", CBC.replace("CBC", "CRP")));
        var page = ok(doctor, get(path + "/exams").param("limit", "1").param("offset", "1"));
        assertThat(page.path("total").asInt()).isEqualTo(2);
        assertThat(page.required("items")).hasSize(1);
        String first = "/" + a.required("exam_id").asText();
        denied("DOC_OTHER", post(DOCTOR + first + "/cancel"), 40401);
        var cancelled = ok(doctor, post(DOCTOR + first + "/cancel"));
        assertThat(ok(doctor, post(DOCTOR + first + "/cancel"))).isEqualTo(cancelled);
        denied(patient, post(PATIENT + first + "/pay"), 40901);
        denied(doctor, write(path + "/sign", SIGN), 40901);
        ok(doctor, post(DOCTOR + "/" + b.required("exam_id").asText() + "/cancel"));
        ok(doctor, write(path + "/sign", SIGN));
    }

    @Test
    void orderRacingSignatureCannotLeavePendingExamOnSignedVisit() throws Exception {
        var barrier = new CyclicBarrier(2);
        var pool = Executors.newFixedThreadPool(2);
        try {
            var add = pool.submit(() -> {
                barrier.await(4, TimeUnit.SECONDS);
                return response(doctor, write(path + "/exams", CBC)).path("code").asInt();
            });
            var sign = pool.submit(() -> {
                barrier.await(4, TimeUnit.SECONDS);
                return response(doctor, write(path + "/sign", SIGN)).path("code").asInt();
            });
            assertThat(List.of(add.get(8, TimeUnit.SECONDS), sign.get(8, TimeUnit.SECONDS)))
                    .containsExactlyInAnyOrder(0, 40901);
            boolean signed = ok(doctor, get(path)).path("status").asText().equals("COMPLETED");
            assertThat(ok(doctor, get(path + "/exams")).path("total").asInt()).isEqualTo(signed ? 0 : 1);
        } finally {
            pool.shutdownNow();
        }
    }

    @Test
    void internalExamSettlementEndpointsRequireServiceTokenAndValidatedIdentity() throws Exception {
        var order = ok(doctor, write(path + "/exams", CBC));
        String examId = order.required("exam_id").asText();
        String claim = "/internal/outpatient/exams/claim";
        http.perform(post(claim).contentType("application/json").content("{\"exam_id\":\"" + examId
                        + "\",\"patient_id\":\"" + patient + "\"}")
                        .header("X-Patient-ID", patient).header("X-Request-ID", UUID.randomUUID().toString()))
                .andExpect(status().isUnauthorized());
        var wrongPatient = serviceResponse(write(claim, "{\"exam_id\":\"" + examId
                + "\",\"patient_id\":\"P_OTHER\"}"));
        assertThat(wrongPatient.path("code").asInt()).isEqualTo(40401);
        var wrongDoctor = serviceResponse(write(claim, "{\"exam_id\":\"" + examId
                + "\",\"doctor_id\":\"DOC_OTHER\"}"));
        assertThat(wrongDoctor.path("code").asInt()).isEqualTo(40401);
        var task = serviceOk(write(claim, "{\"exam_id\":\"" + examId
                + "\",\"doctor_id\":\"" + doctor + "\"}")).required("task");
        var fields = new java.util.ArrayList<String>();
        task.fieldNames().forEachRemaining(fields::add);
        assertThat(fields).containsExactlyInAnyOrder(
                "exam_id", "patient_id", "encounter_id", "lease_id", "order_no",
                "name", "price_cents", "action", "auto_pay_eligible");
    }

    private MockHttpServletRequestBuilder write(String uri, String input) {
        return post(uri).contentType("application/json").content(input);
    }

    private JsonNode response(String who, MockHttpServletRequestBuilder request) throws Exception {
        String header = who.startsWith("DOC_") ? "X-Doctor-ID" : who.startsWith("LAB_") ? "X-Lab-ID" : "X-Patient-ID";
        var res = http.perform(request.header(header, who).header("X-Triage-Token", "unit-fixture")
                .with(req -> {
                    if (req.getHeader("X-Request-ID") == null) {
                        req.addHeader("X-Request-ID", UUID.randomUUID().toString());
                    }
                    return req;
                })).andReturn().getResponse();
        return json.readTree(res.getContentAsByteArray());
    }

    private JsonNode ok(String who, MockHttpServletRequestBuilder request) throws Exception {
        var result = response(who, request);
        assertThat(result.path("code").asInt(-1)).as(result.toString()).isZero();
        return result.required("data");
    }

    private JsonNode serviceOk(MockHttpServletRequestBuilder request) throws Exception {
        var result = serviceResponse(request);
        assertThat(result.path("code").asInt(-1)).as(result.toString()).isZero();
        return result.required("data");
    }

    private JsonNode serviceResponse(MockHttpServletRequestBuilder request) throws Exception {
        var res = http.perform(request.header("X-Triage-Token", "unit-fixture")
                .header("X-Request-ID", UUID.randomUUID().toString())).andReturn().getResponse();
        return json.readTree(res.getContentAsByteArray());
    }

    private void denied(String who, MockHttpServletRequestBuilder request, int code) throws Exception {
        assertThat(response(who, request).path("code").asInt()).isEqualTo(code);
    }
}
