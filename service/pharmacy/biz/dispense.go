package biz

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/dal"
)

type DrugWriter struct {
	db     *sqlx.DB
	syncer contract.DrugCacheSyncer
}

func NewDrugWriter(db *sqlx.DB, syncer contract.DrugCacheSyncer) *DrugWriter {
	return &DrugWriter{db: db, syncer: syncer}
}

const (
	ready     = "READY"
	pickedUp  = "PICKED_UP"
	cancelled = "CANCELLED"
)

// Returning this from the transaction rolls back a read-only replay.
var errReplay = errors.New("already completed")

func writeResult(err error) (*base.BaseResp, error) {
	if err == nil || errors.Is(err, errReplay) {
		return errno.OkBaseResp(), nil
	}
	if errors.Is(err, errno.ErrInvalidParam) || errors.Is(err, errno.ErrNotFound) || errors.Is(err, errno.ErrInsufficientStock) {
		return errno.ToBaseResp(err), nil
	}
	return nil, err
}

func validID(id string) bool {
	return strings.TrimSpace(id) != "" && utf8.ValidString(id) && utf8.RuneCountInString(id) <= 64
}

func validItems(items []*pharmacy.DispenseItem) bool {
	seen := make(map[int64]bool, len(items))
	for _, item := range items {
		if item == nil || item.Boxes < 1 || seen[item.DrugId] {
			return false
		}
		seen[item.DrugId] = true
	}
	return len(items) > 0
}

type stockChange func(context.Context, *sqlx.Tx, int64, int32) error

// Preserve prescription order in the stored JSON and pickup response.
func changeStock(ctx context.Context, tx *sqlx.Tx, items []*pharmacy.DispenseItem, change stockChange) ([]int64, error) {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b *pharmacy.DispenseItem) int { return cmp.Compare(a.DrugId, b.DrugId) })
	ids := make([]int64, len(sorted))
	for i, item := range sorted {
		if err := change(ctx, tx, item.DrugId, item.Boxes); err != nil {
			return nil, err
		}
		ids[i] = item.DrugId
	}
	return ids, nil
}

func (w *DrugWriter) DispenseDrugs(ctx context.Context, req *pharmacy.DispenseDrugsReq) (*pharmacy.DispenseDrugsResp, error) {
	if req == nil || !validID(req.OrderNo) || !validID(req.PrescriptionId) || !validItems(req.Items) {
		return &pharmacy.DispenseDrugsResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	items, err := json.Marshal(req.Items)
	if err != nil {
		return nil, err
	}
	code, err := w.dispense(ctx, req, items)
	b, err := writeResult(err)
	if err != nil {
		return nil, err
	}
	return &pharmacy.DispenseDrugsResp{Base: b, PickupCode: code}, nil
}

func (w *DrugWriter) dispense(ctx context.Context, req *pharmacy.DispenseDrugsReq, items []byte) (string, error) {
	for range 3 {
		code := idgen.NewPickupCode()
		_, err := dal.Write(ctx, w.db, w.syncer, func(tx *sqlx.Tx) ([]int64, error) {
			if err := dal.InsertOrder(ctx, tx, req.OrderNo, req.PrescriptionId, items, code); err != nil {
				return nil, err
			}
			return changeStock(ctx, tx, req.Items, dal.Deduct)
		})
		if err == nil {
			return code, nil
		}
		if !errors.Is(err, dal.ErrDuplicateOrderKey) {
			return "", err
		}
		original, err := dal.ResolveDuplicate(ctx, w.db, req.OrderNo, req.PrescriptionId)
		if errors.Is(err, dal.ErrPickupCodeCollision) {
			continue
		}
		if err != nil {
			return "", err
		}
		switch original.Status {
		case ready, pickedUp:
			return original.Code, nil
		case cancelled:
			return "", errno.ErrInvalidParam.WithMsg("该发药单已取消")
		default:
			return "", errors.New("invalid dispense status")
		}
	}
	return "", errors.New("pickup code collision retry limit reached")
}

func decodeItems(data []byte) ([]*pharmacy.DispenseItem, error) {
	var items []*pharmacy.DispenseItem
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, err
	}
	if !validItems(items) {
		return nil, errors.New("invalid stored dispense items")
	}
	return items, nil
}

func (w *DrugWriter) CancelDispense(ctx context.Context, req *pharmacy.CancelDispenseReq) (*pharmacy.CancelDispenseResp, error) {
	if req == nil || !validID(req.OrderNo) {
		return &pharmacy.CancelDispenseResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	_, err := dal.Write(ctx, w.db, w.syncer, func(tx *sqlx.Tx) ([]int64, error) {
		order, err := dal.LockOrder(ctx, tx, req.OrderNo)
		if err != nil {
			return nil, err
		}
		switch order.Status {
		case cancelled:
			return nil, errReplay
		case pickedUp:
			return nil, errno.ErrInvalidParam.WithMsg("药品已从发药机取出，不可退单")
		case ready:
		default:
			return nil, errors.New("invalid dispense status")
		}
		items, err := decodeItems(order.Items)
		if err != nil {
			return nil, err
		}
		if err := dal.Transition(ctx, tx, req.OrderNo, cancelled); err != nil {
			return nil, err
		}
		return changeStock(ctx, tx, items, dal.Restore)
	})
	b, err := writeResult(err)
	if err != nil {
		return nil, err
	}
	return &pharmacy.CancelDispenseResp{Base: b}, nil
}

func (w *DrugWriter) ConfirmPickup(ctx context.Context, req *pharmacy.ConfirmPickupReq) (*pharmacy.ConfirmPickupResp, error) {
	if req == nil || !validID(req.OrderNo) || strings.TrimSpace(req.PickupCode) == "" {
		return &pharmacy.ConfirmPickupResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	var items []*pharmacy.DispenseItem
	_, err := dal.Write(ctx, w.db, w.syncer, func(tx *sqlx.Tx) ([]int64, error) {
		order, err := dal.LockOrder(ctx, tx, req.OrderNo)
		if err != nil {
			return nil, err
		}
		if order.Code != req.PickupCode {
			return nil, errno.ErrInvalidParam.WithMsg("取药码错误")
		}
		if order.Status == cancelled {
			return nil, errno.ErrInvalidParam.WithMsg("该取药码已退单作废")
		}
		items, err = decodeItems(order.Items)
		if err != nil {
			return nil, err
		}
		switch order.Status {
		case pickedUp:
			return nil, errReplay
		case ready:
			return nil, dal.Transition(ctx, tx, req.OrderNo, pickedUp)
		default:
			return nil, errors.New("invalid dispense status")
		}
	})
	b, err := writeResult(err)
	if err != nil {
		return nil, err
	}
	return &pharmacy.ConfirmPickupResp{Base: b, Items: items}, nil
}
