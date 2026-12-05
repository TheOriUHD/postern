package providers

import (
	"context"
	"testing"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
)

func TestRegistryHasEveryKindAndFactoriesDoNoIO(t *testing.T) {
	reg := Registry()
	tok := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "x"})
	cfgs := map[provider.Kind]provider.Config{
		provider.KindIMAP: {Kind: provider.KindIMAP, Email: "a@b.example",
			IMAP: &provider.ServerConfig{Host: "imap.invalid", Port: 993, Security: provider.SecurityTLS},
			SMTP: &provider.ServerConfig{Host: "smtp.invalid", Port: 465, Security: provider.SecurityTLS}},
		provider.KindGmail:     {Kind: provider.KindGmail, Email: "a@gmail.com", Creds: provider.Credentials{OAuth: tok}},
		provider.KindMicrosoft: {Kind: provider.KindMicrosoft, Email: "a@outlook.com", Creds: provider.Credentials{OAuth: tok}},
		provider.KindJMAP:      {Kind: provider.KindJMAP, Email: "a@fastmail.com", JMAPSessionURL: "https://jmap.invalid/session", Creds: provider.Credentials{Token: "t"}},
	}
	for kind, cfg := range cfgs {
		a, err := reg.New(cfg)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if a.Kind() != kind {
			t.Errorf("%s adapter reports kind %s", kind, a.Kind())
		}
		_ = a.Caps()
		if err := a.Close(); err != nil {
			t.Errorf("%s close: %v", kind, err)
		}
	}
	if len(reg) != 4 {
		t.Errorf("registry has %d kinds", len(reg))
	}
	if len(GmailScopes) == 0 || len(MicrosoftScopes) == 0 {
		t.Error("scopes not exported")
	}
}

func TestDiscoverBuiltin(t *testing.T) {
	r, err := Discover(context.Background(), "someone@gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	if r.Kind != provider.KindGmail || r.IMAP == nil || r.AppPasswordURL == "" {
		t.Errorf("gmail discovery = %+v", r)
	}
}
