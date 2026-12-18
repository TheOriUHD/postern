package httpx

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"postern/hub/internal/vault"
)

// A locked vault answers 423 "locked" even when a handler wrapped it in a provider error.
func TestWriteErrorLockedWins(t *testing.T) {
	wrapped := &Error{Status: http.StatusBadGateway, Code: CodeProviderError, Message: "Couldn't download the message from the provider.", Err: fmt.Errorf("open credentials: %w", vault.ErrLocked)}
	for _, err := range []error{vault.ErrLocked, wrapped} {
		rec := httptest.NewRecorder()
		WriteError(rec, httptest.NewRequest("GET", "/", nil), nil, err)
		if rec.Code != http.StatusLocked {
			t.Fatalf("%v: status %d, want 423", err, rec.Code)
		}
	}
}
