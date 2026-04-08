package api

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type authRateLimiter struct {
	mu            sync.Mutex
	entries       map[string]authRateLimitEntry
	maxAttempts   int
	window        time.Duration
	blockDuration time.Duration
}

type authRateLimitEntry struct {
	attempts      int
	attemptsUntil time.Time
	blockedUntil  time.Time
}

func newAuthRateLimiter(maxAttempts int, window, blockDuration time.Duration) *authRateLimiter {
	if maxAttempts <= 0 {
		maxAttempts = 8
	}
	if window <= 0 {
		window = 10 * time.Minute
	}
	if blockDuration <= 0 {
		blockDuration = 15 * time.Minute
	}

	return &authRateLimiter{
		entries:       make(map[string]authRateLimitEntry, 64),
		maxAttempts:   maxAttempts,
		window:        window,
		blockDuration: blockDuration,
	}
}

func (l *authRateLimiter) IsBlocked(key string, now time.Time) (bool, time.Duration) {
	key = strings.TrimSpace(key)
	if l == nil || key == "" {
		return false, 0
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	entry, ok := l.entries[key]
	if !ok {
		return false, 0
	}
	if entry.blockedUntil.After(now) {
		return true, entry.blockedUntil.Sub(now)
	}
	if now.After(entry.attemptsUntil) {
		delete(l.entries, key)
	}
	return false, 0
}

func (l *authRateLimiter) RegisterFailure(key string, now time.Time) (bool, time.Duration) {
	key = strings.TrimSpace(key)
	if l == nil || key == "" {
		return false, 0
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	entry := l.entries[key]
	if entry.blockedUntil.After(now) {
		return true, entry.blockedUntil.Sub(now)
	}

	if entry.attemptsUntil.IsZero() || now.After(entry.attemptsUntil) {
		entry = authRateLimitEntry{
			attemptsUntil: now.Add(l.window),
		}
	}

	entry.attempts++
	if entry.attempts >= l.maxAttempts {
		entry.blockedUntil = now.Add(l.blockDuration)
		entry.attemptsUntil = entry.blockedUntil
		l.entries[key] = entry
		return true, l.blockDuration
	}

	l.entries[key] = entry
	return false, 0
}

func (l *authRateLimiter) Reset(key string) {
	key = strings.TrimSpace(key)
	if l == nil || key == "" {
		return
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

func (l *authRateLimiter) Prune(now time.Time) {
	if l == nil {
		return
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	for key, entry := range l.entries {
		if entry.blockedUntil.After(now) {
			continue
		}
		if entry.attemptsUntil.IsZero() || !entry.attemptsUntil.After(now) {
			delete(l.entries, key)
		}
	}
}

func authRateLimitKey(r *http.Request, username string) string {
	return strings.ToLower(strings.TrimSpace(username)) + "|" + requestClientIP(r)
}

func requestClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}

	forwardedFor := strings.TrimSpace(r.Header.Get("X-Forwarded-For"))
	if forwardedFor != "" {
		first, _, _ := strings.Cut(forwardedFor, ",")
		if value := strings.TrimSpace(first); value != "" {
			return value
		}
	}
	if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
		return realIP
	}

	remoteAddr := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return strings.TrimSpace(host)
	}
	return remoteAddr
}

func writeTooManyRequests(w http.ResponseWriter, retryAfter time.Duration) {
	if retryAfter > 0 {
		seconds := int(retryAfter.Round(time.Second) / time.Second)
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
	}
	http.Error(w, "too many requests", http.StatusTooManyRequests)
}
