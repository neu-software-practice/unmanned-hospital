package gateway

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type doctorInventory struct {
	adminDrugs
	writes []pharmacy.UpdateDrugStockReq
}

func (d *doctorInventory) UpdateDrugStock(_ context.Context, q *pharmacy.UpdateDrugStockReq, _ ...callopt.Option) (*pharmacy.UpdateDrugStockResp, error) {
	d.writes = append(d.writes, *q)
	if q.GetDataVersion() != 9 {
		return &pharmacy.UpdateDrugStockResp{Base: errno.ToBaseResp(errno.ErrSessionBusy)}, nil
	}
	return &pharmacy.UpdateDrugStockResp{Base: errno.OkBaseResp(), DataVersion: 10}, nil
}

func TestDoctorInventoryAccess(t *testing.T) {
	const path = "/v1/doctor/inventory"
	const update = path + "/7/stock"
	const valid = `{"drug_id":8,"stock":0,"status":0,"data_version":9}`
	t.Setenv("INVENTORY_MANAGER_IDS", " DOC_001, DOC_002 ,")
	g, _, _ := setupWithConfig(t, config.GatewayConfig{JWTSecret: "test", RateLimitBurst: 50})
	inventory := &doctorInventory{}
	g.clients.PharmacyAdmin = inventory
	h := g.Public(":8080")
	ordinary, _ := g.sign(roleDoctor, "DOC_00")
	manager, _ := g.sign(roleDoctor, "DOC_002")
	patient, _ := g.sign(rolePatient, "DOC_002")

	for _, token := range []string{patient, "", "ops"} {
		if response := send(h, "GET", path, token, ""); response.Code != 401 || inventory.called != 0 {
			t.Fatal("non-doctor read inventory", response.Code)
		}
	}
	r := send(h, "GET", path+"?limit=15&offset=30", ordinary, "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"can_edit":false`) || inventory.query.Limit != 15 || inventory.query.Offset != 30 {
		t.Fatal(r.Code, r.Body.String())
	}
	r = send(h, "GET", path, manager, "")
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"can_edit":true`) || !strings.Contains(r.Body.String(), `"data_version":9`) {
		t.Fatal(r.Code, r.Body.String())
	}
	for _, query := range []string{"?limit=101", "?offset=-1"} {
		if response := send(h, "GET", path+query, manager, ""); response.Code != 400 || inventory.called != 2 {
			t.Fatal(response.Code, response.Body.String())
		}
	}
	for _, token := range []string{ordinary, patient} {
		if response := send(h, "PUT", update+"?doctor_id=DOC_002", token, valid); response.Code != 401 {
			t.Fatal("unauthorized mutation", response.Code)
		}
	}
	for _, body := range []string{
		`{"stock":0,"status":1}`, `{"stock":1,"status":1,"data_version":null}`,
		`{"stock":1,"data_version":9}`, `{"status":1,"data_version":9}`,
		`{"stock":-1,"status":1,"data_version":9}`, `{"stock":5,"status":2,"data_version":9}`,
		`{"stock":5,"status":1,"data_version":0}`,
	} {
		if response := send(h, "PUT", update, manager, body); response.Code != 400 {
			t.Fatal(response.Code, response.Body.String())
		}
	}
	if len(inventory.writes) != 0 {
		t.Fatal("rejected adjustments reached pharmacy")
	}
	r = send(h, "PUT", update, manager, valid)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"data_version":10`) || len(inventory.writes) != 1 || inventory.writes[0].DrugId != 7 {
		t.Fatal(r.Code, r.Body.String(), inventory.writes)
	}
	r = send(h, "PUT", update, manager, `{"stock":3,"status":1,"data_version":8}`)
	if r.Code != 409 || !strings.Contains(r.Body.String(), `"code":40901`) || len(inventory.writes) != 2 {
		t.Fatal(r.Code, r.Body.String())
	}
	t.Setenv("INVENTORY_MANAGER_IDS", "")
	if response := send(g.Public(":8080"), "PUT", update, manager, valid); response.Code != 401 || len(inventory.writes) != 2 {
		t.Fatal("blank allowlist failed open")
	}
}
