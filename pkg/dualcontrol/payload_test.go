package dualcontrol

import "testing"

func TestPayloadHashIgnoresObjectKeyOrderButDetectsValueChanges(t *testing.T) {
	left, err := Hash([]byte(`{"amount":100,"order_no":"ORD_1"}`))
	if err != nil {
		t.Fatal(err)
	}
	right, err := Hash([]byte(`{"order_no":"ORD_1","amount":100}`))
	if err != nil {
		t.Fatal(err)
	}
	changed, err := Hash([]byte(`{"order_no":"ORD_1","amount":101}`))
	if err != nil {
		t.Fatal(err)
	}
	if left != right || left == changed {
		t.Fatalf("hashes left=%s right=%s changed=%s", left, right, changed)
	}
}

func TestPayloadHashRejectsNonObjectJSON(t *testing.T) {
	for _, raw := range []string{"", `[]`, `"text"`, `{`} {
		if _, err := Hash([]byte(raw)); err == nil {
			t.Fatalf("invalid payload accepted: %q", raw)
		}
	}
}
