package biz_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	p "github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/cache"
)

type mockSyncer struct {
	recorded, synced []cache.DrugSnapshot
	fail             error
	tx               *sqlx.Tx
	t                *testing.T
}

func (m *mockSyncer) RecordOutboxInTx(ctx context.Context, tx *sqlx.Tx, d cache.DrugSnapshot) error {
	m.recorded = append(m.recorded, d)
	m.tx = tx
	if _, err := tx.ExecContext(ctx, "INSERT INTO mock_outbox VALUES (?,?)", d.DrugID, d.DataVersion); err != nil {
		return err
	}
	return m.fail
}

func (m *mockSyncer) SyncAfterCommit(ctx context.Context, d cache.DrugSnapshot) {
	if _, err := m.tx.ExecContext(ctx, "SELECT 1"); !errors.Is(err, sql.ErrTxDone) {
		m.t.Errorf("sync before commit: %v", err)
	}
	m.synced = append(m.synced, d)
}

func setup(t *testing.T) (*biz.DrugWriter, sqlmock.Sqlmock, *mockSyncer) {
	t.Helper()
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		db.Close()
	})
	s := &mockSyncer{t: t}
	return biz.NewDrugWriter(sqlx.NewDb(db, "mysql"), s), m, s
}

func request(items ...*p.DispenseItem) *p.DispenseDrugsReq {
	return &p.DispenseDrugsReq{OrderNo: "O", PrescriptionId: "R", Items: items}
}

func TestValidation(t *testing.T) {
	w, _, _ := setup(t)
	item := &p.DispenseItem{DrugId: 1, Boxes: 1}
	badSource := "KIOSK"
	for _, req := range []*p.DispenseDrugsReq{
		nil,
		request(),
		request(nil),
		request(item, item),
		request(&p.DispenseItem{}),
		{OrderNo: " ", PrescriptionId: "R", Items: []*p.DispenseItem{item}},
		{OrderNo: "O", Items: []*p.DispenseItem{item}},
		{OrderNo: "O", PrescriptionId: "R", Items: []*p.DispenseItem{item}, Source: &badSource},
		{OrderNo: "O", PrescriptionId: "R", Items: []*p.DispenseItem{item}, ItemDetails: []*p.DispenseOrderItem{{DrugId: 1, Boxes: 1}, {DrugId: 2, Boxes: 1}}},
		{OrderNo: "O", PrescriptionId: "R", Items: []*p.DispenseItem{item}, ItemDetails: []*p.DispenseOrderItem{nil}},
		{OrderNo: "O", PrescriptionId: "R", Items: []*p.DispenseItem{item}, ItemDetails: []*p.DispenseOrderItem{{DrugId: 2, Boxes: 1}}},
		{OrderNo: "O", PrescriptionId: "R", Items: []*p.DispenseItem{item}, ItemDetails: []*p.DispenseOrderItem{{DrugId: 1, Boxes: 2}}},
	} {
		r, err := w.DispenseDrugs(t.Context(), req)
		if err != nil || r.Base.Code != 40001 {
			t.Fatalf("%v %v", r, err)
		}
	}
	for _, req := range []*p.UpdateDrugStockReq{nil, {Stock: -1}, {Status: 2}} {
		r, err := w.UpdateDrugStock(t.Context(), req)
		if err != nil || r.Base.Code != 40001 {
			t.Fatalf("%v %v", r, err)
		}
	}
}

func TestDeductionRollback(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		code   int32
	}{{"missing", -1, 40001}, {"off sale", 0, 40001}, {"sold out", 1, 40902}} {
		t.Run(tc.name, func(t *testing.T) {
			w, m, s := setup(t)
			m.ExpectBegin()
			m.ExpectExec(`INSERT INTO dispense_orders \(order_no,prescription_id,items_json,item_details_json,pickup_code,status,source,paid_at_ms\) VALUES \(\?,\?,\?,\?,\?,'READY',\?,\?\)`).
				WithArgs("O", "R", `[{"drug_id":2,"boxes":3},{"drug_id":1,"boxes":2}]`, nil, sqlmock.AnyArg(), "ONLINE", sqlmock.AnyArg()).
				WillReturnResult(sqlmock.NewResult(1, 1))
			m.ExpectExec("UPDATE drugs").WithArgs(2, 1, 2).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectExec("UPDATE drugs").WithArgs(3, 2, 3).WillReturnResult(sqlmock.NewResult(0, 0))
			rows := sqlmock.NewRows([]string{"status", "stock"})
			if tc.status >= 0 {
				rows.AddRow(tc.status, 0)
			}
			m.ExpectQuery("SELECT status,stock").WithArgs(2).WillReturnRows(rows)
			m.ExpectRollback()
			req := request(&p.DispenseItem{DrugId: 2, Boxes: 3}, &p.DispenseItem{DrugId: 1, Boxes: 2})
			r, err := w.DispenseDrugs(t.Context(), req)
			if err != nil || r.Base.Code != tc.code || r.PickupCode != "" || len(s.recorded) != 0 || req.Items[0].DrugId != 2 {
				t.Fatalf("%v %v", r, err)
			}
		})
	}
}

func TestDuplicateKeys(t *testing.T) {
	for _, status := range []string{"READY", "PICKED_UP", "CANCELLED", "prescription", "collision"} {
		t.Run(status, func(t *testing.T) {
			w, m, _ := setup(t)
			for attempt := 0; attempt < 2; attempt++ {
				m.ExpectBegin()
				m.ExpectExec(`INSERT INTO dispense_orders \(order_no,prescription_id,items_json,item_details_json,pickup_code,status,source,paid_at_ms\) VALUES \(\?,\?,\?,\?,\?,'READY',\?,\?\)`).
					WithArgs("O", "R", `[{"drug_id":1,"boxes":1}]`, nil, sqlmock.AnyArg(), "ONLINE", sqlmock.AnyArg()).
					WillReturnError(&mysql.MySQLError{Number: 1062})
				m.ExpectRollback()
				rows := sqlmock.NewRows([]string{"pickup_code", "status"})
				if attempt == 1 {
					rows.AddRow("PICK-A", "READY")
				} else if status != "prescription" && status != "collision" {
					rows.AddRow("PICK-A", status)
				}
				m.ExpectQuery("SELECT pickup_code,status FROM dispense_orders").WithArgs("O").WillReturnRows(rows)
				if attempt == 1 || status != "prescription" && status != "collision" {
					break
				}
				m.ExpectQuery("SELECT EXISTS").WithArgs("R").WillReturnRows(sqlmock.NewRows([]string{"found"}).AddRow(status == "prescription"))
				if status == "prescription" {
					break
				}
			}
			r, err := w.DispenseDrugs(t.Context(), request(&p.DispenseItem{DrugId: 1, Boxes: 1}))
			if err != nil {
				t.Fatal(err)
			}
			if status == "CANCELLED" || status == "prescription" {
				if r.Base.Code != 40001 || r.PickupCode != "" {
					t.Fatal(r)
				}
			} else if r.Base.Code != 0 || r.PickupCode != "PICK-A" {
				t.Fatal(r)
			}
		})
	}
}

func TestAdminOutbox(t *testing.T) {
	for _, mode := range []string{"success", "missing", "outbox", "commit"} {
		t.Run(mode, func(t *testing.T) {
			w, m, s := setup(t)
			failure := errors.New("database failure")
			m.ExpectBegin()
			update := m.ExpectExec("UPDATE drugs SET stock=").WithArgs(5, 0, 7)
			if mode == "missing" {
				update.WillReturnResult(sqlmock.NewResult(0, 0))
				m.ExpectRollback()
			} else {
				update.WillReturnResult(sqlmock.NewResult(0, 1))
				m.ExpectQuery("SELECT drug_id").WithArgs(7).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "spec", "price", "stock", "status", "version"}).AddRow(7, "n", "s", 100, 5, 0, 9))
				m.ExpectExec("INSERT INTO mock_outbox").WithArgs(7, 9).WillReturnResult(sqlmock.NewResult(1, 1))
				switch mode {
				case "outbox":
					s.fail = failure
					m.ExpectRollback()
				case "commit":
					m.ExpectCommit().WillReturnError(failure)
				default:
					m.ExpectCommit()
				}
			}
			r, err := w.UpdateDrugStock(t.Context(), &p.UpdateDrugStockReq{DrugId: 7, Stock: 5})
			if mode != "success" && len(s.synced) != 0 {
				t.Fatal("synced failed write")
			}
			switch mode {
			case "missing":
				if err != nil || r.Base.Code != 40401 {
					t.Fatalf("%v %v", r, err)
				}
			case "success":
				want := cache.DrugSnapshot{DrugID: 7, Name: "n", Spec: "s", UnitPriceCents: 100, Stock: 5, DataVersion: 9}
				if err != nil || r.Base.Code != 0 || r.DataVersion != 9 || len(s.synced) != 1 || s.synced[0] != want || s.recorded[0] != want {
					t.Fatalf("%v %v %+v", r, err, s)
				}
			default:
				if !errors.Is(err, failure) {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestTerminalStates(t *testing.T) {
	for _, tc := range []struct {
		status, code string
		want         int32
	}{
		{"", "", 40401}, {"", "PICK", 40401}, {"PICKED_UP", "", 40001}, {"CANCELLED", "", 0}, {"CANCELLED", "PICK", 40001}, {"PICKED_UP", "wrong", 40001}, {"PICKED_UP", "PICK", 0}, {"READY", "PICK", 0},
	} {
		w, m, _ := setup(t)
		m.ExpectBegin()
		rows := sqlmock.NewRows([]string{"pickup_code", "status", "items_json"})
		if tc.status != "" {
			rows.AddRow("PICK", tc.status, `[{"drug_id":2,"boxes":3}]`)
		}
		m.ExpectQuery("SELECT pickup_code,status,items_json .* FOR UPDATE").WithArgs("O").WillReturnRows(rows)
		if tc.status == "READY" {
			m.ExpectExec("UPDATE dispense_orders").WithArgs("PICKED_UP", "O").WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectCommit()
		} else {
			m.ExpectRollback()
		}
		if tc.code == "" {
			r, err := w.CancelDispense(t.Context(), &p.CancelDispenseReq{OrderNo: "O"})
			if err != nil || r.Base.Code != tc.want {
				t.Fatalf("%+v %v %v", tc, r, err)
			}
		} else {
			r, err := w.ConfirmPickup(t.Context(), &p.ConfirmPickupReq{OrderNo: "O", PickupCode: tc.code})
			if err != nil || r.Base.Code != tc.want || tc.want == 0 && (len(r.Items) != 1 || r.Items[0].Boxes != 3) {
				t.Fatalf("%+v %v %v", tc, r, err)
			}
		}
	}
}

func TestCancelRestoresDelistedDrugsInOrder(t *testing.T) {
	w, m, s := setup(t)
	m.ExpectBegin()
	m.ExpectQuery("SELECT pickup_code,status,items_json .* FOR UPDATE").WithArgs("O").
		WillReturnRows(sqlmock.NewRows([]string{"pickup_code", "status", "items_json"}).
			AddRow("PICK", "READY", `[{"drug_id":2,"boxes":3},{"drug_id":1,"boxes":1}]`))
	m.ExpectExec("UPDATE dispense_orders").WithArgs("CANCELLED", "O").WillReturnResult(sqlmock.NewResult(0, 1))
	for _, id := range []int{1, 2} {
		m.ExpectExec("UPDATE drugs SET stock=stock\\+").WithArgs(2*id-1, id).WillReturnResult(sqlmock.NewResult(0, 1))
	}
	for _, id := range []int{1, 2} {
		m.ExpectQuery("SELECT drug_id").WithArgs(id).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "spec", "price", "stock", "status", "version"}).AddRow(id, "n", "s", 100, 5, 0, 9))
	}
	for _, id := range []int{1, 2} {
		m.ExpectExec("INSERT INTO mock_outbox").WithArgs(id, 9).WillReturnResult(sqlmock.NewResult(1, 1))
	}
	m.ExpectCommit()
	r, err := w.CancelDispense(t.Context(), &p.CancelDispenseReq{OrderNo: "O"})
	if err != nil || r.Base.Code != 0 || len(s.synced) != 2 || s.synced[0].DrugID != 1 || s.synced[1].DrugID != 2 {
		t.Fatalf("%v %v %+v", r, err, s)
	}
}

func TestInventoryVersionGuard(t *testing.T) {
	for _, tc := range []struct {
		name string
		want int32
	}{
		{"save", 0}, {"stale", 40901}, {"missing", 40401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, m, s := setup(t)
			version := int64(8)
			m.ExpectBegin()
			update := m.ExpectExec(`UPDATE drugs SET stock=.*WHERE drug_id=\? AND data_version=\?`).WithArgs(0, 0, 7, version)
			if tc.want == 0 {
				update.WillReturnResult(sqlmock.NewResult(0, 1))
				m.ExpectQuery("SELECT drug_id").WithArgs(7).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "spec", "price", "stock", "status", "version"}).AddRow(7, "n", "s", 100, 0, 0, 9))
				m.ExpectExec("INSERT INTO mock_outbox").WithArgs(7, 9).WillReturnResult(sqlmock.NewResult(1, 1))
				m.ExpectCommit()
			} else {
				update.WillReturnResult(sqlmock.NewResult(0, 0))
				rows := sqlmock.NewRows([]string{"data_version"})
				if tc.want == 40901 {
					rows.AddRow(9)
				}
				m.ExpectQuery("SELECT data_version .* FOR UPDATE").WithArgs(7).WillReturnRows(rows)
				m.ExpectRollback()
			}
			r, err := w.UpdateDrugStock(t.Context(), &p.UpdateDrugStockReq{DrugId: 7, DataVersion: &version})
			if err != nil || r.Base.Code != tc.want {
				t.Fatal(r, err)
			}
			if tc.want == 0 {
				if r.DataVersion != 9 || len(s.synced) != 1 || len(s.recorded) != 1 {
					t.Fatal(r, s)
				}
			} else if len(s.synced) != 0 || len(s.recorded) != 0 {
				t.Fatal("stale write changed outbox")
			}
		})
	}
}

func TestCreateDrugValidation(t *testing.T) {
	w, _, s := setup(t)
	longText := strings.Repeat("药", 129)
	invalidUTF8 := string([]byte{0xff, 0xfe})
	for _, req := range []*p.CreateDrugReq{
		nil,
		{DrugId: -1, Name: "阿莫西林", Spec: "0.25g", UnitPriceCents: 100, Stock: 1, Status: 1},
		{DrugId: 1, Name: "   ", Spec: "0.25g", UnitPriceCents: 100, Stock: 1, Status: 1},
		{DrugId: 1, Name: longText, Spec: "0.25g", UnitPriceCents: 100, Stock: 1, Status: 1},
		{DrugId: 1, Name: invalidUTF8, Spec: "0.25g", UnitPriceCents: 100, Stock: 1, Status: 1},
		{DrugId: 1, Name: "阿莫西林", Spec: "", UnitPriceCents: 100, Stock: 1, Status: 1},
		{DrugId: 1, Name: "阿莫西林", Spec: longText, UnitPriceCents: 100, Stock: 1, Status: 1},
		{DrugId: 1, Name: "阿莫西林", Spec: "0.25g", UnitPriceCents: 0, Stock: 1, Status: 1},
		{DrugId: 1, Name: "阿莫西林", Spec: "0.25g", UnitPriceCents: -10, Stock: 1, Status: 1},
		{DrugId: 1, Name: "阿莫西林", Spec: "0.25g", UnitPriceCents: 100, Stock: -1, Status: 1},
		{DrugId: 1, Name: "阿莫西林", Spec: "0.25g", UnitPriceCents: 100, Stock: 1, Status: 2},
		{DrugId: 1, Name: "阿莫西林", Spec: "0.25g", UnitPriceCents: 100, Stock: 1, Status: -1},
	} {
		resp, err := w.CreateDrug(t.Context(), req)
		if err != nil || resp.Base.Code != 40001 || resp.Drug != nil {
			t.Fatalf("invalid create %+v accepted: resp=%+v err=%v", req, resp, err)
		}
	}
	if len(s.recorded) != 0 || len(s.synced) != 0 {
		t.Fatalf("validation failure touched outbox: %+v", s)
	}
}

func TestCreateDrugExplicitAutoDuplicateAndOutbox(t *testing.T) {
	t.Run("explicit_id_and_trim", func(t *testing.T) {
		w, m, s := setup(t)
		m.ExpectBegin()
		m.ExpectExec(`INSERT INTO drugs \(drug_id,name,spec,unit_price_cents,stock,status,data_version\) VALUES \(\?,\?,\?,\?,\?,\?,1\)`).
			WithArgs(int64(42), "阿莫西林胶囊", "0.25g*24粒/盒", int64(1280), int32(20), int32(1)).
			WillReturnResult(sqlmock.NewResult(42, 1))
		m.ExpectQuery(`SELECT COALESCE\(FLOOR\(UNIX_TIMESTAMP\(updated_at\) \* 1000\), 0\) FROM drugs WHERE drug_id=\?`).
			WithArgs(int64(42)).
			WillReturnRows(sqlmock.NewRows([]string{"ms"}).AddRow(int64(1766500001000)))
		m.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=\?`).
			WithArgs(int64(42)).
			WillReturnRows(sqlmock.NewRows([]string{"drug_id", "name", "spec", "unit_price_cents", "stock", "status", "data_version"}).
				AddRow(int64(42), "阿莫西林胶囊", "0.25g*24粒/盒", int64(1280), int32(20), int32(1), int64(1)))
		m.ExpectExec("INSERT INTO mock_outbox").WithArgs(int64(42), int64(1)).WillReturnResult(sqlmock.NewResult(1, 1))
		m.ExpectCommit()

		resp, err := w.CreateDrug(t.Context(), &p.CreateDrugReq{
			DrugId: 42, Name: " 阿莫西林胶囊 ", Spec: " 0.25g*24粒/盒 ", UnitPriceCents: 1280, Stock: 20, Status: 1,
		})
		if err != nil || resp.Base.Code != 0 || resp.Drug == nil {
			t.Fatalf("explicit create failed: resp=%+v err=%v", resp, err)
		}
		wantSnap := cache.DrugSnapshot{
			DrugID: 42, Name: "阿莫西林胶囊", Spec: "0.25g*24粒/盒", UnitPriceCents: 1280, Stock: 20, Status: 1, DataVersion: 1,
		}
		if resp.Drug.DrugId != 42 || resp.Drug.Name != "阿莫西林胶囊" || resp.Drug.Spec != "0.25g*24粒/盒" ||
			resp.Drug.UnitPriceCents != 1280 || resp.Drug.Stock != 20 || resp.Drug.Status != 1 ||
			resp.Drug.DataVersion != 1 || resp.Drug.UpdatedAtMs != 1766500001000 {
			t.Fatalf("unexpected created drug: %+v", resp.Drug)
		}
		if len(s.recorded) != 1 || s.recorded[0] != wantSnap || len(s.synced) != 1 || s.synced[0] != wantSnap {
			t.Fatalf("outbox/sync mismatch: recorded=%+v synced=%+v", s.recorded, s.synced)
		}
	})

	t.Run("auto_id", func(t *testing.T) {
		w, m, s := setup(t)
		m.ExpectBegin()
		m.ExpectQuery(`SELECT COALESCE\(MAX\(drug_id\), 0\) \+ 1 FROM drugs`).
			WillReturnRows(sqlmock.NewRows([]string{"next_id"}).AddRow(int64(101)))
		m.ExpectExec(`INSERT INTO drugs`).
			WithArgs(int64(101), "布洛芬缓释胶囊", "0.3g*20粒/盒", int64(1850), int32(0), int32(0)).
			WillReturnResult(sqlmock.NewResult(101, 1))
		m.ExpectQuery(`SELECT COALESCE\(FLOOR\(UNIX_TIMESTAMP\(updated_at\) \* 1000\), 0\) FROM drugs WHERE drug_id=\?`).
			WithArgs(int64(101)).
			WillReturnRows(sqlmock.NewRows([]string{"ms"}).AddRow(int64(1766500002000)))
		m.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=\?`).
			WithArgs(int64(101)).
			WillReturnRows(sqlmock.NewRows([]string{"drug_id", "name", "spec", "unit_price_cents", "stock", "status", "data_version"}).
				AddRow(int64(101), "布洛芬缓释胶囊", "0.3g*20粒/盒", int64(1850), int32(0), int32(0), int64(1)))
		m.ExpectExec("INSERT INTO mock_outbox").WithArgs(int64(101), int64(1)).WillReturnResult(sqlmock.NewResult(1, 1))
		m.ExpectCommit()

		resp, err := w.CreateDrug(t.Context(), &p.CreateDrugReq{
			DrugId: 0, Name: "布洛芬缓释胶囊", Spec: "0.3g*20粒/盒", UnitPriceCents: 1850, Stock: 0, Status: 0,
		})
		if err != nil || resp.Base.Code != 0 || resp.Drug == nil || resp.Drug.DrugId != 101 || resp.Drug.DataVersion != 1 {
			t.Fatalf("auto id create failed: resp=%+v err=%v", resp, err)
		}
		if len(s.recorded) != 1 || len(s.synced) != 1 || s.synced[0].DrugID != 101 {
			t.Fatalf("outbox/sync mismatch: recorded=%+v synced=%+v", s.recorded, s.synced)
		}
	})

	t.Run("duplicate_40901", func(t *testing.T) {
		w, m, s := setup(t)
		m.ExpectBegin()
		m.ExpectExec(`INSERT INTO drugs`).
			WithArgs(int64(7), "阿莫西林胶囊", "0.25g*24粒/盒", int64(1280), int32(10), int32(1)).
			WillReturnError(&mysql.MySQLError{Number: 1062, Message: "Duplicate entry"})
		m.ExpectRollback()

		resp, err := w.CreateDrug(t.Context(), &p.CreateDrugReq{
			DrugId: 7, Name: "阿莫西林胶囊", Spec: "0.25g*24粒/盒", UnitPriceCents: 1280, Stock: 10, Status: 1,
		})
		if err != nil || resp.Base.Code != 40901 || resp.Drug != nil {
			t.Fatalf("duplicate create expected 40901, got resp=%+v err=%v", resp, err)
		}
		if len(s.recorded) != 0 || len(s.synced) != 0 {
			t.Fatalf("duplicate create touched outbox: %+v", s)
		}
	})

	for _, mode := range []string{"outbox_fail", "commit_fail"} {
		t.Run(mode, func(t *testing.T) {
			w, m, s := setup(t)
			failure := errors.New("tx failure")
			m.ExpectBegin()
			m.ExpectExec(`INSERT INTO drugs`).
				WithArgs(int64(50), "对乙酰氨基酚片", "0.5g*10片", int64(600), int32(5), int32(1)).
				WillReturnResult(sqlmock.NewResult(50, 1))
			m.ExpectQuery(`SELECT COALESCE\(FLOOR\(UNIX_TIMESTAMP\(updated_at\) \* 1000\), 0\) FROM drugs WHERE drug_id=\?`).
				WithArgs(int64(50)).
				WillReturnRows(sqlmock.NewRows([]string{"ms"}).AddRow(int64(1766500003000)))
			m.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=\?`).
				WithArgs(int64(50)).
				WillReturnRows(sqlmock.NewRows([]string{"drug_id", "name", "spec", "unit_price_cents", "stock", "status", "data_version"}).
					AddRow(int64(50), "对乙酰氨基酚片", "0.5g*10片", int64(600), int32(5), int32(1), int64(1)))
			m.ExpectExec("INSERT INTO mock_outbox").WithArgs(int64(50), int64(1)).WillReturnResult(sqlmock.NewResult(1, 1))
			if mode == "outbox_fail" {
				s.fail = failure
				m.ExpectRollback()
			} else {
				m.ExpectCommit().WillReturnError(failure)
			}

			resp, err := w.CreateDrug(t.Context(), &p.CreateDrugReq{
				DrugId: 50, Name: "对乙酰氨基酚片", Spec: "0.5g*10片", UnitPriceCents: 600, Stock: 5, Status: 1,
			})
			if !errors.Is(err, failure) || resp != nil || len(s.synced) != 0 {
				t.Fatalf("%s expected error without sync: resp=%+v err=%v synced=%+v", mode, resp, err, s.synced)
			}
		})
	}
}

func TestUpdateDrugValidationAndEmptyPatch(t *testing.T) {
	w, _, s := setup(t)
	blank := "   "
	longText := strings.Repeat("规", 129)
	badPrice := int64(0)
	negStock := int32(-1)
	badStatus := int32(2)
	badVer := int64(0)
	goodVer := int64(1)
	for _, req := range []*p.UpdateDrugReq{
		nil,
		{DrugId: 0, Name: &longText},
		{DrugId: -1, Stock: &negStock},
		{DrugId: 1}, // empty patch
		{DrugId: 1, DataVersion: &goodVer}, // empty patch with version
		{DrugId: 1, DataVersion: &badVer, Spec: &blank},
		{DrugId: 1, Name: &blank},
		{DrugId: 1, Name: &longText},
		{DrugId: 1, Spec: &blank},
		{DrugId: 1, Spec: &longText},
		{DrugId: 1, UnitPriceCents: &badPrice},
		{DrugId: 1, Stock: &negStock},
		{DrugId: 1, Status: &badStatus},
	} {
		resp, err := w.UpdateDrug(t.Context(), req)
		if err != nil || resp.Base.Code != 40001 || resp.Drug != nil {
			t.Fatalf("invalid update %+v accepted: resp=%+v err=%v", req, resp, err)
		}
	}
	if len(s.recorded) != 0 || len(s.synced) != 0 {
		t.Fatalf("invalid update touched outbox: %+v", s)
	}
}

func TestUpdateDrugPatchRenameAndConflicts(t *testing.T) {
	cols := []string{"drug_id", "name", "spec", "unit_price_cents", "stock", "status", "data_version"}

	t.Run("partial_patch", func(t *testing.T) {
		w, m, s := setup(t)
		newPrice := int64(1500)
		newStatus := int32(0)
		m.ExpectBegin()
		m.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=\? FOR UPDATE`).
			WithArgs(int64(7)).
			WillReturnRows(sqlmock.NewRows(cols).AddRow(int64(7), "阿莫西林胶囊", "0.25g*24粒/盒", int64(1280), int32(15), int32(1), int64(3)))
		m.ExpectExec(`UPDATE drugs SET name=\?,spec=\?,unit_price_cents=\?,stock=\?,status=\?,data_version=data_version\+1 WHERE drug_id=\? AND data_version=\?`).
			WithArgs("阿莫西林胶囊", "0.25g*24粒/盒", int64(1500), int32(15), int32(0), int64(7), int64(3)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		m.ExpectQuery(`SELECT COALESCE\(FLOOR\(UNIX_TIMESTAMP\(updated_at\) \* 1000\), 0\) FROM drugs WHERE drug_id=\?`).
			WithArgs(int64(7)).
			WillReturnRows(sqlmock.NewRows([]string{"ms"}).AddRow(int64(1766500010000)))
		m.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=\?`).
			WithArgs(int64(7)).
			WillReturnRows(sqlmock.NewRows(cols).AddRow(int64(7), "阿莫西林胶囊", "0.25g*24粒/盒", int64(1500), int32(15), int32(0), int64(4)))
		m.ExpectExec("INSERT INTO mock_outbox").WithArgs(int64(7), int64(4)).WillReturnResult(sqlmock.NewResult(1, 1))
		m.ExpectCommit()

		resp, err := w.UpdateDrug(t.Context(), &p.UpdateDrugReq{
			DrugId: 7, UnitPriceCents: &newPrice, Status: &newStatus,
		})
		if err != nil || resp.Base.Code != 0 || resp.Drug == nil {
			t.Fatalf("partial patch failed: resp=%+v err=%v", resp, err)
		}
		if resp.Drug.Name != "阿莫西林胶囊" || resp.Drug.Spec != "0.25g*24粒/盒" || resp.Drug.UnitPriceCents != 1500 ||
			resp.Drug.Stock != 15 || resp.Drug.Status != 0 || resp.Drug.DataVersion != 4 || resp.Drug.UpdatedAtMs != 1766500010000 {
			t.Fatalf("partial patch result mismatch: %+v", resp.Drug)
		}
		if len(s.recorded) != 1 || len(s.synced) != 1 || s.synced[0].DataVersion != 4 || s.synced[0].UnitPriceCents != 1500 {
			t.Fatalf("outbox/sync mismatch: recorded=%+v synced=%+v", s.recorded, s.synced)
		}
	})

	t.Run("rename_with_version", func(t *testing.T) {
		w, m, s := setup(t)
		newName := " 阿莫西林克拉维酸钾片 "
		newSpec := " 0.375g*12片/盒 "
		newStock := int32(30)
		ver := int64(4)
		m.ExpectBegin()
		m.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=\? FOR UPDATE`).
			WithArgs(int64(7)).
			WillReturnRows(sqlmock.NewRows(cols).AddRow(int64(7), "阿莫西林胶囊", "0.25g*24粒/盒", int64(1500), int32(15), int32(1), int64(4)))
		m.ExpectExec(`UPDATE drugs SET name=\?,spec=\?,unit_price_cents=\?,stock=\?,status=\?,data_version=data_version\+1 WHERE drug_id=\? AND data_version=\?`).
			WithArgs("阿莫西林克拉维酸钾片", "0.375g*12片/盒", int64(1500), int32(30), int32(1), int64(7), int64(4)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		m.ExpectQuery(`SELECT COALESCE\(FLOOR\(UNIX_TIMESTAMP\(updated_at\) \* 1000\), 0\) FROM drugs WHERE drug_id=\?`).
			WithArgs(int64(7)).
			WillReturnRows(sqlmock.NewRows([]string{"ms"}).AddRow(int64(1766500020000)))
		m.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=\?`).
			WithArgs(int64(7)).
			WillReturnRows(sqlmock.NewRows(cols).AddRow(int64(7), "阿莫西林克拉维酸钾片", "0.375g*12片/盒", int64(1500), int32(30), int32(1), int64(5)))
		m.ExpectExec("INSERT INTO mock_outbox").WithArgs(int64(7), int64(5)).WillReturnResult(sqlmock.NewResult(1, 1))
		m.ExpectCommit()

		resp, err := w.UpdateDrug(t.Context(), &p.UpdateDrugReq{
			DrugId: 7, Name: &newName, Spec: &newSpec, Stock: &newStock, DataVersion: &ver,
		})
		if err != nil || resp.Base.Code != 0 || resp.Drug == nil {
			t.Fatalf("rename failed: resp=%+v err=%v", resp, err)
		}
		if resp.Drug.Name != "阿莫西林克拉维酸钾片" || resp.Drug.Spec != "0.375g*12片/盒" ||
			resp.Drug.Stock != 30 || resp.Drug.DataVersion != 5 {
			t.Fatalf("rename result mismatch: %+v", resp.Drug)
		}
		if len(s.synced) != 1 || s.synced[0].Name != "阿莫西林克拉维酸钾片" || s.synced[0].DataVersion != 5 {
			t.Fatalf("rename sync mismatch: %+v", s.synced)
		}
	})

	t.Run("missing_40401", func(t *testing.T) {
		w, m, s := setup(t)
		newName := "新药名"
		m.ExpectBegin()
		m.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=\? FOR UPDATE`).
			WithArgs(int64(999)).
			WillReturnRows(sqlmock.NewRows(cols))
		m.ExpectRollback()

		resp, err := w.UpdateDrug(t.Context(), &p.UpdateDrugReq{DrugId: 999, Name: &newName})
		if err != nil || resp.Base.Code != 40401 || resp.Drug != nil {
			t.Fatalf("missing drug expected 40401, got resp=%+v err=%v", resp, err)
		}
		if len(s.recorded) != 0 || len(s.synced) != 0 {
			t.Fatalf("missing drug touched outbox: %+v", s)
		}
	})

	t.Run("version_conflict_40901", func(t *testing.T) {
		w, m, s := setup(t)
		newName := "新药名"
		staleVer := int64(2)
		m.ExpectBegin()
		m.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=\? FOR UPDATE`).
			WithArgs(int64(7)).
			WillReturnRows(sqlmock.NewRows(cols).AddRow(int64(7), "阿莫西林胶囊", "0.25g*24粒/盒", int64(1280), int32(15), int32(1), int64(5)))
		m.ExpectRollback()

		resp, err := w.UpdateDrug(t.Context(), &p.UpdateDrugReq{DrugId: 7, Name: &newName, DataVersion: &staleVer})
		if err != nil || resp.Base.Code != 40901 || resp.Drug != nil {
			t.Fatalf("version conflict expected 40901, got resp=%+v err=%v", resp, err)
		}
		if len(s.recorded) != 0 || len(s.synced) != 0 {
			t.Fatalf("version conflict touched outbox: %+v", s)
		}
	})

	t.Run("duplicate_name_40901", func(t *testing.T) {
		w, m, s := setup(t)
		dupName := "已存在药品名"
		m.ExpectBegin()
		m.ExpectQuery(`SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=\? FOR UPDATE`).
			WithArgs(int64(7)).
			WillReturnRows(sqlmock.NewRows(cols).AddRow(int64(7), "阿莫西林胶囊", "0.25g*24粒/盒", int64(1280), int32(15), int32(1), int64(5)))
		m.ExpectExec(`UPDATE drugs SET name=\?,spec=\?,unit_price_cents=\?,stock=\?,status=\?,data_version=data_version\+1 WHERE drug_id=\? AND data_version=\?`).
			WithArgs(dupName, "0.25g*24粒/盒", int64(1280), int32(15), int32(1), int64(7), int64(5)).
			WillReturnError(&mysql.MySQLError{Number: 1062, Message: "Duplicate entry"})
		m.ExpectRollback()

		resp, err := w.UpdateDrug(t.Context(), &p.UpdateDrugReq{DrugId: 7, Name: &dupName})
		if err != nil || resp.Base.Code != 40901 || resp.Drug != nil {
			t.Fatalf("duplicate name expected 40901, got resp=%+v err=%v", resp, err)
		}
		if len(s.recorded) != 0 || len(s.synced) != 0 {
			t.Fatalf("duplicate name touched outbox: %+v", s)
		}
	})
}

func TestDispenseOrderInsertSQLMockMetadata(t *testing.T) {
	w, m, s := setup(t)
	source := "OUTPATIENT"
	paidAt := int64(1766501234567)
	details := []*p.DispenseOrderItem{
		{
			DrugId:         2,
			DrugName:       "布洛芬缓释胶囊",
			Spec:           "0.3g*20粒/盒",
			Boxes:          2,
			UnitPriceCents: 1850,
			Dosage:         "1粒",
			Frequency:      "每日2次",
			Duration:       "3天",
		},
	}
	wantDetailsJSON := `[{"drug_id":2,"drug_name":"布洛芬缓释胶囊","spec":"0.3g*20粒/盒","boxes":2,"unit_price_cents":1850,"dosage":"1粒","frequency":"每日2次","duration":"3天"}]`

	m.ExpectBegin()
	m.ExpectExec(`INSERT INTO dispense_orders \(order_no,prescription_id,items_json,item_details_json,pickup_code,status,source,paid_at_ms\) VALUES \(\?,\?,\?,\?,\?,'READY',\?,\?\)`).
		WithArgs("ORD-META-1", "RX-META-1", `[{"drug_id":2,"boxes":2}]`, wantDetailsJSON, sqlmock.AnyArg(), source, paidAt).
		WillReturnResult(sqlmock.NewResult(1, 1))
	m.ExpectExec("UPDATE drugs").WithArgs(2, 2, 2).WillReturnResult(sqlmock.NewResult(0, 1))
	m.ExpectQuery("SELECT drug_id").WithArgs(2).WillReturnRows(
		sqlmock.NewRows([]string{"id", "name", "spec", "price", "stock", "status", "version"}).
			AddRow(2, "布洛芬缓释胶囊", "0.3g*20粒/盒", 1850, 8, 1, 2),
	)
	m.ExpectExec("INSERT INTO mock_outbox").WithArgs(2, 2).WillReturnResult(sqlmock.NewResult(1, 1))
	m.ExpectCommit()

	resp, err := w.DispenseDrugs(t.Context(), &p.DispenseDrugsReq{
		OrderNo:        "ORD-META-1",
		PrescriptionId: "RX-META-1",
		Items:          []*p.DispenseItem{{DrugId: 2, Boxes: 2}},
		Source:         &source,
		PaidAtMs:       &paidAt,
		ItemDetails:    details,
	})
	if err != nil || resp.Base.Code != 0 || resp.PickupCode == "" {
		t.Fatalf("DispenseDrugs failed: resp=%+v err=%v", resp, err)
	}
	if len(s.recorded) != 1 || len(s.synced) != 1 || s.synced[0].DrugID != 2 || s.synced[0].Stock != 8 {
		t.Fatalf("outbox/sync mismatch: recorded=%+v synced=%+v", s.recorded, s.synced)
	}
}
