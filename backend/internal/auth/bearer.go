// Package auth provides a fixed-token-list Bearer authenticator for the MCP
// endpoint. Tokens come from Helm values → a Kubernetes Secret → config.yaml.
package auth

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// Bearer holds the accepted token set and gates an http.Handler.
type Bearer struct {
	tokens map[string]struct{}
}

// NewBearer builds a Bearer from a token list. Empty/blank tokens are ignored.
// If the resulting set is empty, authentication is DISABLED (open) — callers
// should log a warning in that case.
func NewBearer(tokens []string) *Bearer {
	set := make(map[string]struct{}, len(tokens))
	for _, t := range tokens {
		t = strings.TrimSpace(t)
		if t != "" {
			set[t] = struct{}{}
		}
	}
	return &Bearer{tokens: set}
}

// Enabled reports whether any token is configured.
func (b *Bearer) Enabled() bool { return len(b.tokens) > 0 }

// valid reports whether the presented token matches one of the configured
// tokens, using a constant-time comparison against each candidate.
func (b *Bearer) valid(presented string) bool {
	if presented == "" {
		return false
	}
	// Fast path: exact map hit is fine because the token itself is the secret;
	// we still use constant-time compare to avoid leaking which token matched.
	ok := false
	for t := range b.tokens {
		if subtle.ConstantTimeCompare([]byte(t), []byte(presented)) == 1 {
			ok = true
		}
	}
	return ok
}

// Middleware wraps next, requiring "Authorization: Bearer <token>" where token
// is in the configured set. When no tokens are configured, requests pass through.
func (b *Bearer) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !b.Enabled() {
			next.ServeHTTP(w, r)
			return
		}
		const prefix = "Bearer "
		h := r.Header.Get("Authorization")
		if !strings.HasPrefix(h, prefix) || !b.valid(strings.TrimSpace(h[len(prefix):])) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "missing or invalid Authorization bearer token", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
