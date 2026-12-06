package mail

import (
	"net/http"
	"strings"
	"testing"

	"postern/hub/internal/core"
)

// HS-01: an app session that was only approved from a browser session (not
// signed in with a credential) must not read the credentials vault.
func TestVaultRequiresTrustedSession(t *testing.T) {
	imapA := imapAccount("me@example.com")
	e := newTestEnv(t, imapA)
	rec := &recordingAuth{}
	e.d.Auth = rec
	e.addMailbox(userA, imapA)
	r, b := e.do(http.MethodGet, "/api/v1/vault/mailboxes", userA, nil, "X-Test-Client", core.ClientDesktop, "X-Test-Untrusted", "1")
	if r.StatusCode != http.StatusForbidden || !strings.Contains(string(b), "reauth_required") {
		t.Fatalf("untrusted desktop session: %d %s", r.StatusCode, b)
	}
	if len(rec.events) != 0 {
		t.Fatalf("refused request recorded as access: %v", rec.events)
	}
	if r, b := e.do(http.MethodGet, "/api/v1/vault/mailboxes", userA, nil, "X-Test-Client", core.ClientDesktop); r.StatusCode != 200 {
		t.Fatalf("trusted desktop session: %d %s", r.StatusCode, b)
	}
}

// A companion device (watch) is refused by its kind alone, even with a session
// that would otherwise count as trusted.
func TestVaultRefusesCompanion(t *testing.T) {
	imapA := imapAccount("me@example.com")
	e := newTestEnv(t, imapA)
	e.addMailbox(userA, imapA)
	r, b := e.do(http.MethodGet, "/api/v1/vault/mailboxes", userA, nil, "X-Test-Client", core.ClientWatchOS)
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("watch session: %d %s", r.StatusCode, b)
	}
}
