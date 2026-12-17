package ratelimiter

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"
)

type errResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Option is rate limiter option.
type Option func(*options)

// options defines the configuration for rate limiter middleware
type options struct {
	// Rate is the number of requests allowed per second
	rate float64

	// Burst is the maximum number of requests allowed in a burst
	burst int

	// KeyFunc is a function to extract the key for rate limiting
	// Default: uses IP address
	keyFunc func(*http.Request) string

	// ErrorHandler defines a function which is executed when rate limit is exceeded
	// Optional. Default value returns 429 Too Many Requests
	errorHandler func(http.ResponseWriter, *http.Request)

	// ctx controls the cleanup goroutine lifecycle
	ctx context.Context
}

// WithRate sets the rate limit (requests per second)
func WithRate(r float64) Option {
	return func(o *options) {
		o.rate = r
	}
}

// WithBurst sets the burst size
func WithBurst(b int) Option {
	return func(o *options) {
		o.burst = b
	}
}

// WithKeyFunc sets the key extraction function
func WithKeyFunc(f func(*http.Request) string) Option {
	return func(o *options) {
		o.keyFunc = f
	}
}

// WithErrorHandler sets the error handler
func WithErrorHandler(h func(http.ResponseWriter, *http.Request)) Option {
	return func(o *options) {
		o.errorHandler = h
	}
}

// WithContext sets a context to control the cleanup goroutine lifecycle.
// When ctx is cancelled, the background cleanup goroutine exits.
// If not set, cleanup runs for the lifetime of the process.
func WithContext(ctx context.Context) Option {
	return func(o *options) {
		o.ctx = ctx
	}
}

// limiterEntry holds a rate limiter with its last access time
type limiterEntry struct {
	limiter    *rate.Limiter
	lastAccess atomic.Int64 // UnixNano
}

// rateLimiter holds the rate limiters for each key
type rateLimiter struct {
	limiters    map[string]*limiterEntry
	mu          sync.RWMutex
	rate        rate.Limit
	burst       int
	hasContext  bool
	cleanupDone chan struct{}
}

// newRateLimiter creates a new rate limiter
func newRateLimiter(r float64, burst int) *rateLimiter {
	return &rateLimiter{
		limiters:    make(map[string]*limiterEntry),
		rate:        rate.Limit(r),
		burst:       burst,
		cleanupDone: make(chan struct{}),
	}
}

// getLimiter returns the rate limiter for the given key
func (rl *rateLimiter) getLimiter(key string) *rate.Limiter {
	now := time.Now().UnixNano()

	rl.mu.RLock()
	entry, exists := rl.limiters[key]
	if exists {
		entry.lastAccess.Store(now)
		rl.mu.RUnlock()
		return entry.limiter
	}
	rl.mu.RUnlock()

	rl.mu.Lock()
	// Double-check after acquiring write lock
	entry, exists = rl.limiters[key]
	if !exists {
		entry = &limiterEntry{
			limiter: rate.NewLimiter(rl.rate, rl.burst),
		}
		entry.lastAccess.Store(now)
		rl.limiters[key] = entry
	} else {
		entry.lastAccess.Store(now)
	}
	rl.mu.Unlock()

	return entry.limiter
}

// cleanup removes old limiters periodically until ctx is cancelled.
func (rl *rateLimiter) cleanup(ctx context.Context, interval time.Duration, maxAge time.Duration) {
	ticker := time.NewTicker(interval)
	maxAgeNanos := maxAge.Nanoseconds()
	go func() {
		defer ticker.Stop()
		defer close(rl.cleanupDone)

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				rl.mu.Lock()
				now := time.Now().UnixNano()
				// Remove limiters that haven't been accessed recently
				for key, entry := range rl.limiters {
					if now-entry.lastAccess.Load() > maxAgeNanos {
						delete(rl.limiters, key)
					}
				}
				rl.mu.Unlock()
			}
		}
	}()
}

// Stop waits for the cleanup goroutine to finish.
// Only meaningful when WithContext was provided and the context has been cancelled.
// Safe to call in all cases — does nothing when no context was configured.
func (rl *rateLimiter) Stop() {
	if rl.hasContext {
		<-rl.cleanupDone
	}
}

// extractIP extracts the client IP for rate limiting.
//
// NOTE — reverse proxy deployments: when running behind Nginx, Traefik, or
// similar, RemoteAddr is the proxy's IP. All clients collapse to a single rate
// limit bucket. Use WithKeyFunc to read a trusted forwarded header instead:
//
//	middleware.New(
//	    middleware.WithKeyFunc(func(r *http.Request) string {
//	        return r.Header.Get("X-Forwarded-For") // only if proxy is trusted
//	    }),
//	)
func extractIP(r *http.Request) string {
	// First try RemoteAddr as it's most reliable
	if addrPort, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		return addrPort.Addr().String()
	}

	// Only use proxy headers if RemoteAddr fails and they contain valid IPs
	// Check X-Forwarded-For (can contain multiple IPs, use first valid one)
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		for ip := range strings.SplitSeq(forwarded, ",") {
			ip = strings.TrimSpace(ip)
			if addr, err := netip.ParseAddr(ip); err == nil && !addr.IsLoopback() {
				return addr.String()
			}
		}
	}

	// Check X-Real-IP as fallback
	if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
		if addr, err := netip.ParseAddr(realIP); err == nil && !addr.IsLoopback() {
			return addr.String()
		}
	}

	// Fallback to RemoteAddr without validation
	return r.RemoteAddr
}

// New returns a rate limiter middleware with optional configuration
func New(opts ...Option) func(http.Handler) http.Handler {
	o := &options{
		rate:    10,        // 10 requests per second
		burst:   20,        // Allow burst of 20 requests
		keyFunc: extractIP, // Use secure IP extraction
	}

	for _, opt := range opts {
		opt(o)
	}

	limiter := newRateLimiter(o.rate, o.burst)

	// Start cleanup goroutine to remove old limiters
	// Clean up limiters that haven't been used for 10 minutes every 5 minutes
	cleanupCtx := o.ctx
	if cleanupCtx == nil {
		cleanupCtx = context.Background()
	} else {
		limiter.hasContext = true
	}
	limiter.cleanup(cleanupCtx, 5*time.Minute, 10*time.Minute)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Get key for rate limiting
			key := o.keyFunc(r)

			// Get limiter for this key
			l := limiter.getLimiter(key)

			// Check if request is allowed
			if !l.Allow() {
				if o.errorHandler != nil {
					o.errorHandler(w, r)
					return
				}

				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				_ = json.NewEncoder(w).Encode(errResponse{Code: http.StatusTooManyRequests, Message: "rate limit exceeded"})
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
