package biz

import (
	"context"
	"sort"

	"github.com/neu-software-practice/unmanned-hospital/pkg/inpatientadapter"
)

var allExternalAdapterDomains = []inpatientadapter.Domain{
	inpatientadapter.DomainInstitution,
	inpatientadapter.DomainLaboratory,
	inpatientadapter.DomainImaging,
	inpatientadapter.DomainSurgery,
	inpatientadapter.DomainAnesthesia,
	inpatientadapter.DomainBloodProduct,
	inpatientadapter.DomainInfection,
	inpatientadapter.DomainNutrition,
	inpatientadapter.DomainSupply,
	inpatientadapter.DomainNursingDevice,
	inpatientadapter.DomainCompliance,
}

func (s *Service) ListExternalAdapterStatuses(
	ctx context.Context,
) []inpatientadapter.AdapterStatus {
	out := make([]inpatientadapter.AdapterStatus, 0, len(allExternalAdapterDomains))
	for _, domain := range allExternalAdapterDomains {
		if adapter := s.externalAdapters[domain]; adapter != nil {
			out = append(out, adapter.Status(ctx))
			continue
		}
		out = append(out, (inpatientadapter.NotConnected{Domain: domain}).Status(ctx))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out
}
