package pharmacy

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cloudwego/kitex/client/callopt"
	pb "github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy"
	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/pharmacy/pharmacyservice"
	"github.com/neu-software-practice/unmanned-hospital/pkg/errno"
)

type stubRPC struct {
	pharmacyservice.Client
	dispenseCalls int
	dispenseFn    func(attempt int) (*pb.DispenseDrugsResp, error)
	cancelErr     error
	cancelResp    *pb.CancelDispenseResp
}

func (s *stubRPC) DispenseDrugs(context.Context, *pb.DispenseDrugsReq, ...callopt.Option) (*pb.DispenseDrugsResp, error) {
	s.dispenseCalls++
	return s.dispenseFn(s.dispenseCalls)
}

func (s *stubRPC) CancelDispense(context.Context, *pb.CancelDispenseReq, ...callopt.Option) (*pb.CancelDispenseResp, error) {
	return s.cancelResp, s.cancelErr
}

func TestDispenseRetriesOnceOnTimeout(t *testing.T) {
	stub := &stubRPC{
		dispenseFn: func(attempt int) (*pb.DispenseDrugsResp, error) {
			if attempt == 1 {
				return nil, context.DeadlineExceeded
			}
			return &pb.DispenseDrugsResp{Base: errno.OkBaseResp(), PickupCode: "PICK-ABCDEF"}, nil
		},
	}
	c := NewClient(stub)
	code, err := c.Dispense(t.Context(), &pb.DispenseDrugsReq{OrderNo: "ORD_1"})
	if err != nil || code != "PICK-ABCDEF" || stub.dispenseCalls != 2 {
		t.Fatalf("code=%q err=%v calls=%d", code, err, stub.dispenseCalls)
	}
}

func TestTimeoutMapsToUpstreamTimeout(t *testing.T) {
	stub := &stubRPC{
		dispenseFn: func(int) (*pb.DispenseDrugsResp, error) {
			return nil, context.DeadlineExceeded
		},
	}
	c := Client{rpc: stub, timeout: 10 * time.Millisecond}
	if _, err := c.Dispense(t.Context(), &pb.DispenseDrugsReq{OrderNo: "ORD_1"}); !errors.Is(err, errno.ErrUpstreamTimeout) || stub.dispenseCalls != 2 {
		t.Fatalf("err=%v calls=%d", err, stub.dispenseCalls)
	}
}

func TestBaseRespErrorsMapped(t *testing.T) {
	stub := &stubRPC{
		cancelResp: &pb.CancelDispenseResp{Base: errno.ToBaseResp(errno.ErrInsufficientStock.WithMsg("empty"))},
	}
	c := NewClient(stub)
	err := c.Cancel(t.Context(), "ORD_1")
	if !errors.Is(err, errno.ErrInsufficientStock) || err.Error() != "empty" {
		t.Fatalf("unexpected error: %v", err)
	}
}
