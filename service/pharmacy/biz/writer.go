package biz

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/cache"
	"github.com/neu-software-practice/unmanned-hospital/service/pharmacy/dal"
)

type DrugWriter struct {
	db     *sqlx.DB
	syncer cache.DrugCacheSyncer
}

func NewDrugWriter(db *sqlx.DB, syncer cache.DrugCacheSyncer) *DrugWriter {
	return &DrugWriter{db: db, syncer: syncer}
}

// writeTx executes a transactional mutation, records outbox snapshots for any
// changed drugs before commit, and triggers best-effort Redis sync after commit.
func (w *DrugWriter) writeTx(ctx context.Context, mutate func(*sqlx.Tx) ([]int64, bool, error)) ([]cache.DrugSnapshot, error) {
	tx, err := w.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	ids, commit, err := mutate(tx)
	if err != nil || !commit {
		return nil, err
	}
	rows, err := dal.LoadDrugs(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	snaps := make([]cache.DrugSnapshot, len(rows))
	for i, r := range rows {
		snaps[i] = cache.DrugSnapshot{
			DrugID:         r.DrugID,
			Name:           r.Name,
			Spec:           r.Spec,
			UnitPriceCents: r.UnitPriceCents,
			Stock:          r.Stock,
			Status:         r.Status,
			DataVersion:    r.DataVersion,
		}
		if err = w.syncer.RecordOutboxInTx(ctx, tx, snaps[i]); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	for _, d := range snaps {
		w.syncer.SyncAfterCommit(ctx, d)
	}
	return snaps, nil
}

const (
	ready     = "READY"
	pickedUp  = "PICKED_UP"
	cancelled = "CANCELLED"
)

func writeResult(err error) (*base.BaseResp, error) {
	if err == nil {
		return errno.OkBaseResp(), nil
	}
	if errors.Is(err, errno.ErrInvalidParam) || errors.Is(err, errno.ErrNotFound) || errors.Is(err, errno.ErrInsufficientStock) || errors.Is(err, errno.ErrSessionBusy) {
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

const (
	sourceOnline     = "ONLINE"
	sourceOutpatient = "OUTPATIENT"
	sourceInpatient  = "INPATIENT"
)

func normalizeDispenseMeta(req *pharmacy.DispenseDrugsReq) (string, int64, []byte, error) {
	source := sourceOnline
	if req.Source != nil && *req.Source != "" {
		switch *req.Source {
		case sourceOnline, sourceOutpatient, sourceInpatient:
			source = *req.Source
		default:
			return "", 0, nil, errno.ErrInvalidParam
		}
	}
	paidAtMs := time.Now().UnixMilli()
	if req.PaidAtMs != nil && *req.PaidAtMs > 0 {
		paidAtMs = *req.PaidAtMs
	}
	if len(req.ItemDetails) == 0 {
		return source, paidAtMs, nil, nil
	}
	if len(req.ItemDetails) != len(req.Items) {
		return "", 0, nil, errno.ErrInvalidParam
	}
	for i, detail := range req.ItemDetails {
		if detail == nil || detail.DrugId != req.Items[i].DrugId || detail.Boxes != req.Items[i].Boxes {
			return "", 0, nil, errno.ErrInvalidParam
		}
	}
	raw, err := json.Marshal(req.ItemDetails)
	if err != nil {
		return "", 0, nil, err
	}
	return source, paidAtMs, raw, nil
}

func (w *DrugWriter) DispenseDrugs(ctx context.Context, req *pharmacy.DispenseDrugsReq) (*pharmacy.DispenseDrugsResp, error) {
	if req == nil || !validID(req.OrderNo) || !validID(req.PrescriptionId) || !validItems(req.Items) {
		return &pharmacy.DispenseDrugsResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	source, paidAtMs, details, err := normalizeDispenseMeta(req)
	if err != nil {
		b, wrapErr := writeResult(err)
		if wrapErr != nil {
			return nil, wrapErr
		}
		return &pharmacy.DispenseDrugsResp{Base: b}, nil
	}
	items, err := json.Marshal(req.Items)
	if err != nil {
		return nil, err
	}
	code, err := w.dispense(ctx, req, items, details, source, paidAtMs)
	b, err := writeResult(err)
	if err != nil {
		return nil, err
	}
	return &pharmacy.DispenseDrugsResp{Base: b, PickupCode: code}, nil
}

func (w *DrugWriter) dispense(ctx context.Context, req *pharmacy.DispenseDrugsReq, items, details []byte, source string, paidAtMs int64) (string, error) {
	for range 3 {
		code := idgen.NewPickupCode()
		_, err := w.writeTx(ctx, func(tx *sqlx.Tx) ([]int64, bool, error) {
			if err := dal.InsertOrder(ctx, tx, req.OrderNo, req.PrescriptionId, items, details, code, source, paidAtMs); err != nil {
				return nil, false, err
			}
			ids, err := changeStock(ctx, tx, req.Items, dal.Deduct)
			return ids, err == nil, err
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
	_, err := w.writeTx(ctx, func(tx *sqlx.Tx) ([]int64, bool, error) {
		order, err := dal.LockOrder(ctx, tx, req.OrderNo)
		if err != nil {
			return nil, false, err
		}
		switch order.Status {
		case cancelled:
			return nil, false, nil
		case pickedUp:
			return nil, false, errno.ErrInvalidParam.WithMsg("药品已从发药机取出，不可退单")
		case ready:
		default:
			return nil, false, errors.New("invalid dispense status")
		}
		items, err := decodeItems(order.Items)
		if err != nil {
			return nil, false, err
		}
		if err := dal.Transition(ctx, tx, req.OrderNo, cancelled); err != nil {
			return nil, false, err
		}
		ids, err := changeStock(ctx, tx, items, dal.Restore)
		return ids, err == nil, err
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
	_, err := w.writeTx(ctx, func(tx *sqlx.Tx) ([]int64, bool, error) {
		order, err := dal.LockOrder(ctx, tx, req.OrderNo)
		if err != nil {
			return nil, false, err
		}
		if order.Code != req.PickupCode {
			return nil, false, errno.ErrInvalidParam.WithMsg("取药码错误")
		}
		if order.Status == cancelled {
			return nil, false, errno.ErrInvalidParam.WithMsg("该取药码已退单作废")
		}
		items, err = decodeItems(order.Items)
		if err != nil {
			return nil, false, err
		}
		switch order.Status {
		case pickedUp:
			return nil, false, nil
		case ready:
			return nil, true, dal.Transition(ctx, tx, req.OrderNo, pickedUp)
		default:
			return nil, false, errors.New("invalid dispense status")
		}
	})
	b, err := writeResult(err)
	if err != nil {
		return nil, err
	}
	return &pharmacy.ConfirmPickupResp{Base: b, Items: items}, nil
}

func (w *DrugWriter) UpdateDrugStock(ctx context.Context, req *pharmacy.UpdateDrugStockReq) (*pharmacy.UpdateDrugStockResp, error) {
	if req == nil || req.Stock < 0 || (req.Status != 0 && req.Status != 1) || (req.DataVersion != nil && *req.DataVersion <= 0) {
		return &pharmacy.UpdateDrugStockResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	snaps, err := w.writeTx(ctx, func(tx *sqlx.Tx) ([]int64, bool, error) {
		if err := dal.SetStock(ctx, tx, req.DrugId, req.Stock, req.Status, req.DataVersion); err != nil {
			return nil, false, err
		}
		return []int64{req.DrugId}, true, nil
	})
	b, err := writeResult(err)
	if err != nil {
		return nil, err
	}
	resp := &pharmacy.UpdateDrugStockResp{Base: b}
	if len(snaps) > 0 {
		resp.DataVersion = snaps[0].DataVersion
	}
	return resp, nil
}

func validDrugText(s string, maxRunes int) (string, bool) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || !utf8.ValidString(trimmed) || utf8.RuneCountInString(trimmed) > maxRunes {
		return "", false
	}
	return trimmed, true
}

func adminDrugFromSnapshot(s cache.DrugSnapshot, updatedAtMs int64) *pharmacy.AdminDrugInfo {
	return &pharmacy.AdminDrugInfo{
		DrugId:         s.DrugID,
		Name:           s.Name,
		Spec:           s.Spec,
		UnitPriceCents: s.UnitPriceCents,
		Stock:          s.Stock,
		Status:         s.Status,
		DataVersion:    s.DataVersion,
		UpdatedAtMs:    updatedAtMs,
	}
}

func (w *DrugWriter) CreateDrug(ctx context.Context, req *pharmacy.CreateDrugReq) (*pharmacy.CreateDrugResp, error) {
	if req == nil || req.DrugId < 0 || req.UnitPriceCents <= 0 || req.Stock < 0 || (req.Status != 0 && req.Status != 1) {
		return &pharmacy.CreateDrugResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	name, okName := validDrugText(req.Name, 128)
	spec, okSpec := validDrugText(req.Spec, 128)
	if !okName || !okSpec {
		return &pharmacy.CreateDrugResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	var updatedAtMs int64
	snaps, err := w.writeTx(ctx, func(tx *sqlx.Tx) ([]int64, bool, error) {
		id, err := dal.CreateDrug(ctx, tx, req.DrugId, name, spec, req.UnitPriceCents, req.Stock, req.Status)
		if err != nil {
			return nil, false, err
		}
		updatedAtMs, err = dal.LoadUpdatedAtMs(ctx, tx, id)
		if err != nil {
			return nil, false, err
		}
		return []int64{id}, true, nil
	})
	b, err := writeResult(err)
	if err != nil {
		return nil, err
	}
	resp := &pharmacy.CreateDrugResp{Base: b}
	if len(snaps) > 0 {
		resp.Drug = adminDrugFromSnapshot(snaps[0], updatedAtMs)
	}
	return resp, nil
}

func (w *DrugWriter) UpdateDrug(ctx context.Context, req *pharmacy.UpdateDrugReq) (*pharmacy.UpdateDrugResp, error) {
	if req == nil || req.DrugId <= 0 || (req.DataVersion != nil && *req.DataVersion <= 0) {
		return &pharmacy.UpdateDrugResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	var patch dal.DrugPatch
	changed := false
	if req.Name != nil {
		v, ok := validDrugText(*req.Name, 128)
		if !ok {
			return &pharmacy.UpdateDrugResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
		}
		patch.Name = &v
		changed = true
	}
	if req.Spec != nil {
		v, ok := validDrugText(*req.Spec, 128)
		if !ok {
			return &pharmacy.UpdateDrugResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
		}
		patch.Spec = &v
		changed = true
	}
	if req.UnitPriceCents != nil {
		if *req.UnitPriceCents <= 0 {
			return &pharmacy.UpdateDrugResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
		}
		patch.UnitPriceCents = req.UnitPriceCents
		changed = true
	}
	if req.Stock != nil {
		if *req.Stock < 0 {
			return &pharmacy.UpdateDrugResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
		}
		patch.Stock = req.Stock
		changed = true
	}
	if req.Status != nil {
		if *req.Status != 0 && *req.Status != 1 {
			return &pharmacy.UpdateDrugResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
		}
		patch.Status = req.Status
		changed = true
	}
	if !changed {
		return &pharmacy.UpdateDrugResp{Base: errno.ToBaseResp(errno.ErrInvalidParam)}, nil
	}
	patch.ExpectedVersion = req.DataVersion

	var updatedAtMs int64
	snaps, err := w.writeTx(ctx, func(tx *sqlx.Tx) ([]int64, bool, error) {
		if err := dal.UpdateDrug(ctx, tx, req.DrugId, patch); err != nil {
			return nil, false, err
		}
		ts, err := dal.LoadUpdatedAtMs(ctx, tx, req.DrugId)
		if err != nil {
			return nil, false, err
		}
		updatedAtMs = ts
		return []int64{req.DrugId}, true, nil
	})
	b, err := writeResult(err)
	if err != nil {
		return nil, err
	}
	resp := &pharmacy.UpdateDrugResp{Base: b}
	if len(snaps) > 0 {
		resp.Drug = adminDrugFromSnapshot(snaps[0], updatedAtMs)
	}
	return resp, nil
}
