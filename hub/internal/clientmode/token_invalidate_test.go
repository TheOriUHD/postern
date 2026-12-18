package clientmode

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
)

// After the provider rejects a cached access token, InvalidateToken makes
// the next Token refresh, with the newest (rotated) refresh token.
func TestPersistingSourceInvalidate(t *testing.T) {
	var (
		mu       sync.Mutex
		n        int
		refreshs []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		n++
		refreshs = append(refreshs, r.PostForm.Get("refresh_token"))
		cur := n
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"access_token":"a%d","token_type":"Bearer","expires_in":3600,"refresh_token":"r%d"}`, cur, cur+1)
	}))
	defer srv.Close()

	conf := &oauth2.Config{ClientID: "id", Endpoint: oauth2.Endpoint{TokenURL: srv.URL}}
	var saved []string
	var smu sync.Mutex
	p := newPersistingSource("r1", func(rt string) { smu.Lock(); saved = append(saved, rt); smu.Unlock() },
		func(rt string, _ func(string)) oauth2.TokenSource {
			return conf.TokenSource(context.Background(), &oauth2.Token{RefreshToken: rt})
		})
	var _ provider.TokenInvalidator = p

	tok := func() string {
		t.Helper()
		tk, err := p.Token()
		if err != nil {
			t.Fatal(err)
		}
		return tk.AccessToken
	}
	if got := tok(); got != "a1" {
		t.Fatalf("first token %q", got)
	}
	if got := tok(); got != "a1" {
		t.Fatalf("cached token %q", got)
	}
	p.InvalidateToken()
	if got := tok(); got != "a2" {
		t.Fatalf("after invalidate %q, want a fresh token", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(refreshs) != 2 || refreshs[0] != "r1" || refreshs[1] != "r2" {
		t.Fatalf("refresh tokens sent %v, want [r1 r2] (the rotated one second)", refreshs)
	}
}
