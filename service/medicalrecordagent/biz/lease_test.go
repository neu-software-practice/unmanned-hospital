package biz

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type leaseTestGateway struct {
	mu    sync.Mutex
	calls int
}

func (g *leaseTestGateway) Invoke(
	context.Context, Invocation,
) (CapabilityResult, error) {
	g.mu.Lock()
	g.calls++
	g.mu.Unlock()
	return CapabilityResult{
		Outcome: CapabilitySucceeded, Authoritative: true,
		ResultJSON: `{"records":[]}`,
	}, nil
}

func (g *leaseTestGateway) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

type leaseBlockingGenerator struct {
	calls   atomic.Int32
	entered chan struct{}
	release chan struct{}
}

func (g *leaseBlockingGenerator) Generate(
	_ context.Context, _ GenerationInput,
) (GenerationResult, error) {
	if g.calls.Add(1) == 1 {
		close(g.entered)
		<-g.release
	}
	return GenerationResult{Content: "generated summary"}, nil
}

type leaseFlakyRenewStore struct {
	Store
	failures atomic.Int32
}

func (s *leaseFlakyRenewStore) RenewTaskLease(
	ctx context.Context, taskID, worker string, nowMS, leaseUntilMS int64,
) (bool, error) {
	if s.failures.Add(1) == 1 {
		return false, errors.New("temporary lease database failure")
	}
	return s.Store.RenewTaskLease(
		ctx, taskID, worker, nowMS, leaseUntilMS,
	)
}

func TestWorkerRenewsLeaseWhileModelGenerationIsRunning(t *testing.T) {
	core := &leaseTestGateway{}
	generator := &leaseBlockingGenerator{
		entered: make(chan struct{}), release: make(chan struct{}),
	}
	deps := testDependencies(core, generator, ApprovingReviewer{})
	store := &leaseFlakyRenewStore{Store: deps.Store}
	deps.Store = store
	deps.Options.Now = time.Now
	deps.Options.LeaseDuration = 80 * time.Millisecond
	deps.Options.LeaseRenewInterval = 20 * time.Millisecond
	service := NewService(deps)
	task, err := service.CreateTask(t.Context(), CreateTaskInput{
		Actor: Actor{ID: "P-LEASE", Role: "PATIENT"},
		Kind:  TaskKindPatientSummary, PatientID: "P-LEASE",
		Goal: "生成住院摘要", IdempotencyKey: "lease-renewal",
		ExpiresAtMS: time.Now().Add(time.Minute).UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}

	type runResult struct {
		worked bool
		err    error
	}
	first := make(chan runResult, 1)
	go func() {
		worked, runErr := service.RunOnce(t.Context(), "worker-1")
		first <- runResult{worked: worked, err: runErr}
	}()
	select {
	case <-generator.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("worker-1 did not enter model generation")
	}

	time.Sleep(3 * deps.Options.LeaseDuration)
	secondWorked, secondErr := service.RunOnce(t.Context(), "worker-2")
	if secondErr != nil {
		t.Fatal(secondErr)
	}
	if secondWorked || generator.calls.Load() != 1 || core.count() != 1 {
		t.Fatalf(
			"worker-2 worked=%v model_calls=%d capability_calls=%d, want 0/1/1",
			secondWorked, generator.calls.Load(), core.count(),
		)
	}

	close(generator.release)
	select {
	case result := <-first:
		if result.err != nil || !result.worked {
			t.Fatalf("worker-1 result=%+v", result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("worker-1 did not finish")
	}
	got, err := service.GetTask(
		t.Context(), Actor{ID: "P-LEASE", Role: "PATIENT"}, task.TaskID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != TaskStateCompleted {
		t.Fatalf("task state=%s, want COMPLETED", got.State)
	}
}
