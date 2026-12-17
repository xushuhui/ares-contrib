# Audit Fixes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix all 8 issues from the 2026-05-15 full audit — P0 goroutine leak, P1 panics/error format/allocation, P2 readability and API improvements.

**Architecture:** Each task is a self-contained change to one or two files. No shared packages are introduced. Changes are minimal and targeted. Two tasks involve breaking public API (bodylimit: panic→error, jwt: `GenerateTokenWithDefaultClaims` signature).

**Tech Stack:** Go 1.24.5, `github.com/golang-jwt/jwt/v5`, `golang.org/x/time/rate`, standard library only.

---

## File Map

| File | Changes |
|------|---------|
| `middleware/ratelimiter/ratelimiter.go` | Add `WithContext` option; fix error response format; add reverse proxy comment |
| `middleware/ratelimiter/ratelimiter_test.go` | Add context lifecycle test |
| `middleware/jwt/jwt.go` | Lift `keyFunc`; nil-key → fallback handler; `GenerateTokenWithDefaultClaims` param type |
| `middleware/jwt/jwt_test.go` | Update nil-key test; update `GenerateTokenWithDefaultClaims` call sites |
| `middleware/jwt/example_test.go` | Update `GenerateTokenWithDefaultClaims` call sites |
| `middleware/bodylimit/bodylimit.go` | Zero-limit → fallback handler |
| `middleware/bodylimit/bodylimit_test.go` | Replace panic tests with fallback handler tests |
| `middleware/gzip/gzip.go` | Fix pool reset; replace `*bool` with two fields |

---

### Task 1: ratelimiter — goroutine lifecycle via `WithContext` (P0)

**Files:**
- Modify: `middleware/ratelimiter/ratelimiter.go`
- Modify: `middleware/ratelimiter/ratelimiter_test.go`

- [ ] **Step 1: Write the failing test**

Add to `middleware/ratelimiter/ratelimiter_test.go`:

```go
func TestRateLimiterContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	middleware := New(
		WithRate(100),
		WithBurst(100),
		WithContext(ctx),
	)
	// middleware construction must not panic
	_ = middleware

	// cancelling should not block or panic
	cancel()
	// give goroutine a moment to exit
	time.Sleep(50 * time.Millisecond)
}
```

Add import `"context"` to the test file imports block.

- [ ] **Step 2: Run test — expect compile error**

```bash
cd /Users/xsh/gp/ares-contrib && go test ./middleware/ratelimiter/ -run TestRateLimiterContextCancel -v
```

Expected: `undefined: WithContext`

- [ ] **Step 3: Add `ctx` field to `options` and `WithContext` option**

In `middleware/ratelimiter/ratelimiter.go`, add `ctx context.Context` to the `options` struct:

```go
type options struct {
	rate         float64
	burst        int
	keyFunc      func(*http.Request) string
	errorHandler func(http.ResponseWriter, *http.Request)
	ctx          context.Context
}
```

Add the option constructor after `WithErrorHandler`:

```go
// WithContext sets a context to control the cleanup goroutine lifecycle.
// When ctx is cancelled, the background cleanup goroutine exits.
// If not set, cleanup runs for the lifetime of the process.
func WithContext(ctx context.Context) Option {
	return func(o *options) {
		o.ctx = ctx
	}
}
```

Add `"context"` to the import block (it is already imported).

- [ ] **Step 4: Change `cleanup` to accept context externally**

Replace the `cleanup` method signature and body:

```go
// cleanup removes old limiters periodically until ctx is cancelled.
func (rl *rateLimiter) cleanup(ctx context.Context, interval time.Duration, maxAge time.Duration) {
	rl.cleanupCancel = func() {} // no-op; cancellation handled by ctx

	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		defer close(rl.cleanupDone)

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				rl.mu.Lock()
				now := time.Now()
				for key, entry := range rl.limiters {
					if now.Sub(entry.lastAccess) > maxAge {
						delete(rl.limiters, key)
					}
				}
				rl.mu.Unlock()
			}
		}
	}()
}
```

- [ ] **Step 5: Remove `cleanupCancel` field from `rateLimiter`; update `New()` to pass context**

Remove the `cleanupCancel context.CancelFunc` field from `rateLimiter`:

```go
type rateLimiter struct {
	limiters    map[string]*limiterEntry
	mu          sync.RWMutex
	rate        rate.Limit
	burst       int
	cleanupDone chan struct{}
}
```

Update `Stop()` — it no longer needs to call cancel (caller owns ctx):

```go
// Stop waits for the cleanup goroutine to finish.
// Only useful when WithContext was provided and the context has been cancelled.
func (rl *rateLimiter) Stop() {
	<-rl.cleanupDone
}
```

Update `newRateLimiter` (remove `cleanupCancel` from init — already gone).

In `New()`, pass the context to cleanup:

```go
cleanupCtx := o.ctx
if cleanupCtx == nil {
	cleanupCtx = context.Background()
}
limiter.cleanup(cleanupCtx, 5*time.Minute, 10*time.Minute)
```

- [ ] **Step 6: Run tests — expect pass**

```bash
cd /Users/xsh/gp/ares-contrib && go test ./middleware/ratelimiter/ -v
```

Expected: all tests PASS

- [ ] **Step 7: Commit**

```bash
git add middleware/ratelimiter/ratelimiter.go middleware/ratelimiter/ratelimiter_test.go
git commit -m "fix(ratelimiter): add WithContext option to control cleanup goroutine lifecycle"
```

---

### Task 2: ratelimiter — consistent JSON error response (P1-3)

**Files:**
- Modify: `middleware/ratelimiter/ratelimiter.go`

- [ ] **Step 1: Add `encoding/json` import and local error type**

In `middleware/ratelimiter/ratelimiter.go`, add `"encoding/json"` to the imports.

Add a package-local error response type (after the `import` block, before `Option`):

```go
type errResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}
```

- [ ] **Step 2: Replace raw JSON string in default error handler**

In `New()`, replace:

```go
w.Header().Set("Content-Type", "application/json")
w.WriteHeader(http.StatusTooManyRequests)
w.Write([]byte(`{"error":"rate limit exceeded"}`))
```

with:

```go
w.Header().Set("Content-Type", "application/json")
w.WriteHeader(http.StatusTooManyRequests)
json.NewEncoder(w).Encode(errResponse{Code: http.StatusTooManyRequests, Message: "rate limit exceeded"})
```

- [ ] **Step 3: Run tests — expect pass**

```bash
cd /Users/xsh/gp/ares-contrib && go test ./middleware/ratelimiter/ -v
```

Expected: all tests PASS (existing tests only check status code, not body format)

- [ ] **Step 4: Commit**

```bash
git add middleware/ratelimiter/ratelimiter.go
git commit -m "fix(ratelimiter): use structured JSON error response matching other middleware"
```

---

### Task 3: ratelimiter — document reverse proxy behavior (P2-3)

**Files:**
- Modify: `middleware/ratelimiter/ratelimiter.go`

- [ ] **Step 1: Add comment block to `extractIP`**

Replace the existing `extractIP` function comment with:

```go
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
```

- [ ] **Step 2: Run tests — expect pass**

```bash
cd /Users/xsh/gp/ares-contrib && go test ./middleware/ratelimiter/ -v
```

Expected: all tests PASS

- [ ] **Step 3: Commit**

```bash
git add middleware/ratelimiter/ratelimiter.go
git commit -m "docs(ratelimiter): document reverse proxy IP extraction caveat"
```

---

### Task 4: jwt — lift `keyFunc` out of request handler (P1-2)

**Files:**
- Modify: `middleware/jwt/jwt.go`

- [ ] **Step 1: Move `keyFunc` to outer closure**

In `New()`, find the returned `func(next http.Handler) http.Handler` block. Move `keyFunc` from inside `http.HandlerFunc` to just before it:

Replace this structure:

```go
return func(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        // ...
        var (
            tokenInfo *jwt.Token
            err       error
        )

        // Create keyFunc
        keyFunc := func(token *jwt.Token) (interface{}, error) {
            return o.signingKey, nil
        }
        // ...
    })
}
```

With:

```go
keyFunc := func(token *jwt.Token) (interface{}, error) {
    return o.signingKey, nil
}

return func(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        // ...
        var (
            tokenInfo *jwt.Token
            err       error
        )

        // keyFunc defined in outer scope — allocated once
        // ...
    })
}
```

Remove the `// Create keyFunc` comment inside the handler, and the `keyFunc` variable declaration. Use the outer `keyFunc` directly where `jwt.ParseWithClaims` and `jwt.Parse` are called.

- [ ] **Step 2: Run tests — expect pass**

```bash
cd /Users/xsh/gp/ares-contrib && go test ./middleware/jwt/ -v
```

Expected: all tests PASS (behavior unchanged)

- [ ] **Step 3: Commit**

```bash
git add middleware/jwt/jwt.go
git commit -m "perf(jwt): hoist keyFunc closure to middleware init to avoid per-request allocation"
```

---

### Task 5: jwt — nil signing key panic → fallback handler (P1-1)

**Files:**
- Modify: `middleware/jwt/jwt.go`
- Modify: `middleware/jwt/jwt_test.go`

- [ ] **Step 1: Write failing test**

Add to `middleware/jwt/jwt_test.go` (before the last closing brace of the file):

```go
func TestNewNilSigningKey(t *testing.T) {
	mw := New(nil)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("next handler should not be called when key is nil")
	}))

	req := httptest.NewRequest("GET", "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusInternalServerError {
		t.Errorf("expected 500 for nil signing key, got %d", rr.Code)
	}
}
```

- [ ] **Step 2: Run test — expect panic (current behavior)**

```bash
cd /Users/xsh/gp/ares-contrib && go test ./middleware/jwt/ -run TestNewNilSigningKey -v
```

Expected: test fails with panic `signing key is nil`

- [ ] **Step 3: Replace panic with fallback handler in `New()`**

In `middleware/jwt/jwt.go`, replace:

```go
// Validate signing key
if o.signingKey == nil {
    panic("signing key is nil")
}
```

With:

```go
if o.signingKey == nil {
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            jsonResponse(w, http.StatusInternalServerError, "jwt middleware: signing key is nil")
        })
    }
}
```

- [ ] **Step 4: Run tests — expect pass**

```bash
cd /Users/xsh/gp/ares-contrib && go test ./middleware/jwt/ -v
```

Expected: all tests PASS including `TestNewNilSigningKey`

- [ ] **Step 5: Commit**

```bash
git add middleware/jwt/jwt.go middleware/jwt/jwt_test.go
git commit -m "fix(jwt): replace nil signing key panic with 500 fallback handler"
```

---

### Task 6: bodylimit — zero limit panic → fallback handler (P1-1)

**Files:**
- Modify: `middleware/bodylimit/bodylimit.go`
- Modify: `middleware/bodylimit/bodylimit_test.go`

- [ ] **Step 1: Write new test, replace panic tests**

In `middleware/bodylimit/bodylimit_test.go`, remove `TestBodyLimitPanic` and `TestBodyLimitNegativePanic` entirely.

Add this replacement test:

```go
func TestBodyLimitInvalidConfig(t *testing.T) {
	cases := []struct{ name string; limit int64 }{
		{"zero limit", 0},
		{"negative limit", -1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mw := New(tc.limit)
			handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				t.Error("next handler should not be called for invalid config")
			}))

			req := httptest.NewRequest("GET", "/", nil)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			if rr.Code != http.StatusInternalServerError {
				t.Errorf("expected 500 for invalid limit %d, got %d", tc.limit, rr.Code)
			}
		})
	}
}
```

- [ ] **Step 2: Run test — expect compile error or panic**

```bash
cd /Users/xsh/gp/ares-contrib && go test ./middleware/bodylimit/ -run TestBodyLimitInvalidConfig -v
```

Expected: test crashes with panic `body limit must be greater than 0`

- [ ] **Step 3: Add `encoding/json` import and `errResponse` type to bodylimit**

In `middleware/bodylimit/bodylimit.go`, change imports:

```go
import (
	"encoding/json"
	"net/http"
)
```

Add local error type (before `Option` type):

```go
type errResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}
```

- [ ] **Step 4: Replace panic with fallback handler**

In `middleware/bodylimit/bodylimit.go`, replace:

```go
if o.limit <= 0 {
    panic("body limit must be greater than 0")
}
```

With:

```go
if o.limit <= 0 {
    return func(next http.Handler) http.Handler {
        return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
            w.Header().Set("Content-Type", "application/json")
            w.WriteHeader(http.StatusInternalServerError)
            json.NewEncoder(w).Encode(errResponse{Code: http.StatusInternalServerError, Message: "bodylimit middleware: limit must be greater than 0"})
        })
    }
}
```

- [ ] **Step 5: Run tests — expect pass**

```bash
cd /Users/xsh/gp/ares-contrib && go test ./middleware/bodylimit/ -v
```

Expected: all tests PASS

- [ ] **Step 6: Commit**

```bash
git add middleware/bodylimit/bodylimit.go middleware/bodylimit/bodylimit_test.go
git commit -m "fix(bodylimit): replace invalid limit panic with 500 fallback handler"
```

---

### Task 7: gzip — fix writer pool reset + replace `*bool` tri-state (P1-4 + P2-1)

**Files:**
- Modify: `middleware/gzip/gzip.go`

- [ ] **Step 1: Run existing tests to establish baseline**

```bash
cd /Users/xsh/gp/ares-contrib && go test ./middleware/gzip/ -v
```

Expected: all tests PASS (save this baseline)

- [ ] **Step 2: Replace `*bool` field with two explicit fields in `gzipResponseWriter`**

Replace the struct definition:

```go
type gzipResponseWriter struct {
	http.ResponseWriter
	writer             *gzip.Writer
	wroteHeader        bool
	headersSent        bool
	minLength          int
	buffer             []byte
	compressionDecided bool
	shouldCompress     bool
}
```

- [ ] **Step 3: Update `newGzipResponseWriter` — remove nil init**

```go
func newGzipResponseWriter(w http.ResponseWriter, level, minLength int) *gzipResponseWriter {
	gw := gzipWriterPool.Get().(*gzip.Writer)
	gw.Reset(w)

	return &gzipResponseWriter{
		ResponseWriter: w,
		writer:         gw,
		minLength:      minLength,
		buffer:         make([]byte, 0, minLength),
		// compressionDecided and shouldCompress zero-value (false) is correct
	}
}
```

- [ ] **Step 4: Update `WriteHeader` — replace `*bool` checks**

```go
func (w *gzipResponseWriter) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true

	if code == http.StatusNoContent || code == http.StatusNotModified {
		w.compressionDecided = true
		w.shouldCompress = false
	}

	if !w.compressionDecided {
		w.shouldCompress = len(w.buffer) >= w.minLength
		w.compressionDecided = true
	}

	if w.shouldCompress {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Del("Content-Length")
		w.Header().Add("Vary", "Accept-Encoding")
	}

	w.headersSent = true
	w.ResponseWriter.WriteHeader(code)
}
```

- [ ] **Step 5: Update `Write` — replace `*bool` checks**

```go
func (w *gzipResponseWriter) Write(b []byte) (int, error) {
	if !w.headersSent {
		if !w.compressionDecided && len(w.buffer)+len(b) < w.minLength {
			w.buffer = append(w.buffer, b...)
			return len(b), nil
		}

		if !w.compressionDecided {
			w.shouldCompress = len(w.buffer)+len(b) >= w.minLength
			w.compressionDecided = true
		}

		if !w.wroteHeader {
			w.WriteHeader(http.StatusOK)
		}
	}

	if !w.shouldCompress {
		if len(w.buffer) > 0 {
			if _, err := w.ResponseWriter.Write(w.buffer); err != nil {
				return 0, err
			}
			w.buffer = nil
		}
		return w.ResponseWriter.Write(b)
	}

	if len(w.buffer) > 0 {
		if _, err := w.writer.Write(w.buffer); err != nil {
			return 0, err
		}
		w.buffer = nil
	}

	return w.writer.Write(b)
}
```

- [ ] **Step 6: Update `Close` — replace `*bool` checks + add pool reset fix**

```go
func (w *gzipResponseWriter) Close() error {
	if !w.compressionDecided && len(w.buffer) > 0 {
		w.shouldCompress = len(w.buffer) >= w.minLength
		w.compressionDecided = true

		if !w.wroteHeader {
			w.WriteHeader(http.StatusOK)
		}
	}

	if len(w.buffer) > 0 {
		if w.shouldCompress {
			if _, err := w.writer.Write(w.buffer); err != nil {
				return err
			}
		} else {
			if _, err := w.ResponseWriter.Write(w.buffer); err != nil {
				return err
			}
		}
		w.buffer = nil
	}

	if w.compressionDecided && w.shouldCompress {
		if err := w.writer.Close(); err != nil {
			return err
		}
	}

	// Reset to io.Discard before returning to pool to avoid holding
	// a stale ResponseWriter reference across requests.
	w.writer.Reset(io.Discard)
	gzipWriterPool.Put(w.writer)
	return nil
}
```

- [ ] **Step 7: Run tests — expect pass**

```bash
cd /Users/xsh/gp/ares-contrib && go test ./middleware/gzip/ -v
```

Expected: all tests PASS

- [ ] **Step 8: Commit**

```bash
git add middleware/gzip/gzip.go
git commit -m "fix(gzip): replace *bool tri-state with explicit fields; reset pooled writer before reuse"
```

---

### Task 8: jwt — `GenerateTokenWithDefaultClaims` accepts `jwt.MapClaims` (P2-2)

**Files:**
- Modify: `middleware/jwt/jwt.go`
- Modify: `middleware/jwt/jwt_test.go`
- Modify: `middleware/jwt/example_test.go`

> **Breaking change:** callers using `map[string]interface{}` must switch to `jwt.MapClaims{...}`.

- [ ] **Step 1: Update function signature in `jwt.go`**

Replace:

```go
func GenerateTokenWithDefaultClaims(signingKey []byte, claims map[string]interface{}, opts ...Option) (string, error) {
	mapClaims := jwt.MapClaims{}
	for k, v := range claims {
		mapClaims[k] = v
	}
	return GenerateToken(signingKey, mapClaims, opts...)
}
```

With:

```go
func GenerateTokenWithDefaultClaims(signingKey []byte, claims jwt.MapClaims, opts ...Option) (string, error) {
	return GenerateToken(signingKey, claims, opts...)
}
```

- [ ] **Step 2: Run tests — expect compile errors in test files**

```bash
cd /Users/xsh/gp/ares-contrib && go test ./middleware/jwt/ -v
```

Expected: compile errors at call sites that pass `map[string]interface{}`

- [ ] **Step 3: Update `jwt_test.go` call sites**

Find every `map[string]interface{}{` used with `GenerateTokenWithDefaultClaims` and change to `jwt.MapClaims{`:

In `middleware/jwt/jwt_test.go`, the test at line ~437 (and any similar):

```go
// Before:
claims := map[string]interface{}{
    "user_id": "123",
    "exp":     time.Now().Add(time.Hour).Unix(),
}
// After:
claims := jwt.MapClaims{
    "user_id": "123",
    "exp":     time.Now().Add(time.Hour).Unix(),
}
```

Also fix the table-driven test struct type at line ~350:

```go
// Before:
claims map[string]interface{}
// After:
claims jwt.MapClaims
```

And the table entries at lines ~355, ~363:

```go
// Before:
claims: map[string]interface{}{...},
// After:
claims: jwt.MapClaims{...},
```

- [ ] **Step 4: Update `example_test.go` call sites**

In `middleware/jwt/example_test.go`, lines ~15 and ~87:

```go
// Before:
claims := map[string]interface{}{
    "user_id": "123",
    ...
}
// After:
claims := jwt.MapClaims{
    "user_id": "123",
    ...
}
```

- [ ] **Step 5: Run tests — expect pass**

```bash
cd /Users/xsh/gp/ares-contrib && go test ./middleware/jwt/ -v
```

Expected: all tests PASS

- [ ] **Step 6: Run full suite**

```bash
cd /Users/xsh/gp/ares-contrib && go test ./... -v
```

Expected: all packages PASS

- [ ] **Step 7: Commit**

```bash
git add middleware/jwt/jwt.go middleware/jwt/jwt_test.go middleware/jwt/example_test.go
git commit -m "fix(jwt): GenerateTokenWithDefaultClaims takes jwt.MapClaims directly, removing redundant copy"
```

---

## Self-Review

**Spec coverage check:**
- P0-1 ratelimiter goroutine → Task 1 ✓
- P1-1 jwt panic → Task 5 ✓
- P1-1 bodylimit panic → Task 6 ✓
- P1-2 keyFunc allocation → Task 4 ✓
- P1-3 error format → Task 2 ✓
- P1-4 gzip pool reset → Task 7 ✓
- P2-1 gzip *bool → Task 7 ✓
- P2-2 MapClaims signature → Task 8 ✓
- P2-3 reverse proxy docs → Task 3 ✓
- P2-4 lazy buffer → intentionally skipped (complexity > benefit for 1KB buffer)

**Placeholder scan:** None found — all steps have complete code.

**Type consistency:** `errResponse` defined independently in `bodylimit` and `ratelimiter` (no shared package — keeps packages independent per project conventions). `jwt.MapClaims` used consistently across Task 8 steps.
