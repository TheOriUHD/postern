package envx

import "testing"

func TestLookupWithPrefersNewName(t *testing.T) {
	env := map[string]string{"POSTERN_LISTEN": ":9000", "MC_LISTEN": ":8000", "MC_DEV": "1"}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }

	if v, ok := LookupWith(lookup, "POSTERN_LISTEN"); !ok || v != ":9000" {
		t.Fatalf("POSTERN_LISTEN = %q %v, want the new name to win", v, ok)
	}
	if v, ok := LookupWith(lookup, "POSTERN_DEV"); !ok || v != "1" {
		t.Fatalf("POSTERN_DEV = %q %v, want the legacy MC_DEV fallback", v, ok)
	}
	if _, ok := LookupWith(lookup, "POSTERN_DATA_DIR"); ok {
		t.Fatal("POSTERN_DATA_DIR: unset under both names, want !ok")
	}
	if _, ok := LookupWith(lookup, "OTHER"); ok {
		t.Fatal("OTHER: no legacy name, want !ok")
	}
}

func TestLegacy(t *testing.T) {
	if got := Legacy("POSTERN_PUBLIC_URL"); got != "MC_PUBLIC_URL" {
		t.Fatalf("Legacy = %q", got)
	}
	if got := Legacy("RELAY_LISTEN"); got != "" {
		t.Fatalf("Legacy(non-prefixed) = %q, want empty", got)
	}
}

func TestUnsetRemovesBoth(t *testing.T) {
	t.Setenv("POSTERN_HUB_TOKEN", "a")
	t.Setenv("MC_HUB_TOKEN", "b")
	Unset("POSTERN_HUB_TOKEN")
	if _, ok := Lookup("POSTERN_HUB_TOKEN"); ok {
		t.Fatal("token still visible after Unset")
	}
}

func TestShadowed(t *testing.T) {
	got := shadowed([]string{"MC_DATA_DIR=/var/lib/mailclient", "POSTERN_DATA_DIR=/var/lib/postern", "MC_LISTEN=:1", "POSTERN_LISTEN=:1", "MC_DEV=1", "PATH=/bin"})
	if len(got) != 1 || got[0] != "MC_DATA_DIR" {
		t.Fatalf("shadowed = %v, want [MC_DATA_DIR]", got)
	}
}
