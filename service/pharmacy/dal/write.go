// Package dal implements pharmacy writes against InnoDB.
package dal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

// DrugRow holds the columns read from the drugs table after a stock mutation.
type DrugRow struct {
	DrugID         int64
	Name           string
	Spec           string
	UnitPriceCents int64
	Stock          int32
	Status         int32
	DataVersion    int64
}

func LoadDrugs(ctx context.Context, tx *sqlx.Tx, ids []int64) ([]DrugRow, error) {
	rows := make([]DrugRow, len(ids))
	for i, id := range ids {
		d := &rows[i]
		err := tx.QueryRowContext(ctx, `SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=?`, id).
			Scan(&d.DrugID, &d.Name, &d.Spec, &d.UnitPriceCents, &d.Stock, &d.Status, &d.DataVersion)
		if err != nil {
			return nil, err
		}
	}
	return rows, nil
}

func affected(result sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func isDuplicate(tx *sqlx.Tx, err error) bool {
	if err == nil {
		return false
	}
	if e, ok := errors.AsType[*mysql.MySQLError](err); ok && e.Number == 1062 {
		return true
	}
	return tx.DriverName() == "sqlite3" && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func forUpdate(tx *sqlx.Tx) string {
	if tx.DriverName() == "sqlite3" {
		return ""
	}
	return " FOR UPDATE"
}

// DrugPatch holds optional field mutations for admin drug editing.
type DrugPatch struct {
	Name            *string
	Spec            *string
	UnitPriceCents  *int64
	Stock           *int32
	Status          *int32
	ExpectedVersion *int64
}

func LoadUpdatedAtMs(ctx context.Context, tx *sqlx.Tx, id int64) (int64, error) {
	query := "SELECT COALESCE(FLOOR(UNIX_TIMESTAMP(updated_at) * 1000), 0) FROM drugs WHERE drug_id=?"
	if tx.DriverName() == "sqlite3" {
		query = "SELECT COALESCE(CAST(strftime('%s', updated_at) AS INTEGER) * 1000, 0) FROM drugs WHERE drug_id=?"
	}
	var ms int64
	if err := tx.QueryRowContext(ctx, query, id).Scan(&ms); err != nil {
		return 0, err
	}
	return ms, nil
}

func CreateDrug(ctx context.Context, tx *sqlx.Tx, id int64, name, spec string, price int64, stock, status int32) (int64, error) {
	if id == 0 {
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(drug_id), 0) + 1 FROM drugs").Scan(&id); err != nil {
			return 0, err
		}
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO drugs (drug_id,name,spec,unit_price_cents,stock,status,data_version) VALUES (?,?,?,?,?,?,1)`,
		id, name, spec, price, stock, status,
	)
	if isDuplicate(tx, err) {
		return 0, errno.ErrSessionBusy.WithMsg("药品编号或名称已存在")
	}
	if err != nil {
		return 0, err
	}
	return id, nil
}

func UpdateDrug(ctx context.Context, tx *sqlx.Tx, id int64, patch DrugPatch) error {
	var cur DrugRow
	err := tx.QueryRowContext(ctx,
		"SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=?"+forUpdate(tx), //nolint:gosec // G202: static SQL lock suffix.
		id,
	).Scan(&cur.DrugID, &cur.Name, &cur.Spec, &cur.UnitPriceCents, &cur.Stock, &cur.Status, &cur.DataVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return errno.ErrNotFound
	}
	if err != nil {
		return err
	}
	if patch.ExpectedVersion != nil && cur.DataVersion != *patch.ExpectedVersion {
		return errno.ErrSessionBusy.WithMsg("药品数据已变动，请刷新后重新核对")
	}
	if patch.Name != nil {
		cur.Name = *patch.Name
	}
	if patch.Spec != nil {
		cur.Spec = *patch.Spec
	}
	if patch.UnitPriceCents != nil {
		cur.UnitPriceCents = *patch.UnitPriceCents
	}
	if patch.Stock != nil {
		cur.Stock = *patch.Stock
	}
	if patch.Status != nil {
		cur.Status = *patch.Status
	}
	n, err := affected(tx.ExecContext(ctx,
		`UPDATE drugs SET name=?,spec=?,unit_price_cents=?,stock=?,status=?,data_version=data_version+1 WHERE drug_id=? AND data_version=?`,
		cur.Name, cur.Spec, cur.UnitPriceCents, cur.Stock, cur.Status, id, cur.DataVersion,
	))
	if isDuplicate(tx, err) {
		return errno.ErrSessionBusy.WithMsg("药品名称已存在")
	}
	if err != nil {
		return err
	}
	if n != 1 {
		return errno.ErrSessionBusy.WithMsg("药品数据已变动，请刷新后重新核对")
	}
	return nil
}

func SetStock(ctx context.Context, tx *sqlx.Tx, id int64, stock, status int32, expectedVersion *int64) error {
	// Existing operations clients may omit the precondition. Workstation
	// updates always compare the version read by the doctor.
	if expectedVersion != nil {
		n, err := affected(tx.ExecContext(ctx, `UPDATE drugs SET stock=?,status=?,data_version=data_version+1 WHERE drug_id=? AND data_version=?`, stock, status, id, *expectedVersion))
		if err != nil || n == 1 {
			return err
		}
		var current int64
		err = tx.QueryRowContext(ctx, "SELECT data_version FROM drugs WHERE drug_id=?"+forUpdate(tx), id).Scan(&current) //nolint:gosec // G202: static SQL lock suffix.
		if errors.Is(err, sql.ErrNoRows) {
			return errno.ErrNotFound
		}
		if err != nil {
			return err
		}
		return errno.ErrSessionBusy.WithMsg("库存已变动，请刷新后重新核对")
	}
	n, err := affected(tx.ExecContext(ctx, `UPDATE drugs SET stock=?,status=?,data_version=data_version+1 WHERE drug_id=?`, stock, status, id))
	if err == nil && n == 0 {
		return errno.ErrNotFound
	}
	return err
}

func Deduct(ctx context.Context, tx *sqlx.Tx, id int64, boxes int32) error {
	n, err := affected(tx.ExecContext(ctx, `UPDATE drugs SET stock=stock-?,data_version=data_version+1 WHERE drug_id=? AND stock>=? AND status=1`, boxes, id, boxes))
	if err != nil || n > 0 {
		return err
	}
	var status, stock int32
	query := "SELECT status,stock FROM drugs WHERE drug_id=? FOR UPDATE"
	if tx.DriverName() == "sqlite3" {
		query = "SELECT status,stock FROM drugs WHERE drug_id=?"
	}
	err = tx.QueryRowContext(ctx, query, id).Scan(&status, &stock)
	if errors.Is(err, sql.ErrNoRows) {
		return errno.ErrInvalidParam
	}
	if err != nil {
		return err
	}
	if status != 1 {
		return errno.ErrInvalidParam
	}
	if stock < boxes {
		return errno.ErrInsufficientStock
	}
	return fmt.Errorf("drug %d stock changed during deduction", id)
}

func Restore(ctx context.Context, tx *sqlx.Tx, id int64, boxes int32) error {
	n, err := affected(tx.ExecContext(ctx, `UPDATE drugs SET stock=stock+?,data_version=data_version+1 WHERE drug_id=?`, boxes, id))
	if err == nil && n == 0 {
		return fmt.Errorf("cannot restore missing drug %d", id)
	}
	return err
}

var (
	ErrDuplicateOrderKey   = errors.New("duplicate dispense order key")
	ErrPickupCodeCollision = errors.New("pickup code already in use")
)

func InsertOrder(ctx context.Context, tx *sqlx.Tx, no, rx string, items, itemDetails []byte, code, source string, paidAtMs int64) error {
	var details any
	if len(itemDetails) > 0 {
		details = string(itemDetails)
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO dispense_orders (order_no,prescription_id,items_json,item_details_json,pickup_code,status,source,paid_at_ms) VALUES (?,?,?,?,?,'READY',?,?)`,
		no, rx, string(items), details, code, source, paidAtMs,
	)
	if e, ok := errors.AsType[*mysql.MySQLError](err); ok && e.Number == 1062 {
		return ErrDuplicateOrderKey
	}
	if tx.DriverName() == "sqlite3" && err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrDuplicateOrderKey
	}
	return err
}

type Order struct {
	Code, Status string
	Items        []byte
}

// PickupOrder holds the pharmacy-owned dispense record used by pickup kiosks and pharmacy desks.
type PickupOrder struct {
	OrderNo     string
	Code        string
	Status      string
	Source      string
	PaidAtMs    int64
	Items       []byte
	ItemDetails []byte
}

func LockOrder(ctx context.Context, tx *sqlx.Tx, no string) (Order, error) {
	var o Order
	query := `SELECT pickup_code,status,items_json FROM dispense_orders WHERE order_no=? FOR UPDATE`
	if tx.DriverName() == "sqlite3" {
		query = `SELECT pickup_code,status,items_json FROM dispense_orders WHERE order_no=?`
	}
	err := tx.QueryRowContext(ctx, query, no).Scan(&o.Code, &o.Status, &o.Items)
	if errors.Is(err, sql.ErrNoRows) {
		return o, errno.ErrNotFound
	}
	return o, err
}

func LoadOrderByCode(ctx context.Context, db *sqlx.DB, code string) (PickupOrder, error) {
	var o PickupOrder
	var details sql.NullString
	err := db.QueryRowContext(ctx,
		`SELECT order_no,pickup_code,status,source,paid_at_ms,items_json,item_details_json FROM dispense_orders WHERE pickup_code=?`,
		code,
	).Scan(&o.OrderNo, &o.Code, &o.Status, &o.Source, &o.PaidAtMs, &o.Items, &details)
	if errors.Is(err, sql.ErrNoRows) {
		return o, errno.ErrNotFound
	}
	if err != nil {
		return o, err
	}
	if details.Valid {
		o.ItemDetails = []byte(details.String)
	}
	return o, nil
}

func LockOrderByCode(ctx context.Context, tx *sqlx.Tx, code string) (PickupOrder, error) {
	var o PickupOrder
	var details sql.NullString
	query := "SELECT order_no,pickup_code,status,source,paid_at_ms,items_json,item_details_json FROM dispense_orders WHERE pickup_code=?" + forUpdate(tx) //nolint:gosec // G202: static SQL lock suffix.
	err := tx.QueryRowContext(ctx, query, code).Scan(&o.OrderNo, &o.Code, &o.Status, &o.Source, &o.PaidAtMs, &o.Items, &details)
	if errors.Is(err, sql.ErrNoRows) {
		return o, errno.ErrNotFound
	}
	if err != nil {
		return o, err
	}
	if details.Valid {
		o.ItemDetails = []byte(details.String)
	}
	return o, nil
}

func ListReadyOrders(ctx context.Context, tx *sqlx.Tx, limit, offset int32) ([]PickupOrder, int64, error) {
	var total int64
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM dispense_orders WHERE status='READY' AND source<>'INPATIENT'").Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT order_no,source,paid_at_ms,items_json,item_details_json
		FROM dispense_orders WHERE status='READY' AND source<>'INPATIENT'
		ORDER BY paid_at_ms, order_no LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]PickupOrder, 0)
	for rows.Next() {
		var o PickupOrder
		var details sql.NullString
		if err := rows.Scan(&o.OrderNo, &o.Source, &o.PaidAtMs, &o.Items, &details); err != nil {
			return nil, 0, err
		}
		if details.Valid {
			o.ItemDetails = []byte(details.String)
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func LookupDrugMeta(ctx context.Context, q sqlx.QueryerContext, ids []int64) (map[int64]DrugRow, error) {
	out := make(map[int64]DrugRow, len(ids))
	for _, id := range ids {
		if _, ok := out[id]; ok {
			continue
		}
		var d DrugRow
		err := q.QueryRowxContext(ctx, `SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=?`, id).
			Scan(&d.DrugID, &d.Name, &d.Spec, &d.UnitPriceCents, &d.Stock, &d.Status, &d.DataVersion)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[id] = d
	}
	return out, nil
}

// ResolveDuplicate runs after rollback. A missing order and prescription
// means only the randomly generated pickup code collided.
func ResolveDuplicate(ctx context.Context, db *sqlx.DB, no, rx string) (Order, error) {
	var o Order
	err := db.QueryRowContext(ctx, "SELECT pickup_code,status FROM dispense_orders WHERE order_no=?", no).Scan(&o.Code, &o.Status)
	if !errors.Is(err, sql.ErrNoRows) {
		return o, err
	}
	var exists bool
	err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM dispense_orders WHERE prescription_id=?)", rx).Scan(&exists)
	if err != nil {
		return o, err
	}
	if exists {
		return o, errno.ErrInvalidParam.WithMsg("该处方已生成发药单")
	}
	return o, ErrPickupCodeCollision
}

func Transition(ctx context.Context, tx *sqlx.Tx, no, status string) error {
	n, err := affected(tx.ExecContext(ctx, `UPDATE dispense_orders SET status=? WHERE order_no=? AND status='READY'`, status, no))
	if err == nil && n != 1 {
		return errors.New("locked order is no longer ready")
	}
	return err
}
