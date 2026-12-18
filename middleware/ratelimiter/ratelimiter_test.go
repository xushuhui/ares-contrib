package ratelimiter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

func TestRateLimiter(t *testing.T) {
	middleware := New(
		WithRate(2),
		WithBurst(2),
	)

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i := range 2 {
		req := httptest.NewRequest("GET", "/test", nil)
		req.RemoteAddr = "192.168.1.1:1234"
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Errorf("Request %d: Expected status 200, got %d", i+1, rr.Code)
		}
	}

	req := httptest.NewRequest("GET", "/test", nil)
	req.RemoteAddr = "192.168.1.1:1234"
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusTooManyRequests {
		t.Errorf("Expected status 429, got %d", rr.Code)
	}
}

func TestRateLimiterDifferentIPs(t *testing.T) {
	middleware := New(
		WithRate(1),
		WithBurst(1),
	)

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Requests from different IPs should not affect each other
	ips := []string{"192.168.1.1:1234", "192.168.1.2:1234", "192.168.1.3:1234"}

	for _, ip := range ips {
		req := httptest.NewRequest("GET", "/test", nil)
		req.RemoteAddr = ip
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Errorf("Request from %s: Expected status 200, got %d", ip, rr.Code)
		}
	}
}

func TestRateLimiterWithCustomKeyFunc(t *testing.T) {
	middleware := New(
		WithRate(1),
		WithBurst(1),
		WithKeyFunc(func(r *http.Request) string {
			return r.Header.Get("X-User-ID")
		}),
	)

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req1 := httptest.NewRequest("GET", "/test", nil)
	req1.Header.Set("X-User-ID", "user1")
	rr1 := httptest.NewRecorder()
	handler.ServeHTTP(rr1, req1)

	if rr1.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rr1.Code)
	}

	req2 := httptest.NewRequest("GET", "/test", nil)
	req2.Header.Set("X-User-ID", "user1")
	rr2 := httptest.NewRecorder()
	handler.ServeHTTP(rr2, req2)

	if rr2.Code != http.StatusTooManyRequests {
		t.Errorf("Expected status 429, got %d", rr2.Code)
	}

	req3 := httptest.NewRequest("GET", "/test", nil)
	req3.Header.Set("X-User-ID", "user2")
	rr3 := httptest.NewRecorder()
	handler.ServeHTTP(rr3, req3)

	if rr3.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rr3.Code)
	}
}

func TestRateLimiterWithCustomErrorHandler(t *testing.T) {
	customErrorCalled := false

	middleware := New(
		WithRate(1),
		WithBurst(1),
		WithErrorHandler(func(w http.ResponseWriter, r *http.Request) {
			customErrorCalled = true
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("Custom rate limit error"))
		}),
	)

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req1 := httptest.NewRequest("GET", "/test", nil)
	req1.RemoteAddr = "192.168.1.1:1234"
	rr1 := httptest.NewRecorder()
	handler.ServeHTTP(rr1, req1)

	req2 := httptest.NewRequest("GET", "/test", nil)
	req2.RemoteAddr = "192.168.1.1:1234"
	rr2 := httptest.NewRecorder()
	handler.ServeHTTP(rr2, req2)

	if !customErrorCalled {
		t.Error("Expected custom error handler to be called")
	}

	if rr2.Code != http.StatusServiceUnavailable {
		t.Errorf("Expected status 503, got %d", rr2.Code)
	}

	if rr2.Body.String() != "Custom rate limit error" {
		t.Errorf("Expected custom error message, got %s", rr2.Body.String())
	}
}

func TestRateLimiterRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		handler := New(WithRate(2), WithBurst(2), WithContext(t.Context()))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		check := func(want int) {
			t.Helper()
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("GET", "/test", nil))
			if w.Code != want {
				t.Fatalf("got %d, want %d", w.Code, want)
			}
		}
		check(http.StatusOK)
		check(http.StatusOK)
		check(http.StatusTooManyRequests)
		synctest.Sleep(500*time.Millisecond - time.Nanosecond)
		check(http.StatusTooManyRequests)
		synctest.Sleep(time.Nanosecond)
		check(http.StatusOK)
	})
}

func TestRateLimiterCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rl := newRateLimiter(1, 1)
		rl.cleanup(t.Context(), time.Minute, time.Minute)
		stale := rl.getLimiter("stale")
		active := rl.getLimiter("active")
		synctest.Sleep(time.Minute)
		if rl.getLimiter("active") != active {
			t.Fatal("removed limiter at max age")
		}
		synctest.Sleep(time.Minute)
		if rl.getLimiter("stale") == stale {
			t.Fatal("expired limiter retained")
		}
		if rl.getLimiter("active") != active {
			t.Fatal("active limiter removed")
		}
	})
}

func TestRateLimiterContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	rl := newRateLimiter(100, 100)
	rl.cleanup(ctx, time.Minute, time.Minute)

	cancel()

	select {
	case <-rl.cleanupDone:
	case <-time.After(2 * time.Second):
		t.Fatal("cleanup goroutine did not exit within 2s after context cancellation")
	}
}

func TestRateLimiterXRealIP(t *testing.T) {
	middleware := New(
		WithRate(1),
		WithBurst(1),
	)

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req1 := httptest.NewRequest("GET", "/test", nil)
	req1.Header.Set("X-Real-IP", "10.0.0.1")
	rr1 := httptest.NewRecorder()
	handler.ServeHTTP(rr1, req1)

	if rr1.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rr1.Code)
	}

	req2 := httptest.NewRequest("GET", "/test", nil)
	req2.Header.Set("X-Real-IP", "10.0.0.1")
	rr2 := httptest.NewRecorder()
	handler.ServeHTTP(rr2, req2)

	if rr2.Code != http.StatusTooManyRequests {
		t.Errorf("Expected status 429, got %d", rr2.Code)
	}
}
