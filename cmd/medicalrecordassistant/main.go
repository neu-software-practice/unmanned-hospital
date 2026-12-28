package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant/medicalrecordassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/fault"
	"github.com/neu-software-practice/unmanned-hospital/pkg/inpatientadapter"
	"github.com/neu-software-practice/unmanned-hospital/pkg/logx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/backupcrypto"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/convergence"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/dal"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/engine"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/handler"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/inpatientbilling"
	publishoutbox "github.com/neu-software-practice/unmanned-hospital/service/medicalrecordassistant/outbox"
)

func main() {
	if len(os.Args) == 2 {
		keyText := strings.TrimSpace(os.Getenv("MEDICALRECORDASSISTANT_BACKUP_KEY"))
		if keyText == "" {
			keyText = strings.TrimSpace(os.Getenv("CASEASSISTANT_BACKUP_KEY"))
		}
		key, decodeErr := base64.StdEncoding.DecodeString(keyText)
		if decodeErr != nil || len(key) != 32 {
			log.Fatal("MEDICALRECORDASSISTANT_BACKUP_KEY must be Base64-encoded 32-byte key")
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
			log.Fatal("unknown medicalrecordassistant command")
		}
	}
	logx.SetDefault("medicalrecordassistant", os.Stdout)
	if err := fault.Init(os.Getenv("FAULT_POINTS")); err != nil {
		log.Fatal(err)
	}
	if config.MedicalRecordAssistantDSNNeedsRewrite() {
		log.Fatal(
			"CASEASSISTANT_MYSQL_DSN is no longer accepted; configure " +
				"MEDICALRECORDASSISTANT_MYSQL_DSN for hospital_medicalrecordassistant",
		)
	}
	cfg := config.LoadMedicalRecordAssistant()
	profile, ok := convergence.ParseProfile(os.Getenv("INPATIENT_CONVERGENCE_PROFILE"))
	if !ok {
		log.Fatal("INPATIENT_CONVERGENCE_PROFILE must be demo or full")
	}
	convergencePolicy := convergence.New(profile)
	if profile == convergence.ProfileDemo {
		log.Print("medicalrecordassistant inpatient convergence profile: demo")
	} else {
		log.Print("medicalrecordassistant inpatient convergence profile: full")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	stopTrace, err := obs.Use(ctx, "medicalrecordassistant", os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"), os.Stderr)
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
	obs.RegisterDBStats("medicalrecordassistant", db.DB)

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
	externalAdapters, err := loadExternalAdapters(
		cfg.ExternalAdaptersJSON,
	)
	if err != nil {
		log.Fatal(err)
	}
	var outpatientImport biz.OutpatientImportSource
	if cfg.TriageHTTPURL != "" || cfg.TriageInternalToken != "" {
		outpatientImport, err = handler.NewOutpatientImportClient(
			cfg.TriageHTTPURL, cfg.TriageInternalToken,
		)
		if err != nil {
			log.Fatal(err)
		}
	}
	var clinicalRequestSync biz.ClinicalRequestSync
	if cfg.ExamSchedulingURL != "" || cfg.ExamSchedulingToken != "" {
		clinicalRequestSync, err = handler.NewExamRequestSync(
			cfg.ExamSchedulingURL, cfg.ExamSchedulingToken,
		)
		if err != nil {
			log.Fatal(err)
		}
	}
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
		OutpatientImport:   outpatientImport,
		RequestSync:        clinicalRequestSync,
		DrugCatalog:        handler.NewDrugCatalogClient(pharmacyClient),
		DualControl:        store,
		AutomaticBilling:   store,
		AgentCapabilities:  store,
		AgentRuntime:       store,
		AgentGovernance:    store,
		ExternalAdapters:   externalAdapters,
		Convergence:        convergencePolicy,
	})
	h := handler.New(service).WithAgentCredentialSecret(cfg.AgentCredentialSecret)
	go func() {
		for {
			processed, err := service.RunGenerationOnce(ctx)
			if err != nil {
				log.Printf("medicalrecordassistant document generation worker: %v", err)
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
	if convergencePolicy.AllowsBackground("quality-ai") {
		go func() {
			for {
				processed, err := service.RunQualityAIOnce(ctx)
				if err != nil {
					log.Printf("medicalrecordassistant quality worker: %v", err)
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
	}
	go func() {
		for {
			processed, err := service.RunExportOnce(ctx)
			if err != nil {
				log.Printf("medicalrecordassistant export worker: %v", err)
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
				log.Printf("medicalrecordassistant inpatient lifecycle worker: %v", err)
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
	if convergencePolicy.AllowsBackground("automatic-billing") {
		go func() {
			for {
				processed, err := service.RunInpatientAutomaticBillingOnce(ctx)
				if err != nil {
					log.Printf("medicalrecordassistant inpatient automatic billing worker: %v", err)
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
	}
	go func() {
		for {
			processed, err := service.RunInpatientOrderTaskPlanningOnce(ctx)
			if err != nil {
				log.Printf("medicalrecordassistant inpatient order task planner: %v", err)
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
				log.Printf("medicalrecordassistant outbox worker: %v", err)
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
	if convergencePolicy.AllowsBackground("consultation-escalation") {
		go func() {
			for {
				processed, err := service.RunConsultationEscalationOnce(ctx)
				if err != nil {
					log.Printf("medicalrecordassistant consultation escalation worker: %v", err)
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
	}

	addr := cfg.RPCAddr
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	srv := medicalrecordassistantservice.NewServer(
		h, bootstrap.RPCServerOptionsWithService("medicalrecordassistant", ln)...,
	)
	bootstrap.Probes(ctx, cfg.OpsAddr, []string{addr}, db.PingContext)
	if err := bootstrap.RunRPCServer(ctx, srv); err != nil {
		log.Fatal(err)
	}
}

type externalAdapterConfig struct {
	Domain    string `json:"domain"`
	BaseURL   string `json:"base_url"`
	Token     string `json:"token"`
	Version   string `json:"version"`
	TimeoutMS int    `json:"timeout_ms"`
}

func loadExternalAdapters(
	raw string,
) ([]inpatientadapter.Adapter, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var configs []externalAdapterConfig
	if err := json.Unmarshal([]byte(raw), &configs); err != nil {
		return nil, fmt.Errorf("parse external adapter configuration: %w", err)
	}
	seen := map[inpatientadapter.Domain]struct{}{}
	adapters := make([]inpatientadapter.Adapter, 0, len(configs))
	for _, config := range configs {
		domain := inpatientadapter.Domain(config.Domain)
		if !domain.Valid() {
			return nil, fmt.Errorf("unsupported external adapter domain %q", config.Domain)
		}
		if _, duplicate := seen[domain]; duplicate {
			return nil, fmt.Errorf("duplicate external adapter domain %q", config.Domain)
		}
		seen[domain] = struct{}{}
		if strings.TrimSpace(config.BaseURL) == "" {
			adapters = append(adapters, inpatientadapter.NotConnected{Domain: domain})
			continue
		}
		timeout := time.Duration(config.TimeoutMS) * time.Millisecond
		adapter, err := inpatientadapter.NewHTTP(inpatientadapter.HTTPConfig{
			Domain: domain, BaseURL: config.BaseURL, Token: config.Token,
			Version: config.Version, Timeout: timeout,
		})
		if err != nil {
			return nil, fmt.Errorf("configure external adapter %s: %w", domain, err)
		}
		adapters = append(adapters, adapter)
	}
	return adapters, nil
}
