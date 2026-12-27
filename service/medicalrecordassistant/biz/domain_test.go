package biz

import (
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

func TestApplySelectedImportFieldsPreservesUnselectedValues(t *testing.T) {
	current := &mra.CaseProfile{
		PatientId:       "P1",
		DisplayName:     "住院姓名",
		Gender:          "FEMALE",
		Age:             42,
		Allergies:       []string{"青霉素"},
		ChronicDiseases: []string{"高血压"},
		PastHistory:     "住院端修改",
	}
	source := &mra.CaseProfile{
		PatientId:       "P1",
		DisplayName:     "来源姓名",
		Gender:          "FEMALE",
		Age:             42,
		Allergies:       []string{"青霉素", "头孢"},
		ChronicDiseases: []string{"高血压", "糖尿病"},
		PastHistory:     "来源既往史",
	}
	states := map[string]string{
		fieldDisplayName:     stateAvailable,
		fieldAllergies:       stateAvailable,
		fieldChronicDiseases: stateAvailable,
		fieldPastHistory:     stateAvailable,
	}

	got, gotStates, changed, err := applySelectedImportFields(
		current, source, states, []string{fieldAllergies},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 1 || changed[0] != fieldAllergies {
		t.Fatalf("changed = %v, want [%s]", changed, fieldAllergies)
	}
	if len(got.Allergies) != 2 || got.Allergies[1] != "头孢" {
		t.Fatalf("allergies = %v, want source allergies", got.Allergies)
	}
	if got.DisplayName != "住院姓名" || got.PastHistory != "住院端修改" || got.ChronicDiseases[0] != "高血压" {
		t.Fatalf("unselected fields were overwritten: %+v", got)
	}
	if gotStates[fieldAllergies] != stateAvailable {
		t.Fatalf("allergy state = %q, want %q", gotStates[fieldAllergies], stateAvailable)
	}
}

func TestImportDiffRejectsSelectingUnavailableFields(t *testing.T) {
	current := &mra.CaseProfile{PatientId: "P1", Allergies: []string{"青霉素"}}
	source := &mra.CaseProfile{PatientId: "P1", Allergies: []string{"青霉素"}}
	states := map[string]string{fieldAllergies: stateNotProvided, fieldGender: stateKnownNone}

	diff, values := diffProfileFields(current, source, states)
	if len(diff) != 0 {
		t.Fatalf("diff = %v, want no selectable fields: %v", diff, values)
	}
	_, _, _, err := applySelectedImportFields(current, source, states, []string{fieldAllergies})
	if err == nil {
		t.Fatal("selecting NOT_PROVIDED overwrote the inpatient value")
	}
}

func TestImportKnownNoneIsAnExplicitChange(t *testing.T) {
	current := &mra.CaseProfile{PatientId: "P1", Allergies: []string{"青霉素"}}
	source := &mra.CaseProfile{PatientId: "P1", Allergies: []string{}}
	states := map[string]string{fieldAllergies: stateKnownNone}

	diff, _ := diffProfileFields(current, source, states)
	if len(diff) != 1 || diff[0] != fieldAllergies {
		t.Fatalf("diff = %v, want [%s]", diff, fieldAllergies)
	}
	got, gotStates, _, err := applySelectedImportFields(current, source, states, []string{fieldAllergies})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Allergies) != 0 || gotStates[fieldAllergies] != stateKnownNone {
		t.Fatalf("got allergies/state %v/%q, want explicit known-none", got.Allergies, gotStates[fieldAllergies])
	}
}

func TestManualBedStatusCannotBypassReservationOrCleaningWorkflow(t *testing.T) {
	for _, tc := range []struct {
		name       string
		current    string
		next       string
		shouldPass bool
	}{
		{name: "maintenance to available", current: "MAINTENANCE", next: "AVAILABLE", shouldPass: true},
		{name: "available to maintenance", current: "AVAILABLE", next: "MAINTENANCE", shouldPass: true},
		{name: "reserved cannot be released manually", current: "RESERVED", next: "AVAILABLE"},
		{name: "occupied cannot be released manually", current: "OCCUPIED", next: "AVAILABLE"},
		{name: "cleaning cannot be completed manually", current: "CLEANING", next: "AVAILABLE"},
		{name: "cannot set reserved manually", current: "AVAILABLE", next: "RESERVED"},
		{name: "cannot set cleaning manually", current: "AVAILABLE", next: "CLEANING"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateBedStatusChange(tc.current, tc.next)
			if (err == nil) != tc.shouldPass {
				t.Fatalf("validateBedStatusChange(%q, %q) error=%v, shouldPass=%v",
					tc.current, tc.next, err, tc.shouldPass)
			}
		})
	}
}

func TestConfirmCareTaskIsIdempotentOnlyAfterDispatch(t *testing.T) {
	if got, err := confirmCareTaskStatus(taskDispatched); err != nil || got != taskCompleted {
		t.Fatalf("DISPATCHED -> %q, %v; want COMPLETED", got, err)
	}
	if got, err := confirmCareTaskStatus(taskCompleted); err != nil || got != taskCompleted {
		t.Fatalf("COMPLETED -> %q, %v; want idempotent COMPLETED", got, err)
	}
	if _, err := confirmCareTaskStatus("EXECUTING"); err == nil {
		t.Fatal("unsupported care-task state was accepted")
	}
}

func TestCareTaskInputValidation(t *testing.T) {
	valid := &mra.CreateCareTaskReq{
		EncounterNo: "ENC_1",
		TaskName:    "测量体温",
		TaskKind:    "VITAL_SIGNS",
		Priority:    "NORMAL",
		DueAtMs:     1000,
		SourceId:    "CARE_1",
		RequestId:   "REQ_1",
		DoctorId:    "DOC_1",
	}
	if err := validateCareTask(valid); err != nil {
		t.Fatal(err)
	}
	cases := []*mra.CreateCareTaskReq{
		{},
		{EncounterNo: "E", TaskName: "", TaskKind: "VITAL_SIGNS", Priority: "NORMAL", DueAtMs: 1, SourceId: "S", RequestId: "R", DoctorId: "D"},
		{EncounterNo: "E", TaskName: "T", TaskKind: "VITAL_SIGNS", Priority: "URGENT", DueAtMs: 1, SourceId: "S", RequestId: "R", DoctorId: "D"},
		{EncounterNo: "E", TaskName: "T", TaskKind: "VITAL_SIGNS", Priority: "NORMAL", DueAtMs: 0, SourceId: "S", RequestId: "R", DoctorId: "D"},
	}
	for i, req := range cases {
		if err := validateCareTask(req); err == nil {
			t.Fatalf("case %d accepted invalid task: %+v", i, req)
		}
	}
}

func TestManualBedStatusValidation(t *testing.T) {
	if err := validateBedStatusChange("AVAILABLE", "CLEANING"); err == nil {
		t.Fatal("manual status change bypassed the bed cleaning workflow")
	}
	if err := validateBedStatusChange("MAINTENANCE", "AVAILABLE"); err != nil {
		t.Fatal(err)
	}
	if err := validateBedStatusChange("OCCUPIED", "AVAILABLE"); err == nil {
		t.Fatal("manual status change released an occupied bed")
	}
	if err := validateBedStatusChange("AVAILABLE", "OCCUPIED"); err == nil {
		t.Fatal("manual status change bypassed admission")
	}
	if err := validateBedStatusChange("AVAILABLE", "UNKNOWN"); err == nil {
		t.Fatal("unknown bed status was accepted")
	}
}
