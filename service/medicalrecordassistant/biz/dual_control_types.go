package biz

import (
	"context"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

type DualControlStore interface {
	CreateDualControlApproval(
		context.Context, *mra.DualControlApprovalDTO, string, string,
	) (*mra.DualControlApprovalDTO, error)
	GetDualControlApproval(context.Context, string) (*mra.DualControlApprovalDTO, error)
	DecideDualControlApproval(
		context.Context, string, int64, string, string, string, string, int64,
	) (*mra.DualControlApprovalDTO, error)
	MarkDualControlApprovalApplied(
		context.Context, string, string, string,
	) (*mra.DualControlApprovalDTO, error)
}
