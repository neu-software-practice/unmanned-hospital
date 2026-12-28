//go:build integration

package test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/gopkg/cloud/metainfo"
	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/transport"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult/consultservice"
	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant/medicalrecordassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
)

func gatewayBase() string {
	port := os.Getenv("GATEWAY_PORT")
	if port == "" {
		port = "8080"
	}
	return "http://127.0.0.1:" + port
}

func TestTTHeader(t *testing.T) {
	t.Run("record", func(t *testing.T) {
		c, err := recordservice.NewClient("record", client.WithHostPorts("127.0.0.1:8884"), client.WithTransportProtocol(transport.TTHeader), client.WithRPCTimeout(2*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.ListDoctors(context.Background(), &record.ListDoctorsReq{OnlineOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		if resp.GetBase().GetCode() != 0 || len(resp.Doctors) < 4 {
			t.Fatalf("unexpected doctors response: %v", resp)
		}
	})

	t.Run("pharmacy", func(t *testing.T) {
		c, err := pharmacyservice.NewClient("pharmacy", client.WithHostPorts("127.0.0.1:8882"), client.WithTransportProtocol(transport.TTHeader), client.WithRPCTimeout(2*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.QueryDrugSpecs(context.Background(), &pharmacy.QueryDrugSpecsReq{DrugNames: []string{"阿莫西林胶囊", "氯雷他定片"}})
		if err != nil {
			t.Fatal(err)
		}
		if resp.GetBase().GetCode() != 0 || len(resp.Drugs) != 2 {
			t.Fatalf("unexpected pharmacy response: %v", resp)
		}
	})

	t.Run("billing", func(t *testing.T) {
		c, err := billingservice.NewClient("billing", client.WithHostPorts("127.0.0.1:8883"), client.WithTransportProtocol(transport.TTHeader), client.WithRPCTimeout(2*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.GetAccount(context.Background(), &billing.GetAccountReq{PatientId: "P10001"})
		if err != nil {
			t.Fatal(err)
		}
		if resp.GetBase().GetCode() != 0 {
			t.Fatalf("unexpected billing response: %v", resp)
		}
	})

	t.Run("consult", func(t *testing.T) {
		c, err := consultservice.NewClient("consult", client.WithHostPorts("127.0.0.1:8881"), client.WithTransportProtocol(transport.TTHeader), client.WithRPCTimeout(2*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.GetLiveSession(context.Background(), &consult.GetLiveSessionReq{})
		if err != nil {
			t.Fatal(err)
		}
		// 40001 proves consult infra is wired (unwired returns 50301).
		if resp.GetBase().GetCode() != 40001 {
			t.Fatalf("unexpected consult response: %v", resp)
		}
	})

	t.Run("medicalrecordassistant", func(t *testing.T) {
		c, err := medicalrecordassistantservice.NewClient(
			"medicalrecordassistant",
			client.WithHostPorts("127.0.0.1:8885"),
			client.WithTransportProtocol(transport.TTHeader),
			client.WithMetaHandler(transmeta.ClientTTHeaderHandler),
			client.WithRPCTimeout(2*time.Second),
		)
		if err != nil {
			t.Fatal(err)
		}
		ctx := metainfo.WithPersistentValue(t.Context(), "x-doctor-id", "DOC_DEMO_01")
		resp, err := c.ListCareSources(ctx, &mra.ListCareSourcesReq{
			WardId:   "WARD_DEMO_01",
			DoctorId: "DOC_DEMO_01",
		})
		if err != nil {
			t.Fatal(err)
		}
		if resp.GetBase().GetCode() != 0 || len(resp.Sources) != 4 {
			t.Fatalf("unexpected medicalrecordassistant response: %v", resp)
		}
		deadlines, err := c.ListDocumentDeadlines(ctx, &mra.ListDocumentDeadlinesReq{
			EncounterNo: "ENC_DEMO_01",
			DoctorId:    "DOC_DEMO_01",
		})
		if err != nil || deadlines.GetBase().GetCode() != 0 {
			t.Fatalf("unexpected medicalrecordassistant deadlines: %v, %v", deadlines, err)
		}
		required := map[string]bool{
			"ADMISSION_RECORD":    false,
			"FIRST_PROGRESS_NOTE": false,
		}
		for _, deadline := range deadlines.Deadlines {
			if _, ok := required[deadline.DocType]; ok {
				required[deadline.DocType] = true
			}
		}
		for docType, found := range required {
			if !found {
				t.Fatalf("missing required document deadline %s in %v", docType, deadlines)
			}
		}
	})
}

func TestHTTP(t *testing.T) {
	httpClient := http.Client{Timeout: 3 * time.Second}
	check := func(url string, status int) {
		t.Helper()
		resp, err := httpClient.Get(url)
		if err != nil {
			t.Error(err)
			return
		}
		resp.Body.Close()
		if resp.StatusCode != status {
			t.Errorf("%s returned %s, want %d", url, resp.Status, status)
		}
	}
	for _, p := range []string{"6060", "6061", "6062", "6063", "6064", "6065"} {
		for _, path := range []string{"/livez", "/readyz", "/metrics"} {
			check("http://127.0.0.1:"+p+path, 200)
		}
	}
	payMockPort := os.Getenv("PAY_MOCK_PORT")
	if payMockPort == "" {
		payMockPort = "9080"
	}
	check("http://127.0.0.1:"+payMockPort+"/livez", 200)
	check(gatewayBase()+"/v1/does-not-exist", 404)
	check("http://127.0.0.1:8090/does-not-exist", 404)
}

type apiResp struct {
	Code int32           `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

func doJSON(t *testing.T, hc *http.Client, method, url, token string, body any) (int, apiResp) {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	for attempt := range 4 {
		var r io.Reader
		if payload != nil {
			r = bytes.NewReader(payload)
		}
		req, err := http.NewRequest(method, url, r)
		if err != nil {
			t.Fatal(err)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < 3 {
			time.Sleep(300 * time.Millisecond)
			continue
		}
		var out apiResp
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s %s status=%d non-JSON body=%s", method, url, resp.StatusCode, string(raw))
		}
		return resp.StatusCode, out
	}
	t.Fatalf("%s %s rate limited after retries", method, url)
	return 0, apiResp{}
}

func uploadPNG(t *testing.T, hc *http.Client, base, token string, content []byte) string {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", "rash.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	mw.Close()
	req, err := http.NewRequest(http.MethodPost, base+"/v1/media/images", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out apiResp
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || out.Code != 0 {
		t.Fatalf("upload failed: status=%d %+v", resp.StatusCode, out)
	}
	var data struct {
		MediaID string `json:"media_id"`
	}
	if err := json.Unmarshal(out.Data, &data); err != nil || data.MediaID == "" {
		t.Fatalf("missing media_id: %s", string(out.Data))
	}
	return data.MediaID
}

func TestEndToEndFlow(t *testing.T) {
	hc := &http.Client{Timeout: 10 * time.Second}
	base := gatewayBase()

	// 1. Seeded accounts login check (read-only)
	code, resp := doJSON(t, hc, "POST", base+"/v1/auth/patient/login", "", map[string]any{"username": "patient", "password": "123456"})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("seeded patient login failed: %d %+v", code, resp)
	}
	code, resp = doJSON(t, hc, "POST", base+"/v1/auth/doctor/login", "", map[string]any{"username": "doc_li", "password": "123456"})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("seeded doctor login failed: %d %+v", code, resp)
	}
	var docAuth struct {
		DoctorToken string `json:"doctor_token"`
	}
	_ = json.Unmarshal(resp.Data, &docAuth)
	docLiToken := docAuth.DoctorToken

	code, resp = doJSON(t, hc, "POST", base+"/v1/auth/doctor/login", "", map[string]any{"username": "doc_zhang", "password": "123456"})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("doc_zhang login failed: %d %+v", code, resp)
	}
	_ = json.Unmarshal(resp.Data, &docAuth)
	docZhangToken := docAuth.DoctorToken

	// 2. Register a fresh patient for full write/payment/archive verification
	username := "e2e_" + strings.ToLower(idgen.NewPatientID()[1:9])
	code, resp = doJSON(t, hc, "POST", base+"/v1/auth/patient/register", "", map[string]any{"username": username, "password": "123456"})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("register failed: %d %+v", code, resp)
	}
	var reg struct {
		PatientID    string `json:"patient_id"`
		PatientToken string `json:"patient_token"`
	}
	if err := json.Unmarshal(resp.Data, &reg); err != nil || reg.PatientToken == "" {
		t.Fatalf("bad register payload: %s", string(resp.Data))
	}
	pToken := reg.PatientToken

	// 3. Save profile with penicillin allergy & recharge ¥50.00
	code, resp = doJSON(t, hc, "PUT", base+"/v1/records/profile", pToken, map[string]any{
		"age":              28,
		"gender":           "MALE",
		"allergies":        []string{"青霉素"},
		"chronic_diseases": []string{},
	})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("profile save failed: %d %+v", code, resp)
	}
	code, resp = doJSON(t, hc, "POST", base+"/v1/billing/account/recharge", pToken, map[string]any{
		"request_id":   idgen.NewEventID(),
		"amount_cents": 5000,
		"channel":      "mockpay",
	})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("recharge failed: %d %+v", code, resp)
	}

	// 4. Upload PNG image & verify access control (patient 200, unrelated doctor 401)
	pngBytes := []byte("\x89PNG\r\n\x1a\nfake-png-payload")
	mediaID := uploadPNG(t, hc, base, pToken, pngBytes)

	getImg := func(tok string) (int, []byte) {
		req, _ := http.NewRequest("GET", base+"/v1/media/images/"+mediaID, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		r, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, b
	}
	if st, b := getImg(pToken); st != 200 || !bytes.Equal(b, pngBytes) {
		t.Fatalf("patient image fetch failed: status=%d", st)
	}
	if st, _ := getImg(docZhangToken); st != 401 {
		t.Fatalf("unrelated doctor should get 401 on image, got %d", st)
	}

	// 5. Start HUMAN consult session with DOC_002 (doc_li)
	code, resp = doJSON(t, hc, "POST", base+"/v1/consult/sessions", pToken, map[string]any{
		"chief_complaint": "手背红疹瘙痒两天",
		"media_ids":       []string{mediaID},
		"consult_mode":    "HUMAN",
		"doctor_id":       "DOC_002",
	})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("start session failed: %d %+v", code, resp)
	}
	var step struct {
		SessionID    string `json:"session_id"`
		FSMState     string `json:"fsm_state"`
		Prescription *struct {
			PayOrderNo string `json:"pay_order_no"`
			PickupCode string `json:"pickup_code"`
			PayStatus  string `json:"pay_status"`
		} `json:"prescription"`
	}
	_ = json.Unmarshal(resp.Data, &step)
	if step.SessionID == "" || step.FSMState != "S_WAIT_DOCTOR" {
		t.Fatalf("unexpected start step: %s", string(resp.Data))
	}

	// 6. Active doctor doc_li can now view the image (200) and session view
	if st, b := getImg(docLiToken); st != 200 || !bytes.Equal(b, pngBytes) {
		t.Fatalf("active doctor image fetch failed: status=%d", st)
	}
	code, resp = doJSON(t, hc, "GET", base+"/v1/doctor/sessions/"+step.SessionID, docLiToken, nil)
	if code != 200 || resp.Code != 0 || !strings.Contains(string(resp.Data), "青霉素") {
		t.Fatalf("doctor session view missing allergy: %d %s", code, string(resp.Data))
	}

	// 7. Allergy guard: doc_li tries prescribing Amoxicillin (drug_id=1, penicillin) -> 40001
	code, resp = doJSON(t, hc, "POST", base+"/v1/doctor/sessions/"+step.SessionID+"/decide", docLiToken, map[string]any{
		"action_kind": "PRESCRIBE",
		"diagnosis":   "过敏性皮炎",
		"basis":       "手背红疹",
		"advice":      "注意饮食",
		"rx_items":    []map[string]any{{"drug_id": 1, "boxes": 1, "dosage": "1粒", "frequency": "每日3次", "duration": "3天"}},
	})
	if resp.Code != 40001 {
		t.Fatalf("expected allergy guard 40001, got status=%d resp=%+v", code, resp)
	}

	// 8. Valid prescription: Loratadine (drug_id=2, ¥15) -> auto-deducts from ¥50 balance and issues pickup_code
	code, resp = doJSON(t, hc, "POST", base+"/v1/doctor/sessions/"+step.SessionID+"/decide", docLiToken, map[string]any{
		"action_kind": "PRESCRIBE",
		"diagnosis":   "过敏性皮炎",
		"basis":       "手背红疹伴瘙痒",
		"advice":      "避免抓挠",
		"rx_items":    []map[string]any{{"drug_id": 2, "boxes": 1, "dosage": "1片", "frequency": "每日1次", "duration": "5天"}},
	})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("prescribe failed: %d %+v", code, resp)
	}
	step.Prescription = nil
	_ = json.Unmarshal(resp.Data, &step)
	if step.FSMState != "S5_PAID_DISPENSED" || step.Prescription == nil || !strings.HasPrefix(step.Prescription.PickupCode, "PICK-") {
		t.Fatalf("expected auto-deduct pickup code: %s", string(resp.Data))
	}
	if st, _ := getImg(docLiToken); st != http.StatusUnauthorized {
		t.Fatalf("doctor retained image access after session closed: %d", st)
	}
	orderNo := step.Prescription.PayOrderNo
	pickupCode := step.Prescription.PickupCode

	// 9. Pickup order -> PICKED_UP; subsequent refund must fail
	code, resp = doJSON(t, hc, "POST", fmt.Sprintf("%s/v1/billing/orders/%s/pickup", base, orderNo), pToken, map[string]any{"pickup_code": pickupCode})
	if code != 200 || resp.Code != 0 || !strings.Contains(string(resp.Data), "PICKED_UP") {
		t.Fatalf("pickup failed: %d %+v %s", code, resp, string(resp.Data))
	}
	code, resp = doJSON(t, hc, "POST", fmt.Sprintf("%s/v1/billing/orders/%s/refund", base, orderNo), pToken, map[string]any{"reason": "test"})
	if code == 200 || resp.Code == 0 {
		t.Fatalf("refund after pickup should fail, got status=%d resp=%+v", code, resp)
	}

	// 10. Withdraw remaining ¥35 balance -> 0
	code, resp = doJSON(t, hc, "POST", base+"/v1/billing/account/withdraw", pToken, map[string]any{
		"request_id":   idgen.NewEventID(),
		"amount_cents": 0,
	})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("withdraw failed: %d %+v", code, resp)
	}

	// 11. Hybrid pay (balance ¥10 + mockpay ¥5) + refund before pickup
	code, resp = doJSON(t, hc, "POST", base+"/v1/billing/account/recharge", pToken, map[string]any{
		"request_id":   idgen.NewEventID(),
		"amount_cents": 1000,
		"channel":      "mockpay",
	})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("second recharge failed: %d %+v", code, resp)
	}
	code, resp = doJSON(t, hc, "POST", base+"/v1/consult/sessions", pToken, map[string]any{
		"chief_complaint": "皮肤瘙痒复发",
		"consult_mode":    "HUMAN",
		"doctor_id":       "DOC_002",
	})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("second session failed: %d %+v", code, resp)
	}
	var step2 struct {
		SessionID    string `json:"session_id"`
		FSMState     string `json:"fsm_state"`
		Prescription *struct {
			PayOrderNo string `json:"pay_order_no"`
		} `json:"prescription"`
	}
	_ = json.Unmarshal(resp.Data, &step2)
	code, resp = doJSON(t, hc, "POST", base+"/v1/doctor/sessions/"+step2.SessionID+"/decide", docLiToken, map[string]any{
		"action_kind": "PRESCRIBE",
		"diagnosis":   "慢性荨麻疹",
		"basis":       "复发瘙痒",
		"advice":      "按时服药",
		"rx_items":    []map[string]any{{"drug_id": 2, "boxes": 1, "dosage": "1片", "frequency": "每日1次", "duration": "5天"}},
	})
	if code != 200 || resp.Code != 0 {
		t.Fatalf("second prescribe failed: %d %+v", code, resp)
	}
	_ = json.Unmarshal(resp.Data, &step2)
	if step2.FSMState != "S4_WAIT_PAY" || step2.Prescription == nil {
		t.Fatalf("expected S4_WAIT_PAY when balance < price, got %s", string(resp.Data))
	}
	order2 := step2.Prescription.PayOrderNo
	code, resp = doJSON(t, hc, "POST", fmt.Sprintf("%s/v1/billing/orders/%s/pay", base, order2), pToken, map[string]any{
		"channel":     "mockpay",
		"use_balance": true,
	})
	if code != 200 || resp.Code != 0 || !strings.Contains(string(resp.Data), `"status":"PAID"`) {
		t.Fatalf("hybrid pay failed: %d %s", code, string(resp.Data))
	}
	code, resp = doJSON(t, hc, "POST", fmt.Sprintf("%s/v1/billing/orders/%s/refund", base, order2), pToken, map[string]any{"reason": "未取药退单"})
	if code != 200 || resp.Code != 0 || !strings.Contains(string(resp.Data), `"status":"REFUNDED"`) {
		t.Fatalf("refund before pickup failed: %d %s", code, string(resp.Data))
	}

	// 12. Verify Kafka -> record async archiving completed for session 1
	deadline := time.Now().Add(10 * time.Second)
	var archived bool
	for time.Now().Before(deadline) {
		st, r := doJSON(t, hc, "GET", base+"/v1/consult/sessions/"+step.SessionID, pToken, nil)
		if st == 200 && r.Code == 0 && strings.Contains(string(r.Data), "PICKED_UP") && strings.Contains(string(r.Data), "过敏性皮炎") {
			archived = true
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	if !archived {
		st, r := doJSON(t, hc, "GET", base+"/v1/consult/sessions/"+step.SessionID, pToken, nil)
		t.Fatalf("kafka archive did not converge in 10s: status=%d resp=%+v data=%s", st, r, string(r.Data))
	}
}
