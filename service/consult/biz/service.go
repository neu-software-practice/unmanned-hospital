package biz

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	c "github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/engine"
)

type Record interface {
	ListDoctors(context.Context, *record.ListDoctorsReq, ...callopt.Option) (*record.ListDoctorsResp, error)
	GetPatientMedicalRecord(context.Context, *record.GetPatientMedicalRecordReq, ...callopt.Option) (*record.GetPatientMedicalRecordResp, error)
	GetPatientProfile(context.Context, *record.GetPatientProfileReq, ...callopt.Option) (*record.GetPatientProfileResp, error)
	GetSessionSnapshot(context.Context, *record.GetSessionSnapshotReq, ...callopt.Option) (*record.GetSessionSnapshotResp, error)
}

type Billing interface {
	CreateAndSettleOrder(context.Context, *billing.CreateAndSettleOrderReq, ...callopt.Option) (*billing.OrderResp, error)
}

type Pharmacy interface {
	QueryDrugSpecs(context.Context, *pharmacy.QueryDrugSpecsReq, ...callopt.Option) (*pharmacy.QueryDrugSpecsResp, error)
}

type Infrastructure struct {
	Sessions contract.SessionStore
	Locks    contract.SessionLocker
	Queue    contract.DoctorQueueStore
	Events   contract.EventPublisher
	Media    contract.MediaReader
}

type Service struct {
	Infrastructure
	Record   Record
	Billing  Billing
	Pharmacy Pharmacy
	Engine   engine.LLMEngine
}

func check(b *base.BaseResp) error {
	if b == nil {
		return errors.New("missing upstream base")
	}
	if b.Code != 0 {
		return errno.Errno{Code: b.Code, Msg: b.Msg}
	}
	return nil
}

// Only idempotent record reads retry transport failures.
func read[R any, T interface {
	*R
	GetBase() *base.BaseResp
}](ctx context.Context, fn func(context.Context) (T, error)) (T, error) {
	var r T
	var err error
	for range 2 {
		attempt, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		r, err = fn(attempt)
		cancel()
		if err == nil {
			if r == nil {
				return nil, errors.New("empty record response")
			}
			return r, check(r.GetBase())
		}
		if ctx.Err() != nil || errno.CodeOf(err) != errno.ErrInternal.Code {
			break
		}
	}
	return r, err
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }
func validMedia(ids []string) bool {
	if len(ids) > 3 {
		return false
	}
	for _, id := range ids {
		if !strings.HasPrefix(id, "IMG_") || len(id) <= 4 || strings.ContainsAny(id, "/\\. \n\r\t") {
			return false
		}
	}
	return true
}

func validComplaint(patient, text string, ids []string) bool {
	return !blank(patient) && !blank(text) && utf8.RuneCountInString(text) <= 2000 && validMedia(ids)
}

func validExams(items []*c.ExamItemResult_) bool {
	for _, e := range items {
		if e == nil || blank(e.ExamName) || blank(e.Summary) {
			return false
		}
		if _, err := time.Parse(time.DateOnly, e.ReportedAt); err != nil {
			return false
		}
	}
	return true
}
