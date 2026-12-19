package sieve

import (
	"encoding/json"
	"strings"
	"time"
)

// The Postern out-of-office block. It lives in the user's active script,
// right after the script's leading require commands (its own require may
// stand there: requires are allowed anywhere before the first other
// command), between two marker lines, so Postern finds and replaces it
// without touching anything else:
//
//	# BEGIN Postern out-of-office
//	# Managed by Postern: change it in Postern's out-of-office settings.
//	# postern-ooo: {"enabled":true,"start":"…","subject":"…","message":"…"}
//	require ["vacation", "date", "relational"];
//	if allof (currentdate :zone "+0000" :value "ge" "iso8601" "2027-01-02T08:00:00",
//	          currentdate :zone "+0000" :value "le" "iso8601" "2027-01-09T18:00:00") {
//	    vacation :days 4 :subject "Away" :addresses ["me@x.de"] "I'm away until Monday.";
//	}
//	# END Postern out-of-office
//
// The postern-ooo line keeps what the user set (also while the responder
// is off), so reading back does not have to parse Sieve.

const (
	BeginMarker = "# BEGIN Postern out-of-office"
	EndMarker   = "# END Postern out-of-office"
	metaPrefix  = "# postern-ooo: "
)

// Days is the vacation :days value (one reply per sender in this many days).
const Days = 4

// Settings is what the block stores and does.
type Settings struct {
	Enabled bool      `json:"enabled"`
	Start   time.Time `json:"start,omitzero"`
	End     time.Time `json:"end,omitzero"`
	Subject string    `json:"subject,omitempty"`
	Message string    `json:"message"`
}

// BlockOptions say how to write the block.
type BlockOptions struct {
	// Addresses are the mailbox's own addresses (vacation :addresses).
	Addresses []string
	// Dates: the server has "date" and "relational", so the range is part
	// of the script. Without them the caller writes the block on or off
	// at the range edges (Active).
	Dates bool
	// Active: without Dates, whether the responder answers now.
	Active bool
	// EOL is the line ending to write ("\r\n" for a new script).
	EOL string
}

// Block renders the marked block (ending with a line ending).
func Block(s Settings, o BlockOptions) string {
	eol := o.EOL
	if eol == "" {
		eol = "\r\n"
	}
	meta, _ := json.Marshal(s)
	lines := []string{BeginMarker, "# Managed by Postern: change it in Postern's out-of-office settings.", metaPrefix + string(meta)}
	ranged := !s.Start.IsZero() || !s.End.IsZero()
	answering := s.Enabled && (o.Dates || o.Active)
	if answering {
		var action strings.Builder
		action.WriteString("vacation :days 4")
		if sub := strings.TrimSpace(s.Subject); sub != "" {
			action.WriteString(" :subject " + Quote(oneLine(sub)))
		}
		if len(o.Addresses) > 0 {
			q := make([]string, 0, len(o.Addresses))
			for _, a := range o.Addresses {
				q = append(q, Quote(a))
			}
			action.WriteString(" :addresses [" + strings.Join(q, ", ") + "]")
		}
		msg := strings.ReplaceAll(strings.ReplaceAll(s.Message, "\r\n", "\n"), "\n", eol)
		action.WriteString(" " + Quote(msg) + ";")
		if o.Dates && ranged {
			lines = append(lines, `require ["vacation", "date", "relational"];`)
			var tests []string
			if !s.Start.IsZero() {
				tests = append(tests, `currentdate :zone "+0000" :value "ge" "iso8601" `+Quote(s.Start.UTC().Format("2006-01-02T15:04:05")))
			}
			if !s.End.IsZero() {
				tests = append(tests, `currentdate :zone "+0000" :value "le" "iso8601" `+Quote(s.End.UTC().Format("2006-01-02T15:04:05")))
			}
			lines = append(lines, "if allof ("+strings.Join(tests, ", ")+") {", "    "+action.String(), "}")
		} else {
			lines = append(lines, `require ["vacation"];`, action.String())
		}
	}
	lines = append(lines, EndMarker)
	return strings.Join(lines, eol) + eol
}

// Quote is a Sieve quoted string.
func Quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// EOL is the line ending a script uses ("\r\n" when it has none yet).
func EOL(script string) string {
	if strings.Contains(script, "\n") && !strings.Contains(script, "\r\n") {
		return "\n"
	}
	return "\r\n"
}

// blockSpan finds the Postern block: its start and the end of its END line
// (including the line ending), or -1.
func blockSpan(script string) (int, int) {
	b := strings.Index(script, BeginMarker)
	if b < 0 {
		return -1, -1
	}
	// The BEGIN marker starts a line.
	if b > 0 && script[b-1] != '\n' {
		return -1, -1
	}
	e := strings.Index(script[b:], EndMarker)
	if e < 0 {
		return -1, -1
	}
	end := b + e + len(EndMarker)
	if strings.HasPrefix(script[end:], "\r\n") {
		end += 2
	} else if strings.HasPrefix(script[end:], "\n") {
		end++
	}
	return b, end
}

// withoutBlock removes the Postern block (and reports whether there was one).
func withoutBlock(script string) (string, bool) {
	b, e := blockSpan(script)
	if b < 0 {
		return script, false
	}
	return script[:b] + script[e:], true
}

// Remove returns script without the Postern block.
func Remove(script string) string {
	s, _ := withoutBlock(script)
	return s
}

// Read returns the settings stored in the script's Postern block.
func Read(script string) (*Settings, bool) {
	b, e := blockSpan(script)
	if b < 0 {
		return nil, false
	}
	for _, l := range strings.Split(script[b:e], "\n") {
		l = strings.TrimRight(l, "\r")
		if rest, ok := strings.CutPrefix(l, metaPrefix); ok {
			var s Settings
			if json.Unmarshal([]byte(rest), &s) == nil {
				return &s, true
			}
		}
	}
	return nil, false
}

// HasOtherVacation reports a vacation action outside the Postern block (the
// user's own responder, which Postern does not change).
func HasOtherVacation(script string) bool {
	for _, t := range tokenize(Remove(script)) {
		if !t.str && strings.EqualFold(t.text, "vacation") {
			return true
		}
	}
	return false
}

// Insert puts block into script (replacing an earlier Postern block) right
// after its leading require commands and comments.
func Insert(script, block string) string {
	script = Remove(script)
	at := afterRequires(script)
	head, tail := script[:at], script[at:]
	if head != "" && !strings.HasSuffix(head, "\n") {
		head += EOL(script)
	}
	return head + block + tail
}

// afterRequires is the offset after the leading require commands, at the
// start of a line when the next command is on a line of its own. Comments
// before the first require (a header) stay above the block; comments after
// the last one belong to what follows and stay below it.
func afterRequires(s string) int {
	i := 0
	lastEnd := 0 // offset after the last require (or header comment)
	required := false
	for i < len(s) {
		switch c := s[i]; {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case c == '#':
			for i < len(s) && s[i] != '\n' {
				i++
			}
			if i < len(s) {
				i++
			}
			if !required {
				lastEnd = i
			}
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return lastEnd
			}
			i += end + 4
			if !required {
				lastEnd = i
			}
		case len(s)-i >= 7 && strings.EqualFold(s[i:i+7], "require") && (len(s) == i+7 || !isIdentStart(s[i+7])):
			j := skipCommand(s, i+7)
			if j < 0 {
				return lastEnd
			}
			i = j
			// Keep the rest of the require's line (a trailing comment).
			for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r') {
				i++
			}
			if i < len(s) && s[i] == '\n' {
				i++
			}
			lastEnd, required = i, true
		default:
			return lastEnd
		}
	}
	return lastEnd
}

// skipCommand returns the offset after the ';' that ends the command
// starting before i (outside strings), or -1.
func skipCommand(s string, i int) int {
	for i < len(s) {
		switch s[i] {
		case '"':
			i++
			for i < len(s) && s[i] != '"' {
				if s[i] == '\\' {
					i++
				}
				i++
			}
			i++
		case ';':
			return i + 1
		default:
			i++
		}
	}
	return -1
}
