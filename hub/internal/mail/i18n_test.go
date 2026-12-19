package mail

import (
	"testing"

	"postern/hub/internal/core"
	"postern/hub/internal/i18n"
	"postern/hub/internal/mail/phish"
)

// Every warning phish.Check writes has a German text (FEATURE-DEPTH bug 41).
func TestLocalWarnings(t *testing.T) {
	ws := phish.Check(phish.Input{
		From:      core.Address{Name: "PayPal <service@paypal.com>", Email: "x@paypa1.com"},
		FirstTime: true,
		Links:     []phish.Link{{Text: "https://bank.com", Href: "https://evil.test/login"}},
	})
	if len(ws) < 3 {
		t.Fatalf("want several warnings, got %+v", ws)
	}
	en := make([]string, len(ws))
	for i, w := range ws {
		en[i] = w.Message
	}
	de := localWarnings(i18n.DE, ws)
	for i, w := range de {
		if w.Message == en[i] {
			t.Errorf("%s not translated: %q", w.Kind, w.Message)
		}
	}
	if got := localWarnings(i18n.EN, nil); got != nil {
		t.Error("nil stays nil")
	}
}
