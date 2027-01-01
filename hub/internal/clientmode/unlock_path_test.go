package clientmode

import "testing"

// Every request that may carry the typed password is converted for accounts
// with an encryption password (the same list as packages/core PASSWORD_PATHS).
func TestPasswordPaths(t *testing.T) {
	for path, want := range map[string]bool{
		"/api/v1/account":                          true,
		"/api/v1/account/totp/setup":               true,
		"/api/v1/account/totp/disable":             true,
		"/api/v1/account/passkeys/register/begin":  true,
		"/api/v1/pairing/claims/pcl_1/approve":     true,
		"/api/v1/account/totp/enable":              false,
		"/api/v1/account/passkeys/register/finish": false,
	} {
		if passwordPath.MatchString(path) != want {
			t.Errorf("%s: want %v", path, want)
		}
	}
}
