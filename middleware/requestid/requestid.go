package requestid

import (
	"context"
	"net/http"
	"uuid"
)

const defaultContextKey = "requestID"

// Option is request ID option.
type Option func(*options)

type options struct {
	// Default: RFC 9562 UUID v4
	generator func() string

	requestIDHeader string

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

// New returns a RequestID middleware with optional configuration
func New(opts ...Option) func(http.Handler) http.Handler {
	o := &options{
		generator:       func() string { return uuid.NewV4().String() },
		requestIDHeader: "X-Request-ID",
		contextKey:      defaultContextKey,
	}

	for _, opt := range opts {
		opt(o)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestID := r.Header.Get(o.requestIDHeader)
			if requestID == "" {
				requestID = o.generator()
			}

			w.Header().Set(o.requestIDHeader, requestID)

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

type contextKey string
