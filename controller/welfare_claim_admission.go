package controller

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"golang.org/x/sync/semaphore"
)

var errWelfareClaimBusy = errors.New("welfare claim admission is busy")

var welfareClaims = sync.OnceValue(func() *welfareClaimAdmission {
	concurrency := min(8, max(1, common.GetEnvOrDefault("WELFARE_CLAIM_MAX_IN_FLIGHT", 2)))
	queueSize := min(256, max(1, common.GetEnvOrDefault("WELFARE_CLAIM_QUEUE_SIZE", 64)))
	waitMs := min(5000, max(100, common.GetEnvOrDefault("WELFARE_CLAIM_QUEUE_WAIT_MS", 3000)))
	return &welfareClaimAdmission{
		active:   semaphore.NewWeighted(int64(concurrency)),
		capacity: concurrency + queueSize,
		wait:     time.Duration(waitMs) * time.Millisecond,
		pending:  make(map[welfareClaimRequest]struct{}),
	}
})

type welfareClaimRequest struct {
	userId  int
	issueNo int64
}

// 等待发生在 SQL 事务之外；pending 同时限制等待总数和同一用户同一期的重复请求。
type welfareClaimAdmission struct {
	active   *semaphore.Weighted
	capacity int
	wait     time.Duration
	mu       sync.Mutex
	pending  map[welfareClaimRequest]struct{}
}

func (a *welfareClaimAdmission) acquire(ctx context.Context, request welfareClaimRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	a.mu.Lock()
	_, duplicate := a.pending[request]
	if duplicate || len(a.pending) >= a.capacity {
		a.mu.Unlock()
		return errWelfareClaimBusy
	}
	a.pending[request] = struct{}{}
	a.mu.Unlock()
	if a.active.TryAcquire(1) {
		return nil
	}

	waitCtx, cancel := context.WithTimeout(ctx, a.wait)
	defer cancel()
	if err := a.active.Acquire(waitCtx, 1); err != nil {
		a.forget(request)
		if err := ctx.Err(); err != nil {
			return err
		}
		return errWelfareClaimBusy
	}
	return nil
}

func (a *welfareClaimAdmission) forget(request welfareClaimRequest) {
	a.mu.Lock()
	delete(a.pending, request)
	a.mu.Unlock()
}
