// Package dal implements pharmacy writes against InnoDB.
package dal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

// Write records snapshots for every changed drug before committing. The callback
// returns the affected IDs in lock order, or nil for a state-only transition.
func Write(ctx context.Context, db *sqlx.DB, syncer contract.DrugCacheSyncer, mutate func(*sqlx.Tx) ([]int64, error)) ([]contract.DrugSnapshot, error) {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	ids, err := mutate(tx)
	if err != nil {
		return nil, err
	}
	snaps := make([]contract.DrugSnapshot, len(ids))
	for i, id := range ids {
		d := &snaps[i]
		err = tx.QueryRowContext(ctx, `SELECT drug_id,name,spec,unit_price_cents,stock,status,data_version FROM drugs WHERE drug_id=?`, id).
			Scan(&d.DrugID, &d.Name, &d.Spec, &d.UnitPriceCents, &d.Stock, &d.Status, &d.DataVersion)
		if err != nil {
			return nil, err
		}
	}
	for _, d := range snaps {
		if err = syncer.RecordOutboxInTx(ctx, tx, d); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	for _, d := range snaps {
		syncer.SyncAfterCommit(ctx, d)
	}
	return snaps, nil
}

func affected(result sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func SetStock(ctx context.Context, tx *sqlx.Tx, id int64, stock, status int32) error {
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
	err = tx.QueryRowContext(ctx, "SELECT status,stock FROM drugs WHERE drug_id=? FOR UPDATE", id).Scan(&status, &stock)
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

func InsertOrder(ctx context.Context, tx *sqlx.Tx, no, rx string, items []byte, code string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO dispense_orders (order_no,prescription_id,items_json,pickup_code,status) VALUES (?,?,?,?,'READY')`, no, rx, items, code)
	if e, ok := errors.AsType[*mysql.MySQLError](err); ok && e.Number == 1062 {
		return ErrDuplicateOrderKey
	}
	return err
}

type Order struct {
	Code, Status string
	Items        []byte
}

func LockOrder(ctx context.Context, tx *sqlx.Tx, no string) (Order, error) {
	var o Order
	err := tx.QueryRowContext(ctx, `SELECT pickup_code,status,items_json FROM dispense_orders WHERE order_no=? FOR UPDATE`, no).Scan(&o.Code, &o.Status, &o.Items)
	if errors.Is(err, sql.ErrNoRows) {
		return o, errno.ErrNotFound
	}
	return o, err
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
