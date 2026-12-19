package apns

import (
	"encoding/json"
	"testing"

	"postern/relay/internal/push"
)

func TestSoundAndIDs(t *testing.T) {
	for in, want := range map[string]string{"": "default", "default": "default", "none": "", "chime.wav": "chime.wav", "../x.wav": "default"} {
		if got := apnsSound(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	body, _, _, err := BuildPayload("hub", push.Message{Payload: push.Payload{Type: push.TypeMail, MailboxID: "mbx_1", MessageID: "msg_1", Sound: "none", Count: 3}})
	if err != nil {
		t.Fatal(err)
	}
	var n map[string]any
	_ = json.Unmarshal(body, &n)
	if n["mailboxId"] != "mbx_1" || n["messageId"] != "msg_1" || n["count"] != float64(3) {
		t.Fatalf("%s", body)
	}
	if _, ok := n["aps"].(map[string]any)["sound"]; ok {
		t.Fatalf("silent push has a sound: %s", body)
	}
}
