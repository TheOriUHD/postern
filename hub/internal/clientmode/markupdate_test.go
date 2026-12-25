package clientmode

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"postern/hub/internal/mail/mailapi"
)

// Every field of a MarkUpdate has to reach the Hub: one that is left out shows
// for a moment on this device and is then reverted by the Hub's answer.
func TestMarkUpdateKeepsEveryField(t *testing.T) {
	yes, blue, state := true, 4, "sent"
	at := "2026-12-26T08:00:00.000Z"
	full := mailapi.MarkUpdate{MessageIDHeaders: []string{"a@x"}, Pinned: &yes, Muted: &yes, Screened: &yes, NotifyReplies: &yes,
		SnoozedUntil: &at, FollowUpAt: &at, FlagColor: mailapi.IntOpt(&blue), FlagDueAt: mailapi.StringOpt(&at), Color: mailapi.IntOpt(&blue),
		ReceiptState: &state, NudgeDismissed: &yes,
		AICheck: mailapi.OptAICheck{Set: true, V: &mailapi.AICheck{Verdict: "suspicious", Score: 60, Reason: "x", CheckedAt: at}}, MarkedSafe: &yes}
	m := markUpdateJSON(full)
	typ := reflect.TypeOf(full)
	for i := 0; i < typ.NumField(); i++ {
		if reflect.ValueOf(full).Field(i).IsZero() {
			t.Fatalf("add %s to this test", typ.Field(i).Name)
		}
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		if m[name] == nil {
			t.Errorf("%s is not sent", name)
		}
	}

	// The same update, made while the Hub is away.
	raw, _ := json.Marshal([]any{m})
	back, err := parseMarkUpdates(raw)
	if err != nil || len(back) != 1 || !reflect.DeepEqual(back[0], full) {
		t.Errorf("offline: %v %+v", err, back)
	}
	cleared, err := parseMarkUpdates(json.RawMessage(`[{"messageIdHeaders":["a@x"],"color":null}]`))
	if err != nil || !cleared[0].Color.Set || cleared[0].Color.V != nil || cleared[0].FlagColor.Set {
		t.Errorf("offline clearing: %v %+v", err, cleared)
	}

	empty := ""
	b, _ := json.Marshal(markUpdateJSON(mailapi.MarkUpdate{MessageIDHeaders: []string{"a@x"}, SnoozedUntil: &empty, Color: mailapi.IntOpt(nil), FlagDueAt: mailapi.StringOpt(nil)}))
	if string(b) != `{"color":null,"flagDueAt":null,"messageIdHeaders":["a@x"],"snoozedUntil":null}` {
		t.Errorf("clearing: %s", b)
	}
}
