package updates

import "testing"

// A custom build after a release (what `git describe` names it) was once
// "updated" back to that release within seconds of being installed.
func TestBuildsAfterATagAreNotDowngraded(t *testing.T) {
	for _, c := range []struct {
		current, latest string
		offered         bool
	}{
		{"0.10.0-14-gdbc0d5c1", "0.10.0", false},
		{"0.10.0-14-gdbc0d5c1-dirty", "0.10.0", false},
		{"0.10.0-14-gdbc0d5c1", "0.10.1", true},
		{"0.10.0-14-gdbc0d5c1", "0.9.9", false},
		{"0.10.1-dev.1", "0.10.0", false},
		{"0.10.1-dev.1", "0.10.1", true},
		{"0.10.0", "0.10.1", true},
	} {
		if got := Offered(ChannelStable, c.current, c.latest); got != c.offered {
			t.Errorf("Offered(%s -> %s) = %v, want %v", c.current, c.latest, got, c.offered)
		}
	}
}
