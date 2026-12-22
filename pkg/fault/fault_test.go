package fault

import (
	"context"
	"testing"
)

func TestInitAndPointOnce(t *testing.T) {
	t.Cleanup(func() { _ = Init("") })

	if err := Init("unknown.point"); err == nil {
		t.Fatal("unknown fault point should fail")
	}
	if err := Init("billing.after_order_tx,billing.after_order_tx:once"); err == nil {
		t.Fatal("duplicate fault point should fail")
	}

	dir := t.TempDir()
	kills := 0
	if err := Init("billing.after_order_tx:once,pharmacy.after_dispense_tx",
		WithMarkerDir(dir),
		WithKill(func() { kills++ }),
	); err != nil {
		t.Fatal(err)
	}

	Point(context.Background(), "billing.after_order_tx")
	Point(context.Background(), "billing.after_order_tx")
	if kills != 1 {
		t.Fatalf(":once triggered %d times, want 1", kills)
	}

	Point(context.Background(), "pharmacy.after_dispense_tx")
	Point(context.Background(), "pharmacy.after_dispense_tx")
	if kills != 3 {
		t.Fatalf("repeatable point total kills = %d, want 3", kills)
	}

	Point(context.Background(), "record.after_event_commit")
	if kills != 3 {
		t.Fatalf("disabled point triggered kill")
	}
}
