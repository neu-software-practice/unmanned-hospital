package biz

import (
	"context"
	"errors"
	"testing"

	"github.com/neu-software-practice/unmanned-hospital/pkg/inpatientadapter"
)

type connectedAdapterStub struct{}

func (connectedAdapterStub) AdapterDomain() inpatientadapter.Domain {
	return inpatientadapter.DomainLaboratory
}

func (connectedAdapterStub) Status(context.Context) inpatientadapter.AdapterStatus {
	return inpatientadapter.AdapterStatus{
		Domain:  inpatientadapter.DomainLaboratory,
		State:   inpatientadapter.AdapterConnected,
		Version: "locc-v1", EvidenceLimit: "REAL_PROVIDER",
	}
}

func (connectedAdapterStub) Submit(
	context.Context, inpatientadapter.Command,
) (inpatientadapter.Receipt, error) {
	return inpatientadapter.Receipt{}, errors.New("not used")
}

func (connectedAdapterStub) Query(
	context.Context, string,
) (inpatientadapter.Receipt, error) {
	return inpatientadapter.Receipt{}, errors.New("not used")
}

func TestExternalAdapterInventoryDefaultsToNotConnectedAndReportsInjectedBoundary(t *testing.T) {
	service := NewService(Dependencies{
		ExternalAdapters: []inpatientadapter.Adapter{connectedAdapterStub{}},
	})
	statuses := service.ListExternalAdapterStatuses(t.Context())
	if len(statuses) != 11 {
		t.Fatalf("adapter status count=%d, want 11", len(statuses))
	}
	byDomain := map[inpatientadapter.Domain]inpatientadapter.AdapterStatus{}
	for _, status := range statuses {
		byDomain[status.Domain] = status
	}
	if byDomain[inpatientadapter.DomainLaboratory].State !=
		inpatientadapter.AdapterConnected ||
		byDomain[inpatientadapter.DomainImaging].State !=
			inpatientadapter.AdapterNotConnected {
		t.Fatalf("adapter statuses=%+v", byDomain)
	}
}
