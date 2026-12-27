package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/cloudwego/kitex/client"
	"github.com/jmoiron/sqlx"
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/internal/inpatientevents"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordagent/medicalrecordagentservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant/medicalrecordassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
	"github.com/neu-software-practice/unmanned-hospital/pkg/dbx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/fault"
	"github.com/neu-software-practice/unmanned-hospital/pkg/logx"
	"github.com/neu-software-practice/unmanned-hospital/pkg/obs"
	institutionauthority "github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/authority"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/biz"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/compliance"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/coreclient"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/dal"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/engine"
	"github.com/neu-software-practice/unmanned-hospital/service/medicalrecordagent/handler"
)

func main() {
	logx.SetDefault("medicalrecordagent", os.Stdout)
	if err := fault.Init(os.Getenv("FAULT_POINTS")); err != nil {
		log.Fatal(err)
	}
	cfg := config.LoadMedicalRecordAgent()
	if cfg.CredentialSecret == "" {
		log.Fatal("MEDICALRECORDAGENT_CREDENTIAL_SECRET is required")
	}
	runMode := strings.ToLower(strings.TrimSpace(cfg.RunMode))
	switch runMode {
	case "all", "control", "worker", "reviewer":
	default:
		log.Fatalf("unsupported MEDICALRECORDAGENT_RUN_MODE %q", cfg.RunMode)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	stopTrace, err := obs.Use(
		ctx, "medicalrecordagent", os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"), os.Stderr,
	)
	if err != nil {
		log.Fatal(err)
	}
	defer stopTrace()

	dbCtx, cancelDB := context.WithTimeout(ctx, 10*time.Second)
	db, err := dbx.OpenSQL(dbCtx, cfg.MySQLDSN, dbx.PoolConfig{})
	cancelDB()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	obs.RegisterDBStats("medicalrecordagent", db)

	coreRPC := medicalrecordassistantservice.MustNewClient(
		"medicalrecordassistant",
		bootstrap.RPCClientOptions(
			cfg.MedicalRecordAssistantAddr, client.WithRPCTimeout(10*time.Second),
		)...,
	)
	store := dal.New(sqlx.NewDb(db, "mysql"))
	institutionalAuthority, err := institutionauthority.New(institutionauthority.Config{
		BaseURL: cfg.AuthorityURL, Token: cfg.AuthorityToken,
		Timeout: time.Duration(cfg.AuthorityTimeoutMS) * time.Millisecond,
	})
	if err != nil {
		log.Fatal(err)
	}
	var complianceChecker biz.ComplianceChecker = unavailableComplianceChecker{}
	if cfg.L3ComplianceURL != "" {
		complianceClient, complianceErr := compliance.New(compliance.Config{
			BaseURL: cfg.L3ComplianceURL, Token: cfg.L3ComplianceToken,
			Timeout: time.Duration(cfg.L3ComplianceTimeoutMS) * time.Millisecond,
		})
		if complianceErr != nil {
			log.Fatal(complianceErr)
		}
		complianceChecker = complianceClient
	}
	var generator biz.Generator = engine.TemplateGenerator{}
	var toolCaller biz.ToolCaller = engine.NewRuleToolCaller(generator)
	if cfg.ModelEnabled {
		modelGenerator, modelErr := engine.NewModelGenerator(engine.ModelConfig{
			Enabled: true, BaseURL: cfg.ModelBaseURL, APIKey: cfg.ModelAPIKey,
			Model: cfg.ModelName, Provider: "openai-compatible",
			Timeout: time.Duration(cfg.ModelTimeoutMS) * time.Millisecond,
		})
		if modelErr != nil {
			log.Fatal(modelErr)
		}
		generator = modelGenerator
		modelToolCaller, toolErr := engine.NewModelToolCaller(engine.ModelConfig{
			Enabled: true, BaseURL: cfg.ModelBaseURL, APIKey: cfg.ModelAPIKey,
			Model: cfg.ModelName, Provider: "openai-compatible",
			Timeout: time.Duration(cfg.ModelTimeoutMS) * time.Millisecond,
		})
		if toolErr != nil {
			log.Fatal(toolErr)
		}
		toolCaller = modelToolCaller
	}
	coreGateway := coreclient.New(coreRPC)
	var l3Reviewer biz.L3Reviewer
	if runMode != "worker" {
		l3Reviewer = engine.PolicyL3Reviewer{}
	}
	service := biz.NewService(biz.Dependencies{
		Store: store, Core: coreGateway, Catalog: coreGateway,
		Generator: generator, ToolCaller: toolCaller,
		Reviewer:        engine.PolicyReviewer{},
		ScopedAuthority: institutionalAuthority,
		L3Reviewer:      l3Reviewer, Compliance: complianceChecker,
		Options: biz.Options{
			CredentialSecret:                 cfg.CredentialSecret,
			MaxActiveTasksPerAuthorization:   cfg.MaxActiveTasksPerAuthorization,
			MaxTaskRetries:                   cfg.MaxTaskRetries,
			MaxModelTokensPerTask:            cfg.MaxModelTokensPerTask,
			InputCostMicrosPerMillionTokens:  cfg.ModelInputCostMicrosPerMillionTokens,
			OutputCostMicrosPerMillionTokens: cfg.ModelOutputCostMicrosPerMillionTokens,
			MaxModelCostMicrosPerTask:        cfg.MaxModelCostMicrosPerTask,
		},
	})
	h := handler.New(service)
	hostname, _ := os.Hostname()
	concurrency := cfg.WorkerConcurrency
	if concurrency <= 0 || concurrency > 64 {
		log.Fatal("MEDICALRECORDAGENT_WORKER_CONCURRENCY must be between 1 and 64")
	}
	runControl := runMode == "all" || runMode == "control"
	runExecution := runMode == "all" || runMode == "worker"
	runReview := runMode == "reviewer"
	if runExecution {
		for index := 0; index < concurrency; index++ {
			workerID := fmt.Sprintf(
				"medicalrecordagent-worker-%s-%d", hostname, index,
			)
			go runWorker(ctx, service, workerID)
		}
		go runReconciliation(ctx, service)
	}
	if runReview {
		for index := 0; index < concurrency; index++ {
			reviewerID := fmt.Sprintf(
				"medicalrecordagent-reviewer-%s-%d", hostname, index,
			)
			go runReviewer(ctx, service, reviewerID)
		}
	}
	if runControl {
		go func() {
			if err := inpatientevents.Consume(
				ctx, cfg.KafkaBrokers, cfg.KafkaGroupID, service,
			); err != nil && ctx.Err() == nil {
				log.Printf("medicalrecordagent inpatient event consumer: %v", err)
			}
		}()
	}
	if !runControl {
		bootstrap.Probes(ctx, cfg.OpsAddr, nil, db.PingContext)
		<-ctx.Done()
		return
	}

	addr := cfg.RPCAddr
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	srv := medicalrecordagentservice.NewServer(
		h, bootstrap.RPCServerOptionsWithService("medicalrecordagent", ln)...,
	)
	bootstrap.Probes(ctx, cfg.OpsAddr, []string{addr}, db.PingContext)
	if err := bootstrap.RunRPCServer(ctx, srv); err != nil {
		log.Fatal(err)
	}
}

type unavailableComplianceChecker struct{}

func (unavailableComplianceChecker) CheckCompliance(
	context.Context, biz.L3ComplianceRequest,
) (biz.L3ComplianceDecision, error) {
	return biz.L3ComplianceDecision{}, errors.New(
		"L3 compliance adapter is not configured",
	)
}

func runReconciliation(ctx context.Context, service *biz.Service) {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	for {
		if _, err := service.RunReconciliationOnce(ctx, 50); err != nil &&
			ctx.Err() == nil {
			log.Printf("medicalrecordagent fact reconciliation: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func runWorker(ctx context.Context, service *biz.Service, workerID string) {
	for {
		worked, err := service.RunOnce(ctx, workerID)
		if err != nil {
			log.Printf("medicalrecordagent worker: %v", err)
		}
		if worked {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func runReviewer(
	ctx context.Context, service *biz.Service, reviewerID string,
) {
	for {
		worked, err := service.RunReviewOnce(ctx, reviewerID)
		if err != nil {
			log.Printf("medicalrecordagent reviewer: %v", err)
		}
		if worked {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
