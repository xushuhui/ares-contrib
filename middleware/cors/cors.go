package cors

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// Option configures CORS middleware.
type Option func(*options)

type options struct {
	allowedOrigins []string

	allowedMethods []string

	allowedHeaders []string

	exposedHeaders []string

	allowCredentials bool

	maxAge int
}

// WithAllowedOrigins sets the allowed origins
func WithAllowedOrigins(origins []string) Option {
	return func(o *options) {
		o.allowedOrigins = origins
	}
}

// WithAllowedMethods sets the allowed methods
func WithAllowedMethods(methods []string) Option {
	return func(o *options) {
		o.allowedMethods = methods
	}
}

// WithAllowedHeaders sets the allowed headers
func WithAllowedHeaders(headers []string) Option {
	return func(o *options) {
		o.allowedHeaders = headers
	}
}

// WithExposedHeaders sets the exposed headers
func WithExposedHeaders(headers []string) Option {
	return func(o *options) {
		o.exposedHeaders = headers
	}
}

// WithAllowCredentials sets whether credentials are allowed
func WithAllowCredentials(allow bool) Option {
	return func(o *options) {
		o.allowCredentials = allow
	}
}

// WithMaxAge sets the preflight cache lifetime in seconds (default 3600).
func WithMaxAge(age int) Option {
	return func(o *options) {
		o.maxAge = age
	}
}

func isOriginAllowed(origin string, allowedOrigins []string) bool {
	return slices.Contains(allowedOrigins, "*") || slices.Contains(allowedOrigins, origin)
}

// New returns CORS middleware that allows all origins by default.
func New(opts ...Option) func(http.Handler) http.Handler {
	o := &options{
		allowedOrigins: []string{"*"},
		allowedMethods: []string{"GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS"},
		allowedHeaders: []string{"Accept", "Content-Type", "Content-Length", "Accept-Encoding", "Authorization"},
		maxAge:         3600,
	}

	for _, opt := range opts {
		opt(o)
	}

	allowedMethods := strings.Join(o.allowedMethods, ", ")
	allowedHeaders := strings.Join(o.allowedHeaders, ", ")
	exposedHeaders := strings.Join(o.exposedHeaders, ", ")
	maxAge := ""
	if o.maxAge > 0 {
		maxAge = strconv.Itoa(o.maxAge)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")

			var allowedOrigin string
			if len(o.allowedOrigins) == 1 && o.allowedOrigins[0] == "*" {
				allowedOrigin = "*"
			} else if isOriginAllowed(origin, o.allowedOrigins) {
				allowedOrigin = origin
			} else {
				// Origin not allowed, still set other headers but not Access-Control-Allow-Origin
				w.Header().Set("Access-Control-Allow-Methods", allowedMethods)
				w.Header().Set("Access-Control-Allow-Headers", allowedHeaders)

				if r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusNoContent)
					return
				}

				next.ServeHTTP(w, r)
				return
			}

			w.Header().Set("Access-Control-Allow-Origin", allowedOrigin)
			w.Header().Set("Access-Control-Allow-Methods", allowedMethods)
			w.Header().Set("Access-Control-Allow-Headers", allowedHeaders)

			// Caches must distinguish responses that echo a specific origin.
			if allowedOrigin != "*" {
				w.Header().Add("Vary", "Origin")
			}

			if len(exposedHeaders) > 0 {
				w.Header().Set("Access-Control-Expose-Headers", exposedHeaders)
			}

			// Credentialed requests require an explicit origin.
			if o.allowCredentials && allowedOrigin != "*" {
				w.Header().Set("Access-Control-Allow-Credentials", "true")
			}

			if maxAge != "" {
				w.Header().Set("Access-Control-Max-Age", maxAge)
			}

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
