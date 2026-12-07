// Package metrics 提供管理埠的健康檢查與 Prometheus 文字格式指標。
package metrics

import (
	"context"
	"slices"
	"sync"
	"time"
)

// Heartbeats 記錄各背景迴圈最近一次完成時間。
type Heartbeats struct {
	mu    sync.Mutex
	now   func() time.Time
	loops []*loopState
}

type loopState struct {
	job    string
	maxAge time.Duration
	last   time.Time
	errors uint64
}

type jobStatus struct {
	job     string
	age     time.Duration // 該工作中最久未完成的迴圈
	healthy bool
	errors  uint64
}

func NewHeartbeats() *Heartbeats {
	return &Heartbeats{now: time.Now}
}

type heartbeatKey struct{}

type heartbeatJob struct {
	registry *Heartbeats
	name     string
}

// WithJob 讓該背景工作啟動的迴圈以 name 回報心跳。
func (h *Heartbeats) WithJob(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, heartbeatKey{}, heartbeatJob{h, name})
}

// Loop 登記一個背景迴圈。每一輪結束時呼叫回傳的函式；超過 maxAge 未呼叫即視為停滯，
// 因此 maxAge 須大於單輪的最長耗時加上輪詢間隔。ctx 未經 WithJob 時不做任何事。
func Loop(ctx context.Context, maxAge time.Duration) func(error) {
	job, ok := ctx.Value(heartbeatKey{}).(heartbeatJob)
	if !ok {
		return func(error) {}
	}
	h := job.registry
	h.mu.Lock()
	defer h.mu.Unlock()
	state := &loopState{job: job.name, maxAge: maxAge, last: h.now()}
	h.loops = append(h.loops, state)
	return func(err error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		state.last = h.now()
		// 停機中斷的那一輪不算失敗。
		if err != nil && ctx.Err() == nil {
			state.errors++
		}
	}
}

func (h *Heartbeats) status() []jobStatus {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	jobs := make(map[string]*jobStatus)
	for _, loop := range h.loops {
		status := jobs[loop.job]
		if status == nil {
			status = &jobStatus{job: loop.job, healthy: true}
			jobs[loop.job] = status
		}
		age := now.Sub(loop.last)
		status.age = max(status.age, age)
		status.healthy = status.healthy && age <= loop.maxAge
		status.errors += loop.errors
	}
	result := make([]jobStatus, 0, len(jobs))
	for _, status := range jobs {
		result = append(result, *status)
	}
	slices.SortFunc(result, func(a, b jobStatus) int {
		if a.job < b.job {
			return -1
		}
		return 1
	})
	return result
}
