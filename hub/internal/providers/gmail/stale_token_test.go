package gmail

import (
	"context"
	"sync"
	"testing"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
)

// staleSource hands out a token Google no longer accepts until it is told
// to drop it, like a cached access token that outlived its real expiry
// while the device slept.
type staleSource struct {
	mu          sync.Mutex
	stale       bool
	invalidated int
}

func (s *staleSource) Token() (*oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stale {
		return &oauth2.Token{AccessToken: "ya29.stale"}, nil
	}
	return &oauth2.Token{AccessToken: testToken}, nil
}

func (s *staleSource) InvalidateToken() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stale = false
	s.invalidated++
}

var _ provider.TokenInvalidator = (*staleSource)(nil)

func TestRejectedTokenIsRefreshedOnce(t *testing.T) {
	ctx := context.Background()
	f := newFakeGmail(t)
	srv := f.server()
	a := f.adapter(srv)
	ts := &staleSource{stale: true}
	a.ts = ts

	if err := a.Check(ctx); err != nil {
		t.Fatalf("check with a stale cached token: %v", err)
	}
	if ts.invalidated != 1 {
		t.Fatalf("invalidated %d times, want 1", ts.invalidated)
	}

	// A sync (with its batched message reads) recovers the same way.
	ts.mu.Lock()
	ts.stale = true
	ts.mu.Unlock()
	if _, err := a.Sync(ctx, nil, &recSink{}, provider.SyncOptions{}); err != nil {
		t.Fatalf("sync with a stale cached token: %v", err)
	}

	// A token that is rejected after a fresh one too is a real sign-in error.
	bad := newAdapter(provider.Config{Creds: provider.Credentials{OAuth: &alwaysStale{}}}, srv.URL)
	if err := bad.Check(ctx); !provider.IsAuthError(err) {
		t.Fatalf("token rejected twice: %v", err)
	}
}

type alwaysStale struct{ invalidated int }

func (s *alwaysStale) Token() (*oauth2.Token, error) {
	return &oauth2.Token{AccessToken: "ya29.revoked"}, nil
}
func (s *alwaysStale) InvalidateToken() { s.invalidated++ }
