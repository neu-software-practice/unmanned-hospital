package biz

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/kitex/client/callopt"
	"github.com/cloudwego/kitex/pkg/kerrors"
	"github.com/neu-software-practice/unmanned-hospital/internal/mediastore"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/base"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
	c "github.com/neu-software-practice/unmanned-hospital/kitex_gen/consult"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/record"
	"github.com/neu-software-practice/unmanned-hospital/pkg/contract"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/engine"
	"github.com/neu-software-practice/unmanned-hospital/service/consult/openaicompat"
)

type requestMetaKey struct{}

// RequestMeta carries trusted request context from the gateway.
type RequestMeta struct {
	ExamCatalog []contract.ConsultExamItem
	RequestID   string
	TraceID     string
}

func WithRequestMeta(ctx context.Context, meta RequestMeta) context.Context {
	return context.WithValue(ctx, requestMetaKey{}, meta)
}

func requestMeta(ctx context.Context) RequestMeta {
	if m, ok := ctx.Value(requestMetaKey{}).(RequestMeta); ok {
		return m
	}
	return RequestMeta{}
}

type SessionStore interface {
	Load(ctx context.Context, sessionID string) (*contract.SessionSnapshot, error)
	Save(ctx context.Context, snap *contract.SessionSnapshot) error
}

type SessionLocker interface {
	TryLock(ctx context.Context, sessionID string) (unlock func(), err error)
}

type DoctorQueueStore interface {
	AddActiveSession(ctx context.Context, doctorID, sessionID string, updatedAtMs int64) error
	RemoveActiveSession(ctx context.Context, doctorID, sessionID string) error
	ListActiveSessionIDs(ctx context.Context, doctorID string) ([]string, error)
	CountActiveByDoctors(ctx context.Context, doctorIDs []string) (map[string]int32, error)
}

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

type Service struct {
	Sessions     SessionStore
	Locks        SessionLocker
	Queue        DoctorQueueStore
	Events       contract.EventPublisher
	Record       Record
	Billing      Billing
	Pharmacy     Pharmacy
	Engine       engine.LLMEngine
	SelfFixLimit int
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

func isNetTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		return true
	}
	return false
}

func mapLLMError(err error) error {
	switch {
	case errors.Is(err, openaicompat.ErrNotConfigured):
		return errno.ErrInternal.WithMsg("LLM 未配置")
	case errors.Is(err, openaicompat.ErrUnavailable):
		return errno.ErrCacheUnavailable.WithMsg("AI 服务暂不可用，请稍后重试")
	case errors.Is(err, openaicompat.ErrRateLimited):
		return errno.ErrRateLimited
	case isNetTimeout(err):
		return errno.ErrUpstreamTimeout
	default:
		return err
	}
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
		if ctx.Err() != nil || errno.IsBusiness(err) {
			break
		}
	}
	if err != nil && (kerrors.IsTimeoutError(err) || errors.Is(err, context.DeadlineExceeded)) {
		return r, errno.ErrUpstreamTimeout
	}
	return r, err
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }
func validMedia(ids []string) bool {
	if len(ids) > 3 {
		return false
	}
	for _, id := range ids {
		if !mediastore.ValidID(id) {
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
