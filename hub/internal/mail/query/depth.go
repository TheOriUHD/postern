package query

import (
	"strings"
	"time"
)

// positiveTerms returns the terms every match must satisfy: n itself or the
// direct children of a top-level AND (terms under OR or NOT are left out).
func positiveTerms(n Node) []Term {
	var out []Term
	var walk func(Node)
	walk = func(n Node) {
		switch v := n.(type) {
		case Term:
			out = append(out, v)
		case *Term:
			if v != nil {
				out = append(out, *v)
			}
		case And:
			for _, c := range v.Children {
				walk(c)
			}
		case *And:
			if v != nil {
				for _, c := range v.Children {
					walk(c)
				}
			}
		}
	}
	walk(n)
	return out
}

// RankMatch returns an FTS5 MATCH expression for ranking the matches of n by
// relevance: its free-text and body: terms (positive or inside OR), joined by
// OR so every term adds to the score. "" when n has no free text.
func RankMatch(n Node) string {
	var parts []string
	var walk func(Node)
	walk = func(n Node) {
		switch v := n.(type) {
		case Term:
			s := ftsString(Term{Value: v.Value, Quoted: v.Quoted})
			if s == "" {
				return
			}
			switch v.Field {
			case "":
				parts = append(parts, s)
			case "body":
				parts = append(parts, "body : "+s)
			}
		case *Term:
			if v != nil {
				walk(*v)
			}
		case And:
			for _, c := range v.Children {
				walk(c)
			}
		case *And:
			if v != nil {
				for _, c := range v.Children {
					walk(c)
				}
			}
		case Or:
			for _, c := range v.Children {
				walk(c)
			}
		case *Or:
			if v != nil {
				for _, c := range v.Children {
					walk(c)
				}
			}
		}
	}
	walk(n)
	return strings.Join(parts, " OR ")
}

// ServerQuery is the part of a query a mail provider's own search can
// answer: positive free text (and body:), from:, to:, subject: and the date
// bounds. Everything else is left to the engine.
type ServerQuery struct {
	Text, From, To, Subject []string
	After, Before           time.Time
}

// ServerTerms extracts the ServerQuery of n.
func ServerTerms(n Node, env Env) ServerQuery {
	if env.Now.IsZero() {
		env.Now = time.Now()
	}
	if env.Location == nil {
		env.Location = time.UTC
	}
	var sq ServerQuery
	later := func(a, b time.Time) time.Time {
		if a.IsZero() || b.After(a) {
			return b
		}
		return a
	}
	earlier := func(a, b time.Time) time.Time {
		if a.IsZero() || b.Before(a) {
			return b
		}
		return a
	}
	for _, t := range positiveTerms(n) {
		v := strings.TrimSpace(t.Value)
		if v == "" {
			continue
		}
		nt, err := normalizeTerm(t)
		if err != nil {
			continue
		}
		switch nt.Field {
		case "", "body":
			if hasToken(v) {
				sq.Text = append(sq.Text, strings.TrimRight(v, "*"))
			}
		case "from":
			sq.From = append(sq.From, v)
		case "to":
			sq.To = append(sq.To, v)
		case "subject":
			sq.Subject = append(sq.Subject, v)
		case "after", "before":
			d, err := parseDate(v, env.Location)
			if err != nil {
				continue
			}
			if nt.Field == "after" {
				sq.After = later(sq.After, d)
			} else {
				sq.Before = earlier(sq.Before, d)
			}
		case "newer_than", "older_than":
			k, unit, err := parseRelative(nt.Value)
			if err != nil {
				continue
			}
			at := relativeTime(env.Now, k, unit)
			if nt.Field == "newer_than" {
				sq.After = later(sq.After, at)
			} else {
				sq.Before = earlier(sq.Before, at)
			}
		}
	}
	return sq
}
