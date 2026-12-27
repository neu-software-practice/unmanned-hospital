package gateway

import (
	"context"
	"log/slog"
	"time"

	"github.com/neu-software-practice/unmanned-hospital/kitex_gen/billing"
)

const (
	defaultAsyncSlots = 32
	asyncTaskTimeout  = 8 * time.Second
)

func (g *Gateway) asyncPool() chan struct{} {
	g.asyncOnce.Do(func() {
		if g.asyncSem == nil {
			g.asyncSem = make(chan struct{}, defaultAsyncSlots)
		}
	})
	return g.asyncSem
}

// enqueueAsync runs best-effort post-response work on a bounded worker pool
// without blocking the HTTP request goroutine. When all slots are occupied,
// the task is dropped with a warning so background sync never stalls requests
// or spawns unbounded goroutines.
func (g *Gateway) enqueueAsync(name string, fn func(context.Context)) {
	if g == nil || fn == nil {
		return
	}
	sem := g.asyncPool()
	select {
	case sem <- struct{}{}:
	default:
		slog.Warn("gateway async queue saturated; dropping task", "task", name)
		return
	}
	g.asyncWG.Add(1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), asyncTaskTimeout)
		defer func() {
			if r := recover(); r != nil {
				slog.Error("gateway async task panicked", "task", name, "panic", r)
			}
			cancel()
			<-sem
			g.asyncWG.Done()
		}()
		fn(ctx)
	}()
}

// WaitAsync blocks until all currently enqueued async tasks complete.
func (g *Gateway) WaitAsync() {
	if g == nil {
		return
	}
	g.asyncWG.Wait()
}

// syncBillingPickedUp asynchronously propagates physical pickup confirmation
// from pharmacy back to billing's master order ledger.
func (g *Gateway) syncBillingPickedUp(orderNo string) {
	if orderNo == "" || g.clients.Billing == nil {
		return
	}
	client := g.clients.Billing
	g.enqueueAsync("billing_pickup_sync", func(ctx context.Context) {
		res, err := invoke(ctx, 3*time.Second, 0, client.MarkOrderPickedUp, &billing.MarkOrderPickedUpReq{
			OrderNo: orderNo,
		})
		if status := rpcStatus(res, err); status.Code != 0 {
			slog.Warn("async billing pickup sync failed", "order_no", orderNo, "code", status.Code, "msg", status.Msg)
		}
	})
}
