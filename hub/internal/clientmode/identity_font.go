package clientmode

import (
	"encoding/json"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
)

// checkIdentityFont refuses an identity write with an unknown compose font
// or size (COMPOSE-HTML.md §5), like the Hub does, before it is applied
// locally and queued.
func checkIdentityFont(entity string, in map[string]json.RawMessage) error {
	if entity != "identity" {
		return nil
	}
	if raw, ok := in["composeFont"]; ok && string(raw) != "null" {
		var f string
		if err := json.Unmarshal(raw, &f); err != nil || !mailapi.ValidComposeFont(f) {
			return httpx.BadRequest("Unknown compose font %s", string(raw))
		}
	}
	if raw, ok := in["composeFontSize"]; ok && string(raw) != "null" {
		var n int
		if err := json.Unmarshal(raw, &n); err != nil || !mailapi.ValidComposeFontSize(n) {
			return httpx.BadRequest("Unsupported compose font size %s (use 12, 18 or 24, or 0 for normal)", string(raw))
		}
	}
	return nil
}
