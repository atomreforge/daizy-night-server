package middleware

import (
	"errors"
	"net/http"
	"testing"

	abstract "github.com/atomreforge/daizy-night-server/internal/abstract/interface"
)

// The 429 deny error must satisfy the application error interface so the HTTP
// error handler can answer with a readable message instead of the generic
// internal-server-error fallback.
func TestRateLimitErrorIsAppError(t *testing.T) {
	var err error = rateLimitError{}
	var appErr abstract.InterfaceAppError
	if !errors.As(err, &appErr) {
		t.Fatalf("rateLimitError does not implement InterfaceAppError: %T", err)
	}
	if appErr.StatusCode() != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", appErr.StatusCode())
	}
	if appErr.Respond() != "too many requests" {
		t.Fatalf("respond = %q, want %q", appErr.Respond(), "too many requests")
	}
}
