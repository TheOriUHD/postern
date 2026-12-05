package platform

import (
	"testing"

	"postern/hub/internal/config"
)

// Apps built before the rename to Postern send mailclient://auth; both schemes
// stay accepted, anything else (and exp:// outside dev mode) is refused.
func TestAllowedAppRedirectSchemes(t *testing.T) {
	p := &Platform{cfg: &config.Config{}}
	for _, u := range []string{"postern://auth", "POSTERN://auth?x=1", "mailclient://auth"} {
		if !p.allowedAppRedirect(u) {
			t.Errorf("%s refused", u)
		}
	}
	for _, u := range []string{"https://evil.example/cb", "exp://192.168.1.2:8081/--/auth", "postern://auth#frag"} {
		if p.allowedAppRedirect(u) {
			t.Errorf("%s accepted", u)
		}
	}
	p.cfg.Dev = true
	if !p.allowedAppRedirect("exp://192.168.1.2:8081/--/auth") {
		t.Error("exp:// refused in dev mode")
	}
}
