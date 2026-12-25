package biz

import (
	"context"

	ca "github.com/neu-software-practice/unmanned-hospital/kitex_gen/caseassistant"
)

type DualControlStore interface {
	CreateDualControlApproval(
		context.Context, *ca.DualControlApprovalDTO, string, string,
	) (*ca.DualControlApprovalDTO, error)
	GetDualControlApproval(context.Context, string) (*ca.DualControlApprovalDTO, error)
	DecideDualControlApproval(
		context.Context, string, int64, string, string, string, string, int64,
	) (*ca.DualControlApprovalDTO, error)
	MarkDualControlApprovalApplied(
		context.Context, string, string, string,
	) (*ca.DualControlApprovalDTO, error)
}
