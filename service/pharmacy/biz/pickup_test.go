package biz_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"

	p "github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/cache"
)

var (
	reSQLiteInlineIndex   = regexp.MustCompile(`,\s*INDEX\s*(?:[A-Za-z0-9_]+\s*)?\([^)]+\)`)
	reSQLiteEngineClause  = regexp.MustCompile(`\s*ENGINE=InnoDB[^;]*`)
	reSQLiteOnUpdateTS    = regexp.MustCompile(`\s+ON UPDATE CURRENT_TIMESTAMP(?:\(\d+\))?`)
	reSQLiteAutoIncrement = regexp.MustCompile(`(?i)\bBIGINT\s+AUTO_INCREMENT\s+PRIMARY\s+KEY\b`)
	reSQLiteTimestampPrec = regexp.MustCompile(`(?i)\bTIMESTAMP\(\d+\)`)
	reSQLiteDefaultTSPrec = regexp.MustCompile(`(?i)\bCURRENT_TIMESTAMP\(\d+\)`)
)

func translateMySQLDDLForSQLite(raw string) string {
	s := reSQLiteInlineIndex.ReplaceAllString(raw, "")
	s = reSQLiteEngineClause.ReplaceAllString(s, "")
	s = reSQLiteOnUpdateTS.ReplaceAllString(s, "")
	s = reSQLiteAutoIncrement.ReplaceAllString(s, "INTEGER PRIMARY KEY AUTOINCREMENT")
	s = reSQLiteTimestampPrec.ReplaceAllString(s, "TIMESTAMP")
	s = reSQLiteDefaultTSPrec.ReplaceAllString(s, "CURRENT_TIMESTAMP")
	return s
}

type sqliteOutboxSyncer struct {
	recorded []cache.DrugSnapshot
	synced   []cache.DrugSnapshot
}

func (s *sqliteOutboxSyncer) RecordOutboxInTx(ctx context.Context, tx *sqlx.Tx, d cache.DrugSnapshot) error {
	payload, err := json.Marshal(d)
	if err != nil {
		return err
	}
	bizKey := fmt.Sprintf("drug:%d:v%d", d.DrugID, d.DataVersion)
	if _, err := tx.ExecContext(ctx, `INSERT INTO outbox_events (biz_key, payload, status) VALUES (?, ?, 'PENDING')`, bizKey, string(payload)); err != nil {
		return err
	}
	s.recorded = append(s.recorded, d)
	return nil
}

func (s *sqliteOutboxSyncer) SyncAfterCommit(_ context.Context, d cache.DrugSnapshot) {
	s.synced = append(s.synced, d)
}

func openPickupTestDB(t *testing.T) (*sqlx.DB, *biz.DrugWriter, *sqliteOutboxSyncer) {
	t.Helper()
	db, err := sqlx.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// Single connection keeps :memory: schema/data shared across queries and transactions.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	root := filepath.Join("..", "..", "..")
	for _, rel := range []string{
		filepath.Join("migrations", "pharmacy", "000001_outbox.up.sql"),
		filepath.Join("migrations", "pharmacy", "000002_pharmacy.up.sql"),
	} {
		raw, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("read migration %s: %v", rel, err)
		}
		ddl := translateMySQLDDLForSQLite(string(raw))
		if _, err := db.Exec(ddl); err != nil {
			t.Fatalf("apply migration %s: %v\n%s", rel, err, ddl)
		}
	}
	fixturePath := filepath.Join(root, "test", "fixtures", "sqlite", "pharmacy_pickup_queue.sql")
	fixtureRaw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read sqlite fixture %s: %v", fixturePath, err)
	}
	if _, err := db.Exec(string(fixtureRaw)); err != nil {
		t.Fatalf("apply sqlite fixture: %v", err)
	}

	seedDrugs := []struct {
		id    int64
		name  string
		spec  string
		price int64
		stock int32
	}{
		{1, "阿莫西林胶囊", "0.25g*24粒/盒", 1280, 50},
		{2, "布洛芬缓释胶囊", "0.3g*20粒/盒", 1850, 50},
		{3, "连花清瘟胶囊", "0.35g*24粒/盒", 1480, 50},
	}
	for _, d := range seedDrugs {
		if _, err := db.Exec(
			`INSERT INTO drugs (drug_id, name, spec, unit_price_cents, stock, status, data_version) VALUES (?, ?, ?, ?, ?, 1, 1)`,
			d.id, d.name, d.spec, d.price, d.stock,
		); err != nil {
			t.Fatalf("seed drug %d: %v", d.id, err)
		}
	}

	syncer := &sqliteOutboxSyncer{}
	return db, biz.NewDrugWriter(db, syncer), syncer
}

func strPtr(s string) *string { return &s }
func i64Ptr(v int64) *int64   { return &v }

func TestInpatientDispenseIsNotPlacedInPatientPickupQueue(t *testing.T) {
	ctx := t.Context()
	_, w, _ := openPickupTestDB(t)
	source := "INPATIENT"
	resp, err := w.DispenseDrugs(ctx, &p.DispenseDrugsReq{
		OrderNo: "ORD-INPATIENT-1", PrescriptionId: "MO-1",
		Items: []*p.DispenseItem{{DrugId: 1, Boxes: 1}}, Source: &source,
	})
	if err != nil || resp.Base.Code != 0 {
		t.Fatalf("inpatient dispense: resp=%+v err=%v", resp, err)
	}
	queue, err := w.ListPickupQueue(ctx, &p.ListPickupQueueReq{Limit: 20})
	if err != nil || queue.Base.Code != 0 {
		t.Fatalf("list pickup queue: resp=%+v err=%v", queue, err)
	}
	for _, item := range queue.Items {
		if item != nil && item.OrderNo == "ORD-INPATIENT-1" {
			t.Fatalf("inpatient dispense appeared in patient pickup queue: %+v", item)
		}
	}
}

func TestDispenseDrugsMetadataAndFallbackLookup(t *testing.T) {
	ctx := t.Context()
	db, w, _ := openPickupTestDB(t)

	// 1. Order with explicit source, paid_at_ms, and item_details.
	richPaidAt := int64(1766500100000)
	richResp, err := w.DispenseDrugs(ctx, &p.DispenseDrugsReq{
		OrderNo:        "ORD-RICH-1",
		PrescriptionId: "RX-RICH-1",
		Items: []*p.DispenseItem{
			{DrugId: 1, Boxes: 2},
			{DrugId: 2, Boxes: 1},
		},
		Source:   strPtr("OUTPATIENT"),
		PaidAtMs: i64Ptr(richPaidAt),
		ItemDetails: []*p.DispenseOrderItem{
			{
				DrugId:         1,
				DrugName:       "阿莫西林胶囊(处方快照)",
				Spec:           "0.25g*24粒/盒",
				Boxes:          2,
				UnitPriceCents: 1280,
				Dosage:         "2粒",
				Frequency:      "每日3次",
				Duration:       "5天",
			},
			{
				DrugId:         2,
				DrugName:       "布洛芬缓释胶囊(处方快照)",
				Spec:           "0.3g*20粒/盒",
				Boxes:          1,
				UnitPriceCents: 1850,
				Dosage:         "1粒",
				Frequency:      "每日2次",
				Duration:       "3天",
			},
		},
	})
	if err != nil || richResp.Base.Code != 0 || richResp.PickupCode == "" {
		t.Fatalf("rich DispenseDrugs failed: resp=%+v err=%v", richResp, err)
	}

	var storedSource string
	var storedPaidAt int64
	var storedDetails sql.NullString
	if err := db.QueryRowContext(ctx,
		`SELECT source, paid_at_ms, item_details_json FROM dispense_orders WHERE order_no=?`,
		"ORD-RICH-1",
	).Scan(&storedSource, &storedPaidAt, &storedDetails); err != nil {
		t.Fatalf("query stored rich order: %v", err)
	}
	if storedSource != "OUTPATIENT" || storedPaidAt != richPaidAt || !storedDetails.Valid || !strings.Contains(storedDetails.String, "阿莫西林胶囊(处方快照)") {
		t.Fatalf("unexpected stored rich metadata: source=%q paid_at=%d details=%+v", storedSource, storedPaidAt, storedDetails)
	}

	// 2. Order omitting source, paid_at_ms, and item_details -> defaults source=ONLINE, paid_at_ms>0, item_details_json=NULL.
	fallbackResp, err := w.DispenseDrugs(ctx, &p.DispenseDrugsReq{
		OrderNo:        "ORD-FALLBACK-1",
		PrescriptionId: "RX-FALLBACK-1",
		Items: []*p.DispenseItem{
			{DrugId: 3, Boxes: 2},
			{DrugId: 1, Boxes: 1},
		},
	})
	if err != nil || fallbackResp.Base.Code != 0 || fallbackResp.PickupCode == "" {
		t.Fatalf("fallback DispenseDrugs failed: resp=%+v err=%v", fallbackResp, err)
	}

	if err := db.QueryRowContext(ctx,
		`SELECT source, paid_at_ms, item_details_json FROM dispense_orders WHERE order_no=?`,
		"ORD-FALLBACK-1",
	).Scan(&storedSource, &storedPaidAt, &storedDetails); err != nil {
		t.Fatalf("query stored fallback order: %v", err)
	}
	if storedSource != "ONLINE" || storedPaidAt <= 0 || storedDetails.Valid {
		t.Fatalf("unexpected stored fallback metadata: source=%q paid_at=%d details=%+v", storedSource, storedPaidAt, storedDetails)
	}

	// Mutate drug #1 name in catalog after dispensing to verify rich snapshot is preserved while fallback reads current drugs table.
	if _, err := db.ExecContext(ctx, `UPDATE drugs SET name=?, spec=? WHERE drug_id=1`, "阿莫西林胶囊-更新", "0.25g*24粒/新包装"); err != nil {
		t.Fatalf("update drug 1: %v", err)
	}

	// Verify preview for rich order returns stored snapshot metadata in prescription order.
	richPreview, err := w.RedeemPickup(ctx, &p.RedeemPickupReq{PickupCode: richResp.PickupCode, Confirm: false})
	if err != nil || richPreview.Base.Code != 0 || len(richPreview.Items) != 2 {
		t.Fatalf("rich preview failed: resp=%+v err=%v", richPreview, err)
	}
	if richPreview.Items[0].DrugId != 1 || richPreview.Items[0].DrugName != "阿莫西林胶囊(处方快照)" ||
		richPreview.Items[0].Spec != "0.25g*24粒/盒" || richPreview.Items[0].Boxes != 2 ||
		richPreview.Items[1].DrugId != 2 || richPreview.Items[1].DrugName != "布洛芬缓释胶囊(处方快照)" {
		t.Fatalf("rich preview items mismatch: %+v", richPreview.Items)
	}

	// Verify preview for fallback order looks up drug_name & spec from drugs table in prescription order.
	fbPreview, err := w.RedeemPickup(ctx, &p.RedeemPickupReq{PickupCode: fallbackResp.PickupCode, Confirm: false})
	if err != nil || fbPreview.Base.Code != 0 || len(fbPreview.Items) != 2 {
		t.Fatalf("fallback preview failed: resp=%+v err=%v", fbPreview, err)
	}
	if fbPreview.Items[0].DrugId != 3 || fbPreview.Items[0].DrugName != "连花清瘟胶囊" ||
		fbPreview.Items[0].Spec != "0.35g*24粒/盒" || fbPreview.Items[0].Boxes != 2 ||
		fbPreview.Items[1].DrugId != 1 || fbPreview.Items[1].DrugName != "阿莫西林胶囊-更新" ||
		fbPreview.Items[1].Spec != "0.25g*24粒/新包装" || fbPreview.Items[1].Boxes != 1 {
		t.Fatalf("fallback preview items mismatch: %+v", fbPreview.Items)
	}

	// Verify ListPickupQueue also returns fallback drug_name/spec/unit_price_cents for omitted item_details.
	queue, err := w.ListPickupQueue(ctx, &p.ListPickupQueueReq{Limit: 10})
	if err != nil || queue.Base.Code != 0 || queue.Total != 2 || len(queue.Items) != 2 {
		t.Fatalf("ListPickupQueue failed: resp=%+v err=%v", queue, err)
	}
	if queue.Items[0].OrderNo != "ORD-RICH-1" || queue.Items[0].Items[0].Dosage != "2粒" || queue.Items[0].Items[0].Frequency != "每日3次" {
		t.Fatalf("rich queue entry mismatch: %+v", queue.Items[0])
	}
	fbEntry := queue.Items[1]
	if fbEntry.OrderNo != "ORD-FALLBACK-1" || fbEntry.Source != "ONLINE" || len(fbEntry.Items) != 2 ||
		fbEntry.Items[0].DrugName != "连花清瘟胶囊" || fbEntry.Items[0].Spec != "0.35g*24粒/盒" || fbEntry.Items[0].UnitPriceCents != 1480 ||
		fbEntry.Items[1].DrugName != "阿莫西林胶囊-更新" || fbEntry.Items[1].UnitPriceCents != 1280 {
		t.Fatalf("fallback queue entry mismatch: %+v", fbEntry)
	}
}

func TestListPickupQueueOrderingPaginationAndNoPickupCode(t *testing.T) {
	ctx := t.Context()
	_, w, _ := openPickupTestDB(t)

	// Parameter validation.
	for _, req := range []*p.ListPickupQueueReq{nil, {Limit: -1}, {Limit: 101}, {Offset: -1}} {
		resp, err := w.ListPickupQueue(ctx, req)
		if err != nil || resp.Base.Code != 40001 || resp.Items == nil || len(resp.Items) != 0 {
			t.Fatalf("invalid ListPickupQueue req %+v accepted: resp=%+v err=%v", req, resp, err)
		}
	}

	dispense := func(orderNo, source string, paidAt int64, drugID int64, drugName, spec string, price int64, boxes int32) string {
		t.Helper()
		resp, err := w.DispenseDrugs(ctx, &p.DispenseDrugsReq{
			OrderNo:        orderNo,
			PrescriptionId: "RX-" + orderNo,
			Items:          []*p.DispenseItem{{DrugId: drugID, Boxes: boxes}},
			Source:         strPtr(source),
			PaidAtMs:       i64Ptr(paidAt),
			ItemDetails: []*p.DispenseOrderItem{{
				DrugId:         drugID,
				DrugName:       drugName,
				Spec:           spec,
				Boxes:          boxes,
				UnitPriceCents: price,
			}},
		})
		if err != nil || resp.Base.Code != 0 {
			t.Fatalf("dispense %s failed: resp=%+v err=%v", orderNo, resp, err)
		}
		return resp.PickupCode
	}

	// Insert out of order, including a paid_at_ms tie to verify (paid_at_ms, order_no) ordering.
	codes := []string{
		dispense("ORD-03", "OUTPATIENT", 2000, 1, "阿莫西林胶囊", "0.25g*24粒/盒", 1280, 1),
		dispense("ORD-02-B", "ONLINE", 1000, 2, "布洛芬缓释胶囊", "0.3g*20粒/盒", 1850, 2),
		dispense("ORD-02-A", "OUTPATIENT", 1000, 3, "连花清瘟胶囊", "0.35g*24粒/盒", 1480, 1),
		dispense("ORD-01", "ONLINE", 500, 1, "阿莫西林胶囊", "0.25g*24粒/盒", 1280, 3),
	}
	pickedCode := dispense("ORD-PICKED", "ONLINE", 100, 1, "阿莫西林胶囊", "0.25g*24粒/盒", 1280, 1)
	cancelledCode := dispense("ORD-CANCELLED", "OUTPATIENT", 200, 2, "布洛芬缓释胶囊", "0.3g*20粒/盒", 1850, 1)
	codes = append(codes, pickedCode, cancelledCode)

	// Transition ORD-PICKED -> PICKED_UP and ORD-CANCELLED -> CANCELLED.
	if resp, err := w.RedeemPickup(ctx, &p.RedeemPickupReq{PickupCode: pickedCode, Confirm: true}); err != nil || resp.Base.Code != 0 {
		t.Fatalf("redeem ORD-PICKED failed: resp=%+v err=%v", resp, err)
	}
	if resp, err := w.CancelDispense(ctx, &p.CancelDispenseReq{OrderNo: "ORD-CANCELLED"}); err != nil || resp.Base.Code != 0 {
		t.Fatalf("cancel ORD-CANCELLED failed: resp=%+v err=%v", resp, err)
	}

	// Default limit (0 -> 20) returns all 4 READY orders in exact (paid_at_ms, order_no) order.
	all, err := w.ListPickupQueue(ctx, &p.ListPickupQueueReq{})
	if err != nil || all.Base.Code != 0 || all.Total != 4 || len(all.Items) != 4 {
		t.Fatalf("ListPickupQueue all failed: resp=%+v err=%v", all, err)
	}
	wantOrder := []struct {
		no     string
		source string
		paidAt int64
	}{
		{"ORD-01", "ONLINE", 500},
		{"ORD-02-A", "OUTPATIENT", 1000},
		{"ORD-02-B", "ONLINE", 1000},
		{"ORD-03", "OUTPATIENT", 2000},
	}
	for i, want := range wantOrder {
		got := all.Items[i]
		if got.OrderNo != want.no || got.Source != want.source || got.PaidAtMs != want.paidAt || len(got.Items) != 1 {
			t.Fatalf("queue[%d] got %+v want %+v", i, got, want)
		}
	}

	// Never expose pickup_code anywhere in the serialized queue response.
	rawJSON, err := json.Marshal(all)
	if err != nil {
		t.Fatalf("marshal queue response: %v", err)
	}
	if strings.Contains(string(rawJSON), "pickup_code") {
		t.Fatalf("queue response exposed pickup_code key: %s", string(rawJSON))
	}
	for _, code := range codes {
		if strings.Contains(string(rawJSON), code) {
			t.Fatalf("queue response exposed pickup code %q: %s", code, string(rawJSON))
		}
	}

	// Pagination: limit=2, offset=0 / offset=2 / offset=4.
	page1, err := w.ListPickupQueue(ctx, &p.ListPickupQueueReq{Limit: 2, Offset: 0})
	if err != nil || page1.Base.Code != 0 || page1.Total != 4 || len(page1.Items) != 2 ||
		page1.Items[0].OrderNo != "ORD-01" || page1.Items[1].OrderNo != "ORD-02-A" {
		t.Fatalf("page1 mismatch: resp=%+v err=%v", page1, err)
	}
	page2, err := w.ListPickupQueue(ctx, &p.ListPickupQueueReq{Limit: 2, Offset: 2})
	if err != nil || page2.Base.Code != 0 || page2.Total != 4 || len(page2.Items) != 2 ||
		page2.Items[0].OrderNo != "ORD-02-B" || page2.Items[1].OrderNo != "ORD-03" {
		t.Fatalf("page2 mismatch: resp=%+v err=%v", page2, err)
	}
	page3, err := w.ListPickupQueue(ctx, &p.ListPickupQueueReq{Limit: 2, Offset: 4})
	if err != nil || page3.Base.Code != 0 || page3.Total != 4 || page3.Items == nil || len(page3.Items) != 0 {
		t.Fatalf("page3 mismatch: resp=%+v err=%v", page3, err)
	}
}

func TestRedeemPickupValidationAndFlows(t *testing.T) {
	ctx := t.Context()
	db, w, _ := openPickupTestDB(t)

	dispense := func(orderNo string) string {
		t.Helper()
		resp, err := w.DispenseDrugs(ctx, &p.DispenseDrugsReq{
			OrderNo:        orderNo,
			PrescriptionId: "RX-" + orderNo,
			Items:          []*p.DispenseItem{{DrugId: 1, Boxes: 2}},
			Source:         strPtr("ONLINE"),
			PaidAtMs:       i64Ptr(1766500500000),
			ItemDetails: []*p.DispenseOrderItem{{
				DrugId:         1,
				DrugName:       "阿莫西林胶囊",
				Spec:           "0.25g*24粒/盒",
				Boxes:          2,
				UnitPriceCents: 1280,
			}},
		})
		if err != nil || resp.Base.Code != 0 {
			t.Fatalf("dispense %s failed: resp=%+v err=%v", orderNo, resp, err)
		}
		return resp.PickupCode
	}

	kioskCode := dispense("ORD-KIOSK-1")
	deskCode := dispense("ORD-DESK-1")
	cancelledCode := dispense("ORD-CANCEL-1")
	if resp, err := w.CancelDispense(ctx, &p.CancelDispenseReq{OrderNo: "ORD-CANCEL-1"}); err != nil || resp.Base.Code != 0 {
		t.Fatalf("cancel ORD-CANCEL-1 failed: resp=%+v err=%v", resp, err)
	}

	t.Run("validation_and_not_found", func(t *testing.T) {
		invalidReqs := []*p.RedeemPickupReq{
			nil,
			{PickupCode: "", Confirm: false},
			{PickupCode: "PICK-12345", Confirm: false},                              // too short
			{PickupCode: "PICK-1234567", Confirm: false},                            // too long
			{PickupCode: "pick-ABCDEF", Confirm: false},                             // lowercase
			{PickupCode: "BAD-ABCDEF", Confirm: false},                              // wrong prefix
			{PickupCode: "PICK-ABC_EF", Confirm: true},                              // non-alnum
			{PickupCode: kioskCode, Confirm: false, OrderNo: strPtr("ORD-KIOSK-1")}, // rejects order_no when confirm=false
			{PickupCode: kioskCode, Confirm: true, OrderNo: strPtr("   ")},          // blank order_no
			{PickupCode: kioskCode, Confirm: true, OrderNo: strPtr(strings.Repeat("A", 65))},
		}
		for _, req := range invalidReqs {
			resp, err := w.RedeemPickup(ctx, req)
			if err != nil || resp.Base.Code != 40001 {
				t.Fatalf("invalid req %+v expected 40001, got resp=%+v err=%v", req, resp, err)
			}
		}

		notFoundReqs := []*p.RedeemPickupReq{
			{PickupCode: "PICK-ZZZZZZ", Confirm: false},
			{PickupCode: "PICK-ZZZZZZ", Confirm: true},
			{PickupCode: "PICK-ZZZZZZ", Confirm: true, OrderNo: strPtr("ORD-UNKNOWN")},
			{PickupCode: cancelledCode, Confirm: false},
			{PickupCode: cancelledCode, Confirm: true},
			{PickupCode: cancelledCode, Confirm: true, OrderNo: strPtr("ORD-CANCEL-1")},
		}
		for _, req := range notFoundReqs {
			resp, err := w.RedeemPickup(ctx, req)
			if err != nil || resp.Base.Code != 40401 {
				t.Fatalf("not found req %+v expected 40401, got resp=%+v err=%v", req, resp, err)
			}
		}
	})

	t.Run("preview_and_kiosk_idempotent_confirm", func(t *testing.T) {
		// Preview before pickup: returns READY, does not mutate status, newly_picked=false.
		prev1, err := w.RedeemPickup(ctx, &p.RedeemPickupReq{PickupCode: kioskCode, Confirm: false})
		if err != nil || prev1.Base.Code != 0 || prev1.Status != "READY" || prev1.NewlyPicked_ ||
			prev1.OrderNo != "ORD-KIOSK-1" || len(prev1.Items) != 1 || prev1.Items[0].DrugName != "阿莫西林胶囊" || prev1.Items[0].Boxes != 2 {
			t.Fatalf("preview READY mismatch: resp=%+v err=%v", prev1, err)
		}
		var dbStatus string
		if err := db.QueryRowContext(ctx, `SELECT status FROM dispense_orders WHERE order_no='ORD-KIOSK-1'`).Scan(&dbStatus); err != nil || dbStatus != "READY" {
			t.Fatalf("preview mutated status: status=%q err=%v", dbStatus, err)
		}

		// Self-service kiosk first confirm (confirm=true, order_no=nil): transitions READY -> PICKED_UP with newly_picked=true.
		conf1, err := w.RedeemPickup(ctx, &p.RedeemPickupReq{PickupCode: kioskCode, Confirm: true})
		if err != nil || conf1.Base.Code != 0 || conf1.Status != "PICKED_UP" || !conf1.NewlyPicked_ ||
			conf1.OrderNo != "ORD-KIOSK-1" || len(conf1.Items) != 1 || conf1.Items[0].DrugId != 1 || conf1.Items[0].Boxes != 2 {
			t.Fatalf("kiosk first confirm mismatch: resp=%+v err=%v", conf1, err)
		}
		if err := db.QueryRowContext(ctx, `SELECT status FROM dispense_orders WHERE order_no='ORD-KIOSK-1'`).Scan(&dbStatus); err != nil || dbStatus != "PICKED_UP" {
			t.Fatalf("kiosk confirm did not persist PICKED_UP: status=%q err=%v", dbStatus, err)
		}

		// Preview after pickup: returns PICKED_UP, newly_picked=false.
		prev2, err := w.RedeemPickup(ctx, &p.RedeemPickupReq{PickupCode: kioskCode, Confirm: false})
		if err != nil || prev2.Base.Code != 0 || prev2.Status != "PICKED_UP" || prev2.NewlyPicked_ ||
			prev2.OrderNo != "ORD-KIOSK-1" || len(prev2.Items) != 1 {
			t.Fatalf("preview PICKED_UP mismatch: resp=%+v err=%v", prev2, err)
		}

		// Self-service kiosk repeat confirm (confirm=true, order_no=nil): idempotent PICKED_UP with newly_picked=false.
		conf2, err := w.RedeemPickup(ctx, &p.RedeemPickupReq{PickupCode: kioskCode, Confirm: true})
		if err != nil || conf2.Base.Code != 0 || conf2.Status != "PICKED_UP" || conf2.NewlyPicked_ ||
			conf2.OrderNo != "ORD-KIOSK-1" || len(conf2.Items) != 1 {
			t.Fatalf("kiosk repeat confirm mismatch: resp=%+v err=%v", conf2, err)
		}

		// Cancel after pickup must be rejected.
		cancelResp, err := w.CancelDispense(ctx, &p.CancelDispenseReq{OrderNo: "ORD-KIOSK-1"})
		if err != nil || cancelResp.Base.Code != 40001 {
			t.Fatalf("cancel after pickup expected 40001, got resp=%+v err=%v", cancelResp, err)
		}
	})

	t.Run("pharmacy_desk_confirm_with_order_no", func(t *testing.T) {
		// Mismatched order_no returns 40401 and leaves order READY.
		mismatch, err := w.RedeemPickup(ctx, &p.RedeemPickupReq{
			PickupCode: deskCode,
			Confirm:    true,
			OrderNo:    strPtr("ORD-OTHER"),
		})
		if err != nil || mismatch.Base.Code != 40401 {
			t.Fatalf("mismatched order_no expected 40401, got resp=%+v err=%v", mismatch, err)
		}
		var dbStatus string
		if err := db.QueryRowContext(ctx, `SELECT status FROM dispense_orders WHERE order_no='ORD-DESK-1'`).Scan(&dbStatus); err != nil || dbStatus != "READY" {
			t.Fatalf("mismatched order_no mutated status: status=%q err=%v", dbStatus, err)
		}

		// First matching confirm transitions READY -> PICKED_UP with newly_picked=true.
		first, err := w.RedeemPickup(ctx, &p.RedeemPickupReq{
			PickupCode: deskCode,
			Confirm:    true,
			OrderNo:    strPtr("ORD-DESK-1"),
		})
		if err != nil || first.Base.Code != 0 || first.Status != "PICKED_UP" || !first.NewlyPicked_ ||
			first.OrderNo != "ORD-DESK-1" || len(first.Items) != 1 || first.Items[0].DrugName != "阿莫西林胶囊" {
			t.Fatalf("desk first confirm mismatch: resp=%+v err=%v", first, err)
		}
		if err := db.QueryRowContext(ctx, `SELECT status FROM dispense_orders WHERE order_no='ORD-DESK-1'`).Scan(&dbStatus); err != nil || dbStatus != "PICKED_UP" {
			t.Fatalf("desk confirm did not persist PICKED_UP: status=%q err=%v", dbStatus, err)
		}

		// Repeat desk confirm returns 40901 (ErrSessionBusy).
		repeat, err := w.RedeemPickup(ctx, &p.RedeemPickupReq{
			PickupCode: deskCode,
			Confirm:    true,
			OrderNo:    strPtr("ORD-DESK-1"),
		})
		if err != nil || repeat.Base.Code != 40901 {
			t.Fatalf("desk repeat confirm expected 40901, got resp=%+v err=%v", repeat, err)
		}

		// Mismatched order_no on an already picked-up order still returns 40401.
		mismatchAfter, err := w.RedeemPickup(ctx, &p.RedeemPickupReq{
			PickupCode: deskCode,
			Confirm:    true,
			OrderNo:    strPtr("ORD-WRONG"),
		})
		if err != nil || mismatchAfter.Base.Code != 40401 {
			t.Fatalf("mismatched order_no after pickup expected 40401, got resp=%+v err=%v", mismatchAfter, err)
		}
	})
}
