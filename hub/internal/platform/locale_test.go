package platform

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"postern/hub/internal/config"
	"postern/hub/internal/core"
	"postern/hub/internal/i18n"
)

// The Hub writes push texts in the user's language: the account's, or with
// "system" the one their devices send (FEATURE-DEPTH bug 41).
func TestPushLocalised(t *testing.T) {
	pushes := make(chan []relayMessage, 8)
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/register":
			json.NewEncoder(w).Encode(map[string]string{"hubId": "hub_1", "hubSecret": "relay-secret"})
		case "/v1/push":
			var body struct {
				Messages []relayMessage `json:"messages"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			results := []relayResult{}
			for _, m := range body.Messages {
				results = append(results, relayResult{Token: m.Token, OK: true})
			}
			json.NewEncoder(w).Encode(map[string]any{"results": results})
			pushes <- body.Messages
		default:
			w.WriteHeader(200)
		}
	}))
	defer relay.Close()
	h := newTestHub(t, func(c *config.Config) { c.RelayURL = relay.URL })
	admin, setup := h.setupAdmin()
	phone, _ := h.login("ada@example.com", "ios")
	// The phone speaks German and lives in Berlin; the Hub keeps that on its device.
	phone.raw("POST", "/api/v1/devices/current/push", map[string]any{"kind": "relay", "platform": "ios", "token": "tok"},
		map[string]string{"Accept-Language": "de-DE,de;q=0.9", i18n.TimeZoneHeader: "Europe/Berlin"})
	waitFor(t, "device locale stored", func() bool {
		d := i18n.LastDevice(context.Background(), h.st.R, setup.User.ID)
		return d.Languages == "de-DE,de;q=0.9" && d.TimeZone == "Europe/Berlin"
	})

	next := func() relayMessage {
		t.Helper()
		select {
		case ms := <-pushes:
			if len(ms) != 1 {
				t.Fatalf("pushes: %+v", ms)
			}
			return ms[0]
		case <-time.After(5 * time.Second):
			t.Fatal("no relay push")
		}
		return relayMessage{}
	}

	admin.call(200, "PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"notifyPreviewOnMobile": false}}, nil)
	h.p.Notify(context.Background(), core.Notification{UserID: setup.User.ID, Kind: core.NotifyMail, ThreadID: "thr_1",
		From: core.Address{Name: "Grace", Email: "grace@example.com"}, Subject: "Private"})
	if m := next(); m.Payload.Title != "Neue E-Mail" {
		t.Errorf("generic title: %+v", m.Payload)
	}

	admin.call(200, "PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"notifyPreviewOnMobile": true}}, nil)
	h.p.Notify(context.Background(), core.Notification{UserID: setup.User.ID, Kind: core.NotifyFollowUp, ThreadID: "thr_2",
		From: core.Address{Email: "bob@example.com"}, Title: "No reply yet: Snoozed: plans", Subject: "Snoozed: plans", Snippet: "See you"})
	m := next()
	// The Hub's words change; the mail's own subject stays as it was.
	if m.Payload.Title != "Noch keine Antwort: Snoozed: plans" || m.Payload.Subtitle != "Snoozed: plans" || m.Payload.Body != "See you" {
		t.Errorf("follow-up: %+v", m.Payload)
	}
	h.p.Notify(context.Background(), core.Notification{UserID: setup.User.ID, Kind: core.NotifySendFail, ThreadID: "thr_3",
		Title: "Message not sent", Subject: "(no subject)", Snippet: "SMTP 550"})
	if m := next(); m.Payload.Title != "Nachricht nicht gesendet" || m.Payload.Subtitle != "(kein Betreff)" {
		t.Errorf("send failure: %+v", m.Payload)
	}

	// An English account stays English on the German phone.
	admin.call(200, "PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"language": "en"}}, nil)
	h.p.Notify(context.Background(), core.Notification{UserID: setup.User.ID, Kind: core.NotifySystem,
		Title: "Reconnect ada@example.com", Subject: "Mail for ada@example.com can't sync because the provider rejected the sign-in."})
	if m := next(); m.Payload.Title != "Reconnect ada@example.com" {
		t.Errorf("English account: %+v", m.Payload)
	}
	admin.call(200, "PATCH", "/api/v1/settings", map[string]any{"account": map[string]any{"language": "de"}}, nil)
	h.p.Notify(context.Background(), core.Notification{UserID: setup.User.ID, Kind: core.NotifySystem,
		Title: "Reconnect ada@example.com", Subject: "Mail for ada@example.com can't sync because the provider rejected the sign-in."})
	if m := next(); m.Payload.Title != "ada@example.com erneut verbinden" ||
		m.Payload.Subtitle != "E-Mails für ada@example.com werden nicht synchronisiert, weil der Anbieter die Anmeldung abgelehnt hat." {
		t.Errorf("German system notification: %+v", m.Payload)
	}
}
