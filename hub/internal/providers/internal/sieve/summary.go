// Package sieve holds the bits of Sieve (RFC 5228) the adapters share: a
// rough one-line summary of a script for the read-only "server filters" list,
// and the Postern out-of-office block that the ManageSieve adapter puts into
// the user's active script (vacation.go).
package sieve

import (
	"strconv"
	"strings"
)

// Summary describes a script in one line: how many rules ("if" blocks) it
// has and where it files mail ("3 rules, files into Work, Lists"). Scripts
// without rules are summarised by their first meaningful line. The Postern
// out-of-office block is left out and mentioned at the end.
func Summary(script string) string {
	script, hasOOO := withoutBlock(script)
	toks := tokenize(script)
	ifs := 0
	var targets []string
	seen := map[string]bool{}
	var actions []string
	seenAct := map[string]bool{}
	for i, t := range toks {
		if t.str {
			continue
		}
		switch strings.ToLower(t.text) {
		case "if":
			ifs++
		case "fileinto":
			// fileinto [:copy] [:create] [:flags ...] "folder"
			for j := i + 1; j < len(toks) && j < i+8; j++ {
				if toks[j].str {
					if !seen[toks[j].text] {
						seen[toks[j].text] = true
						targets = append(targets, toks[j].text)
					}
					break
				}
				if toks[j].text == ";" {
					break
				}
			}
		case "redirect", "discard", "reject", "vacation":
			a := strings.ToLower(t.text)
			if !seenAct[a] {
				seenAct[a] = true
				actions = append(actions, a)
			}
		}
	}
	var parts []string
	switch {
	case ifs == 1:
		parts = append(parts, "1 rule")
	case ifs > 1:
		parts = append(parts, strconv.Itoa(ifs)+" rules")
	}
	if len(targets) > 0 {
		const max = 4
		list := targets
		more := ""
		if len(list) > max {
			more = " and " + strconv.Itoa(len(list)-max) + " more"
			list = list[:max]
		}
		parts = append(parts, "files into "+strings.Join(list, ", ")+more)
	}
	if len(actions) > 0 {
		parts = append(parts, "also "+strings.Join(actions, ", "))
	}
	if len(parts) == 0 {
		if l := firstLine(script); l != "" {
			parts = append(parts, l)
		} else if !hasOOO {
			parts = append(parts, "Sieve script")
		}
	}
	if hasOOO {
		parts = append(parts, "Postern's out-of-office")
	}
	return strings.Join(parts, "; ")
}

// firstLine is the first line that is not a comment or a require.
func firstLine(script string) string {
	for _, l := range strings.Split(script, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(strings.ToLower(l), "require") {
			continue
		}
		if len(l) > 80 {
			l = l[:80] + "…"
		}
		return l
	}
	return ""
}

type token struct {
	text string
	str  bool // a quoted string or text: block (decoded)
}

// tokenize splits a script into identifiers, tags, punctuation and strings,
// dropping comments. It is lenient: a broken script still gives tokens.
func tokenize(s string) []token {
	var out []token
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == '#':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return out
			}
			i += end + 4
		case c == '"':
			var b strings.Builder
			i++
			for i < len(s) && s[i] != '"' {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}
				b.WriteByte(s[i])
				i++
			}
			i++
			out = append(out, token{b.String(), true})
		case isIdentStart(c) && strings.HasPrefix(strings.ToLower(s[i:]), "text:"):
			// text: ... CRLF . CRLF (multi-line string)
			nl := strings.IndexByte(s[i:], '\n')
			if nl < 0 {
				return out
			}
			i += nl + 1
			var b strings.Builder
			for i < len(s) {
				nl := strings.IndexByte(s[i:], '\n')
				line := s[i:]
				if nl >= 0 {
					line = s[i : i+nl]
				}
				if strings.TrimRight(line, "\r") == "." {
					i += len(line) + 1
					break
				}
				b.WriteString(strings.TrimPrefix(line, "."))
				b.WriteByte('\n')
				if nl < 0 {
					i = len(s)
					break
				}
				i += nl + 1
			}
			out = append(out, token{b.String(), true})
		case c == ':' || isIdentStart(c):
			j := i + 1
			for j < len(s) && (isIdentStart(s[j]) || (s[j] >= '0' && s[j] <= '9')) {
				j++
			}
			out = append(out, token{s[i:j], false})
			i = j
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		default:
			out = append(out, token{string(c), false})
			i++
		}
	}
	return out
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
