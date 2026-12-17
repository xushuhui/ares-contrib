package requestid

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
)

const defaultContextKey = "requestID"

// Option is request ID option.
type Option func(*options)

// options defines the configuration for RequestID middleware
type options struct {
	// Generator is a function to generate request ID
	// Default: RFC 4122 UUID v4 using crypto/rand
	generator func() string

	// RequestIDHeader is the header name for request ID
	// Default: X-Request-ID
	requestIDHeader string

	// ContextKey is the key used to store request ID in context
	// Default: requestID
	contextKey string
}

// WithGenerator sets the ID generator function
func WithGenerator(f func() string) Option {
	return func(o *options) {
		o.generator = f
	}
}

// WithRequestIDHeader sets the request ID header name
func WithRequestIDHeader(header string) Option {
	return func(o *options) {
		o.requestIDHeader = header
	}
}

// WithRequestIDContextKey sets the context key for storing request ID
func WithRequestIDContextKey(key string) Option {
	return func(o *options) {
		o.contextKey = key
	}
}

func newUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// New returns a RequestID middleware with optional configuration
func New(opts ...Option) func(http.Handler) http.Handler {
	o := &options{
		generator:       newUUIDv4,
		requestIDHeader: "X-Request-ID",
		contextKey:      defaultContextKey,
	}

	for _, opt := range opts {
		opt(o)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Check if request ID already exists
			requestID := r.Header.Get(o.requestIDHeader)
			if requestID == "" {
				requestID = o.generator()
			}

			// Set request ID in response header
			w.Header().Set(o.requestIDHeader, requestID)

			// Store request ID in context
			ctx := context.WithValue(r.Context(), contextKey(o.contextKey), requestID)
			r = r.WithContext(ctx)

			next.ServeHTTP(w, r)
		})
	}
}

// Get retrieves the request ID from context using the default key.
func Get(ctx context.Context) (string, bool) {
	return GetWithKey(ctx, defaultContextKey)
}

// GetWithKey retrieves the request ID from context using a custom key.
func GetWithKey(ctx context.Context, key string) (string, bool) {
	id, ok := ctx.Value(contextKey(key)).(string)
	return id, ok
}

// contextKey is the type used for context keys
type contextKey string
