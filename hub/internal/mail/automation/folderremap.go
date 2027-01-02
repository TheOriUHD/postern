package automation

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// RemapFolders rewrites the folder references in the user's rules after
// folders were renamed or moved: folder ids (an IMAP folder's id follows
// its name) in "move to" and "copy" actions, and folder paths in the
// queries' in: terms. The folders belong to mailbox mailboxID; ids and
// paths map old to new values, either may be empty. alsoIn holds the
// user's other mailboxes that still have folders at the old paths: rules
// scoped to other mailboxes keep their queries, and rules that also cover
// one of alsoIn search both the old and the new path. Changed rules are
// emitted like any rule edit.
func (s *Service) RemapFolders(ctx context.Context, userID, mailboxID string, ids, paths map[string]string, alsoIn map[string]bool) error {
	if len(ids) == 0 && len(paths) == 0 {
		return nil
	}
	rules, err := s.listRules(ctx, userID)
	if err != nil {
		return err
	}
	changed := false
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		for i := range rules {
			r := &rules[i]
			if !remapRule(r, mailboxID, ids, paths, alsoIn) {
				continue
			}
			changed = true
			mbx, acts, conds, excs, steps := ruleJSONCols(r)
			r.UpdatedAt = store.FormatTime(s.now())
			if _, err := tx.Exec(`UPDATE automation_rules SET query = ?, mailbox_ids = ?, actions = ?, conditions = ?, exceptions = ?,
				steps = ?, updated_at = ? WHERE id = ? AND user_id = ?`, r.Query, mbx, acts, conds, excs, steps, r.UpdatedAt, r.ID, userID); err != nil {
				return err
			}
			if err := s.d.Changes.Upsert(tx, userID, "rule", r.ID, *r); err != nil {
				return err
			}
		}
		return nil
	})
	if changed {
		s.invalidateRules(userID)
	}
	return err
}

// remapRule applies the maps to one rule and reports whether it changed.
func remapRule(r *mailapi.Rule, mailboxID string, ids, paths map[string]string, alsoIn map[string]bool) bool {
	changed := false
	if n, ok := ids[r.Actions.MoveToFolderID]; ok && r.Actions.MoveToFolderID != "" {
		r.Actions.MoveToFolderID, changed = n, true
	}
	for i := range r.Steps {
		if n, ok := ids[r.Steps[i].FolderID]; ok && r.Steps[i].FolderID != "" {
			r.Steps[i].FolderID, changed = n, true
		}
	}
	if len(r.MailboxIDs) > 0 && !slices.Contains(r.MailboxIDs, mailboxID) {
		return changed
	}
	keep := len(r.MailboxIDs) == 0 && len(alsoIn) > 0
	for _, id := range r.MailboxIDs {
		if id != mailboxID && alsoIn[id] {
			keep = true
		}
	}
	if q := remapInPaths(r.Query, paths, keep); q != r.Query {
		r.Query, changed = q, true
	}
	return changed
}

var inTerm = regexp.MustCompile(`(^|[\s(])(-?in:)("[^"]*"|[^\s()]+)`)

// RemapInPaths rewrites in:<path> terms of a search query whose path is a
// key of paths (or lies below one), case-insensitively.
func RemapInPaths(q string, paths map[string]string) string {
	return remapInPaths(q, paths, false)
}

// remapInPaths is RemapInPaths; with keep, a term is widened to search the
// old and the new path, in:Old → (in:Old OR in:New) and -in:Old →
// -(in:Old OR in:New), unless it already is.
func remapInPaths(q string, paths map[string]string, keep bool) string {
	if len(paths) == 0 || !strings.Contains(strings.ToLower(q), "in:") {
		return q
	}
	var b strings.Builder
	last := 0
	for _, loc := range inTerm.FindAllStringSubmatchIndex(q, -1) {
		lead, field, v := q[loc[2]:loc[3]], q[loc[4]:loc[5]], q[loc[6]:loc[7]]
		val := strings.Trim(v, `"`)
		lv := strings.ToLower(val)
		nw, ok := "", false
		for old, n := range paths {
			lo := strings.ToLower(old)
			switch {
			case lv == lo:
				nw, ok = n, true
			case strings.HasPrefix(lv, lo+"/"):
				nw, ok = n+val[len(old):], true
			}
			if ok {
				break
			}
		}
		if !ok {
			continue
		}
		rep := lead + field + quotePath(nw)
		if keep {
			alt := " OR in:" + quotePath(nw) + ")"
			if strings.HasSuffix(lead, "(") && strings.HasPrefix(strings.ToLower(q[loc[1]:]), strings.ToLower(alt)) {
				continue // widened by an earlier remap
			}
			neg := ""
			if strings.HasPrefix(field, "-") {
				neg = "-"
			}
			rep = lead + neg + "(in:" + v + alt
		}
		b.WriteString(q[last:loc[0]])
		b.WriteString(rep)
		last = loc[1]
	}
	if last == 0 {
		return q
	}
	b.WriteString(q[last:])
	return b.String()
}

func quotePath(v string) string {
	if strings.ContainsAny(v, " \t\"()") {
		return `"` + strings.ReplaceAll(v, `"`, ``) + `"`
	}
	return v
}
