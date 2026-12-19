package config

import "testing"

// The encryption password is offered unless the admin turns the option off.
func TestZeroAccessDefault(t *testing.T) {
	for v, want := range map[string]bool{"": true, "1": true, "0": false, "off": false, "false": false} {
		t.Setenv("POSTERN_ZERO_ACCESS", v)
		cfg, _, err := Load(nil)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.ZeroAccess != want {
			t.Errorf("POSTERN_ZERO_ACCESS=%q: %v", v, cfg.ZeroAccess)
		}
	}
}
