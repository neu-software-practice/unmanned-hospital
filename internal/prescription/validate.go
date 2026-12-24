// Package prescription checks medication orders against the hospital's demo
// catalog, a fresh pharmacy response and the patient's recorded allergies.
package prescription

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/drugcatalog"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

var catalog = func() map[int64]drugcatalog.CatalogItem {
	byID := make(map[int64]drugcatalog.CatalogItem)
	for _, drug := range drugcatalog.All() {
		byID[drug.DrugID] = drug
	}
	return byID
}()

// DrugName returns the catalog name or an empty string for an unknown ID.
func DrugName(id int64) string { return catalog[id].Name }

// Names validates an outpatient submission before any pharmacy RPC. The client
// supplies IDs and a price to confirm, never the lookup names.
func Names(items []*billing.OrderItem) ([]string, error) {
	if len(items) == 0 || len(items) > 20 {
		return nil, errno.ErrInvalidParam.WithMsg("处方需包含 1 至 20 种药品")
	}
	names := make([]string, 0, len(items))
	seen := make(map[int64]bool, len(items))
	for _, item := range items {
		if item == nil || catalog[item.DrugId].Name == "" || seen[item.DrugId] {
			return nil, errno.ErrInvalidParam.WithMsg("处方中有无效或重复的药品")
		}
		if item.Boxes < 1 || item.Boxes > 999 || item.UnitPriceCents <= 0 {
			return nil, errno.ErrInvalidParam.WithMsg("请核对药品盒数和单价")
		}
		for _, text := range []string{item.Dosage, item.Frequency, item.Duration} {
			if strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > 100 {
				return nil, errno.ErrInvalidParam.WithMsg("请填写用量、频次和疗程，每项不超过 100 字")
			}
		}
		seen[item.DrugId] = true
		names = append(names, catalog[item.DrugId].Name)
	}
	return names, nil
}

// Validate returns the outpatient order snapshot only if the doctor confirmed
// the current pharmacy price. It never mutates the caller's items.
func Validate(items []*billing.OrderItem, drugs []*pharmacy.DrugSpecInfo, allergies []string) ([]*billing.OrderItem, int64, error) {
	if _, err := Names(items); err != nil {
		return nil, 0, err
	}
	snapshot, total, err := Price(items, drugs, allergies)
	if err != nil {
		return nil, 0, err
	}
	for i, drug := range snapshot {
		drug.Dosage = strings.TrimSpace(drug.Dosage)
		drug.Frequency = strings.TrimSpace(drug.Frequency)
		drug.Duration = strings.TrimSpace(drug.Duration)
		if drug.UnitPriceCents != items[i].UnitPriceCents {
			return nil, 0, errno.ErrInvalidParam.WithMsg(drug.DrugName + " 价格已变动，请重新查询并确认")
		}
	}
	return snapshot, total, nil
}

// Price checks an order against verified pharmacy stock and the current
// allergies, then calculates its price in cents. The online consultation
// contract relies on this price without a separate client quote.
func Price(items []*billing.OrderItem, drugs []*pharmacy.DrugSpecInfo, allergies []string) ([]*billing.OrderItem, int64, error) {
	if len(items) == 0 || len(items) > 20 {
		return nil, 0, errno.ErrInvalidParam
	}
	specs := make(map[int64]*pharmacy.DrugSpecInfo, len(drugs))
	for _, drug := range drugs {
		if drug == nil || drug.Name == "" || catalog[drug.DrugId].Name != drug.Name || strings.TrimSpace(drug.Spec) == "" ||
			drug.UnitPriceCents <= 0 || specs[drug.DrugId] != nil {
			return nil, 0, errno.ErrInternal.WithMsg("药房返回的药品资料无效")
		}
		specs[drug.DrugId] = drug
	}
	var total int64
	snapshot := make([]*billing.OrderItem, 0, len(items))
	for _, item := range items {
		if item == nil || item.Boxes <= 0 || strings.TrimSpace(item.Dosage) == "" ||
			strings.TrimSpace(item.Duration) == "" || strings.TrimSpace(item.Frequency) == "" {
			return nil, 0, errno.ErrInvalidParam
		}
		drug := specs[item.DrugId]
		if drug == nil || drug.Status != 1 || drug.Stock < item.Boxes {
			return nil, 0, errno.ErrInsufficientStock.WithMsg("药品已停售或库存不足，请重新选择")
		}
		delete(specs, item.DrugId)
		for _, allergy := range allergies {
			for _, tag := range catalog[item.DrugId].ContraindicatedAllergens {
				if strings.Contains(strings.ToLower(allergy), strings.ToLower(tag)) {
					return nil, 0, errno.ErrInvalidParam.WithMsg(drug.Name + " 禁忌过敏原：" + tag)
				}
			}
		}
		if drug.UnitPriceCents > (math.MaxInt64-total)/int64(item.Boxes) {
			return nil, 0, errno.ErrInvalidParam.WithMsg("处方总金额超出范围")
		}
		total += drug.UnitPriceCents * int64(item.Boxes)
		line := *item
		line.DrugName, line.Spec, line.UnitPriceCents = drug.Name, drug.Spec, drug.UnitPriceCents
		snapshot = append(snapshot, &line)
	}
	return snapshot, total, nil
}
