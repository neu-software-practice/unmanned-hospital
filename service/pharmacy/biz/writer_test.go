package biz_test

import (
	"context"
	"database/sql"
	"errors"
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
	for _, req := range []*p.DispenseDrugsReq{nil, request(), request(nil), request(item, item), request(&p.DispenseItem{}), {OrderNo: " ", PrescriptionId: "R", Items: []*p.DispenseItem{item}}, {OrderNo: "O", Items: []*p.DispenseItem{item}}} {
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
			m.ExpectExec("INSERT INTO dispense_orders").WillReturnResult(sqlmock.NewResult(1, 1))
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
				m.ExpectExec("INSERT INTO dispense_orders").WillReturnError(&mysql.MySQLError{Number: 1062})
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
