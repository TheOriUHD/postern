package httpx

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"postern/hub/internal/i18n"
)

func TestWriteErrorLanguage(t *testing.T) {
	message := func(accept string, account i18n.Lang, err error) (string, string) {
		r := httptest.NewRequest("GET", "/api/v1/x", nil)
		r.Header.Set("Accept-Language", accept)
		if account != "" {
			r = r.WithContext(WithLanguage(r.Context(), func() i18n.Lang { return account }))
		}
		w := httptest.NewRecorder()
		WriteError(w, r, nil, err)
		var body errorBody
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Error.Code, body.Error.Message
	}
	cases := []struct {
		accept  string
		account i18n.Lang
		err     error
		want    string
	}{
		{"de-DE,de;q=0.9", "", NotFound("Thread"), "Unterhaltung nicht gefunden"},
		{"de", "", ErrIndexLocked, "Deine E-Mails sind gesperrt. Entsperre sie mit deinem Verschlüsselungspasswort."},
		{"de", "", BadRequest("Too many recipients (at most %d)", 100), "Zu viele Empfänger (höchstens 100)."},
		{"de", "", BadRequest("%s", `steps.0.to: "x@" is not a valid email address`), "„x@“ ist keine gültige E-Mail-Adresse."},
		{"de", "", BadRequest("%s", `Invalid query: Unknown search operator "foo:"`), "Ungültige Suche: Unbekannter Suchoperator „foo:“"},
		{"de", i18n.EN, NotFound("Thread"), "Thread not found"},
		{"en-US", i18n.DE, NotFound("Mailbox"), "Postfach nicht gefunden"},
		{"", "", NotFound("Mailbox"), "Mailbox not found"},
	}
	for _, c := range cases {
		code, got := message(c.accept, c.account, c.err)
		if got != c.want {
			t.Errorf("%q/%q: %q, want %q", c.accept, c.account, got, c.want)
		}
		if en := c.err.(*Error).Code; code != en {
			t.Errorf("code changed: %q, want %q", code, en)
		}
	}
}
