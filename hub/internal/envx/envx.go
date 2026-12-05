// Package envx reads the Hub's environment variables under their current
// POSTERN_* names and falls back to the legacy MC_* names, so installs made
// before the rename to Postern (e.g. /etc/mailclient/hub.env) keep working
// with an unchanged env file.
package envx

import (
	"os"
	"slices"
	"strings"
)

const (
	// Prefix is the current prefix of every Hub environment variable.
	Prefix = "POSTERN_"
	// LegacyPrefix is the prefix used before the rename; still read.
	LegacyPrefix = "MC_"
)

// Legacy returns the legacy (MC_*) name for a POSTERN_* key, or "" when key
// does not carry the current prefix.
func Legacy(key string) string {
	if rest, ok := strings.CutPrefix(key, Prefix); ok {
		return LegacyPrefix + rest
	}
	return ""
}

// LookupWith looks key up with lookup, then its legacy MC_* name. The new
// name wins when both are set.
func LookupWith(lookup func(string) (string, bool), key string) (string, bool) {
	if v, ok := lookup(key); ok {
		return v, true
	}
	if old := Legacy(key); old != "" {
		return lookup(old)
	}
	return "", false
}

// Lookup is LookupWith(os.LookupEnv, key).
func Lookup(key string) (string, bool) { return LookupWith(os.LookupEnv, key) }

// Get returns the value of key (or its legacy name), "" when unset.
func Get(key string) string {
	v, _ := Lookup(key)
	return v
}

// Unset removes key and its legacy name from the process environment.
func Unset(key string) {
	_ = os.Unsetenv(key)
	if old := Legacy(key); old != "" {
		_ = os.Unsetenv(old)
	}
}

// Shadowed lists the legacy MC_* variables that are set but ignored because
// their POSTERN_* name is also set to a different value (e.g. an old env file
// combined with a new unit's defaults), sorted.
func Shadowed() []string { return shadowed(os.Environ()) }

func shadowed(environ []string) []string {
	vals := make(map[string]string, len(environ))
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok {
			vals[k] = v
		}
	}
	var out []string
	for k, v := range vals {
		rest, ok := strings.CutPrefix(k, LegacyPrefix)
		if !ok {
			continue
		}
		if nv, ok := vals[Prefix+rest]; ok && strings.TrimSpace(nv) != strings.TrimSpace(v) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}
