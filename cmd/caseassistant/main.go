package main

import (
	"context"
	"encoding/base64"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant/caseassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/fault"
	"github.com/neu-software-practice/unmanned-hospital/pkg/logx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"github.com/neu-software-practice/unmanned-hospital/service/caseassistant/backupcrypto"
	"github.com/neu-software-practice/unmanned-hospital/service/caseassistant/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/caseassistant/dal"
	"github.com/neu-software-practice/unmanned-hospital/service/caseassistant/engine"
	"github.com/neu-software-practice/unmanned-hospital/service/caseassistant/handler"
	"github.com/neu-software-practice/unmanned-hospital/service/caseassistant/inpatientbilling"
	publishoutbox "github.com/neu-software-practice/unmanned-hospital/service/caseassistant/outbox"
)

func main() {
	if len(os.Args) == 2 {
		keyText := strings.TrimSpace(os.Getenv("CASEASSISTANT_BACKUP_KEY"))
		key, decodeErr := base64.StdEncoding.DecodeString(keyText)
		if decodeErr != nil || len(key) != 32 {
			log.Fatal("CASEASSISTANT_BACKUP_KEY must be Base64-encoded 32-byte key")
		}
		switch os.Args[1] {
		case "backup-encrypt":
			if err := backupcrypto.Encrypt(os.Stdout, os.Stdin, key); err != nil {
				log.Fatal(err)
			}
			return
		case "backup-decrypt":
			if err := backupcrypto.Decrypt(os.Stdout, os.Stdin, key); err != nil {
				log.Fatal(err)
			}
			return
		default:
			log.Fatal("unknown caseassistant command")
		}
	}
	logx.SetDefault("caseassistant", os.Stdout)
	if err := fault.Init(os.Getenv("FAULT_POINTS")); err != nil {
		log.Fatal(err)
	}
	cfg := config.LoadCaseAssistant()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	stopTrace, err := obs.Use(ctx, "caseassistant", os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"), os.Stderr)
	if err != nil {
		log.Fatal(err)
	}
	defer stopTrace()

	dbCtx, cancelDB := context.WithTimeout(ctx, 10*time.Second)
	db, err := dbx.Open(dbCtx, cfg.MySQLDSN, dbx.PoolConfig{})
	cancelDB()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	obs.RegisterDBStats("caseassistant", db.DB)

	recordClient := recordservice.MustNewClient(
		"record", bootstrap.RPCClientOptions(cfg.RecordAddr)...,
	)
	pharmacyClient := pharmacyservice.MustNewClient(
		"pharmacy", bootstrap.RPCClientOptions(cfg.PharmacyAddr)...,
	)
	billingClient := billingservice.MustNewClient(
		"billing", bootstrap.RPCClientOptions(cfg.BillingAddr)...,
	)
	store := dal.New(db)
	outboxPublisher, err := publishoutbox.NewKafkaPublisher(cfg.KafkaBrokers)
	if err != nil {
		log.Fatal(err)
	}
	defer outboxPublisher.Close()
	generator := engine.NewModelClient(engine.ModelConfig{
		Enabled:  cfg.LLMEnabled,
		BaseURL:  cfg.LLMBaseURL,
		APIKey:   cfg.LLMAPIKey,
		Model:    cfg.LLMModel,
		Provider: "openai-compatible",
		Timeout:  time.Duration(cfg.LLMTimeoutMS) * time.Millisecond,
	})
	qualityGenerator := engine.NewModelClient(engine.ModelConfig{
		Enabled:  cfg.QCEnabled,
		BaseURL:  cfg.QCBaseURL,
		APIKey:   cfg.QCAPIKey,
		Model:    cfg.QCModel,
		Provider: "openai-compatible-qc",
		Timeout:  time.Duration(cfg.QCTimeoutMS) * time.Millisecond,
	})
	inpatientBilling := inpatientbilling.New(
		db.DB, handler.NewBillingLedgerClient(billingClient),
	)
	service := biz.NewService(biz.Dependencies{
		Cases:              store,
		Facilities:         store,
		Encounters:         store,
		Inpatient:          store,
		Organization:       store,
		Clinical:           store,
		ObservationBatches: store,
		ScaleRules:         store,
		MDTs:               store,
		TransfusionProcess: store,
		DemoAdapter:        store,
		Results:            store,
		InpatientBilling:   inpatientBilling,
		PatientMerges:      store,
		ComplianceQueries:  store,
		RecordBatches:      store,
		OrderTaskPlanner:   store,
		Consumables:        store,
		Outbox:             store,
		Publisher:          outboxPublisher,
		Workload:           store,
		Safety:             store,
		Notifications:      store,
		Consultations:      store,
		CareDevices:        store,
		TerminalStays:      store,
		Corrections:        store,
		Rescues:            store,
		CarePlans:          store,
		Care:               store,
		Documents:          store,
		Generator:          generator,
		Quality:            store,
		QualityAI:          qualityGenerator,
		Standards:          store,
		Archives:           store,
		Access:             store,
		ImportSource:       handler.NewRecordImportClient(recordClient, cfg.RecordImportToken),
		DrugCatalog:        handler.NewDrugCatalogClient(pharmacyClient),
		DualControl:        store,
		AutomaticBilling:   store,
	})
	h := handler.New(service)
	go func() {
		for {
			processed, err := service.RunGenerationOnce(ctx)
			if err != nil {
				log.Printf("caseassistant document generation worker: %v", err)
			}
			if processed {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}()
	go func() {
		for {
			processed, err := service.RunQualityAIOnce(ctx)
			if err != nil {
				log.Printf("caseassistant quality worker: %v", err)
			}
			if processed {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}()
	go func() {
		for {
			processed, err := service.RunExportOnce(ctx)
			if err != nil {
				log.Printf("caseassistant export worker: %v", err)
			}
			if processed {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(1 * time.Second):
			}
		}
	}()
	go func() {
		for {
			processed, err := service.RunInpatientLifecycleOnce(ctx)
			if err != nil {
				log.Printf("caseassistant inpatient lifecycle worker: %v", err)
			}
			if processed {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(15 * time.Second):
			}
		}
	}()
	go func() {
		for {
			processed, err := service.RunInpatientAutomaticBillingOnce(ctx)
			if err != nil {
				log.Printf("caseassistant inpatient automatic billing worker: %v", err)
			}
			if processed {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(30 * time.Second):
			}
		}
	}()
	go func() {
		for {
			processed, err := service.RunInpatientOrderTaskPlanningOnce(ctx)
			if err != nil {
				log.Printf("caseassistant inpatient order task planner: %v", err)
			}
			if processed {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(15 * time.Second):
			}
		}
	}()
	go func() {
		for {
			processed, err := service.RunOutboxOnce(ctx)
			if err != nil {
				log.Printf("caseassistant outbox worker: %v", err)
			}
			if processed {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}()
	go func() {
		for {
			processed, err := service.RunConsultationEscalationOnce(ctx)
			if err != nil {
				log.Printf("caseassistant consultation escalation worker: %v", err)
			}
			if processed {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(15 * time.Second):
			}
		}
	}()

	addr := cfg.RPCAddr
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	srv := caseassistantservice.NewServer(
		h, bootstrap.RPCServerOptionsWithService("caseassistant", ln)...,
	)
	bootstrap.Probes(ctx, cfg.OpsAddr, []string{addr}, db.PingContext)
	if err := bootstrap.RunRPCServer(ctx, srv); err != nil {
		log.Fatal(err)
	}
}
