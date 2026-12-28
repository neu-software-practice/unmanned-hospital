package test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	hertzserver "github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/network/standard"
	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/server"
	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3"
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult/consultservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/drugcatalog"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/pkg/idgen"
	billinghandler "github.com/neu-software-practice/unmanned-hospital/service/billing/handler"
	"github.com/neu-software-practice/unmanned-hospital/service/billing/payment"
	billingpharmacy "github.com/neu-software-practice/unmanned-hospital/service/billing/pharmacy"
	consultbiz "github.com/neu-software-practice/unmanned-hospital/service/consult/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/engine"
	consulthandler "github.com/neu-software-practice/unmanned-hospital/service/consult/handler"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/openaicompat"
	consultstore "github.com/neu-software-practice/unmanned-hospital/service/consult/store"
	"github.com/neu-software-practice/unmanned-hospital/service/gateway"
	pharmacybiz "github.com/neu-software-practice/unmanned-hospital/service/pharmacy/biz"
	pharmacycache "github.com/neu-software-practice/unmanned-hospital/service/pharmacy/cache"
	pharmacyhandler "github.com/neu-software-practice/unmanned-hospital/service/pharmacy/handler"
	recordhandler "github.com/neu-software-practice/unmanned-hospital/service/record/handler"
	"github.com/redis/go-redis/v9"
)

type e2eAPIResp struct {
	Code      int32           `json:"code"`
	Msg       string          `json:"msg"`
	RequestID string          `json:"request_id"`
	Data      json.RawMessage `json:"data"`
}

// e2eEventBridge delivers published consult/billing events asynchronously to
// record.HandleConsultEvent, mirroring the production Kafka consumer loop.
type e2eEventBridge struct {
	ch      chan contract.ConsultEventEnvelope
	handler *recordhandler.Handler
	done    chan struct{}

	mu   sync.Mutex
	errs []error
}

func newE2EEventBridge(ctx context.Context, h *recordhandler.Handler) *e2eEventBridge {
	b := &e2eEventBridge{
		ch:      make(chan contract.ConsultEventEnvelope, 256),
		handler: h,
		done:    make(chan struct{}),
	}
	go func() {
		defer close(b.done)
		for evt := range b.ch {
			callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			err := b.handler.HandleConsultEvent(callCtx, evt)
			cancel()
			if err != nil {
				b.mu.Lock()
				b.errs = append(b.errs, fmt.Errorf("event %s (%s): %w", evt.EventID, evt.EventType, err))
				b.mu.Unlock()
			}
		}
	}()
	return b
}

func (b *e2eEventBridge) PublishConsultEvent(ctx context.Context, evt contract.ConsultEventEnvelope) error {
	select {
	case b.ch <- evt:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *e2eEventBridge) CloseAndCheck(t *testing.T) {
	t.Helper()
	close(b.ch)
	<-b.done
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, err := range b.errs {
		t.Errorf("in-process event bridge delivery failed: %v", err)
	}
}

// e2eMockPay mimics cmd/pay-mock over real HTTP for billing/payment.Client.
type e2eMockPay struct {
	srv *httptest.Server

	mu      sync.Mutex
	charges map[string]int64
	refunds map[string]int64
}

func newE2EMockPay(t *testing.T) *e2eMockPay {
	t.Helper()
	m := &e2eMockPay{
		charges: make(map[string]int64),
		refunds: make(map[string]int64),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /mockpay/charge", func(w http.ResponseWriter, r *http.Request) {
		var req payment.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OrderNo == "" || req.Amount <= 0 {
			http.Error(w, "invalid charge", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.charges[req.OrderNo] = req.Amount
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":   "SUCCESS",
			"trade_no": "TRADE_" + req.OrderNo,
		})
	})
	mux.HandleFunc("POST /mockpay/refund", func(w http.ResponseWriter, r *http.Request) {
		var req payment.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OrderNo == "" {
			http.Error(w, "invalid refund", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.refunds[req.OrderNo] = req.Amount
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":   "REFUNDED",
			"trade_no": "REFUND_" + req.OrderNo,
		})
	})
	m.srv = httptest.NewServer(mux)
	return m
}

func (m *e2eMockPay) ChargeAmount(orderNo string) (int64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.charges[orderNo]
	return v, ok
}

func (m *e2eMockPay) RefundAmount(orderNo string) (int64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.refunds[orderNo]
	return v, ok
}

func (m *e2eMockPay) FindRefundWithPrefix(prefix string) (string, int64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range m.refunds {
		if strings.HasPrefix(k, prefix) {
			return k, v, true
		}
	}
	return "", 0, false
}

// e2eMockLLM implements an OpenAI-compatible /chat/completions server driving
// triage, multi-turn AI consult, multimodal image verification, and allergy self-fix.
type e2eMockLLM struct {
	srv *httptest.Server

	mu               sync.Mutex
	sawImageDataURL  bool
	allergyAttempted bool
	selfFixTriggered bool
	lastFeedback     string
}

func newE2EMockLLM(t *testing.T) *e2eMockLLM {
	t.Helper()
	m := &e2eMockLLM{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		var userText string
		var hasImage bool
		if len(req.Messages) >= 2 {
			var parts []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				ImageURL *struct {
					URL string `json:"url"`
				} `json:"image_url"`
			}
			if json.Unmarshal(req.Messages[1].Content, &parts) == nil {
				for _, p := range parts {
					if p.Type == "text" {
						userText = p.Text
					}
					if p.Type == "image_url" && p.ImageURL != nil && strings.HasPrefix(p.ImageURL.URL, "data:image/png;base64,") {
						hasImage = true
					}
				}
			}
		}
		hasTool := func(name string) bool {
			for _, tool := range req.Tools {
				if tool.Function.Name == name {
					return true
				}
			}
			return false
		}
		replyTool := func(name string, args any) {
			raw, _ := json.Marshal(args)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{
					map[string]any{
						"message": map[string]any{
							"content": "",
							"tool_calls": []any{
								map[string]any{
									"function": map[string]any{
										"name":      name,
										"arguments": string(raw),
									},
								},
							},
						},
					},
				},
				"usage": map[string]int{
					"prompt_tokens":     120,
					"completion_tokens": 45,
					"total_tokens":      165,
				},
			})
		}

		// 1. Smart triage tool call.
		if hasTool("evaluate_doctor_match") {
			var payload struct {
				Doctors []struct {
					ID         string `json:"doctor_id"`
					Department string `json:"department"`
				} `json:"doctors"`
			}
			_ = json.Unmarshal([]byte(userText), &payload)
			matches := make([]map[string]any, 0, len(payload.Doctors))
			for _, d := range payload.Doctors {
				score := 65
				reason := "具备基础全科接诊能力"
				if strings.Contains(d.Department, "皮肤") {
					score = 95
					reason = "皮肤科专科高度匹配手背红疹瘙痒主诉"
				}
				matches = append(matches, map[string]any{
					"doctor_id":       d.ID,
					"specialty_score": score,
					"match_reason":    reason,
				})
			}
			replyTool("evaluate_doctor_match", map[string]any{
				"triage_department": "皮肤科",
				"triage_summary":    "疑似过敏性皮炎，优先推荐皮肤科医生",
				"matches":           matches,
			})
			return
		}

		// 2. AI consult step tool call.
		var input struct {
			Messages      []engine.Message  `json:"messages"`
			VerifiedDrugs []engine.DrugSpec `json:"verified_drugs"`
			Feedback      string            `json:"feedback"`
		}
		_ = json.Unmarshal([]byte(userText), &input)

		m.mu.Lock()
		if hasImage {
			m.sawImageDataURL = true
		}
		m.mu.Unlock()

		// Turn 1: patient just opened session -> ask follow-up question.
		if len(input.Messages) <= 1 {
			replyTool("ask_patient", map[string]any{
				"question": "皮疹是否伴随发热，近期是否接触过新的洗护用品或食物？",
			})
			return
		}

		// Turn 2 step 1: query pharmacy Redis mirror before prescribing.
		if len(input.VerifiedDrugs) == 0 {
			replyTool("ready_to_prescribe", map[string]any{
				"drug_names": []string{"阿莫西林胶囊", "氯雷他定片"},
			})
			return
		}

		// Turn 2 step 2: intentionally prescribe contraindicated Amoxicillin (drug_id=1) first.
		if input.Feedback == "" {
			m.mu.Lock()
			m.allergyAttempted = true
			m.mu.Unlock()
			replyTool("prescribe", map[string]any{
				"diagnosis": "接触性皮炎",
				"basis":     "手背红疹伴瘙痒，接触洗护用品后加重",
				"advice":    "避免再次接触刺激物",
				"rx_items": []map[string]any{
					{"drug_id": 1, "boxes": 1, "dosage": "1粒", "frequency": "每日3次", "duration": "3天"},
				},
			})
			return
		}

		// Turn 2 step 3: after allergy self-fix feedback, switch to safe Loratadine (drug_id=2).
		m.mu.Lock()
		m.selfFixTriggered = true
		m.lastFeedback = input.Feedback
		m.mu.Unlock()
		replyTool("prescribe", map[string]any{
			"diagnosis": "过敏性接触性皮炎",
			"basis":     "手背红疹伴明显瘙痒，规避青霉素过敏风险改用抗组胺药",
			"advice":    "避免抓挠并远离过敏原，按疗程服药",
			"rx_items": []map[string]any{
				{"drug_id": 2, "boxes": 1, "dosage": "1片", "frequency": "每日1次", "duration": "5天"},
			},
		})
	})
	m.srv = httptest.NewServer(mux)
	return m
}

var (
	reInlineIndex   = regexp.MustCompile(`,\s*INDEX\s*(?:[A-Za-z0-9_]+\s*)?\([^)]+\)`)
	reEngineClause  = regexp.MustCompile(`\s*ENGINE=InnoDB[^;]*`)
	reOnUpdateTS    = regexp.MustCompile(`\s+ON UPDATE CURRENT_TIMESTAMP(?:\(\d+\))?`)
	reAutoIncrement = regexp.MustCompile(`(?i)\bBIGINT\s+AUTO_INCREMENT\s+PRIMARY\s+KEY\b`)
	reTimestampPrec = regexp.MustCompile(`(?i)\bTIMESTAMP\(\d+\)`)
	reDefaultTSPrec = regexp.MustCompile(`(?i)\bCURRENT_TIMESTAMP\(\d+\)`)
)

func translateMySQLMigrationForSQLite(raw string) string {
	s := reInlineIndex.ReplaceAllString(raw, "")
	s = reEngineClause.ReplaceAllString(s, "")
	s = reOnUpdateTS.ReplaceAllString(s, "")
	s = reAutoIncrement.ReplaceAllString(s, "INTEGER PRIMARY KEY AUTOINCREMENT")
	s = reTimestampPrec.ReplaceAllString(s, "TIMESTAMP")
	s = reDefaultTSPrec.ReplaceAllString(s, "CURRENT_TIMESTAMP")
	return s
}

func openE2ESQLiteDB(t *testing.T, migrationPaths ...string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// Single connection keeps :memory: shared across goroutines and prevents SQLITE_BUSY.
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, p := range migrationPaths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read migration %s: %v", p, err)
		}
		ddl := translateMySQLMigrationForSQLite(string(raw))
		if _, err := db.Exec(ddl); err != nil {
			t.Fatalf("apply migration %s to sqlite: %v\nDDL:\n%s", p, err, ddl)
		}
	}
	return db
}

func applySQLiteFixture(t *testing.T, db *sql.DB, path string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read sqlite fixture %s: %v", path, err)
	}
	if _, err := db.Exec(string(raw)); err != nil {
		t.Fatalf("apply sqlite fixture %s: %v", path, err)
	}
}

func seedPharmacyCatalog(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, d := range drugcatalog.All() {
		_, err := db.Exec(
			`INSERT INTO drugs(drug_id,name,spec,unit_price_cents,stock,status,data_version) VALUES(?,?,?,?,?,1,1)`,
			d.DrugID, d.Name, d.Spec, d.UnitPriceCents, d.InitialStock,
		)
		if err != nil {
			t.Fatalf("seed drug %d: %v", d.DrugID, err)
		}
	}
}

func listenEphemeral(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen 127.0.0.1:0: %v", err)
	}
	return ln
}

type e2eStack struct {
	mr             *miniredis.Miniredis
	publicBase     string
	adminBase      string
	opsBase        string
	adminToken     string
	dispenserToken string
	pharmacyToken  string
	auditDir       string
	hc             *http.Client
	payMock        *e2eMockPay
	llmMock        *e2eMockLLM
	bridge         *e2eEventBridge
}

func startE2EStack(t *testing.T) *e2eStack {
	t.Helper()

	mediaDir := filepath.Join(t.TempDir(), "media")
	auditDir := filepath.Join(t.TempDir(), "llm-audit")

	// 1. Backing stores (registered in t.Cleanup FIRST so they close LAST).
	mr := miniredis.RunT(t)
	recordDB := openE2ESQLiteDB(t, "../migrations/record/000001_record.up.sql")
	billingDB := openE2ESQLiteDB(t, "../migrations/billing/000001_billing.up.sql")
	applySQLiteFixture(t, billingDB, "fixtures/sqlite/billing_exam_orders.sql")
	pharmacyDB := openE2ESQLiteDB(t,
		"../migrations/pharmacy/000001_outbox.up.sql",
		"../migrations/pharmacy/000002_pharmacy.up.sql",
	)
	applySQLiteFixture(t, pharmacyDB, "fixtures/sqlite/pharmacy_pickup_queue.sql")
	seedPharmacyCatalog(t, pharmacyDB)

	// 2. Mock HTTP upstreams (pay-mock + OpenAI-compatible LLM).
	payMock := newE2EMockPay(t)
	t.Cleanup(payMock.srv.Close)
	llmMock := newE2EMockLLM(t)
	t.Cleanup(llmMock.srv.Close)

	// 3. Redis clients for pharmacy and consult.
	pharmacyReadRDB := pharmacycache.NewReadClient(mr.Addr())
	t.Cleanup(func() { _ = pharmacyReadRDB.Close() })
	pharmacyWriteRDB := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1, ContextTimeoutEnabled: true})
	t.Cleanup(func() { _ = pharmacyWriteRDB.Close() })
	consultRDB := redis.NewClient(&redis.Options{Addr: mr.Addr(), ContextTimeoutEnabled: true})
	t.Cleanup(func() { _ = consultRDB.Close() })

	stackCtx, cancelStack := context.WithCancel(context.Background())

	// 4. Record service + in-process event bridge.
	recordH := recordhandler.New(recordDB)
	recordH.UseSQLiteForTesting()
	bridge := newE2EEventBridge(stackCtx, recordH)
	t.Cleanup(func() { bridge.CloseAndCheck(t) })

	// 5. Pharmacy service (SQLite + miniredis mirror + outbox syncer).
	pharmacySQLX := sqlx.NewDb(pharmacyDB, "sqlite3")
	syncer := pharmacycache.NewSyncer(pharmacySQLX, pharmacyWriteRDB)
	pharmacyH := &pharmacyhandler.Handler{
		Reader:    pharmacybiz.DrugReader{Cache: syncer.NewMirror(pharmacyReadRDB)},
		Writer:    pharmacybiz.NewDrugWriter(pharmacySQLX, syncer),
		Syncer:    syncer,
		Inventory: pharmacybiz.NewDrugInventoryReader(pharmacySQLX),
	}

	// 6. Start Kitex TTHeader RPC servers on dynamic ports.
	var rpcWG sync.WaitGroup
	startRPC := func(name string, makeSrv func(net.Listener) server.Server) string {
		ln := listenEphemeral(t)
		addr := ln.Addr().String()
		srv := makeSrv(ln)
		rpcWG.Add(1)
		go func() {
			defer rpcWG.Done()
			if err := bootstrap.RunRPCServer(stackCtx, srv); err != nil {
				t.Errorf("%s rpc server exited with error: %v", name, err)
			}
		}()
		return addr
	}

	recordAddr := startRPC("record", func(ln net.Listener) server.Server {
		return recordservice.NewServer(recordH, bootstrap.RPCServerOptionsWithService("record", ln)...)
	})
	pharmacyAddr := startRPC("pharmacy", func(ln net.Listener) server.Server {
		return pharmacyservice.NewServer(pharmacyH, bootstrap.RPCServerOptionsWithService("pharmacy", ln)...)
	})

	billingPharmacyClient := pharmacyservice.MustNewClient(
		"pharmacy",
		bootstrap.RPCClientOptions(pharmacyAddr, client.WithRPCTimeout(time.Second))...,
	)
	billingH := billinghandler.New(
		billingDB,
		payment.Client{BaseURL: payMock.srv.URL, HTTPClient: payMock.srv.Client()},
		billingpharmacy.NewClient(billingPharmacyClient),
		bridge,
	)
	billingH.UseSQLiteForTesting()
	billingAddr := startRPC("billing", func(ln net.Listener) server.Server {
		return billingservice.NewServer(billingH, bootstrap.RPCServerOptionsWithService("billing", ln)...)
	})

	consultStore := consultstore.New(consultRDB)
	llmClient := openaicompat.New(llmMock.srv.URL, "e2e-llm-key", "e2e-mock-model")
	llmClient.HTTP = llmMock.srv.Client()
	llmClient.Audit = openaicompat.NewFileAuditSink(auditDir)
	consultH := &consulthandler.Handler{Service: &consultbiz.Service{
		Sessions:     consultStore,
		Locks:        consultStore,
		Queue:        consultStore,
		Events:       bridge,
		Record:       recordservice.MustNewClient("record", bootstrap.RPCClientOptions(recordAddr, client.WithRPCTimeout(time.Second))...),
		Pharmacy:     pharmacyservice.MustNewClient("pharmacy", bootstrap.RPCClientOptions(pharmacyAddr, client.WithRPCTimeout(500*time.Millisecond))...),
		Billing:      billingservice.MustNewClient("billing", bootstrap.RPCClientOptions(billingAddr, client.WithRPCTimeout(3*time.Second))...),
		Engine:       engine.Model{Client: llmClient, Media: consultstore.Media{Dir: mediaDir}},
		SelfFixLimit: 2,
	}}
	consultAddr := startRPC("consult", func(ln net.Listener) server.Server {
		return consultservice.NewServer(consultH, bootstrap.RPCServerOptionsWithService("consult", ln)...)
	})

	// Run pharmacy syncer loop (outbox replay + automatic warmup on wake).
	syncerDone := make(chan struct{})
	go func() {
		defer close(syncerDone)
		syncer.Run(stackCtx)
	}()

	// 7. Start Hertz Gateway (Public + Admin) on dynamic ports using standard transport.
	pubLn := listenEphemeral(t)
	admLn := listenEphemeral(t)
	pubAddr := pubLn.Addr().String()
	admAddr := admLn.Addr().String()
	adminToken := "e2e-admin-secret"
	dispenserToken := "e2e-dispenser-secret"
	pharmacyToken := "e2e-pharmacy-secret"

	gwCfg := config.GatewayConfig{
		DispenserToken:             dispenserToken,
		PharmacyToken:              pharmacyToken,
		HTTPAddr:                   pubAddr,
		AdminAddr:                  admAddr,
		JWTSecret:                  "e2e-jwt-secret-key-for-testing",
		AdminToken:                 adminToken,
		MediaDir:                   mediaDir,
		ConsultAddr:                consultAddr,
		PharmacyAddr:               pharmacyAddr,
		BillingAddr:                billingAddr,
		RecordAddr:                 recordAddr,
		MedicalRecordAssistantAddr: "127.0.0.1:1",
		RateLimitRate:              1000,
		RateLimitBurst:             1000,
		ConsultMaxInFlight:         64,
	}
	gw := gateway.New(gwCfg, gateway.NewClients(gwCfg))
	pubSrv := gw.Public(pubAddr, hertzserver.WithListener(pubLn), hertzserver.WithTransport(standard.NewTransporter), hertzserver.WithExitWaitTime(200*time.Millisecond))
	admSrv := gw.Admin(admAddr, hertzserver.WithListener(admLn), hertzserver.WithTransport(standard.NewTransporter), hertzserver.WithExitWaitTime(200*time.Millisecond))

	var gwWG sync.WaitGroup
	gwWG.Add(2)
	go func() {
		defer gwWG.Done()
		_ = pubSrv.Run()
	}()
	go func() {
		defer gwWG.Done()
		_ = admSrv.Run()
	}()

	// 8. Start Probes (/livez, /readyz, /metrics) on dynamic port.
	opsLn := listenEphemeral(t)
	opsAddr := opsLn.Addr().String()
	probesDone := bootstrap.ProbesListener(
		stackCtx,
		opsLn,
		[]string{pubAddr, admAddr, recordAddr, pharmacyAddr, billingAddr, consultAddr},
		recordDB.PingContext,
		billingDB.PingContext,
		pharmacyDB.PingContext,
		func(c context.Context) error { return consultRDB.Ping(c).Err() },
	)

	hc := &http.Client{Timeout: 10 * time.Second}

	// Register graceful shutdown AFTER backing stores so LIFO stops servers before DBs close.
	t.Cleanup(func() {
		hc.CloseIdleConnections()
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer shutCancel()
		_ = admSrv.Shutdown(shutCtx)
		_ = pubSrv.Shutdown(shutCtx)
		gwWG.Wait()
		gw.WaitAsync()

		cancelStack()
		<-probesDone
		<-syncerDone
		rpcWG.Wait()
	})

	st := &e2eStack{
		mr:             mr,
		publicBase:     "http://" + pubAddr,
		adminBase:      "http://" + admAddr,
		opsBase:        "http://" + opsAddr,
		adminToken:     adminToken,
		dispenserToken: dispenserToken,
		pharmacyToken:  pharmacyToken,
		auditDir:       auditDir,
		hc:             hc,
		payMock:        payMock,
		llmMock:        llmMock,
		bridge:         bridge,
	}

	// Wait for /readyz to turn 200 and initial pharmacy warmup to settle.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := st.hc.Get(st.opsBase + "/readyz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK && mr.Exists("hospital:pharmacy:cache_ready") {
				return st
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("e2e stack failed to become ready within 5s (ops=%s)", st.opsBase)
	return nil
}

func (s *e2eStack) doJSON(t *testing.T, method, url, token string, body any) (int, e2eAPIResp) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("build request %s %s: %v", method, url, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := s.hc.Do(req)
	if err != nil {
		t.Fatalf("http %s %s failed: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response %s %s: %v", method, url, err)
	}
	var out e2eAPIResp
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s %s status=%d non-JSON body=%s", method, url, resp.StatusCode, string(raw))
	}
	return resp.StatusCode, out
}

func (s *e2eStack) uploadPNG(t *testing.T, token string, content []byte) string {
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
	_ = mw.Close()
	req, err := http.NewRequest(http.MethodPost, s.publicBase+"/v1/media/images", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := s.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out e2eAPIResp
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || out.Code != 0 {
		t.Fatalf("upload image failed: status=%d resp=%+v", resp.StatusCode, out)
	}
	var data struct {
		MediaID string `json:"media_id"`
	}
	if err := json.Unmarshal(out.Data, &data); err != nil || data.MediaID == "" {
		t.Fatalf("missing media_id: %s", string(out.Data))
	}
	return data.MediaID
}

func (s *e2eStack) fetchImage(t *testing.T, token, mediaID string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, s.publicBase+"/v1/media/images/"+mediaID, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func (s *e2eStack) registerPatient(t *testing.T, username string) (patientID, token string) {
	t.Helper()
	status, resp := s.doJSON(t, http.MethodPost, s.publicBase+"/v1/auth/patient/register", "", map[string]any{
		"username": username,
		"password": "password123",
	})
	if status != http.StatusOK || resp.Code != 0 {
		t.Fatalf("register patient %s failed: status=%d resp=%+v", username, status, resp)
	}
	var data struct {
		PatientID    string `json:"patient_id"`
		PatientToken string `json:"patient_token"`
	}
	if err := json.Unmarshal(resp.Data, &data); err != nil || data.PatientID == "" || data.PatientToken == "" {
		t.Fatalf("bad patient register payload: %s", string(resp.Data))
	}
	return data.PatientID, data.PatientToken
}

func TestBackendE2E(t *testing.T) {
	st := startE2EStack(t)

	// Shared fixtures built progressively across E2E scenarios.
	var (
		doctorID    string
		doctorToken string
		patientTok  string
		mediaID     string
		pngPayload  = []byte("\x89PNG\r\n\x1a\nE2E-RASH-IMAGE-BYTES-1234567890")
	)

	// Scenario 1: Admin CRUD (PR #6), pharmacy mirror sync, patient profile & media isolation.
	t.Run("AdminAndBaseCRUD", func(t *testing.T) {
		// Verify admin route isolation & auth.
		if status, _ := st.doJSON(t, http.MethodGet, st.publicBase+"/admin/drugs", st.adminToken, nil); status != http.StatusNotFound {
			t.Fatalf("admin route leaked on public listener: status=%d", status)
		}
		if status, _ := st.doJSON(t, http.MethodGet, st.adminBase+"/admin/drugs", "wrong-token", nil); status != http.StatusUnauthorized {
			t.Fatalf("admin auth did not reject invalid token: status=%d", status)
		}

		// POST /admin/doctors -> create doctor.
		status, resp := st.doJSON(t, http.MethodPost, st.adminBase+"/admin/doctors", st.adminToken, map[string]any{
			"username":       "doc_chen_e2e",
			"password":       "docpass123",
			"name":           "陈敏",
			"department":     "皮肤科",
			"title":          "主任医师",
			"specialties":    []string{"湿疹"},
			"bio":            "擅长皮肤过敏及皮炎诊治",
			"max_concurrent": 5,
			"online_status":  1,
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("POST /admin/doctors failed: status=%d resp=%+v", status, resp)
		}
		if strings.Contains(string(resp.Data), "docpass123") || strings.Contains(string(resp.Data), "password_hash") {
			t.Fatalf("create doctor leaked credentials: %s", string(resp.Data))
		}
		var docResp struct {
			Doctor struct {
				DoctorID    string   `json:"doctor_id"`
				Name        string   `json:"name"`
				Department  string   `json:"department"`
				Specialties []string `json:"specialties"`
			} `json:"doctor"`
		}
		if err := json.Unmarshal(resp.Data, &docResp); err != nil || !strings.HasPrefix(docResp.Doctor.DoctorID, "DOC_") {
			t.Fatalf("unexpected created doctor: %s", string(resp.Data))
		}
		doctorID = docResp.Doctor.DoctorID

		// PUT /admin/doctors/:id -> update specialties.
		status, resp = st.doJSON(t, http.MethodPut, st.adminBase+"/admin/doctors/"+doctorID, st.adminToken, map[string]any{
			"specialties": []string{"湿疹", "过敏性皮炎", "荨麻疹"},
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("PUT /admin/doctors/:id failed: status=%d resp=%+v", status, resp)
		}
		if !strings.Contains(string(resp.Data), "过敏性皮炎") || !strings.Contains(string(resp.Data), "荨麻疹") {
			t.Fatalf("updated specialties missing: %s", string(resp.Data))
		}

		// Create a second general-practice doctor so triage evaluates multiple candidates.
		status, resp = st.doJSON(t, http.MethodPost, st.adminBase+"/admin/doctors", st.adminToken, map[string]any{
			"username":       "doc_wang_e2e",
			"password":       "docpass123",
			"name":           "王磊",
			"department":     "全科",
			"title":          "主治医师",
			"specialties":    []string{"感冒发热", "慢病随访"},
			"bio":            "全科常见病诊治",
			"max_concurrent": 5,
			"online_status":  1,
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("create second doctor failed: status=%d resp=%+v", status, resp)
		}

		// New doctor logs in on public gateway.
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/auth/doctor/login", "", map[string]any{
			"username": "doc_chen_e2e",
			"password": "docpass123",
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("doctor login failed: status=%d resp=%+v", status, resp)
		}
		var docAuth struct {
			DoctorToken string `json:"doctor_token"`
			Doctor      struct {
				DoctorID    string   `json:"doctor_id"`
				Specialties []string `json:"specialties"`
			} `json:"doctor"`
		}
		if err := json.Unmarshal(resp.Data, &docAuth); err != nil || docAuth.DoctorToken == "" || docAuth.Doctor.DoctorID != doctorID {
			t.Fatalf("bad doctor login payload: %s", string(resp.Data))
		}
		doctorToken = docAuth.DoctorToken

		// Patient register & login, then check GET /v1/doctors visibility.
		_, patientTok = st.registerPatient(t, "patient_e2e_a")
		_, otherPatientTok := st.registerPatient(t, "patient_e2e_b")

		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/auth/patient/login", "", map[string]any{
			"username": "patient_e2e_a",
			"password": "password123",
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("patient login failed: status=%d resp=%+v", status, resp)
		}

		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/doctors?online_only=true", patientTok, nil)
		if status != http.StatusOK || resp.Code != 0 || !strings.Contains(string(resp.Data), doctorID) || !strings.Contains(string(resp.Data), "过敏性皮炎") {
			t.Fatalf("newly created doctor not visible to patient: status=%d data=%s", status, string(resp.Data))
		}

		// Admin pharmacy warmup, paginated inventory read, stock update -> Redis mirror sync.
		status, resp = st.doJSON(t, http.MethodPost, st.adminBase+"/admin/cache/warmup", st.adminToken, nil)
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("POST /admin/cache/warmup failed: status=%d resp=%+v", status, resp)
		}
		var warmData struct {
			LoadedCount int32 `json:"loaded_count"`
		}
		if err := json.Unmarshal(resp.Data, &warmData); err != nil || int(warmData.LoadedCount) != len(drugcatalog.All()) {
			t.Fatalf("unexpected warmup loaded_count: %s", string(resp.Data))
		}

		status, resp = st.doJSON(t, http.MethodGet, st.adminBase+"/admin/drugs?limit=5&offset=0", st.adminToken, nil)
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("GET /admin/drugs failed: status=%d resp=%+v", status, resp)
		}
		var drugsPage struct {
			Drugs []struct {
				DrugID      int64  `json:"drug_id"`
				Name        string `json:"name"`
				Stock       int32  `json:"stock"`
				DataVersion int64  `json:"data_version"`
				UpdatedAtMs int64  `json:"updated_at_ms"`
			} `json:"drugs"`
		}
		if err := json.Unmarshal(resp.Data, &drugsPage); err != nil || len(drugsPage.Drugs) != 5 || drugsPage.Drugs[0].DrugID != 1 || drugsPage.Drugs[0].UpdatedAtMs <= 0 {
			t.Fatalf("unexpected /admin/drugs page 1: %s", string(resp.Data))
		}

		status, resp = st.doJSON(t, http.MethodPut, st.adminBase+"/admin/drugs/2/stock", st.adminToken, map[string]any{
			"stock":  88,
			"status": 1,
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("PUT /admin/drugs/2/stock failed: status=%d resp=%+v", status, resp)
		}
		var stockUpd struct {
			DataVersion int64 `json:"data_version"`
		}
		if err := json.Unmarshal(resp.Data, &stockUpd); err != nil || stockUpd.DataVersion < 2 {
			t.Fatalf("expected incremented data_version, got: %s", string(resp.Data))
		}

		// Verify Redis mirror updated synchronously via doctor drug spec query.
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/doctor/drugs/specs?names=氯雷他定片,阿莫西林胶囊", doctorToken, nil)
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("GET /v1/doctor/drugs/specs failed: status=%d resp=%+v", status, resp)
		}
		var specs struct {
			Drugs []struct {
				DrugID int64  `json:"drug_id"`
				Name   string `json:"name"`
				Stock  int32  `json:"stock"`
			} `json:"drugs"`
		}
		if err := json.Unmarshal(resp.Data, &specs); err != nil || len(specs.Drugs) != 2 {
			t.Fatalf("unexpected drug specs: %s", string(resp.Data))
		}
		var loratadineStock int32
		for _, d := range specs.Drugs {
			if d.DrugID == 2 {
				loratadineStock = d.Stock
			}
		}
		if loratadineStock != 88 {
			t.Fatalf("Redis mirror did not reflect updated stock 88, got %d (data=%s)", loratadineStock, string(resp.Data))
		}

		for _, term := range []string{"雷他", "lvleitading", "LLTD"} {
			status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/doctor/drugs/specs?match=fuzzy&names="+url.QueryEscape(term), doctorToken, nil)
			specs.Drugs = nil
			if status != http.StatusOK || resp.Code != 0 || json.Unmarshal(resp.Data, &specs) != nil ||
				len(specs.Drugs) != 1 || specs.Drugs[0].DrugID != 2 || specs.Drugs[0].Stock != 88 {
				t.Fatalf("search %q: status=%d resp=%+v", term, status, resp)
			}
		}

		// Patient profile CRUD (penicillin allergy) + media upload & ownership isolation.
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/records/profile", patientTok, nil)
		if status != http.StatusOK || resp.Code != 0 || !strings.Contains(string(resp.Data), `"is_initialized":false`) {
			t.Fatalf("initial profile mismatch: status=%d data=%s", status, string(resp.Data))
		}
		status, resp = st.doJSON(t, http.MethodPut, st.publicBase+"/v1/records/profile", patientTok, map[string]any{
			"age":              29,
			"gender":           "FEMALE",
			"allergies":        []string{"青霉素"},
			"chronic_diseases": []string{"过敏性鼻炎"},
		})
		if status != http.StatusOK || resp.Code != 0 || !strings.Contains(string(resp.Data), `"is_initialized":true`) {
			t.Fatalf("profile update failed: status=%d data=%s", status, string(resp.Data))
		}
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/records/profile", patientTok, nil)
		if status != http.StatusOK || resp.Code != 0 || !strings.Contains(string(resp.Data), "青霉素") {
			t.Fatalf("saved allergy missing in profile: status=%d data=%s", status, string(resp.Data))
		}

		mediaID = st.uploadPNG(t, patientTok, pngPayload)
		if code, body := st.fetchImage(t, patientTok, mediaID); code != http.StatusOK || !bytes.Equal(body, pngPayload) {
			t.Fatalf("owner image read failed: status=%d len=%d", code, len(body))
		}
		if code, _ := st.fetchImage(t, otherPatientTok, mediaID); code != http.StatusUnauthorized {
			t.Fatalf("other patient must receive 401 on image, got %d", code)
		}
		if code, _ := st.fetchImage(t, doctorToken, mediaID); code != http.StatusUnauthorized {
			t.Fatalf("unrelated doctor must receive 401 on image, got %d", code)
		}
	})

	// Scenario 1b: Admin drug create, rename/price/spec update, atomic Redis name_idx swap, and optimistic lock conflict.
	t.Run("AdminDrugCRUDAndRenameSync", func(t *testing.T) {
		type adminDrug struct {
			DrugID         int64  `json:"drug_id"`
			Name           string `json:"name"`
			Spec           string `json:"spec"`
			UnitPriceCents int64  `json:"unit_price_cents"`
			Stock          int32  `json:"stock"`
			Status         int32  `json:"status"`
			DataVersion    int64  `json:"data_version"`
			UpdatedAtMs    int64  `json:"updated_at_ms"`
		}
		type drugSpec struct {
			DrugID         int64  `json:"drug_id"`
			Name           string `json:"name"`
			Spec           string `json:"spec"`
			UnitPriceCents int64  `json:"unit_price_cents"`
			Stock          int32  `json:"stock"`
			Status         int32  `json:"status"`
		}

		const (
			createdName = "蒙脱石散E2E测试"
			createdSpec = "3g*10袋/盒"
			renamedName = "双八面体蒙脱石散E2E"
			renamedSpec = "3g*12袋/盒"
		)

		// 1. POST /admin/drugs with auto-allocated drug_id -> data_version == 1.
		status, resp := st.doJSON(t, http.MethodPost, st.adminBase+"/admin/drugs", st.adminToken, map[string]any{
			"name":             createdName,
			"spec":             createdSpec,
			"unit_price_cents": 2450,
			"stock":            35,
			"status":           1,
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("POST /admin/drugs failed: status=%d resp=%+v", status, resp)
		}
		var createData struct {
			Drug adminDrug `json:"drug"`
		}
		if err := json.Unmarshal(resp.Data, &createData); err != nil {
			t.Fatalf("decode POST /admin/drugs response: %v (data=%s)", err, string(resp.Data))
		}
		created := createData.Drug
		if created.DrugID <= int64(len(drugcatalog.All())) ||
			created.Name != createdName ||
			created.Spec != createdSpec ||
			created.UnitPriceCents != 2450 ||
			created.Stock != 35 ||
			created.Status != 1 ||
			created.DataVersion != 1 ||
			created.UpdatedAtMs <= 0 {
			t.Fatalf("unexpected created AdminDrugInfo: %+v (raw=%s)", created, string(resp.Data))
		}

		// Immediately queryable via GET /v1/doctor/drugs/specs (Redis mirror).
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/doctor/drugs/specs?names="+url.QueryEscape(createdName), doctorToken, nil)
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("GET /v1/doctor/drugs/specs for created drug failed: status=%d resp=%+v", status, resp)
		}
		var mirrorSpecs struct {
			Drugs []drugSpec `json:"drugs"`
		}
		if err := json.Unmarshal(resp.Data, &mirrorSpecs); err != nil || len(mirrorSpecs.Drugs) != 1 {
			t.Fatalf("expected 1 created drug in Redis mirror, got err=%v data=%s", err, string(resp.Data))
		}
		if d := mirrorSpecs.Drugs[0]; d.DrugID != created.DrugID || d.Name != createdName || d.Spec != createdSpec || d.UnitPriceCents != 2450 || d.Stock != 35 || d.Status != 1 {
			t.Fatalf("Redis mirror mismatch for created drug: %+v", d)
		}

		// Immediately queryable via GET /admin/drugs (DB).
		status, resp = st.doJSON(t, http.MethodGet, st.adminBase+"/admin/drugs?limit=100&offset=0", st.adminToken, nil)
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("GET /admin/drugs failed: status=%d resp=%+v", status, resp)
		}
		var adminList struct {
			Drugs []adminDrug `json:"drugs"`
		}
		if err := json.Unmarshal(resp.Data, &adminList); err != nil {
			t.Fatalf("decode GET /admin/drugs: %v (data=%s)", err, string(resp.Data))
		}
		var foundCreated *adminDrug
		for i := range adminList.Drugs {
			if adminList.Drugs[i].DrugID == created.DrugID {
				foundCreated = &adminList.Drugs[i]
				break
			}
		}
		if foundCreated == nil || foundCreated.Name != createdName || foundCreated.Spec != createdSpec || foundCreated.UnitPriceCents != 2450 || foundCreated.Stock != 35 || foundCreated.DataVersion != 1 {
			t.Fatalf("created drug missing or mismatched in GET /admin/drugs: found=%+v", foundCreated)
		}

		// 2. PUT /admin/drugs/:drug_id updates name, spec, unit_price_cents with valid data_version=1 -> data_version == 2.
		drugURL := st.adminBase + "/admin/drugs/" + strconv.FormatInt(created.DrugID, 10)
		status, resp = st.doJSON(t, http.MethodPut, drugURL, st.adminToken, map[string]any{
			"name":             renamedName,
			"spec":             renamedSpec,
			"unit_price_cents": 2890,
			"data_version":     created.DataVersion,
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("PUT /admin/drugs/:drug_id failed: status=%d resp=%+v", status, resp)
		}
		var updateData struct {
			Drug adminDrug `json:"drug"`
		}
		if err := json.Unmarshal(resp.Data, &updateData); err != nil {
			t.Fatalf("decode PUT /admin/drugs/:drug_id response: %v (data=%s)", err, string(resp.Data))
		}
		updated := updateData.Drug
		if updated.DrugID != created.DrugID ||
			updated.Name != renamedName ||
			updated.Spec != renamedSpec ||
			updated.UnitPriceCents != 2890 ||
			updated.Stock != 35 ||
			updated.Status != 1 ||
			updated.DataVersion != 2 ||
			updated.UpdatedAtMs <= 0 {
			t.Fatalf("unexpected updated AdminDrugInfo: %+v (raw=%s)", updated, string(resp.Data))
		}

		// Old drug name is removed from Redis name_idx and no longer returned.
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/doctor/drugs/specs?names="+url.QueryEscape(createdName), doctorToken, nil)
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("GET /v1/doctor/drugs/specs for old name failed: status=%d resp=%+v", status, resp)
		}
		mirrorSpecs.Drugs = nil
		if err := json.Unmarshal(resp.Data, &mirrorSpecs); err != nil || len(mirrorSpecs.Drugs) != 0 {
			t.Fatalf("expected old drug name to be removed from Redis mirror, got err=%v data=%s", err, string(resp.Data))
		}

		// New drug name immediately resolves with updated spec & unit_price_cents.
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/doctor/drugs/specs?names="+url.QueryEscape(renamedName), doctorToken, nil)
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("GET /v1/doctor/drugs/specs for renamed drug failed: status=%d resp=%+v", status, resp)
		}
		mirrorSpecs.Drugs = nil
		if err := json.Unmarshal(resp.Data, &mirrorSpecs); err != nil || len(mirrorSpecs.Drugs) != 1 {
			t.Fatalf("expected renamed drug in Redis mirror, got err=%v data=%s", err, string(resp.Data))
		}
		if d := mirrorSpecs.Drugs[0]; d.DrugID != created.DrugID || d.Name != renamedName || d.Spec != renamedSpec || d.UnitPriceCents != 2890 || d.Stock != 35 || d.Status != 1 {
			t.Fatalf("Redis mirror mismatch for renamed drug: %+v", d)
		}

		// 3. PUT /admin/drugs/:drug_id with stale data_version returns 409 / 40901 (ErrSessionBusy).
		status, resp = st.doJSON(t, http.MethodPut, drugURL, st.adminToken, map[string]any{
			"unit_price_cents": 3100,
			"data_version":     created.DataVersion,
		})
		if status != http.StatusConflict || resp.Code != errno.ErrSessionBusy.Code {
			t.Fatalf("expected 409/%d on stale data_version, got status=%d resp=%+v", errno.ErrSessionBusy.Code, status, resp)
		}
	})

	// Scenario 2: AI consult full chain + allergy self-fix loop + auto-deduct + pickup + audit + archive.
	t.Run("AIConsultSelfFixAutoSettlePickupArchive", func(t *testing.T) {
		// Recharge wallet ¥50.00 and verify account/ledger.
		status, resp := st.doJSON(t, http.MethodPost, st.publicBase+"/v1/billing/account/recharge", patientTok, map[string]any{
			"request_id":   idgen.NewEventID(),
			"amount_cents": 5000,
			"channel":      "mockpay",
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("recharge failed: status=%d resp=%+v", status, resp)
		}
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/billing/account", patientTok, nil)
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("get account failed: status=%d resp=%+v", status, resp)
		}
		var acct struct {
			BalanceCents  int64 `json:"balance_cents"`
			AutoDeduct    bool  `json:"auto_deduct"`
			RecentLedgers []struct {
				ChangeType string `json:"change_type"`
				DeltaCents int64  `json:"delta_cents"`
			} `json:"recent_ledgers"`
		}
		if err := json.Unmarshal(resp.Data, &acct); err != nil || acct.BalanceCents != 5000 || !acct.AutoDeduct || len(acct.RecentLedgers) != 1 {
			t.Fatalf("unexpected account state: %s", string(resp.Data))
		}

		// Smart triage recommendation.
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/consult/triage", patientTok, map[string]any{
			"chief_complaint": "手背红疹伴明显瘙痒两天",
			"media_ids":       []string{mediaID},
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("triage failed: status=%d resp=%+v", status, resp)
		}
		var triage struct {
			TriageDepartment string `json:"triage_department"`
			Doctors          []struct {
				DoctorID    string `json:"doctor_id"`
				Recommended bool   `json:"recommended"`
			} `json:"doctors"`
		}
		if err := json.Unmarshal(resp.Data, &triage); err != nil || triage.TriageDepartment != "皮肤科" || len(triage.Doctors) < 2 || !triage.Doctors[0].Recommended || triage.Doctors[0].DoctorID != doctorID {
			t.Fatalf("unexpected triage result: %s", string(resp.Data))
		}

		// Turn 1: start AI consult with uploaded image -> S1_CONSULTING.
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/consult/sessions", patientTok, map[string]any{
			"chief_complaint": "手背红疹伴明显瘙痒两天",
			"media_ids":       []string{mediaID},
			"consult_mode":    "AI",
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("start AI session failed: status=%d resp=%+v", status, resp)
		}
		var step struct {
			SessionID    string `json:"session_id"`
			FSMState     string `json:"fsm_state"`
			ActionKind   string `json:"action_kind"`
			ReplyText    string `json:"reply_text"`
			Prescription *struct {
				PrescriptionID      string `json:"prescription_id"`
				Diagnosis           string `json:"diagnosis"`
				PayOrderNo          string `json:"pay_order_no"`
				PayStatus           string `json:"pay_status"`
				PickupCode          string `json:"pickup_code"`
				BalancePaidCents    int64  `json:"balance_paid_cents"`
				CurrentBalanceCents int64  `json:"current_balance_cents"`
				TotalAmountCents    int64  `json:"total_amount_cents"`
				Items               []struct {
					DrugID   int64  `json:"drug_id"`
					DrugName string `json:"drug_name"`
					Boxes    int32  `json:"boxes"`
				} `json:"items"`
			} `json:"prescription"`
		}
		if err := json.Unmarshal(resp.Data, &step); err != nil || step.SessionID == "" || step.FSMState != "S1_CONSULTING" || step.ActionKind != "ASK" {
			t.Fatalf("unexpected AI turn 1 step: %s", string(resp.Data))
		}
		sessionID := step.SessionID

		// Turn 2: chat -> ready_to_prescribe -> contraindicated Amoxicillin -> self-fix -> Loratadine -> auto-settle & dispense.
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/consult/sessions/"+sessionID+"/chat", patientTok, map[string]any{
			"message": "没有发热，前天接触了新洗衣液后开始起疹子",
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("AI turn 2 chat failed: status=%d resp=%+v", status, resp)
		}
		step.Prescription = nil
		if err := json.Unmarshal(resp.Data, &step); err != nil || step.FSMState != "S5_PAID_DISPENSED" || step.Prescription == nil {
			t.Fatalf("expected S5_PAID_DISPENSED with prescription: %s", string(resp.Data))
		}
		rx := step.Prescription
		if rx.PayStatus != "PAID" || !strings.HasPrefix(rx.PickupCode, "PICK-") || rx.BalancePaidCents != 1500 || rx.CurrentBalanceCents != 3500 || len(rx.Items) != 1 || rx.Items[0].DrugName != "氯雷他定片" {
			t.Fatalf("unexpected settled prescription: %+v", rx)
		}

		// Verify LLM actually saw the multimodal image and executed the allergy self-fix loop.
		st.llmMock.mu.Lock()
		sawImage := st.llmMock.sawImageDataURL
		allergyAttempted := st.llmMock.allergyAttempted
		selfFixTriggered := st.llmMock.selfFixTriggered
		lastFeedback := st.llmMock.lastFeedback
		st.llmMock.mu.Unlock()
		if !sawImage || !allergyAttempted || !selfFixTriggered || !strings.Contains(lastFeedback, "青霉素") {
			t.Fatalf("expected multimodal + allergy self-fix loop: sawImage=%v allergy=%v selfFix=%v feedback=%q",
				sawImage, allergyAttempted, selfFixTriggered, lastFeedback)
		}

		// Verify FileAuditSink wrote valid JSONL without raw base64 image content.
		auditPath := filepath.Join(st.auditDir, sessionID+".jsonl")
		auditRaw, err := os.ReadFile(auditPath)
		if err != nil {
			t.Fatalf("read LLM audit log %s: %v", auditPath, err)
		}
		b64PNG := base64.StdEncoding.EncodeToString(pngPayload)
		if strings.Contains(string(auditRaw), b64PNG) || strings.Contains(string(auditRaw), "data:image/png;base64") {
			t.Fatalf("LLM audit log leaked base64 image content: %s", string(auditRaw))
		}
		lines := strings.Split(strings.TrimSpace(string(auditRaw)), "\n")
		if len(lines) < 4 {
			t.Fatalf("expected at least 4 LLM audit records (ask + query + rejected rx + fixed rx), got %d:\n%s", len(lines), string(auditRaw))
		}
		for i, line := range lines {
			var rec openaicompat.AuditRecord
			if err := json.Unmarshal([]byte(line), &rec); err != nil || rec.SessionID != sessionID || rec.ToolName == "" {
				t.Fatalf("invalid JSONL audit record #%d: err=%v line=%s", i, err, line)
			}
		}

		// Verify GET /v1/billing/orders (PR #6 pagination + status filter).
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/billing/orders?limit=10&offset=0&status=PAID", patientTok, nil)
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("GET /v1/billing/orders failed: status=%d resp=%+v", status, resp)
		}
		var orderList struct {
			Orders []struct {
				OrderNo    string `json:"order_no"`
				Status     string `json:"status"`
				PickupCode string `json:"pickup_code"`
			} `json:"orders"`
			CurrentBalanceCents int64 `json:"current_balance_cents"`
		}
		if err := json.Unmarshal(resp.Data, &orderList); err != nil || len(orderList.Orders) != 1 || orderList.Orders[0].OrderNo != rx.PayOrderNo || orderList.CurrentBalanceCents != 3500 {
			t.Fatalf("unexpected paid order list: %s", string(resp.Data))
		}
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/billing/orders?status=UNPAID", patientTok, nil)
		if status != http.StatusOK || resp.Code != 0 || !strings.Contains(string(resp.Data), `"orders":[]`) {
			t.Fatalf("expected empty UNPAID orders list, got: %s", string(resp.Data))
		}

		// Pickup order -> PICKED_UP; verify pharmacy Redis mirror decremented stock (88 -> 87).
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/billing/orders/"+rx.PayOrderNo+"/pickup", patientTok, map[string]any{
			"pickup_code": rx.PickupCode,
		})
		if status != http.StatusOK || resp.Code != 0 || !strings.Contains(string(resp.Data), `"status":"PICKED_UP"`) {
			t.Fatalf("pickup order failed: status=%d data=%s", status, string(resp.Data))
		}
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/doctor/drugs/specs?names=氯雷他定片", doctorToken, nil)
		if status != http.StatusOK || resp.Code != 0 || !strings.Contains(string(resp.Data), `"stock":87`) {
			t.Fatalf("expected Loratadine stock 87 in Redis mirror after dispense, got status=%d data=%s", status, string(resp.Data))
		}

		// Verify cross-service event archiving to record (GET /v1/records/me & GET /v1/consult/sessions/:id).
		deadline := time.Now().Add(3 * time.Second)
		var archived bool
		for time.Now().Before(deadline) {
			s1, r1 := st.doJSON(t, http.MethodGet, st.publicBase+"/v1/consult/sessions/"+sessionID, patientTok, nil)
			s2, r2 := st.doJSON(t, http.MethodGet, st.publicBase+"/v1/records/me?limit=10&offset=0", patientTok, nil)
			if s1 == http.StatusOK && r1.Code == 0 &&
				strings.Contains(string(r1.Data), `"final_state":"S5_PAID_DISPENSED"`) &&
				strings.Contains(string(r1.Data), `"order_status":"PICKED_UP"`) &&
				strings.Contains(string(r1.Data), "过敏性接触性皮炎") &&
				s2 == http.StatusOK && r2.Code == 0 &&
				strings.Contains(string(r2.Data), sessionID) {
				archived = true
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !archived {
			_, r1 := st.doJSON(t, http.MethodGet, st.publicBase+"/v1/consult/sessions/"+sessionID, patientTok, nil)
			_, r2 := st.doJSON(t, http.MethodGet, st.publicBase+"/v1/records/me", patientTok, nil)
			t.Fatalf("record archiving did not converge: detail=%s list=%s", string(r1.Data), string(r2.Data))
		}
	})

	// Scenario 3: Human doctor multi-session queue + hybrid payment + refund/restock + withdrawal.
	t.Run("HumanConsultMultiSessionHybridPayRefundWithdraw", func(t *testing.T) {
		// Fresh low-balance patient C (¥1.00).
		_, lowBalTok := st.registerPatient(t, "patient_e2e_lowbal")
		status, resp := st.doJSON(t, http.MethodPut, st.publicBase+"/v1/records/profile", lowBalTok, map[string]any{
			"age":              34,
			"gender":           "MALE",
			"allergies":        []string{},
			"chronic_diseases": []string{},
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("save low-bal profile failed: status=%d resp=%+v", status, resp)
		}
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/billing/account/recharge", lowBalTok, map[string]any{
			"request_id":   idgen.NewEventID(),
			"amount_cents": 100,
			"channel":      "mockpay",
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("low-bal recharge failed: status=%d resp=%+v", status, resp)
		}

		// Open two concurrent HUMAN sessions to the same doctor to verify multi-session queue.
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/consult/sessions", lowBalTok, map[string]any{
			"chief_complaint": "手臂突发风团伴瘙痒",
			"consult_mode":    "HUMAN",
			"doctor_id":       doctorID,
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("start human session 1 failed: status=%d resp=%+v", status, resp)
		}
		var hStep struct {
			SessionID    string `json:"session_id"`
			FSMState     string `json:"fsm_state"`
			Prescription *struct {
				PayOrderNo string `json:"pay_order_no"`
				PayStatus  string `json:"pay_status"`
			} `json:"prescription"`
		}
		if err := json.Unmarshal(resp.Data, &hStep); err != nil || hStep.SessionID == "" || hStep.FSMState != "S_WAIT_DOCTOR" {
			t.Fatalf("unexpected human session 1 start: %s", string(resp.Data))
		}
		humanSessionID := hStep.SessionID

		// Second concurrent patient queues to the same doctor.
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/consult/sessions", patientTok, map[string]any{
			"chief_complaint": "小腿皮肤干燥脱屑",
			"consult_mode":    "HUMAN",
			"doctor_id":       doctorID,
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("start human session 2 failed: status=%d resp=%+v", status, resp)
		}

		// Doctor lists active queue -> active_count == 2.
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/doctor/sessions", doctorToken, nil)
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("GET /v1/doctor/sessions failed: status=%d resp=%+v", status, resp)
		}
		var docQueue struct {
			ActiveCount int32 `json:"active_count"`
			Sessions    []struct {
				SessionID string `json:"session_id"`
				FSMState  string `json:"fsm_state"`
			} `json:"sessions"`
		}
		if err := json.Unmarshal(resp.Data, &docQueue); err != nil || docQueue.ActiveCount != 2 || len(docQueue.Sessions) != 2 {
			t.Fatalf("expected 2 active sessions in doctor queue, got: %s", string(resp.Data))
		}

		// Doctor views session detail and checks drug stock before prescribing.
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/doctor/sessions/"+humanSessionID, doctorToken, nil)
		if status != http.StatusOK || resp.Code != 0 || !strings.Contains(string(resp.Data), "手臂突发风团伴瘙痒") {
			t.Fatalf("GET /v1/doctor/sessions/:id failed: status=%d data=%s", status, string(resp.Data))
		}
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/doctor/drugs/specs?names=氯雷他定片", doctorToken, nil)
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("doctor drug spec query failed: status=%d resp=%+v", status, resp)
		}
		var preSpec struct {
			Drugs []struct {
				Stock int32 `json:"stock"`
			} `json:"drugs"`
		}
		if err := json.Unmarshal(resp.Data, &preSpec); err != nil || len(preSpec.Drugs) != 1 {
			t.Fatalf("bad pre-dispense drug spec: %s", string(resp.Data))
		}
		stockBefore := preSpec.Drugs[0].Stock

		// Doctor asks a follow-up question first -> S1_CONSULTING.
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/doctor/sessions/"+humanSessionID+"/decide", doctorToken, map[string]any{
			"action_kind": "ASK",
			"question":    "风团出现多长时间了，有无胸闷或呼吸困难？",
		})
		if status != http.StatusOK || resp.Code != 0 || !strings.Contains(string(resp.Data), `"fsm_state":"S1_CONSULTING"`) {
			t.Fatalf("doctor ASK decide failed: status=%d data=%s", status, string(resp.Data))
		}

		// Patient replies -> back to S_WAIT_DOCTOR.
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/consult/sessions/"+humanSessionID+"/chat", lowBalTok, map[string]any{
			"message": "刚起半天，无胸闷呼吸困难",
		})
		if status != http.StatusOK || resp.Code != 0 || !strings.Contains(string(resp.Data), `"fsm_state":"S_WAIT_DOCTOR"`) {
			t.Fatalf("patient reply to doctor failed: status=%d data=%s", status, string(resp.Data))
		}

		// Doctor prescribes Loratadine (¥15.00 > ¥1.00 balance) -> S4_WAIT_PAY with UNPAID order.
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/doctor/sessions/"+humanSessionID+"/decide", doctorToken, map[string]any{
			"action_kind": "PRESCRIBE",
			"diagnosis":   "急性荨麻疹",
			"basis":       "手臂风团伴明显瘙痒",
			"advice":      "清淡饮食，按时服药",
			"rx_items":    []map[string]any{{"drug_id": 2, "boxes": 1, "dosage": "1片", "frequency": "每日1次", "duration": "5天"}},
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("doctor PRESCRIBE failed: status=%d resp=%+v", status, resp)
		}
		hStep.Prescription = nil
		if err := json.Unmarshal(resp.Data, &hStep); err != nil || hStep.FSMState != "S4_WAIT_PAY" || hStep.Prescription == nil || hStep.Prescription.PayStatus != "UNPAID" {
			t.Fatalf("expected S4_WAIT_PAY UNPAID order, got: %s", string(resp.Data))
		}
		orderNo := hStep.Prescription.PayOrderNo

		// Hybrid pay: ¥1.00 balance + ¥14.00 mockpay channel -> PAID + PICK-xxxxxx + stock decremented.
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/billing/orders/"+orderNo+"/pay", lowBalTok, map[string]any{
			"channel":     "mockpay",
			"use_balance": true,
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("hybrid pay failed: status=%d resp=%+v", status, resp)
		}
		var paidOrder struct {
			Status              string `json:"status"`
			BalancePaidCents    int64  `json:"balance_paid_cents"`
			ChannelPaidCents    int64  `json:"channel_paid_cents"`
			CurrentBalanceCents int64  `json:"current_balance_cents"`
			PickupCode          string `json:"pickup_code"`
		}
		if err := json.Unmarshal(resp.Data, &paidOrder); err != nil || paidOrder.Status != "PAID" ||
			paidOrder.BalancePaidCents != 100 || paidOrder.ChannelPaidCents != 1400 ||
			paidOrder.CurrentBalanceCents != 0 || !strings.HasPrefix(paidOrder.PickupCode, "PICK-") {
			t.Fatalf("unexpected hybrid pay result: %s", string(resp.Data))
		}
		if charged, ok := st.payMock.ChargeAmount(orderNo); !ok || charged != 1400 {
			t.Fatalf("expected mockpay channel charge 1400 for %s, got ok=%v amount=%d", orderNo, ok, charged)
		}
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/doctor/drugs/specs?names=氯雷他定片", doctorToken, nil)
		if status != http.StatusOK || resp.Code != 0 || !strings.Contains(string(resp.Data), fmt.Sprintf(`"stock":%d`, stockBefore-1)) {
			t.Fatalf("expected stock %d after hybrid pay dispense, got: %s", stockBefore-1, string(resp.Data))
		}

		// Refund before pickup -> REFUNDED, stock restored in Redis mirror, ¥1.00 returned to wallet, ¥14.00 refunded to channel.
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/billing/orders/"+orderNo+"/refund", lowBalTok, map[string]any{
			"reason": "未取药申请退单",
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("refund order failed: status=%d resp=%+v", status, resp)
		}
		var refundedOrder struct {
			Status              string `json:"status"`
			CurrentBalanceCents int64  `json:"current_balance_cents"`
		}
		if err := json.Unmarshal(resp.Data, &refundedOrder); err != nil || refundedOrder.Status != "REFUNDED" || refundedOrder.CurrentBalanceCents != 100 {
			t.Fatalf("unexpected refund result: %s", string(resp.Data))
		}
		if refundedAmt, ok := st.payMock.RefundAmount(orderNo); !ok || refundedAmt != 1400 {
			t.Fatalf("expected mockpay channel refund 1400 for %s, got ok=%v amount=%d", orderNo, ok, refundedAmt)
		}
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/doctor/drugs/specs?names=氯雷他定片", doctorToken, nil)
		if status != http.StatusOK || resp.Code != 0 || !strings.Contains(string(resp.Data), fmt.Sprintf(`"stock":%d`, stockBefore)) {
			t.Fatalf("expected stock restored to %d in Redis mirror after refund, got: %s", stockBefore, string(resp.Data))
		}

		// Verify refunded status is archived in record.
		deadline := time.Now().Add(3 * time.Second)
		var refundArchived bool
		for time.Now().Before(deadline) {
			s1, r1 := st.doJSON(t, http.MethodGet, st.publicBase+"/v1/consult/sessions/"+humanSessionID, lowBalTok, nil)
			if s1 == http.StatusOK && r1.Code == 0 && strings.Contains(string(r1.Data), `"order_status":"REFUNDED"`) {
				refundArchived = true
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !refundArchived {
			_, r1 := st.doJSON(t, http.MethodGet, st.publicBase+"/v1/consult/sessions/"+humanSessionID, lowBalTok, nil)
			t.Fatalf("refunded order status not archived in record: %s", string(r1.Data))
		}

		// Withdraw remaining ¥1.00 wallet balance (amount_cents=0 withdraws all).
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/billing/account/withdraw", lowBalTok, map[string]any{
			"request_id":   idgen.NewEventID(),
			"amount_cents": 0,
		})
		if status != http.StatusOK || resp.Code != 0 || !strings.Contains(string(resp.Data), `"balance_cents":0`) {
			t.Fatalf("withdraw balance failed: status=%d data=%s", status, string(resp.Data))
		}
		if _, amt, ok := st.payMock.FindRefundWithPrefix("WDR_"); !ok || amt != 100 {
			t.Fatalf("expected mockpay withdrawal refund 100, got ok=%v amount=%d", ok, amt)
		}
	})

	// Scenario 3b: Pharmacy natively owns pickup queue & dispenser redemption; billing receives async MarkOrderPickedUp sync.
	t.Run("DispenserAndPharmacyQueueDecoupledFromBilling", func(t *testing.T) {
		_, pickupPatientTok := st.registerPatient(t, "patient_e2e_pickup")
		status, resp := st.doJSON(t, http.MethodPut, st.publicBase+"/v1/records/profile", pickupPatientTok, map[string]any{
			"age":              28,
			"gender":           "FEMALE",
			"allergies":        []string{},
			"chronic_diseases": []string{},
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("save pickup patient profile failed: status=%d resp=%+v", status, resp)
		}
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/billing/account/recharge", pickupPatientTok, map[string]any{
			"request_id":   idgen.NewEventID(),
			"amount_cents": 5000,
			"channel":      "mockpay",
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("recharge pickup patient wallet failed: status=%d resp=%+v", status, resp)
		}

		// Start HUMAN session and have doctor prescribe Loratadine (2 boxes = ¥30.00, auto-deducted -> PAID + PICK-xxxxxx).
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/consult/sessions", pickupPatientTok, map[string]any{
			"chief_complaint": "季节性过敏打喷嚏流涕",
			"consult_mode":    "HUMAN",
			"doctor_id":       doctorID,
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("start human session for pickup failed: status=%d resp=%+v", status, resp)
		}
		var startStep struct {
			SessionID string `json:"session_id"`
			FSMState  string `json:"fsm_state"`
		}
		if err := json.Unmarshal(resp.Data, &startStep); err != nil || startStep.SessionID == "" || startStep.FSMState != "S_WAIT_DOCTOR" {
			t.Fatalf("unexpected pickup session start: %s", string(resp.Data))
		}
		pickupSessionID := startStep.SessionID

		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/doctor/sessions/"+pickupSessionID+"/decide", doctorToken, map[string]any{
			"action_kind": "PRESCRIBE",
			"diagnosis":   "季节性过敏性鼻炎",
			"basis":       "打喷嚏流涕明显",
			"advice":      "规避花粉过敏原，按时服药",
			"rx_items":    []map[string]any{{"drug_id": 2, "boxes": 2, "dosage": "1片", "frequency": "每日1次", "duration": "10天"}},
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("doctor PRESCRIBE for pickup failed: status=%d resp=%+v", status, resp)
		}
		var rxStep struct {
			FSMState     string `json:"fsm_state"`
			Prescription *struct {
				PayOrderNo string `json:"pay_order_no"`
				PayStatus  string `json:"pay_status"`
				PickupCode string `json:"pickup_code"`
			} `json:"prescription"`
		}
		if err := json.Unmarshal(resp.Data, &rxStep); err != nil || rxStep.FSMState != "S5_PAID_DISPENSED" || rxStep.Prescription == nil ||
			rxStep.Prescription.PayStatus != "PAID" || rxStep.Prescription.PayOrderNo == "" || !strings.HasPrefix(rxStep.Prescription.PickupCode, "PICK-") {
			t.Fatalf("expected auto-settled PAID medication order, got: %s", string(resp.Data))
		}
		orderNo := rxStep.Prescription.PayOrderNo
		pickupCode := rxStep.Prescription.PickupCode

		// 1. GET /v1/pharmacy/queue (with PharmacyToken) lists the order natively from pharmacy without exposing pickup_code.
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/pharmacy/queue?limit=20&offset=0", st.pharmacyToken, nil)
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("GET /v1/pharmacy/queue failed: status=%d resp=%+v", status, resp)
		}
		if strings.Contains(string(resp.Data), pickupCode) {
			t.Fatalf("GET /v1/pharmacy/queue leaked pickup_code %s: %s", pickupCode, string(resp.Data))
		}
		var queueResp struct {
			Total int64 `json:"total"`
			Items []struct {
				OrderNo  string `json:"order_no"`
				Source   string `json:"source"`
				PaidAtMs int64  `json:"paid_at_ms"`
				Items    []struct {
					DrugID   int64  `json:"drug_id"`
					DrugName string `json:"drug_name"`
					Spec     string `json:"spec"`
					Boxes    int32  `json:"boxes"`
				} `json:"items"`
			} `json:"items"`
		}
		if err := json.Unmarshal(resp.Data, &queueResp); err != nil || queueResp.Total < 1 {
			t.Fatalf("unexpected pharmacy queue response: err=%v data=%s", err, string(resp.Data))
		}
		var foundInQueue bool
		for _, entry := range queueResp.Items {
			if entry.OrderNo == orderNo {
				foundInQueue = true
				if entry.Source != "ONLINE" || entry.PaidAtMs <= 0 || len(entry.Items) != 1 ||
					entry.Items[0].DrugID != 2 || entry.Items[0].DrugName != "氯雷他定片" ||
					entry.Items[0].Spec != "10片/盒" || entry.Items[0].Boxes != 2 {
					t.Fatalf("unexpected pharmacy queue entry for %s: %+v", orderNo, entry)
				}
				break
			}
		}
		if !foundInQueue {
			t.Fatalf("order %s missing from GET /v1/pharmacy/queue: %s", orderNo, string(resp.Data))
		}

		// 2. POST /v1/dispenser/preview (with DispenserToken) returns status="PAID" and drug name/spec/boxes without exposing pickup_code.
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/dispenser/preview", st.dispenserToken, map[string]any{
			"pickup_code": pickupCode,
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("POST /v1/dispenser/preview failed: status=%d resp=%+v", status, resp)
		}
		if strings.Contains(string(resp.Data), pickupCode) {
			t.Fatalf("POST /v1/dispenser/preview leaked pickup_code %s: %s", pickupCode, string(resp.Data))
		}
		var previewResp struct {
			Status string `json:"status"`
			Items  []struct {
				DrugName string `json:"drug_name"`
				Spec     string `json:"spec"`
				Boxes    int32  `json:"boxes"`
			} `json:"items"`
		}
		if err := json.Unmarshal(resp.Data, &previewResp); err != nil || previewResp.Status != "PAID" ||
			len(previewResp.Items) != 1 || previewResp.Items[0].DrugName != "氯雷他定片" ||
			previewResp.Items[0].Spec != "10片/盒" || previewResp.Items[0].Boxes != 2 {
			t.Fatalf("unexpected dispenser preview response: %s", string(resp.Data))
		}

		// 3. POST /v1/dispenser/confirm returns status="PICKED_UP".
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/dispenser/confirm", st.dispenserToken, map[string]any{
			"pickup_code": pickupCode,
		})
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("POST /v1/dispenser/confirm failed: status=%d resp=%+v", status, resp)
		}
		var confirmResp struct {
			Status string `json:"status"`
			Items  []struct {
				DrugName string `json:"drug_name"`
				Spec     string `json:"spec"`
				Boxes    int32  `json:"boxes"`
			} `json:"items"`
		}
		if err := json.Unmarshal(resp.Data, &confirmResp); err != nil || confirmResp.Status != "PICKED_UP" ||
			len(confirmResp.Items) != 1 || confirmResp.Items[0].DrugName != "氯雷他定片" ||
			confirmResp.Items[0].Spec != "10片/盒" || confirmResp.Items[0].Boxes != 2 {
			t.Fatalf("unexpected dispenser confirm response: %s", string(resp.Data))
		}

		// 4. Poll GET /v1/billing/orders/:no until async MarkOrderPickedUp converges billing status to PICKED_UP.
		deadline := time.Now().Add(3 * time.Second)
		var billingPickedUp bool
		for time.Now().Before(deadline) {
			s1, r1 := st.doJSON(t, http.MethodGet, st.publicBase+"/v1/billing/orders/"+orderNo, pickupPatientTok, nil)
			if s1 == http.StatusOK && r1.Code == 0 && strings.Contains(string(r1.Data), `"status":"PICKED_UP"`) {
				billingPickedUp = true
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !billingPickedUp {
			_, r1 := st.doJSON(t, http.MethodGet, st.publicBase+"/v1/billing/orders/"+orderNo, pickupPatientTok, nil)
			t.Fatalf("billing order %s did not converge to PICKED_UP asynchronously: %s", orderNo, string(r1.Data))
		}

		// 5. GET /v1/pharmacy/queue no longer lists the picked-up order.
		status, resp = st.doJSON(t, http.MethodGet, st.publicBase+"/v1/pharmacy/queue?limit=20&offset=0", st.pharmacyToken, nil)
		if status != http.StatusOK || resp.Code != 0 {
			t.Fatalf("GET /v1/pharmacy/queue after confirm failed: status=%d resp=%+v", status, resp)
		}
		if strings.Contains(string(resp.Data), orderNo) {
			t.Fatalf("picked-up order %s still listed in GET /v1/pharmacy/queue: %s", orderNo, string(resp.Data))
		}

		// 6. Verify record archives PICKED_UP for this session.
		deadline = time.Now().Add(3 * time.Second)
		var recordArchived bool
		for time.Now().Before(deadline) {
			s1, r1 := st.doJSON(t, http.MethodGet, st.publicBase+"/v1/consult/sessions/"+pickupSessionID, pickupPatientTok, nil)
			if s1 == http.StatusOK && r1.Code == 0 &&
				strings.Contains(string(r1.Data), `"final_state":"S5_PAID_DISPENSED"`) &&
				strings.Contains(string(r1.Data), `"order_status":"PICKED_UP"`) {
				recordArchived = true
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !recordArchived {
			_, r1 := st.doJSON(t, http.MethodGet, st.publicBase+"/v1/consult/sessions/"+pickupSessionID, pickupPatientTok, nil)
			t.Fatalf("record did not archive PICKED_UP for session %s: %s", pickupSessionID, string(r1.Data))
		}

		// 7. Subsequent refund after PICKED_UP must be rejected.
		status, resp = st.doJSON(t, http.MethodPost, st.publicBase+"/v1/billing/orders/"+orderNo+"/refund", pickupPatientTok, map[string]any{
			"reason": "已取药后尝试退单",
		})
		if status != http.StatusBadRequest || resp.Code != errno.ErrInvalidParam.Code {
			t.Fatalf("expected 400/%d refund rejection after PICKED_UP, got status=%d resp=%+v", errno.ErrInvalidParam.Code, status, resp)
		}
	})

	// Scenario 4: Pharmacy Redis cache fail-fast resilience + /livez, /readyz, /metrics verification (PR #4).
	t.Run("PharmacyCacheFailFastAndObservability", func(t *testing.T) {
		// Clear cache_ready flag in miniredis; drug query MUST fail-fast with 503/50301 without hitting MySQL.
		st.mr.Del("hospital:pharmacy:cache_ready")

		status, resp := st.doJSON(t, http.MethodGet, st.publicBase+"/v1/doctor/drugs/specs?names=氯雷他定片", doctorToken, nil)
		if status != http.StatusServiceUnavailable || resp.Code != 50301 {
			t.Fatalf("expected fail-fast 503/50301 when cache_ready missing, got status=%d resp=%+v", status, resp)
		}

		// Fail-fast query wakes Syncer.Run for automatic warmup recovery back to 200.
		deadline := time.Now().Add(3 * time.Second)
		var recovered bool
		for time.Now().Before(deadline) {
			s1, r1 := st.doJSON(t, http.MethodGet, st.publicBase+"/v1/doctor/drugs/specs?names=氯雷他定片", doctorToken, nil)
			if s1 == http.StatusOK && r1.Code == 0 && strings.Contains(string(r1.Data), "氯雷他定片") {
				recovered = true
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !recovered {
			t.Fatal("pharmacy Redis mirror did not recover to 200 after warmup")
		}

		// Verify /livez, /readyz, and /metrics Prometheus exposition.
		for _, path := range []string{"/livez", "/readyz"} {
			r, err := st.hc.Get(st.opsBase + path)
			if err != nil {
				t.Fatalf("GET %s failed: %v", path, err)
			}
			_ = r.Body.Close()
			if r.StatusCode != http.StatusOK {
				t.Fatalf("GET %s returned %d, want 200", path, r.StatusCode)
			}
		}

		r, err := st.hc.Get(st.opsBase + "/metrics")
		if err != nil {
			t.Fatalf("GET /metrics failed: %v", err)
		}
		metricsRaw, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET /metrics returned %d, want 200", r.StatusCode)
		}
		metricsText := string(metricsRaw)
		for _, want := range []string{
			"hospital_http_requests_total",
			"hospital_rpc_duration_seconds",
			`service="record"`,
			`service="pharmacy"`,
			`service="billing"`,
			`service="consult"`,
			`hospital_pharmacy_cache_queries_total{result="hit"}`,
			`hospital_pharmacy_cache_queries_total{result="not_ready"}`,
			`hospital_pharmacy_warmup_total{result="ok"}`,
		} {
			if !strings.Contains(metricsText, want) {
				t.Errorf("expected /metrics to contain %q", want)
			}
		}
	})
}
