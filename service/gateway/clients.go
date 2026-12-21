package gateway

import (
	"github.com/cloudwego/kitex/client"
	"github.com/cloudwego/kitex/pkg/transmeta"
	"github.com/cloudwego/kitex/transport"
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
	options := func(addr string) []client.Option {
		return []client.Option{bootstrap.TCPHostPort(addr), client.WithTransportProtocol(transport.TTHeader), client.WithMetaHandler(transmeta.ClientTTHeaderHandler)}
	}
	return Clients{
		Consult:  consultservice.MustNewClient("consult", options(cfg.ConsultAddr)...),
		Slow:     consultservice.MustNewClient("consult", options(cfg.ConsultAddr)...),
		Billing:  billingservice.MustNewClient("billing", options(cfg.BillingAddr)...),
		Payments: billingservice.MustNewClient("billing", options(cfg.BillingAddr)...),
		Record:   recordservice.MustNewClient("record", options(cfg.RecordAddr)...),
		Pharmacy: pharmacyservice.MustNewClient("pharmacy", options(cfg.PharmacyAddr)...),
		Admin:    pharmacyservice.MustNewClient("pharmacy", options(cfg.PharmacyAddr)...),
	}
}
