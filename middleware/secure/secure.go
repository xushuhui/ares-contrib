package secure

import (
	"net/http"
	"strconv"
)

// Option is secure option.
type Option func(*options)

type options struct {
	xssProtection string

	contentTypeNosniff string

	xFrameOptions string

	// HSTS lifetime in seconds. Zero disables HSTS.
	hstsMaxAge int

	// By default, HSTS also applies to subdomains.
	hstsExcludeSubdomains bool

	contentSecurityPolicy string

	// Report CSP violations without blocking resources.
	cspReportOnly bool

	referrerPolicy string

	permissionsPolicy string
}

// WithXSSProtection sets the X-XSS-Protection header
func WithXSSProtection(value string) Option {
	return func(o *options) {
		o.xssProtection = value
	}
}

// WithContentTypeNosniff sets the X-Content-Type-Options header
func WithContentTypeNosniff(value string) Option {
	return func(o *options) {
		o.contentTypeNosniff = value
	}
}

// WithXFrameOptions sets the X-Frame-Options header
func WithXFrameOptions(value string) Option {
	return func(o *options) {
		o.xFrameOptions = value
	}
}

// WithHSTSMaxAge sets the Strict-Transport-Security header max-age
func WithHSTSMaxAge(maxAge int) Option {
	return func(o *options) {
		o.hstsMaxAge = maxAge
	}
}

// WithHSTSExcludeSubdomains excludes subdomains from HSTS
func WithHSTSExcludeSubdomains(exclude bool) Option {
	return func(o *options) {
		o.hstsExcludeSubdomains = exclude
	}
}

// WithContentSecurityPolicy sets the Content-Security-Policy header
func WithContentSecurityPolicy(policy string) Option {
	return func(o *options) {
		o.contentSecurityPolicy = policy
	}
}

// WithCSPReportOnly enables CSP report-only mode
func WithCSPReportOnly(reportOnly bool) Option {
	return func(o *options) {
		o.cspReportOnly = reportOnly
	}
}

// WithReferrerPolicy sets the Referrer-Policy header
func WithReferrerPolicy(policy string) Option {
	return func(o *options) {
		o.referrerPolicy = policy
	}
}

// WithPermissionsPolicy sets the Permissions-Policy header
func WithPermissionsPolicy(policy string) Option {
	return func(o *options) {
		o.permissionsPolicy = policy
	}
}

// New returns a middleware that sets security headers
func New(opts ...Option) func(http.Handler) http.Handler {
	o := &options{
		xssProtection:      "1; mode=block",
		contentTypeNosniff: "nosniff",
		xFrameOptions:      "SAMEORIGIN",
		hstsMaxAge:         0,
	}

	for _, opt := range opts {
		opt(o)
	}

	hstsValue := ""
	if o.hstsMaxAge > 0 {
		hstsValue = "max-age=" + strconv.Itoa(o.hstsMaxAge)
		if !o.hstsExcludeSubdomains {
			hstsValue += "; includeSubDomains"
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if o.xssProtection != "" {
				w.Header().Set("X-XSS-Protection", o.xssProtection)
			}

			if o.contentTypeNosniff != "" {
				w.Header().Set("X-Content-Type-Options", o.contentTypeNosniff)
			}

			if o.xFrameOptions != "" {
				w.Header().Set("X-Frame-Options", o.xFrameOptions)
			}

			if hstsValue != "" {
				w.Header().Set("Strict-Transport-Security", hstsValue)
			}

			if o.contentSecurityPolicy != "" {
				if o.cspReportOnly {
					w.Header().Set("Content-Security-Policy-Report-Only", o.contentSecurityPolicy)
				} else {
					w.Header().Set("Content-Security-Policy", o.contentSecurityPolicy)
				}
			}

			if o.referrerPolicy != "" {
				w.Header().Set("Referrer-Policy", o.referrerPolicy)
			}

			if o.permissionsPolicy != "" {
				w.Header().Set("Permissions-Policy", o.permissionsPolicy)
			}

			next.ServeHTTP(w, r)
		})
	}
}
