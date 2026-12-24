package prescription_test

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/internal/prescription"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func line(id, price int64) *billing.OrderItem {
	return &billing.OrderItem{
		DrugId: id, Boxes: 2, UnitPriceCents: price,
		Dosage: "用量", Frequency: "频次", Duration: "疗程",
	}
}

func TestPharmacySnapshotAndConfirmedPrices(t *testing.T) {
	a, b := line(2, 432), line(1, 123)
	a.DrugName, a.Spec, a.Dosage = "不可信药名", "不可信规格", " 用量 "
	items := []*billing.OrderItem{a, b}
	names, err := prescription.Names(items)
	if err != nil || !slices.Equal(names, []string{"氯雷他定片", "阿莫西林胶囊"}) {
		t.Fatalf("names=%v err=%v", names, err)
	}
	drugs := []*pharmacy.DrugSpecInfo{
		{DrugId: 1, Name: names[1], Spec: "规格一", UnitPriceCents: 123, Stock: 10, Status: 1},
		{DrugId: 2, Name: names[0], Spec: "规格二", UnitPriceCents: 432, Stock: 2, Status: 1},
	}
	got, total, err := prescription.Validate(items, drugs, nil)
	if err != nil || len(got) != 2 || total != 1110 || got[0].DrugName != names[0] ||
		got[0].Spec != "规格二" || got[0].Dosage != "用量" || a.Spec != "不可信规格" {
		t.Fatalf("snapshot=%v total=%d err=%v", got, total, err)
	}
	drugs[0].UnitPriceCents++
	if got, total, err = prescription.Validate(items, drugs, nil); !errors.Is(err, errno.ErrInvalidParam) || got != nil || total != 0 {
		t.Fatalf("repriced order must require confirmation: %v %d %v", got, total, err)
	}
}

func TestOutpatientInputRejectedBeforeLookup(t *testing.T) {
	long := line(1, 1800)
	long.Duration = strings.Repeat("次", 101)
	tooMany := line(1, 1800)
	tooMany.Boxes = 1000
	empty := line(1, 1800)
	empty.Frequency = "　"
	for _, items := range [][]*billing.OrderItem{
		nil, {nil}, {line(9999, 1800)}, {line(1, 0)}, {line(1, 10), line(1, 20)}, {long}, {tooMany}, {empty},
	} {
		if _, err := prescription.Names(items); !errors.Is(err, errno.ErrInvalidParam) {
			t.Errorf("accepted %v: %v", items, err)
		}
	}
}

func TestSafetyChecks(t *testing.T) {
	items := []*billing.OrderItem{line(7, 12)}
	base := pharmacy.DrugSpecInfo{DrugId: 7, Name: "维生素C片", Spec: "实时规格", UnitPriceCents: 12, Stock: 10, Status: 1}
	for _, tc := range []struct {
		name   string
		modify func(*pharmacy.DrugSpecInfo)
		want   error
	}{
		{"stock", func(d *pharmacy.DrugSpecInfo) { d.Stock = 1 }, errno.ErrInsufficientStock},
		{"inactive", func(d *pharmacy.DrugSpecInfo) { d.Status = 0 }, errno.ErrInsufficientStock},
		{"invalid name", func(d *pharmacy.DrugSpecInfo) { d.Name = "其他药品" }, errno.ErrInternal},
		{"invalid price", func(d *pharmacy.DrugSpecInfo) { d.UnitPriceCents = 0 }, errno.ErrInternal},
		{"overflow", func(d *pharmacy.DrugSpecInfo) { d.UnitPriceCents = math.MaxInt64 }, errno.ErrInvalidParam},
	} {
		t.Run(tc.name, func(t *testing.T) {
			drug := base
			tc.modify(&drug)
			if _, _, err := prescription.Validate(items, []*pharmacy.DrugSpecInfo{&drug}, nil); !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
		})
	}
	if _, _, err := prescription.Validate(items, []*pharmacy.DrugSpecInfo{&base}, []string{"维生素c过敏"}); !errors.Is(err, errno.ErrInvalidParam) || !strings.Contains(err.Error(), "禁忌过敏原") {
		t.Fatal(err)
	}
}
