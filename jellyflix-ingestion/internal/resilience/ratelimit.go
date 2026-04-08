package resilience

import (
	"context"
	"sync"
	"time"
)

// RateGate is a lightweight serial rate limiter for low-cost external APIs.
// It spaces calls by a fixed interval and avoids bursts that trip free-tier quotas.
type RateGate struct {
	mu       sync.Mutex
	interval time.Duration
	nextAt   time.Time
}

func NewRateGate(rpm int) *RateGate {
	if rpm <= 0 {
		rpm = 1
	}
	interval := time.Minute / time.Duration(rpm)
	if interval <= 0 {
		interval = time.Second
	}
	return &RateGate{interval: interval}
}

func (g *RateGate) Wait(ctx context.Context) error {
	g.mu.Lock()
	now := time.Now()
	waitUntil := g.nextAt
	if waitUntil.Before(now) {
		waitUntil = now
	}
	g.nextAt = waitUntil.Add(g.interval)
	g.mu.Unlock()

	wait := time.Until(waitUntil)
	if wait <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(wait):
		return nil
	}
}
