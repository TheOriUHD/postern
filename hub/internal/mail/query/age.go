package query

import "time"

// AgeCutoff reports whether every match of n must have been received before
// a time that moves with the clock: an older_than: term or a negated
// newer_than: term, alone or among the direct children of an AND. It
// returns that time at now (the earliest one when there are several).
//
// Such a query can only start to match a message after the message arrived,
// when it has grown old enough, so rules with it are run by a periodic
// sweep as well as on new mail.
func AgeCutoff(n Node, now time.Time) (time.Time, bool) {
	var children []Node
	switch v := n.(type) {
	case And:
		children = v.Children
	case *And:
		if v == nil {
			return time.Time{}, false
		}
		children = v.Children
	default:
		children = []Node{n}
	}
	var cutoff time.Time
	found := false
	for _, ch := range children {
		at, ok := ageTerm(ch, now)
		if !ok {
			continue
		}
		if !found || at.Before(cutoff) {
			cutoff = at
		}
		found = true
	}
	return cutoff, found
}

func ageTerm(n Node, now time.Time) (time.Time, bool) {
	field, value := "", ""
	switch v := n.(type) {
	case Term:
		field, value = v.Field, v.Value
	case *Term:
		if v == nil {
			return time.Time{}, false
		}
		field, value = v.Field, v.Value
	case Not:
		return negatedNewer(v.Child, now)
	case *Not:
		if v == nil {
			return time.Time{}, false
		}
		return negatedNewer(v.Child, now)
	}
	if field != "older_than" {
		return time.Time{}, false
	}
	return relative(value, now)
}

func negatedNewer(n Node, now time.Time) (time.Time, bool) {
	switch v := n.(type) {
	case Term:
		if v.Field == "newer_than" {
			return relative(v.Value, now)
		}
	case *Term:
		if v != nil && v.Field == "newer_than" {
			return relative(v.Value, now)
		}
	}
	return time.Time{}, false
}

func relative(v string, now time.Time) (time.Time, bool) {
	n, unit, err := parseRelative(v)
	if err != nil {
		return time.Time{}, false
	}
	return relativeTime(now, n, unit), true
}
