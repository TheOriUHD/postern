package automation

import (
	"context"
	"regexp"
	"strings"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// RemapFolders rewrites the folder references in the user's rules after
// folders were renamed or moved: folder ids (an IMAP folder's id follows
// its name) in "move to" and "copy" actions, and folder paths in the
// queries' in: terms. ids and paths map old to new values; either may be
// empty. Changed rules are emitted like any rule edit.
func (s *Service) RemapFolders(ctx context.Context, userID string, ids, paths map[string]string) error {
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
			if !remapRule(r, ids, paths) {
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
func remapRule(r *mailapi.Rule, ids, paths map[string]string) bool {
	changed := false
	if n, ok := ids[r.Actions.MoveToFolderID]; ok && r.Actions.MoveToFolderID != "" {
		r.Actions.MoveToFolderID, changed = n, true
	}
	for i := range r.Steps {
		if n, ok := ids[r.Steps[i].FolderID]; ok && r.Steps[i].FolderID != "" {
			r.Steps[i].FolderID, changed = n, true
		}
	}
	if q := RemapInPaths(r.Query, paths); q != r.Query {
		r.Query, changed = q, true
	}
	return changed
}

var inTerm = regexp.MustCompile(`(^|[\s(])(-?in:)("[^"]*"|[^\s()]+)`)

// RemapInPaths rewrites in:<path> terms of a search query whose path is a
// key of paths (or lies below one), case-insensitively.
func RemapInPaths(q string, paths map[string]string) string {
	if len(paths) == 0 || !strings.Contains(strings.ToLower(q), "in:") {
		return q
	}
	return inTerm.ReplaceAllStringFunc(q, func(m string) string {
		sub := inTerm.FindStringSubmatch(m)
		lead, field, v := sub[1], sub[2], sub[3]
		val := strings.Trim(v, `"`)
		lv := strings.ToLower(val)
		for old, nw := range paths {
			lo := strings.ToLower(old)
			switch {
			case lv == lo:
				return lead + field + quotePath(nw)
			case strings.HasPrefix(lv, lo+"/"):
				return lead + field + quotePath(nw+val[len(old):])
			}
		}
		return m
	})
}

func quotePath(v string) string {
	if strings.ContainsAny(v, " \t\"()") {
		return `"` + strings.ReplaceAll(v, `"`, ``) + `"`
	}
	return v
}
