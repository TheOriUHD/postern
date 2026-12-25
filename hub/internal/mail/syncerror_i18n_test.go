package mail

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"

	"postern/hub/internal/i18n"
	"postern/hub/internal/provider"
)

func TestSyncProblemGerman(t *testing.T) {
	rows := []*mailboxRow{
		{Provider: string(provider.KindIMAP), Config: mailboxConfig{IMAP: &ServerConfig{Host: "mail.example.com"}}},
		{Provider: string(provider.KindIMAP)},
		{Provider: string(provider.KindGmail)},
		{Provider: string(provider.KindMicrosoft)},
	}
	errs := []error{
		&provider.RateLimitError{RetryAfter: time.Minute, Err: errors.New("429")},
		errors.New("mailbox is full"),
		x509.UnknownAuthorityError{},
		syscall.ECONNREFUSED,
		errors.New("http 502: Bad Gateway"),
		&provider.AuthError{Err: errors.New("535")},
		errors.New("odd"),
	}
	for _, row := range rows {
		for _, err := range errs {
			en := syncProblem(err, serverName(row))
			de := i18n.Translate(i18n.DE, en)
			if de == en || strings.Contains(de, "the mail") || strings.Contains(de, "Trying") {
				t.Errorf("no German for %q: %q", en, de)
			}
		}
	}
}

func TestStatusMessageAndDiscoverLanguage(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	e.settings.set(userA, "language", "de")
	refused := fmt.Errorf("imap: dial: %w", syscall.ECONNREFUSED)
	acct.SyncErrs = []error{refused, refused, refused}
	for i := 0; i < failSurfaceCount; i++ {
		_ = e.s.syncNow(e.ctx, mbx.ID)
	}
	const de = "Der Mailserver imap.example.com ist nicht erreichbar. Ein neuer Versuch folgt."
	const en = "Can't reach the mail server at imap.example.com. Trying again."

	list := func(accept string) string {
		_, b := e.do(http.MethodGet, "/api/v1/mailboxes", userA, nil, "Accept-Language", accept)
		var out struct{ Mailboxes []Mailbox }
		if err := json.Unmarshal(b, &out); err != nil || len(out.Mailboxes) != 1 {
			t.Fatalf("mailboxes: %v %s", err, b)
		}
		return out.Mailboxes[0].StatusMessage
	}
	// The account's language wins over the device's.
	if got := list("en"); got != de {
		t.Errorf("list: %q", got)
	}
	boot, err := e.s.mailboxesAPI(context.Background(), userA)
	if err != nil || boot[0].StatusMessage != de {
		t.Errorf("bootstrap: %v %+v", err, boot)
	}
	changes, _, _, err := e.d.Changes.Since(context.Background(), userA, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	feed := ""
	for _, c := range changes {
		if c.Entity == entMailbox {
			b, _ := json.Marshal(c)
			feed = string(b)
		}
	}
	if !strings.Contains(feed, de) {
		t.Errorf("change feed: %s", feed)
	}
	// Stored in English.
	if m, _ := e.s.loadMailbox(e.ctx, e.d.Store.R, "", mbx.ID); m.StatusMessage != en {
		t.Errorf("stored: %q", m.StatusMessage)
	}
	e.settings.set(userA, "language", "system")
	if got := list("de-DE"); got != de {
		t.Errorf("Accept-Language de: %q", got)
	}
	if got := list("en"); got != en {
		t.Errorf("Accept-Language en: %q", got)
	}

	_, b := e.do(http.MethodPost, "/api/v1/mailboxes/discover", userA, map[string]string{"email": "a@icloud.com"}, "Accept-Language", "de")
	var d DiscoverResult
	if err := json.Unmarshal(b, &d); err != nil || !strings.HasPrefix(d.Help, "Die Einstellungen ließen sich nicht") {
		t.Errorf("discover: %v %s", err, b)
	}
	// An API error, in the account's language.
	e.settings.set(userA, "language", "de")
	_, b = e.do(http.MethodPost, "/api/v1/mailboxes/discover", userA, map[string]string{"email": "nope"}, "Accept-Language", "en")
	if !strings.Contains(string(b), "Gib eine gültige E-Mail-Adresse ein.") {
		t.Errorf("error: %s", b)
	}
}
