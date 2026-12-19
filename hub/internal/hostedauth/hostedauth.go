// Package hostedauth holds what a hosted Hub and the Postern+ service both
// compute from the Hub's shared secret: OAuth states for the central
// redirect, service request authentication and the unlock-box purpose.
package hostedauth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"

	"postern/hub/internal/ids"
)

// UnlockPurpose is the sealed-box purpose of a data key the portal sends to
// a hosted Hub through the service (zakeys.SealTo).
const UnlockPurpose = "postern-hosted-unlock-v1"

// ExportInfo is the HKDF info of the key that encrypts a hosted export.
const ExportInfo = "postern-export-v1"

// OAuthState returns a state for a Google/Microsoft sign-in that the
// central redirect can route to the Hub: "<hubid>.<random>.<mac>".
func OAuthState(hubID, secret string) string {
	r := ids.Token(24)
	return hubID + "." + r + "." + stateMAC(hubID, r, secret)
}

// HubFromOAuthState returns the Hub id a state names (unverified).
func HubFromOAuthState(state string) (string, bool) {
	parts := strings.Split(state, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", false
	}
	return parts[0], true
}

// VerifyOAuthState checks the MAC of state with the Hub's secret.
func VerifyOAuthState(state, secret string) bool {
	parts := strings.Split(state, ".")
	if len(parts) != 3 {
		return false
	}
	want := stateMAC(parts[0], parts[1], secret)
	return subtle.ConstantTimeCompare([]byte(want), []byte(parts[2])) == 1
}

func stateMAC(hubID, r, secret string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("oauth-state:" + hubID + "." + r))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:16])
}

// Bearer reports whether r carries "Authorization: Bearer <secret>".
func Bearer(r *http.Request, secret string) bool {
	h := r.Header.Get("Authorization")
	tok, ok := strings.CutPrefix(h, "Bearer ")
	if !ok || secret == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) == 1
}
