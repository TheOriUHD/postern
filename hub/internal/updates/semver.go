package updates

import (
	"regexp"
	"strconv"
	"strings"
)

// Version is a parsed semantic version (semver.org 2.0; build metadata is
// ignored, as in comparisons).
type Version struct {
	Major, Minor, Patch int
	Pre                 []string // "beta", "1" for 1.2.3-beta.1; nil for a release
}

// ParseVersion parses "1.2.3", "v1.2.3", "1.2.3-beta.1" and "1.2.3+build".
// ok is false for anything else ("dev", "0.0.0-docker" parses).
func ParseVersion(s string) (Version, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	core, pre, hasPre := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return Version{}, false
	}
	var n [3]int
	for i, p := range parts {
		if p == "" || len(p) > 9 || (len(p) > 1 && p[0] == '0') {
			return Version{}, false
		}
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 {
			return Version{}, false
		}
		n[i] = v
	}
	v := Version{Major: n[0], Minor: n[1], Patch: n[2]}
	if hasPre {
		if pre == "" {
			return Version{}, false
		}
		for _, id := range strings.Split(pre, ".") {
			if id == "" || !validIdent(id) {
				return Version{}, false
			}
			v.Pre = append(v.Pre, id)
		}
	}
	return v, true
}

func validIdent(id string) bool {
	for _, r := range id {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-') {
			return false
		}
	}
	return true
}

// Prerelease reports whether v is a prerelease (0.9.1-beta.1).
func (v Version) Prerelease() bool { return len(v.Pre) > 0 }

// String formats v without a leading "v".
func (v Version) String() string {
	s := strconv.Itoa(v.Major) + "." + strconv.Itoa(v.Minor) + "." + strconv.Itoa(v.Patch)
	if len(v.Pre) > 0 {
		s += "-" + strings.Join(v.Pre, ".")
	}
	return s
}

// Compare returns -1, 0 or 1 by semver precedence.
func (v Version) Compare(o Version) int {
	for _, d := range [3]int{v.Major - o.Major, v.Minor - o.Minor, v.Patch - o.Patch} {
		if d != 0 {
			return sign(d)
		}
	}
	// A build some commits after a tag (git describe: 1.2.3-14-gabc1234) is
	// newer than that tag, not a prerelease of it: it must not be "updated"
	// back to the release it grew from.
	va, vAhead := v.sinceTag()
	oa, oAhead := o.sinceTag()
	if vAhead > 0 || oAhead > 0 {
		if c := va.Compare(oa); c != 0 {
			return c
		}
		return sign(vAhead - oAhead)
	}
	switch {
	case len(v.Pre) == 0 && len(o.Pre) == 0:
		return 0
	case len(v.Pre) == 0:
		return 1 // a release is newer than its prereleases
	case len(o.Pre) == 0:
		return -1
	}
	for i := 0; i < len(v.Pre) && i < len(o.Pre); i++ {
		a, b := v.Pre[i], o.Pre[i]
		an, aNum := numeric(a)
		bn, bNum := numeric(b)
		switch {
		case aNum && bNum:
			if an != bn {
				return sign(an - bn)
			}
		case aNum:
			return -1 // numeric identifiers sort before alphanumeric ones
		case bNum:
			return 1
		default:
			if c := strings.Compare(a, b); c != 0 {
				return c
			}
		}
	}
	return sign(len(v.Pre) - len(o.Pre))
}

var describeSuffix = regexp.MustCompile(`(^|-)([0-9]+)-g[0-9a-f]{4,40}(-dirty)?$`)

// sinceTag splits a git describe version into the tagged version and the
// number of commits after it (0 for any other version).
func (v Version) sinceTag() (Version, int) {
	pre := strings.Join(v.Pre, ".")
	m := describeSuffix.FindStringSubmatchIndex(pre)
	if m == nil {
		return v, 0
	}
	n, err := strconv.Atoi(pre[m[4]:m[5]])
	if err != nil || n <= 0 {
		return v, 0
	}
	base := v
	base.Pre = nil
	if m[0] > 0 {
		base.Pre = strings.Split(pre[:m[0]], ".")
	}
	return base, n
}

func numeric(s string) (int, bool) {
	if len(s) > 9 {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0
}

func sign(d int) int {
	switch {
	case d < 0:
		return -1
	case d > 0:
		return 1
	}
	return 0
}

// Channels.
const (
	ChannelStable = "stable"
	ChannelBeta   = "beta"
)

// ValidChannel reports whether c is a known channel.
func ValidChannel(c string) bool { return c == ChannelStable || c == ChannelBeta }

// Offered reports whether latest is an update for a Hub running current on
// channel: strictly newer by semver, and a prerelease only on beta. A Hub
// whose own version doesn't parse (built from source: "dev") is never
// offered one; it is shown the newest version only.
func Offered(channel, current, latest string) bool {
	cur, ok := ParseVersion(current)
	if !ok {
		return false
	}
	lat, ok := ParseVersion(latest)
	if !ok {
		return false
	}
	if lat.Prerelease() && channel != ChannelBeta {
		return false
	}
	return lat.Compare(cur) > 0
}

// Newer reports whether a is a newer version than b (both must parse).
func Newer(a, b string) bool {
	va, ok1 := ParseVersion(a)
	vb, ok2 := ParseVersion(b)
	return ok1 && ok2 && va.Compare(vb) > 0
}
