package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func newOK() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}

func do(t *testing.T, h http.Handler, authHeader string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestBearer_TokenList(t *testing.T) {
	b := NewBearer([]string{"tok_a", "tok_b", "  ", ""})
	if !b.Enabled() {
		t.Fatal("expected enabled with 2 valid tokens")
	}
	h := b.Middleware(newOK())

	if code := do(t, h, "Bearer tok_a"); code != http.StatusOK {
		t.Fatalf("valid token A: want 200, got %d", code)
	}
	if code := do(t, h, "Bearer tok_b"); code != http.StatusOK {
		t.Fatalf("valid token B: want 200, got %d", code)
	}
	if code := do(t, h, "Bearer wrong"); code != http.StatusUnauthorized {
		t.Fatalf("wrong token: want 401, got %d", code)
	}
	if code := do(t, h, ""); code != http.StatusUnauthorized {
		t.Fatalf("no token: want 401, got %d", code)
	}
	if code := do(t, h, "tok_a"); code != http.StatusUnauthorized {
		t.Fatalf("missing Bearer prefix: want 401, got %d", code)
	}
}

func TestBearer_Disabled(t *testing.T) {
	b := NewBearer(nil)
	if b.Enabled() {
		t.Fatal("expected disabled with no tokens")
	}
	h := b.Middleware(newOK())
	if code := do(t, h, ""); code != http.StatusOK {
		t.Fatalf("disabled auth should pass through: want 200, got %d", code)
	}
}
