package biz

import (
	"context"

	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
)

type InpatientBillingCycle = contract.InpatientBillingCycle
type InpatientBillingJob = contract.InpatientBillingJob

type AutomaticBillingStore interface {
	ListInpatientBillingCycles(context.Context, int64) ([]*InpatientBillingCycle, error)
	ListInpatientTransferDays(
		context.Context, string, int64, int64,
	) (map[string]bool, error)
	EnsureInpatientBillingJob(context.Context, *InpatientBillingJob) (bool, error)
	ClaimInpatientBillingJobs(
		context.Context, string, int, int64,
	) ([]*InpatientBillingJob, error)
	MarkInpatientBillingJobDone(context.Context, string, string) error
	MarkInpatientBillingJobFailed(
		context.Context, string, string, string, int64,
	) (bool, error)
}
