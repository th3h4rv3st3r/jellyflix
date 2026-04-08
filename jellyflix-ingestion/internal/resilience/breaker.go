package resilience

import (
	"fmt"
	"sync"
	"time"
)

// Breaker is a simple consecutive-failure circuit breaker.
// It opens after threshold consecutive failures and stays open for cooldown.
type Breaker struct {
	name      string
	threshold int
	cooldown  time.Duration

	mu          sync.Mutex
	consecutive int
	openedUntil time.Time
}

func NewBreaker(name string, threshold int, cooldown time.Duration) *Breaker {
	if threshold <= 0 {
		threshold = 3
	}
	if cooldown <= 0 {
		cooldown = 2 * time.Minute
	}
	return &Breaker{name: name, threshold: threshold, cooldown: cooldown}
}

func (b *Breaker) Allow() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.openedUntil.IsZero() && time.Now().Before(b.openedUntil) {
		return fmt.Errorf("%s circuit breaker open until %s", b.name, b.openedUntil.UTC().Format(time.RFC3339))
	}
	return nil
}

func (b *Breaker) Success() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.consecutive = 0
	b.openedUntil = time.Time{}
}

func (b *Breaker) Failure() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.consecutive++
	if b.consecutive >= b.threshold {
		b.openedUntil = time.Now().Add(b.cooldown)
		b.consecutive = 0
	}
}
