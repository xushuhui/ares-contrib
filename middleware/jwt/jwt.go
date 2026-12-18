package jwt

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	ae "github.com/xushuhui/ares/errors"
)

const (
	bearerWord string = "Bearer"

	authorizationKey string = "Authorization"
)

var (
	ErrMissingJwtToken        = errors.New("JWT token is missing")
	ErrMissingKeyFunc         = errors.New("keyFunc is missing")
	ErrTokenInvalid           = errors.New("token is invalid")
	ErrTokenExpired           = errors.New("JWT token has expired")
	ErrTokenParseFail         = errors.New("fail to parse JWT token")
	ErrUnSupportSigningMethod = errors.New("wrong signing method")
)

// Option is jwt option.
type Option func(*options)

type options struct {
	signingKey    []byte
	signingMethod jwt.SigningMethod
	claims        func() jwt.Claims
	contextKey    string
}

// WithSigningMethod with signing method option.
func WithSigningMethod(method jwt.SigningMethod) Option {
	return func(o *options) {
		o.signingMethod = method
	}
}

// WithClaims with custom claim
// f needs to return a new jwt.Claims object each time to avoid concurrent write problems
func WithClaims(f func() jwt.Claims) Option {
	return func(o *options) {
		o.claims = f
	}
}

// WithContextKey with custom context key for storing claims
func WithContextKey(key string) Option {
	return func(o *options) {
		o.contextKey = key
	}
}

func jsonResponse(w http.ResponseWriter, statusCode int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(ae.Error{
		Code:    statusCode,
		Message: message,
	})
}

// New returns a JWT middleware with signing key and optional configuration
func New(signingKey []byte, opts ...Option) func(http.Handler) http.Handler {
	o := &options{
		signingKey:    signingKey,
		signingMethod: jwt.SigningMethodHS256,
		contextKey:    "user",
	}
	for _, opt := range opts {
		opt(o)
	}

	if o.signingKey == nil {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				jsonResponse(w, http.StatusInternalServerError, "jwt middleware: signing key is nil")
			})
		}
	}

	keyFunc := func(token *jwt.Token) (any, error) {
		return o.signingKey, nil
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scheme, jwtToken, ok := strings.Cut(r.Header.Get(authorizationKey), " ")
			if !ok || !strings.EqualFold(scheme, bearerWord) {
				jsonResponse(w, http.StatusUnauthorized, ErrMissingJwtToken.Error())
				return
			}

			var (
				tokenInfo *jwt.Token
				err       error
			)

			if o.claims != nil {
				tokenInfo, err = jwt.ParseWithClaims(jwtToken, o.claims(), keyFunc)
			} else {
				tokenInfo, err = jwt.Parse(jwtToken, keyFunc)
			}

			if err != nil {
				if errors.Is(err, jwt.ErrTokenMalformed) || errors.Is(err, jwt.ErrTokenUnverifiable) {
					jsonResponse(w, http.StatusUnauthorized, ErrTokenInvalid.Error())
					return
				}
				if errors.Is(err, jwt.ErrTokenNotValidYet) || errors.Is(err, jwt.ErrTokenExpired) {
					jsonResponse(w, http.StatusUnauthorized, ErrTokenExpired.Error())
					return
				}
				jsonResponse(w, http.StatusUnauthorized, ErrTokenParseFail.Error())
				return
			}

			if !tokenInfo.Valid {
				jsonResponse(w, http.StatusUnauthorized, ErrTokenInvalid.Error())
				return
			}

			if tokenInfo.Method != o.signingMethod {
				jsonResponse(w, http.StatusUnauthorized, ErrUnSupportSigningMethod.Error())
				return
			}

			ctx := context.WithValue(r.Context(), contextKey(o.contextKey), tokenInfo.Claims)
			r = r.WithContext(ctx)

			next.ServeHTTP(w, r)
		})
	}
}

type contextKey string

// GetClaims extracts JWT claims from context
func GetClaims(ctx context.Context) (jwt.Claims, bool) {
	claims, ok := ctx.Value(contextKey("user")).(jwt.Claims)
	return claims, ok
}

// GetClaimsWithKey extracts JWT claims from context with custom key
func GetClaimsWithKey(ctx context.Context, key string) (jwt.Claims, bool) {
	claims, ok := ctx.Value(contextKey(key)).(jwt.Claims)
	return claims, ok
}

// GenerateToken creates a signed JWT token with the given claims and middleware configuration
// This function uses the same signing key and method as configured in the middleware
func GenerateToken(signingKey []byte, claims jwt.Claims, opts ...Option) (string, error) {
	o := &options{
		signingKey:    signingKey,
		signingMethod: jwt.SigningMethodHS256,
		contextKey:    "user",
	}
	for _, opt := range opts {
		opt(o)
	}

	if o.signingKey == nil {
		return "", errors.New("signing key is nil")
	}

	token := jwt.NewWithClaims(o.signingMethod, claims)
	tokenString, err := token.SignedString(o.signingKey)
	if err != nil {
		return "", err
	}

	return tokenString, nil
}

// GenerateTokenWithDefaultClaims creates a signed JWT token with default MapClaims
// This is a convenience function for simple use cases
func GenerateTokenWithDefaultClaims(signingKey []byte, claims map[string]any, opts ...Option) (string, error) {
	mapClaims := jwt.MapClaims{}
	maps.Copy(mapClaims, claims)
	return GenerateToken(signingKey, mapClaims, opts...)
}
