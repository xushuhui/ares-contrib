package requestid

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"uuid"
)

func TestRequestID(t *testing.T) {
	middleware := New()

	var capturedID string
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Context().Value(contextKey("requestID"))
		if id != nil {
			capturedID = id.(string)
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	responseID := rr.Header().Get("X-Request-ID")
	id, err := uuid.Parse(responseID)
	if err != nil || id.String() != responseID || id[6]>>4 != 4 || id[8]>>6 != 2 {
		t.Fatalf("expected canonical UUID v4, got %q", responseID)
	}

	if capturedID == "" {
		t.Error("Expected request ID in context")
	}

	if responseID != capturedID {
		t.Error("Response header and context ID should match")
	}
}

func TestRequestIDReuseExisting(t *testing.T) {
	middleware := New()

	existingID := "existing-request-id-123"

	var capturedID string
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Context().Value(contextKey("requestID"))
		if id != nil {
			capturedID = id.(string)
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("X-Request-ID", existingID)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	responseID := rr.Header().Get("X-Request-ID")
	if responseID != existingID {
		t.Errorf("Expected to reuse existing ID %s, got %s", existingID, responseID)
	}

	if capturedID != existingID {
		t.Errorf("Expected context ID %s, got %s", existingID, capturedID)
	}
}

func TestRequestIDWithCustomGenerator(t *testing.T) {
	customID := "custom-id-12345"
	middleware := New(WithGenerator(func() string {
		return customID
	}))

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	responseID := rr.Header().Get("X-Request-ID")
	if responseID != customID {
		t.Errorf("Expected custom ID %s, got %s", customID, responseID)
	}
}

func TestRequestIDWithCustomHeader(t *testing.T) {
	middleware := New(WithRequestIDHeader("X-Trace-ID"))

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	if rr.Header().Get("X-Trace-ID") == "" {
		t.Error("Expected X-Trace-ID header")
	}

	if rr.Header().Get("X-Request-ID") != "" {
		t.Error("Should not have X-Request-ID header")
	}
}

func TestRequestIDWithCustomContextKey(t *testing.T) {
	middleware := New(WithRequestIDContextKey("traceID"))

	var capturedID string
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Context().Value(contextKey("traceID"))
		if id != nil {
			capturedID = id.(string)
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	if capturedID == "" {
		t.Error("Expected ID in context with custom key")
	}
}

func TestRequestIDMultipleRequests(t *testing.T) {
	middleware := New()

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	ids := make(map[string]bool)

	for range 10 {
		req := httptest.NewRequest("GET", "/test", nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		id := rr.Header().Get("X-Request-ID")
		if id == "" {
			t.Error("Expected request ID")
		}

		if ids[id] {
			t.Errorf("Duplicate request ID: %s", id)
		}
		ids[id] = true
	}

	if len(ids) != 10 {
		t.Errorf("Expected 10 unique IDs, got %d", len(ids))
	}
}

func TestRequestIDGetHelpers(t *testing.T) {
	middleware := New()

	var gotDefault string
	var okDefault bool
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotDefault, okDefault = Get(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if !okDefault || gotDefault == "" || gotDefault != rr.Header().Get("X-Request-ID") {
		t.Fatalf("Get() returned (%q, %v), want %q", gotDefault, okDefault, rr.Header().Get("X-Request-ID"))
	}

	custom := New(WithRequestIDContextKey("traceID"))
	var gotCustom string
	var okCustom bool
	customHandler := custom(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCustom, okCustom = GetWithKey(r.Context(), "traceID")
		w.WriteHeader(http.StatusOK)
	}))
	rr2 := httptest.NewRecorder()
	customHandler.ServeHTTP(rr2, httptest.NewRequest("GET", "/test", nil))

	if !okCustom || gotCustom == "" || gotCustom != rr2.Header().Get("X-Request-ID") {
		t.Fatalf("GetWithKey() returned (%q, %v), want %q", gotCustom, okCustom, rr2.Header().Get("X-Request-ID"))
	}
}
