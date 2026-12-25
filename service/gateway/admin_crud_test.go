package gateway

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

func TestBillingOrderHistoryUsesVerifiedIdentity(t *testing.T) {
	g, h, bills := setup(t)
	patient, _ := g.sign(rolePatient, "P1")
	doctor, _ := g.sign(roleDoctor, "D1")
	path := "/v1/billing/orders?limit=10&offset=5&status=PAID&patient_id=OTHER"
	if r := send(h, "GET", path, doctor, ""); r.Code != 401 {
		t.Fatalf("doctor token accepted by patient billing history: %d %s", r.Code, r.Body)
	}
	r := send(h, "GET", path, patient, "")
	if r.Code != 200 || strings.Contains(r.Body.String(), `"base"`) {
		t.Fatalf("list response invalid: %d %s", r.Code, r.Body)
	}
	if bills.orderQuery.PatientId != "P1" || bills.orderQuery.Limit != 10 || bills.orderQuery.Offset != 5 || bills.orderQuery.Status != "PAID" {
		t.Fatalf("query was not bound from token/URL: %+v", bills.orderQuery)
	}
	var body struct {
		Code int `json:"code"`
		Data struct {
			Orders []struct {
				OrderNo string `json:"order_no"`
			} `json:"orders"`
			CurrentBalanceCents int64 `json:"current_balance_cents"`
		} `json:"data"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil || body.Code != 0 || len(body.Data.Orders) != 1 || body.Data.Orders[0].OrderNo != "O1" || body.Data.CurrentBalanceCents != 1500 {
		t.Fatalf("list response mismatch: %s err=%v", r.Body, err)
	}
	for _, bad := range []string{
		"/v1/billing/orders?limit=-1", "/v1/billing/orders?offset=bad", "/v1/billing/orders?limit=2147483648", "/v1/billing/orders?status=BOGUS",
	} {
		if r = send(h, "GET", bad, patient, ""); r.Code != 400 || !strings.Contains(r.Body.String(), `"code":40001`) {
			t.Fatalf("invalid query %q accepted: %d %s", bad, r.Code, r.Body)
		}
	}
	if r = send(g.Admin(":8090"), "GET", "/v1/billing/orders", patient, ""); r.Code != 404 {
		t.Fatalf("patient billing history leaked to admin listener: %d %s", r.Code, r.Body)
	}
}

type adminDrugs struct {
	drugs
	query            pharmacy.ListDrugsReq
	createReq        pharmacy.CreateDrugReq
	updateReq        pharmacy.UpdateDrugReq
	called           int
	created, updated int
	createResp       *pharmacy.CreateDrugResp
	updateResp       *pharmacy.UpdateDrugResp
}

func (d *adminDrugs) ListDrugs(_ context.Context, req *pharmacy.ListDrugsReq, _ ...callopt.Option) (*pharmacy.ListDrugsResp, error) {
	d.called++
	d.query = *req
	return &pharmacy.ListDrugsResp{Base: errno.OkBaseResp(), Drugs: []*pharmacy.AdminDrugInfo{{
		DrugId: 7, Name: "阿莫西林胶囊", Spec: "0.25g*24粒/盒", UnitPriceCents: 1280, Stock: 15, Status: 0, DataVersion: 9, UpdatedAtMs: 1766500000000,
	}}}, nil
}

func (d *adminDrugs) CreateDrug(_ context.Context, req *pharmacy.CreateDrugReq, _ ...callopt.Option) (*pharmacy.CreateDrugResp, error) {
	d.created++
	d.createReq = *req
	if d.createResp != nil {
		return d.createResp, nil
	}
	id := req.DrugId
	if id == 0 {
		id = 101
	}
	return &pharmacy.CreateDrugResp{Base: errno.OkBaseResp(), Drug: &pharmacy.AdminDrugInfo{
		DrugId: id, Name: req.Name, Spec: req.Spec, UnitPriceCents: req.UnitPriceCents, Stock: req.Stock, Status: req.Status, DataVersion: 1, UpdatedAtMs: 1766500001000,
	}}, nil
}

func (d *adminDrugs) UpdateDrug(_ context.Context, req *pharmacy.UpdateDrugReq, _ ...callopt.Option) (*pharmacy.UpdateDrugResp, error) {
	d.updated++
	d.updateReq = *req
	if d.updateResp != nil {
		return d.updateResp, nil
	}
	name := "阿莫西林胶囊"
	if req.Name != nil {
		name = *req.Name
	}
	spec := "0.25g*24粒/盒"
	if req.Spec != nil {
		spec = *req.Spec
	}
	price := int64(1280)
	if req.UnitPriceCents != nil {
		price = *req.UnitPriceCents
	}
	stock := int32(15)
	if req.Stock != nil {
		stock = *req.Stock
	}
	status := int32(1)
	if req.Status != nil {
		status = *req.Status
	}
	return &pharmacy.UpdateDrugResp{Base: errno.OkBaseResp(), Drug: &pharmacy.AdminDrugInfo{
		DrugId: req.DrugId, Name: name, Spec: spec, UnitPriceCents: price, Stock: stock, Status: status, DataVersion: 2, UpdatedAtMs: 1766500002000,
	}}, nil
}

func TestAdminDrugInventoryIsOnlyOnAdminListener(t *testing.T) {
	g, _, _ := setup(t)
	drugs := &adminDrugs{}
	g.clients.PharmacyAdmin = drugs
	public, admin := g.Public(":8080"), g.Admin(":8090")
	patient, _ := g.sign(rolePatient, "P1")
	if r := send(public, "GET", "/admin/drugs", "ops", ""); r.Code != 404 {
		t.Fatalf("inventory list reachable from public gateway: %d %s", r.Code, r.Body)
	}
	if r := send(admin, "GET", "/admin/drugs", patient, ""); r.Code != 401 || drugs.called != 0 {
		t.Fatalf("patient token accepted by admin inventory: %d %s calls=%d", r.Code, r.Body, drugs.called)
	}
	r := send(admin, "GET", "/admin/drugs?limit=2&offset=3", "ops", "")
	if r.Code != 200 || drugs.called != 1 || drugs.query.Limit != 2 || drugs.query.Offset != 3 {
		t.Fatalf("inventory route/binding failed: %d %s calls=%d query=%+v", r.Code, r.Body, drugs.called, drugs.query)
	}
	if strings.Contains(r.Body.String(), `"base"`) || !strings.Contains(r.Body.String(), `"drug_id":7`) || !strings.Contains(r.Body.String(), `"data_version":9`) || !strings.Contains(r.Body.String(), `"updated_at_ms":1766500000000`) {
		t.Fatalf("inventory response mismatch: %s", r.Body)
	}
	for _, bad := range []string{"/admin/drugs?limit=-1", "/admin/drugs?offset=bad"} {
		if r = send(admin, "GET", bad, "ops", ""); r.Code != 400 || drugs.called != 1 {
			t.Fatalf("invalid page %q reached RPC: %d %s calls=%d", bad, r.Code, r.Body, drugs.called)
		}
	}
}

func TestAdminDrugCreateAndUpdateRoutes(t *testing.T) {
	g, _, _ := setupWithConfig(t, config.GatewayConfig{
		MediaDir: t.TempDir(), JWTSecret: "testing", AdminToken: "ops", RateLimitRate: 100, RateLimitBurst: 100,
	})
	store := &adminDrugs{}
	g.clients.PharmacyAdmin = store
	public, admin := g.Public(":8080"), g.Admin(":8090")
	patient, _ := g.sign(rolePatient, "P1")
	doctor, _ := g.sign(roleDoctor, "D1")

	createBody := `{"drug_id":42,"name":"阿莫西林胶囊","spec":"0.25g*24粒/盒","unit_price_cents":1280,"stock":20,"status":1}`
	// Admin-only port isolation.
	if r := send(public, "POST", "/admin/drugs", "ops", createBody); r.Code != 404 || store.created != 0 {
		t.Fatalf("drug create reachable from public gateway: %d %s calls=%d", r.Code, r.Body, store.created)
	}
	// Auth 401 checks.
	for _, cred := range []string{"", patient, doctor, "wrong"} {
		if r := send(admin, "POST", "/admin/drugs", cred, createBody); r.Code != 401 || store.created != 0 {
			t.Fatalf("unauthorized drug create (%q): %d %s calls=%d", cred, r.Code, r.Body, store.created)
		}
	}
	// Invalid JSON / missing required fields -> 400 without hitting RPC.
	for _, bad := range []string{
		`{}`,
		`[]`,
		`null`,
		`{bad`,
		`{"name":"阿莫西林","spec":"0.25g","unit_price_cents":1280,"stock":20}`,
		`{"name":"阿莫西林","spec":"0.25g","unit_price_cents":1280,"stock":null,"status":1}`,
		`{"name":"阿莫西林","spec":"0.25g","stock":20,"status":1}`,
	} {
		if r := send(admin, "POST", "/admin/drugs", "ops", bad); r.Code != 400 || !strings.Contains(r.Body.String(), `"code":40001`) || store.created != 0 {
			t.Fatalf("invalid drug create %s reached RPC: %d %s calls=%d", bad, r.Code, r.Body, store.created)
		}
	}
	// Valid POST with explicit drug_id.
	r := send(admin, "POST", "/admin/drugs", "ops", createBody)
	if r.Code != 200 || store.created != 1 || store.createReq.DrugId != 42 || store.createReq.Name != "阿莫西林胶囊" ||
		store.createReq.Spec != "0.25g*24粒/盒" || store.createReq.UnitPriceCents != 1280 || store.createReq.Stock != 20 || store.createReq.Status != 1 {
		t.Fatalf("drug create binding failed: %d %s req=%+v calls=%d", r.Code, r.Body, store.createReq, store.created)
	}
	if strings.Contains(r.Body.String(), `"base"`) || !strings.Contains(r.Body.String(), `"drug_id":42`) || !strings.Contains(r.Body.String(), `"data_version":1`) {
		t.Fatalf("drug create response mismatch: %s", r.Body)
	}
	// Valid POST with omitted drug_id and explicit zero stock/status.
	zeroCreate := `{"name":"停售药","spec":"10mg*10片","unit_price_cents":500,"stock":0,"status":0}`
	r = send(admin, "POST", "/admin/drugs", "ops", zeroCreate)
	if r.Code != 200 || store.created != 2 || store.createReq.DrugId != 0 || store.createReq.Stock != 0 || store.createReq.Status != 0 {
		t.Fatalf("zero-field drug create failed: %d %s req=%+v calls=%d", r.Code, r.Body, store.createReq, store.created)
	}
	if !strings.Contains(r.Body.String(), `"drug_id":101`) {
		t.Fatalf("auto-allocated drug_id missing in response: %s", r.Body)
	}
	// Conflict response mapping (40901 -> HTTP 409).
	store.createResp = &pharmacy.CreateDrugResp{Base: errno.ToBaseResp(errno.ErrSessionBusy)}
	if r = send(admin, "POST", "/admin/drugs", "ops", createBody); r.Code != 409 || !strings.Contains(r.Body.String(), `"code":40901`) {
		t.Fatalf("conflict create response mismatch: %d %s", r.Code, r.Body)
	}
	store.createResp = nil

	// PUT /admin/drugs/:drug_id
	updateBody := `{"drug_id":999,"name":"阿莫西林新名","spec":"0.5g*12粒/盒","unit_price_cents":1600,"stock":0,"status":0,"data_version":3}`
	if r = send(public, "PUT", "/admin/drugs/42", "ops", updateBody); r.Code != 404 || store.updated != 0 {
		t.Fatalf("drug update reachable from public gateway: %d %s calls=%d", r.Code, r.Body, store.updated)
	}
	for _, cred := range []string{"", patient, doctor, "wrong"} {
		if r = send(admin, "PUT", "/admin/drugs/42", cred, updateBody); r.Code != 401 || store.updated != 0 {
			t.Fatalf("unauthorized drug update (%q): %d %s calls=%d", cred, r.Code, r.Body, store.updated)
		}
	}
	for _, tc := range []struct {
		path, body string
	}{
		{"/admin/drugs/0", `{"name":"新名"}`},
		{"/admin/drugs/-5", `{"name":"新名"}`},
		{"/admin/drugs/abc", `{"name":"新名"}`},
		{"/admin/drugs/42", `null`},
		{"/admin/drugs/42", `[]`},
		{"/admin/drugs/42", `{bad`},
	} {
		if r = send(admin, "PUT", tc.path, "ops", tc.body); r.Code != 400 || !strings.Contains(r.Body.String(), `"code":40001`) || store.updated != 0 {
			t.Fatalf("invalid drug update %s %s reached RPC: %d %s calls=%d", tc.path, tc.body, r.Code, r.Body, store.updated)
		}
	}
	r = send(admin, "PUT", "/admin/drugs/42", "ops", updateBody)
	if r.Code != 200 || store.updated != 1 || store.updateReq.DrugId != 42 ||
		store.updateReq.Name == nil || *store.updateReq.Name != "阿莫西林新名" ||
		store.updateReq.Spec == nil || *store.updateReq.Spec != "0.5g*12粒/盒" ||
		store.updateReq.UnitPriceCents == nil || *store.updateReq.UnitPriceCents != 1600 ||
		store.updateReq.Stock == nil || *store.updateReq.Stock != 0 ||
		store.updateReq.Status == nil || *store.updateReq.Status != 0 ||
		store.updateReq.DataVersion == nil || *store.updateReq.DataVersion != 3 {
		t.Fatalf("drug update binding failed: %d %s req=%+v calls=%d", r.Code, r.Body, store.updateReq, store.updated)
	}
	if strings.Contains(r.Body.String(), `"base"`) || !strings.Contains(r.Body.String(), `"drug_id":42`) || !strings.Contains(r.Body.String(), `"阿莫西林新名"`) || !strings.Contains(r.Body.String(), `"data_version":2`) {
		t.Fatalf("drug update response mismatch: %s", r.Body)
	}
	// Business error mapping on PUT (40401 -> 404, 40901 -> 409).
	store.updateResp = &pharmacy.UpdateDrugResp{Base: errno.ToBaseResp(errno.ErrNotFound)}
	if r = send(admin, "PUT", "/admin/drugs/42", "ops", `{"name":"x"}`); r.Code != 404 || !strings.Contains(r.Body.String(), `"code":40401`) {
		t.Fatalf("not-found update response mismatch: %d %s", r.Code, r.Body)
	}
	store.updateResp = &pharmacy.UpdateDrugResp{Base: errno.ToBaseResp(errno.ErrSessionBusy)}
	if r = send(admin, "PUT", "/admin/drugs/42", "ops", `{"name":"x","data_version":1}`); r.Code != 409 || !strings.Contains(r.Body.String(), `"code":40901`) {
		t.Fatalf("conflict update response mismatch: %d %s", r.Code, r.Body)
	}
}

type adminRecords struct {
	records
	created, updated int
	createReq        record.CreateDoctorReq
	updateReq        record.UpdateDoctorReq
}

func (r *adminRecords) CreateDoctor(_ context.Context, req *record.CreateDoctorReq, _ ...callopt.Option) (*record.CreateDoctorResp, error) {
	r.created++
	r.createReq = *req
	return &record.CreateDoctorResp{Base: errno.OkBaseResp(), Doctor: &record.DoctorInfoDTO{
		DoctorId: "DOC_NEW", Name: req.Name, Department: req.Department, Title: req.Title, Specialties: req.Specialties, MaxConcurrent: 5, OnlineStatus: 1,
	}}, nil
}

func (r *adminRecords) UpdateDoctor(_ context.Context, req *record.UpdateDoctorReq, _ ...callopt.Option) (*record.UpdateDoctorResp, error) {
	r.updated++
	r.updateReq = *req
	return &record.UpdateDoctorResp{Base: errno.OkBaseResp(), Doctor: &record.DoctorInfoDTO{DoctorId: req.DoctorId, Specialties: []string{}}}, nil
}

func TestAdminDoctorCreateAndUpdateRoutes(t *testing.T) {
	g, _, _ := setup(t)
	directory := &adminRecords{}
	g.clients.Record = directory
	public, admin := g.Public(":8080"), g.Admin(":8090")
	patient, _ := g.sign(rolePatient, "P1")
	create := `{"username":"doc_new","password":"pw","name":"李医生","department":"皮肤科","title":"副主任医师","specialties":["湿疹","皮炎"],"bio":"简介","max_concurrent":8,"online_status":0,"password_hash":"forged","doctor_id":"ignored"}`
	if r := send(public, "POST", "/admin/doctors", "ops", create); r.Code != 404 || directory.created != 0 {
		t.Fatalf("doctor create reachable from public gateway: %d %s calls=%d", r.Code, r.Body, directory.created)
	}
	for _, credential := range []string{"", patient} {
		if r := send(admin, "POST", "/admin/doctors", credential, create); r.Code != 401 || directory.created != 0 {
			t.Fatalf("unauthorized doctor create: %d %s calls=%d", r.Code, r.Body, directory.created)
		}
	}
	for _, bad := range []string{`{}`, `[]`, `{"username":"doc_new","password":"pw","name":"李医生","department":"皮肤科"}`, `{"username":"doc_new","password":null,"name":"李医生","department":"皮肤科","title":"主任"}`} {
		if r := send(admin, "POST", "/admin/doctors", "ops", bad); r.Code != 400 || directory.created != 0 {
			t.Fatalf("invalid doctor create %s reached RPC: %d %s calls=%d", bad, r.Code, r.Body, directory.created)
		}
	}
	r := send(admin, "POST", "/admin/doctors", "ops", create)
	if r.Code != 200 || directory.created != 1 || directory.createReq.Username != "doc_new" || directory.createReq.Password != "pw" ||
		len(directory.createReq.Specialties) != 2 || directory.createReq.MaxConcurrent == nil || *directory.createReq.MaxConcurrent != 8 ||
		directory.createReq.OnlineStatus == nil || *directory.createReq.OnlineStatus != 0 {
		t.Fatalf("doctor create binding failed: %d %s req=%+v calls=%d", r.Code, r.Body, directory.createReq, directory.created)
	}
	if strings.Contains(r.Body.String(), `"password_hash"`) || strings.Contains(r.Body.String(), `"base"`) {
		t.Fatalf("doctor response leaked internals: %s", r.Body)
	}

	update := `{"doctor_id":"EVIL","name":"王医生","specialties":[],"online_status":0}`
	if r = send(admin, "PUT", "/admin/doctors/D1", patient, update); r.Code != 401 || directory.updated != 0 {
		t.Fatalf("patient token accepted by doctor update: %d %s calls=%d", r.Code, r.Body, directory.updated)
	}
	if r = send(public, "PUT", "/admin/doctors/D1", "ops", update); r.Code != 404 || directory.updated != 0 {
		t.Fatalf("doctor update reachable from public gateway: %d %s calls=%d", r.Code, r.Body, directory.updated)
	}
	if r = send(admin, "PUT", "/admin/doctors/D1", "ops", `null`); r.Code != 400 || directory.updated != 0 {
		t.Fatalf("non-object update accepted: %d %s calls=%d", r.Code, r.Body, directory.updated)
	}
	r = send(admin, "PUT", "/admin/doctors/D1", "ops", update)
	if r.Code != 200 || directory.updated != 1 || directory.updateReq.DoctorId != "D1" || directory.updateReq.Name == nil ||
		*directory.updateReq.Name != "王医生" || directory.updateReq.Specialties == nil || len(directory.updateReq.Specialties) != 0 ||
		directory.updateReq.OnlineStatus == nil || *directory.updateReq.OnlineStatus != 0 {
		t.Fatalf("doctor update binding/identity failed: %d %s req=%+v calls=%d", r.Code, r.Body, directory.updateReq, directory.updated)
	}
}
