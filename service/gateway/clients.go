package gateway

import (
	"github.com/neu-software-practice/unmanned-hospital/internal/bootstrap"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing/billingservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult/consultservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record/recordservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/config"
)

// Separate clients keep long-running operations out of the read pools.
type Clients struct {
	Consult, Slow     consultservice.Client
	Billing, Payments billingservice.Client
	Record            recordservice.Client
	Pharmacy, Admin   pharmacyservice.Client
}

func NewClients(cfg config.Config) Clients {
	return Clients{
		Consult:  consultservice.MustNewClient("consult", bootstrap.RPCClientOptions(cfg.ConsultAddr)...),
		Slow:     consultservice.MustNewClient("consult", bootstrap.RPCClientOptions(cfg.ConsultAddr)...),
		Billing:  billingservice.MustNewClient("billing", bootstrap.RPCClientOptions(cfg.BillingAddr)...),
		Payments: billingservice.MustNewClient("billing", bootstrap.RPCClientOptions(cfg.BillingAddr)...),
		Record:   recordservice.MustNewClient("record", bootstrap.RPCClientOptions(cfg.RecordAddr)...),
		Pharmacy: pharmacyservice.MustNewClient("pharmacy", bootstrap.RPCClientOptions(cfg.PharmacyAddr)...),
		Admin:    pharmacyservice.MustNewClient("pharmacy", bootstrap.RPCClientOptions(cfg.PharmacyAddr)...),
	}
}
