package apns

import (
	"strings"
	"testing"

	"postern/relay/internal/push"
)

func TestBadgeOnlyPayload(t *testing.T) {
	n := 4977
	body, pushType, priority, err := BuildPayload("hub", push.Message{Payload: push.Payload{Type: push.TypeBadge, Badge: &n}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `"aps":{"badge":4977,"content-available":1}`; !contains(string(body), want) || pushType != "alert" || priority != "10" {
		t.Fatalf("body %s, type %s, priority %s", body, pushType, priority)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
