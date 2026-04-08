package cache

import (
	"net/http"
	"sync"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
)

// cachedEntry holds a cached response.
type cachedEntry struct {
	statusCode int
	headers    http.Header
	body       []byte
	expiresAt  time.Time
}

// LRUCache provides an HTTP response cache backed by an LRU store.
type LRUCache struct {
	store *lru.Cache[string, *cachedEntry]
	ttl   time.Duration
	mu    sync.RWMutex
}

// NewLRUCache creates an LRU cache with the given capacity and TTL.
func NewLRUCache(capacity int, ttl time.Duration) *LRUCache {
	store, err := lru.New[string, *cachedEntry](capacity)
	if err != nil {
		panic("cache: failed to create LRU store: " + err.Error())
	}
	return &LRUCache{store: store, ttl: ttl}
}

// Get returns a cached response if available and not expired.
func (c *LRUCache) Get(key string) (*cachedEntry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	entry, ok := c.store.Get(key)
	if !ok {
		return nil, false
	}
	if time.Now().After(entry.expiresAt) {
		return nil, false
	}
	return entry, true
}

// Set stores a response in the cache.
func (c *LRUCache) Set(key string, entry *cachedEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry.expiresAt = time.Now().Add(c.ttl)
	c.store.Add(key, entry)
}

// Invalidate removes a key from the cache.
func (c *LRUCache) Invalidate(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.store.Remove(key)
}

// Purge clears all cached entries.
func (c *LRUCache) Purge() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.store.Purge()
}

// Middleware returns an HTTP middleware that caches GET responses.
func (c *LRUCache) Middleware(keyFn func(r *http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				next.ServeHTTP(w, r)
				return
			}

			key := keyFn(r)
			if key == "" {
				next.ServeHTTP(w, r)
				return
			}

			if entry, ok := c.Get(key); ok {
				for k, vals := range entry.headers {
					for _, v := range vals {
						w.Header().Add(k, v)
					}
				}
				w.Header().Set("X-Cache", "HIT")
				w.WriteHeader(entry.statusCode)
				_, _ = w.Write(entry.body)
				return
			}

			rec := &responseRecorder{ResponseWriter: w, headers: make(http.Header)}
			next.ServeHTTP(rec, r)

			if rec.statusCode >= 200 && rec.statusCode < 300 {
				c.Set(key, &cachedEntry{
					statusCode: rec.statusCode,
					headers:    rec.headers.Clone(),
					body:       rec.body,
					expiresAt:  time.Now().Add(c.ttl),
				})
			}
		})
	}
}

// responseRecorder captures an HTTP response for caching.
type responseRecorder struct {
	http.ResponseWriter
	statusCode int
	headers    http.Header
	body       []byte
	written    bool
}

func (r *responseRecorder) WriteHeader(code int) {
	if !r.written {
		r.statusCode = code
		r.written = true
		// Copy headers from the recorder.
		for k, vals := range r.headers {
			for _, v := range vals {
				r.ResponseWriter.Header().Add(k, v)
			}
		}
		r.ResponseWriter.WriteHeader(code)
	}
}

func (r *responseRecorder) Write(b []byte) (int, error) {
	r.body = append(r.body, b...)
	return r.ResponseWriter.Write(b)
}

func (r *responseRecorder) Header() http.Header {
	return r.headers
}
