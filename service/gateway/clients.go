package gateway

import (
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant/caseassistantservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult/consultservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
)

// Separate client pools isolate long-running operations from low-latency reads.
type Clients struct {
	Consult       consultservice.Client
	ConsultSlow   consultservice.Client
	Billing       billingservice.Client
	BillingPay    billingservice.Client
	Record        recordservice.Client
	Pharmacy      pharmacyservice.Client
	PharmacyAdmin pharmacyservice.Client
	CaseAssistant caseassistantservice.Client
}

func NewClients(cfg config.GatewayConfig) Clients {
	return Clients{
		Consult:       consultservice.MustNewClient("consult", bootstrap.RPCClientOptions(cfg.ConsultAddr)...),
		ConsultSlow:   consultservice.MustNewClient("consult", bootstrap.RPCClientOptions(cfg.ConsultAddr)...),
		Billing:       billingservice.MustNewClient("billing", bootstrap.RPCClientOptions(cfg.BillingAddr)...),
		BillingPay:    billingservice.MustNewClient("billing", bootstrap.RPCClientOptions(cfg.BillingAddr)...),
		Record:        recordservice.MustNewClient("record", bootstrap.RPCClientOptions(cfg.RecordAddr)...),
		Pharmacy:      pharmacyservice.MustNewClient("pharmacy", bootstrap.RPCClientOptions(cfg.PharmacyAddr)...),
		PharmacyAdmin: pharmacyservice.MustNewClient("pharmacy", bootstrap.RPCClientOptions(cfg.PharmacyAddr)...),
		CaseAssistant: caseassistantservice.MustNewClient("caseassistant", bootstrap.RPCClientOptions(cfg.CaseAssistantAddr)...),
	}
}
