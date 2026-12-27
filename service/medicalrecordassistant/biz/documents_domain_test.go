package biz

import "testing"

func TestNormalizeDocumentSectionsRejectsUnknownAndMissingKeys(t *testing.T) {
	templateSections := []string{"chief_complaint", "plan"}
	got, err := normalizeDocumentSections(
		templateSections,
		map[string]string{"chief_complaint": "胸闷", "plan": "完善检查"},
	)
	if err != nil || got["chief_complaint"] != "胸闷" || got["plan"] != "完善检查" {
		t.Fatalf("normalize = %v, %v", got, err)
	}
	if _, err := normalizeDocumentSections(
		templateSections,
		map[string]string{"chief_complaint": "胸闷", "unknown": "x"},
	); err == nil {
		t.Fatal("unknown section accepted")
	}
	if _, err := normalizeDocumentSections(
		templateSections,
		map[string]string{"chief_complaint": "胸闷"},
	); err == nil {
		t.Fatal("missing template section accepted")
	}
}

func TestDocumentContentHashIsOrderIndependentAndChangesWithContent(t *testing.T) {
	a := documentContentHash(
		map[string]string{"chief_complaint": "胸闷", "plan": "观察"},
		"叙述",
	)
	b := documentContentHash(
		map[string]string{"plan": "观察", "chief_complaint": "胸闷"},
		"叙述",
	)
	c := documentContentHash(
		map[string]string{"chief_complaint": "胸痛", "plan": "观察"},
		"叙述",
	)
	if len(a) != 64 || a != b || a == c {
		t.Fatalf("hashes a=%s b=%s c=%s", a, b, c)
	}
}

func TestDocumentDeadlineUsesServerTimeAndCompletion(t *testing.T) {
	if got := documentDeadlineStatus(1_000, 0, 999); got != "PENDING" {
		t.Fatalf("before due = %s", got)
	}
	if got := documentDeadlineStatus(1_000, 0, 1_001); got != "OVERDUE" {
		t.Fatalf("after due = %s", got)
	}
	if got := documentDeadlineStatus(1_000, 900, 2_000); got != "COMPLETED" {
		t.Fatalf("completed = %s", got)
	}
}

func TestSigningRequiresSubmittedCurrentVersion(t *testing.T) {
	if err := validateDocumentSignature("SUBMITTED", 3, 2); err == nil {
		t.Fatal("stale version was signable")
	}
	if err := validateDocumentSignature("DRAFT", 2, 2); err == nil {
		t.Fatal("draft was signable")
	}
	if err := validateDocumentSignature("SUBMITTED", 2, 2); err != nil {
		t.Fatal(err)
	}
	if err := validateDocumentSignature("SIGNED", 2, 2); err != nil {
		t.Fatal(err)
	}
}
