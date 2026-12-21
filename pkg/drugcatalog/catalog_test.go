package drugcatalog

import "testing"

func TestSeedData(t *testing.T) {
	items := All()
	if len(items) < 30 || len(items) > 50 {
		t.Fatal(len(items))
	}
	names := map[string]bool{}
	ids := map[int64]bool{}
	for _, item := range items {
		if item.DrugID <= 0 || item.Name == "" || item.Spec == "" || item.InitialStock < 0 || item.UnitPriceCents <= 0 || ids[item.DrugID] || names[item.Name] {
			t.Fatalf("invalid seed: %+v", item)
		}
		ids[item.DrugID] = true
		names[item.Name] = true
	}
	items[0].ContraindicatedAllergens[0] = ""
	if All()[0].ContraindicatedAllergens[0] != "青霉素" {
		t.Fatal("shared allergy tags mutated")
	}
}
