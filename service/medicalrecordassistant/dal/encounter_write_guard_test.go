package dal

import (
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func TestPreAdmissionEncounterRejectsClinicalWrites(t *testing.T) {
	err := requireAdmittedStatus("PRE_ADMISSION")
	if errno.CodeOf(err) != errno.ErrInvalidParam.Code {
		t.Fatalf("pre-admission guard error=%v", err)
	}
	for _, status := range []string{"ADMITTED", "IN_HOSPITAL"} {
		if err := requireAdmittedEncounter(&encounterRow{Status: status}); err != nil {
			t.Fatalf("admitted status %s was rejected: %v", status, err)
		}
	}
}
