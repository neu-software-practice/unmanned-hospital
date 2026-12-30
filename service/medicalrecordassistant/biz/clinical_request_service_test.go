package biz

import (
	"context"
	"testing"
	"time"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

func TestConsultationSurgeryAndTransfusionTransitions(t *testing.T) {
	cases := []struct {
		current string
		action  string
		want    string
	}{
		{"REQUESTED", "ASSIGN", "REQUESTED"},
		{"REQUESTED", "CALL", "REQUESTED"},
		{"REQUESTED", "ACCEPT", "ACCEPTED"},
		{"IN_PROGRESS", "REPORT", "REPORTED"},
		{"REPORTED", "SECOND_REVIEW", "REVIEWED"},
		{"REVIEWED", "CLOSE", "CLOSED"},
		{"REQUESTED", "SCHEDULE", "SCHEDULED"},
		{"REQUESTED", "ADD_ON", "SCHEDULED"},
		{"REQUESTED", "EMERGENCY_INSERT", "SCHEDULED"},
		{"SCHEDULED", "PREPARE", "PREPARED"},
		{"PREPARED", "START", "IN_PROGRESS"},
		{"IN_PROGRESS", "COMPLETE", "COMPLETED"},
		{"COMPLETED", "TO_RECOVERY", "IN_RECOVERY"},
		{"IN_RECOVERY", "RETURN_WARD", "POSTOP_WARD"},
		{"POSTOP_WARD", "CLOSE", "CLOSED"},
		{"REQUESTED", "CROSSMATCH", "CROSSMATCHED"},
		{"CROSSMATCHED", "ISSUE", "ISSUED"},
		{"ISSUED", "START", "TRANSFUSING"},
		{"TRANSFUSING", "REACTION", "REACTION_REPORTED"},
		{"TRANSFUSING", "DISCARD", "RETURNED"},
	}
	for _, tc := range cases {
		got, err := nextRecordStatus("CLINICAL_REQUEST", tc.current, tc.action)
		if err != nil || got != tc.want {
			t.Fatalf("%s/%s => %q, %v; want %q", tc.current, tc.action, got, err, tc.want)
		}
	}
}

func TestMedicationOrderVerbalConfirmationTransitions(t *testing.T) {
	if got, err := nextRecordStatus(
		"MEDICATION_ORDER", "PENDING_CONFIRMATION", "CONFIRM",
	); err != nil || got != "SUBMITTED" {
		t.Fatalf("verbal confirm => %q, %v", got, err)
	}
	if got, err := nextRecordStatus(
		"MEDICATION_ORDER", "PENDING_CONFIRMATION", "RETURN",
	); err != nil || got != "RETURNED" {
		t.Fatalf("pharmacist return => %q, %v", got, err)
	}
}

func TestReturnedMedicationOrderCanBeResubmittedAfterRevision(t *testing.T) {
	got, err := nextRecordStatus(
		"MEDICATION_ORDER", "RETURNED", "RESUBMIT",
	)
	if err != nil || got != "SUBMITTED" {
		t.Fatalf("returned medication resubmit => %q, %v; want SUBMITTED", got, err)
	}
}

func TestSpecimenChainOfCustodyTransitions(t *testing.T) {
	for _, tc := range []struct {
		current string
		action  string
		want    string
	}{
		{"REQUESTED", "COLLECT", "COLLECTED"},
		{"COLLECTED", "TRANSPORT", "IN_TRANSIT"},
		{"IN_TRANSIT", "RECEIVE", "RECEIVED"},
		{"RECEIVED", "START", "IN_PROGRESS"},
		{"REPORTED", "CLOSE", "CLOSED"},
		{"REJECTED", "RECOLLECT", "REQUESTED"},
	} {
		got, err := nextRecordStatus("SPECIMEN", tc.current, tc.action)
		if err != nil || got != tc.want {
			t.Fatalf("specimen %s/%s => %q, %v; want %q",
				tc.current, tc.action, got, err, tc.want)
		}
	}
}

func TestEarlyWarningScoreCombinesLatestVitals(t *testing.T) {
	latest := map[string]*mra.InpatientObservationDTO{
		"TEMPERATURE_C":    {NumericValue: 39.2, MeasuredAtMs: 10},
		"HEART_RATE":       {NumericValue: 135, MeasuredAtMs: 10},
		"RESPIRATORY_RATE": {NumericValue: 26, MeasuredAtMs: 10},
		"SPO2":             {NumericValue: 90, MeasuredAtMs: 10},
		"SBP":              {NumericValue: 85, MeasuredAtMs: 10},
	}
	score, components := earlyWarningScore(latest)
	if score != 15 || len(components) != 5 {
		t.Fatalf("early warning score=%d components=%v", score, components)
	}
}

func TestImagingSecondReviewRequiresReviewerTimeAndResult(t *testing.T) {
	record := &mra.InpatientRecordDTO{
		ResourceType: "CLINICAL_REQUEST",
		DataJson:     `{"request_kind":"IMAGING"}`,
	}
	for _, data := range []string{
		`{"reviewed_at_ms":1000,"review_result":"与初诊一致"}`,
		`{"reviewer_id":"RAD_2","review_result":"与初诊一致"}`,
		`{"reviewer_id":"RAD_2","reviewed_at_ms":1000}`,
	} {
		if err := validateRecordTransitionSafety(
			&Service{}, context.Background(), record, "SECOND_REVIEW", data,
			"RAD_1", "",
		); err == nil {
			t.Fatalf("incomplete imaging second review accepted: %s", data)
		}
	}
	if err := validateRecordTransitionSafety(
		&Service{}, context.Background(), record, "SECOND_REVIEW",
		`{"reviewer_id":"RAD_2","reviewed_at_ms":1000,"review_result":"与初诊一致"}`,
		"RAD_1", "",
	); err != nil {
		t.Fatalf("complete imaging second review rejected: %v", err)
	}
}

func TestMDTClosesOnlyAfterIndependentOpinions(t *testing.T) {
	got, err := nextRecordStatus("MDT", "IN_PROGRESS", "CLOSE")
	if err != nil || got != "CLOSED" {
		t.Fatalf("MDT close => %q, %v", got, err)
	}
	records := []*mra.InpatientRecordDTO{
		{
			ResourceType: "MDT", Status: "IN_PROGRESS",
			DataJson: `{"opinions":[{"author_id":"DOC_A"}]}`,
		},
		{
			ResourceType: "MDT", Status: "IN_PROGRESS",
			DataJson: `{"opinions":[{"author_id":"DOC_A"},{"author_id":"DOC_B"}]}`,
		},
	}
	if err := validateRecordTransitionSafety(
		&Service{}, context.Background(), records[0], "CLOSE",
		`{"common_opinion":"unified plan"}`, "DOC_A", "",
	); err == nil {
		t.Fatal("MDT closed with only one independent opinion")
	}
	if err := validateRecordTransitionSafety(
		&Service{}, context.Background(), records[1], "CLOSE",
		`{"common_opinion":"unified plan"}`, "DOC_A", "",
	); err != nil {
		t.Fatalf("valid MDT close rejected: %v", err)
	}
}

func TestRiskScaleCalculatesServerScoreAndLevel(t *testing.T) {
	total, err := riskScaleTotal("BRADEN", map[string]any{
		"sensory_perception": 2.0, "moisture": 2.0, "activity": 2.0,
		"mobility": 2.0, "nutrition": 1.0, "friction": 1.0,
	})
	if err != nil || total != 10 {
		t.Fatalf("Braden total=%d err=%v", total, err)
	}
	if riskScaleLevel("BRADEN", total) != "HIGH" {
		t.Fatalf("Braden risk=%q", riskScaleLevel("BRADEN", total))
	}
	if riskScaleLevel("MORSE", 50) != "CRITICAL" ||
		riskScaleLevel("ADL", 30) != "HIGH" {
		t.Fatal("risk scale thresholds do not match configured server rules")
	}
}

func TestConfiguredRiskScaleRuleValidatesAndEvaluates(t *testing.T) {
	raw := `{
		"score_min":0,"score_max":10,"item_min":0,"item_max":10,
		"required_items":1,
		"levels":[
			{"level":"LOW","min_score":0,"max_score":2},
			{"level":"MODERATE","min_score":3,"max_score":5},
			{"level":"HIGH","min_score":6,"max_score":8},
			{"level":"CRITICAL","min_score":9,"max_score":10}
		],
		"reassessment_minutes":{"HIGH":30}
	}`
	config, _, hash, err := normalizeScaleRuleConfig(raw)
	if err != nil || hash == "" {
		t.Fatalf("configured rule rejected: %v", err)
	}
	total, err := configuredScaleTotal(map[string]any{"pain": 7.0}, config)
	if err != nil || total != 7 || configuredScaleLevel(total, config.Levels) != "HIGH" {
		t.Fatalf("configured evaluation total=%d err=%v", total, err)
	}
	if _, _, _, err := normalizeScaleRuleConfig(
		`{"score_min":0,"score_max":10,"item_min":0,"item_max":5,
		  "required_items":1,"levels":[{"level":"LOW","min_score":0,"max_score":8}]}`,
	); err == nil {
		t.Fatal("incomplete risk score coverage was accepted")
	}
}

func TestDemoClinicalResultRequiresExplicitBoundaryMarkers(t *testing.T) {
	service := &Service{now: time.Now}
	base := &mra.PublishClinicalResultReq{
		RequestRecordId: "REC_1", ResultKind: "LAB",
		SourceSystem: "DEMO_ADAPTER", SourceResultId: "D1",
		SourceVersion: "1", Summary: "demo", PublishedAtMs: 1,
		RequestId: "REQ_1", OperatorId: "STAFF_1",
	}
	base.ContentJson = `{"value":"positive"}`
	if _, err := service.PublishClinicalResult(context.Background(), base); err == nil {
		t.Fatal("unmarked demo result was accepted")
	}
	base.SourceSystem = "LIS"
	base.ContentJson = `{"demo":true,"adapter":"DEMO_ADAPTER","evidence_boundary":"SIMULATION_ONLY"}`
	if _, err := service.PublishClinicalResult(context.Background(), base); err == nil {
		t.Fatal("demo content from a non-demo source was accepted")
	}
}

func TestInformedConsentRequiresVersionedPatientFacingContent(t *testing.T) {
	valid := `{"consent_type":"SURGERY","procedure_code":"APPENDECTOMY",` +
		`"title":"腹腔镜阑尾切除知情同意书","statement":"医生已说明手术必要性",` +
		`"risks":"出血、感染","alternatives":"保守治疗"}`
	if err := validateInformedConsentData(valid); err != nil {
		t.Fatalf("valid consent rejected: %v", err)
	}
	for _, raw := range []string{
		`{"consent_type":"SURGERY","title":"缺少说明","risks":"出血","alternatives":"保守"}`,
		`{"consent_type":"UNKNOWN","title":"类型错误","statement":"说明","risks":"出血","alternatives":"保守"}`,
	} {
		if err := validateInformedConsentData(raw); err == nil {
			t.Fatalf("invalid consent accepted: %s", raw)
		}
	}
	if got, err := nextRecordStatus(
		"INFORMED_CONSENT", "DRAFT", "PRESENT",
	); err != nil || got != "PRESENTED" {
		t.Fatalf("consent presentation => %q, %v; want PRESENTED", got, err)
	}
	if _, err := nextRecordStatus(
		"INFORMED_CONSENT", "PRESENTED", "CONFIRM",
	); err == nil {
		t.Fatal("staff transition bypassed patient consent response")
	}
}

func TestSurgerySafetyCheckRequiresConfirmedConsentRecord(t *testing.T) {
	clinical := &medicationClinicalStore{
		active: []*mra.InpatientRecordDTO{
			{
				RecordId: "CONSENT_1", ResourceType: "INFORMED_CONSENT",
				EncounterNo: "ENC_1", Status: "CONFIRMED",
				DataJson: `{"consent_type":"SURGERY","procedure_code":"APPENDECTOMY"}`,
			},
		},
	}
	service := NewService(Dependencies{Clinical: clinical})
	if !informedConsentConfirmed(
		service, t.Context(), "ENC_1", "APPENDECTOMY", "CONSENT_1",
	) {
		t.Fatal("confirmed consent record was not accepted")
	}
	if informedConsentConfirmed(
		service, t.Context(), "ENC_1", "OTHER_PROCEDURE", "CONSENT_1",
	) {
		t.Fatal("consent for another procedure was accepted")
	}
	if informedConsentConfirmed(
		service, t.Context(), "ENC_1", "APPENDECTOMY", "",
	) {
		t.Fatal("client assertion without a consent record was accepted")
	}
}
