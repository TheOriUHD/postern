package automation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// Activity log and undo (RULES-PLAN.md §3.2).

const (
	activityDefaultLimit = 50
	activityMaxLimit     = 200
)

const activityCols = `id, rule_id, rule_name, mode, trigger_kind, mailbox_id, message_id, thread_id, message_id_header, subject,
	from_email, action, summary, outcome, detail, undo IS NOT NULL, undone_at, created_at`

func scanActivity(sc interface{ Scan(...any) error }) (*mailapi.RuleActivity, error) {
	var a mailapi.RuleActivity
	var undoable bool
	var undone sql.NullString
	if err := sc.Scan(&a.ID, &a.RuleID, &a.RuleName, &a.Mode, &a.Trigger, &a.MailboxID, &a.MessageID, &a.ThreadID, &a.MessageIDHeader,
		&a.Subject, &a.From, &a.Action, &a.Summary, &a.Outcome, &a.Detail, &undoable, &undone, &a.CreatedAt); err != nil {
		return nil, err
	}
	a.UndoneAt = undone.String
	a.Undoable = undoable && a.UndoneAt == "" && a.Outcome == mailapi.OutcomeDone
	return &a, nil
}

// handleListActivity: GET /api/v1/rules/activity?ruleId=&mailboxId=&outcome=&messageId=&cursor=&limit=
// → {items, nextCursor?}, newest first.
func (s *Service) handleListActivity(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	q := r.URL.Query()
	where := []string{"user_id = ?"}
	args := []any{p.UserID}
	if v := q.Get("ruleId"); v != "" {
		where, args = append(where, "rule_id = ?"), append(args, v)
	}
	if v := q.Get("mailboxId"); v != "" {
		where, args = append(where, "mailbox_id = ?"), append(args, v)
	}
	if v := q.Get("messageId"); v != "" {
		where, args = append(where, "message_id = ?"), append(args, v)
	}
	if v := q.Get("outcome"); v != "" {
		var outs []string
		for _, o := range strings.Split(v, ",") {
			switch o {
			case mailapi.OutcomeDone, mailapi.OutcomeSimulated, mailapi.OutcomeSkipped, mailapi.OutcomeFailed:
				outs = append(outs, o)
			default:
				return httpx.BadRequest("Unknown outcome %q", o)
			}
		}
		where = append(where, "outcome IN ("+placeholders(len(outs))+")")
		for _, o := range outs {
			args = append(args, o)
		}
	}
	if v := q.Get("cursor"); v != "" {
		where, args = append(where, "id < ?"), append(args, v)
	}
	limit := activityDefaultLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return httpx.BadRequest("Invalid limit")
		}
		limit = min(n, activityMaxLimit)
	}
	rows, err := s.d.Store.R.QueryContext(r.Context(), `SELECT `+activityCols+` FROM rule_activity WHERE `+strings.Join(where, " AND ")+
		` ORDER BY id DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return httpx.Internal(err)
	}
	defer rows.Close()
	items := []mailapi.RuleActivity{}
	for rows.Next() {
		a, err := scanActivity(rows)
		if err != nil {
			return httpx.Internal(err)
		}
		a.Detail = httpx.Localize(r, a.Detail)
		items = append(items, *a)
	}
	if err := rows.Err(); err != nil {
		return httpx.Internal(err)
	}
	out := map[string]any{}
	if len(items) > limit {
		items = items[:limit]
		out["nextCursor"] = items[limit-1].ID
	}
	out["items"] = items
	return httpx.OK(w, out)
}

// handleUndoActivity: POST /api/v1/rules/activity/{id}/undo → RuleActivity.
func (s *Service) handleUndoActivity(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	a, err := s.undoActivity(r.Context(), p.UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	a.Detail = httpx.Localize(r, a.Detail)
	return httpx.OK(w, a)
}

func (s *Service) loadActivity(ctx context.Context, userID, id string) (*mailapi.RuleActivity, *mailapi.RuleUndo, error) {
	var undo sql.NullString
	row := s.d.Store.R.QueryRowContext(ctx, `SELECT undo FROM rule_activity WHERE id = ? AND user_id = ?`, id, userID)
	if err := row.Scan(&undo); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, httpx.NotFound("Activity")
		}
		return nil, nil, httpx.Internal(err)
	}
	a, err := scanActivity(s.d.Store.R.QueryRowContext(ctx, `SELECT `+activityCols+` FROM rule_activity WHERE id = ? AND user_id = ?`, id, userID))
	if err != nil {
		return nil, nil, httpx.Internal(err)
	}
	var u *mailapi.RuleUndo
	if undo.Valid && undo.String != "" {
		u = &mailapi.RuleUndo{}
		if err := json.Unmarshal([]byte(undo.String), u); err != nil {
			return nil, nil, httpx.Internal(err)
		}
	}
	return a, u, nil
}

// undoActivity reverses one done action. The entry is claimed first
// (undone_at), so a double click undoes once; a failure releases it.
func (s *Service) undoActivity(ctx context.Context, userID, id string) (*mailapi.RuleActivity, error) {
	a, u, err := s.loadActivity(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if a.UndoneAt != "" {
		return a, nil // idempotent
	}
	if u == nil || a.Outcome != mailapi.OutcomeDone {
		return nil, httpx.Conflict("This action can't be undone", nil)
	}
	now := store.FormatTime(s.now())
	claimed := false
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(`UPDATE rule_activity SET undone_at = ? WHERE id = ? AND user_id = ? AND undone_at IS NULL`, now, id, userID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		claimed = n == 1
		return nil
	})
	if err != nil {
		return nil, httpx.Internal(err)
	}
	if !claimed {
		a, _, err := s.loadActivity(ctx, userID, id)
		return a, err
	}
	release := func() {
		_ = s.d.Store.Tx(context.WithoutCancel(ctx), func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE rule_activity SET undone_at = NULL WHERE id = ? AND user_id = ?`, id, userID)
			return err
		})
	}
	if err := s.runUndo(ctx, userID, id, u); err != nil {
		release()
		return nil, err
	}
	a.UndoneAt, a.Undoable = now, false
	return a, nil
}

func (s *Service) runUndo(ctx context.Context, userID, id string, u *mailapi.RuleUndo) error {
	if u.OutboundID != "" {
		// A rule job (redirect, capture, permanent delete): cancelled when it
		// has not removed the message yet, else its kept copy goes back.
		if _, err := s.restoreOutbound(ctx, userID, u.OutboundID); err != nil {
			var he *httpx.Error
			if errors.As(err, &he) {
				return he
			}
			if !errors.Is(err, mailapi.ErrNotFound) {
				return httpx.Internal(err)
			}
			// The job row was pruned; its kept copy may still exist
			// (REVIEW-B #9).
			if u.CustodyID == "" || s.RestoreCustody == nil {
				return httpx.Conflict("This action can't be undone any more", nil)
			}
			if err := s.RestoreCustody(ctx, userID, u.CustodyID); err != nil {
				if errors.As(err, &he) {
					return he
				}
				if errors.Is(err, mailapi.ErrNotFound) {
					return httpx.Conflict("This action can't be undone any more", nil)
				}
				return httpx.Internal(err)
			}
		}
	} else if u.CustodyID != "" {
		if s.RestoreCustody == nil {
			return notImplemented("Restoring captured mail")
		}
		if err := s.RestoreCustody(ctx, userID, u.CustodyID); err != nil {
			var he *httpx.Error
			if errors.As(err, &he) {
				return he
			}
			return httpx.Internal(err)
		}
	}
	if len(u.Commands) == 0 {
		return nil
	}
	cmds := make([]mailapi.Command, len(u.Commands))
	for i, c := range u.Commands {
		c.ID = "rules-undo:" + id + ":" + strconv.Itoa(i)
		cmds[i] = c
	}
	results, err := s.core.Exec(ctx, userID, rulesDeviceID, cmds)
	if err != nil {
		return httpx.Internal(err)
	}
	for _, r := range results {
		if !r.OK {
			msg := "The action couldn't be undone"
			if r.Error != nil && r.Error.Message != "" {
				msg = r.Error.Message
			}
			if r.Error != nil && r.Error.Code == httpx.CodeNotFound {
				return &httpx.Error{Status: http.StatusConflict, Code: httpx.CodeConflict, Message: "The message no longer exists"}
			}
			return &httpx.Error{Status: http.StatusBadGateway, Code: httpx.CodeProviderError, Message: msg}
		}
	}
	return nil
}

// ─── rule settings ───

// handleGetRuleSettings: GET /api/v1/rules/settings → RuleSettings.
func (s *Service) handleGetRuleSettings(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	st, err := s.ruleSettings(r.Context(), p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, st)
}

// handlePutRuleSettings: PUT /api/v1/rules/settings RuleSettings → RuleSettings
// (absent fields keep their value).
func (s *Service) handlePutRuleSettings(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	st, err := s.ruleSettings(r.Context(), p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	if err := httpx.DecodeJSON(r, &st); err != nil {
		return err
	}
	st.TimeZone = strings.TrimSpace(st.TimeZone)
	if st.TimeZone != "" {
		if _, err := time.LoadLocation(st.TimeZone); err != nil || st.TimeZone == "Local" {
			return httpx.BadRequest("Unknown time zone %q", st.TimeZone)
		}
	}
	l := st.Limits
	switch {
	case l.PerRulePerDay < 1 || l.PerRulePerDay > 10000:
		return httpx.BadRequest("limits.perRulePerDay must be between 1 and 10000")
	case l.PerMailboxPerDay < 1 || l.PerMailboxPerDay > 10000:
		return httpx.BadRequest("limits.perMailboxPerDay must be between 1 and 10000")
	case l.BreakerPerMinute < 1 || l.BreakerPerMinute > 1000:
		return httpx.BadRequest("limits.breakerPerMinute must be between 1 and 1000")
	case l.BreakerPauseMinutes < 1 || l.BreakerPauseMinutes > 1440:
		return httpx.BadRequest("limits.breakerPauseMinutes must be between 1 and 1440")
	case st.CustodyRetentionDays < 1 || st.CustodyRetentionDays > 3650:
		return httpx.BadRequest("custodyRetentionDays must be between 1 and 3650")
	case st.ActivityRetentionDays < 1 || st.ActivityRetentionDays > 3650:
		return httpx.BadRequest("activityRetentionDays must be between 1 and 3650")
	}
	raw, _ := json.Marshal(st)
	err = s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO rule_settings(user_id, settings, updated_at) VALUES (?, ?, ?)
			ON CONFLICT(user_id) DO UPDATE SET settings = excluded.settings, updated_at = excluded.updated_at`,
			p.UserID, string(raw), store.FormatTime(s.now()))
		return err
	})
	if err != nil {
		return httpx.Internal(err)
	}
	s.tzMu.Lock()
	delete(s.tzCache, p.UserID)
	s.tzMu.Unlock()
	return httpx.OK(w, st)
}

func (s *Service) ruleSettings(ctx context.Context, userID string) (mailapi.RuleSettings, error) {
	st := mailapi.DefaultRuleSettings()
	var raw string
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT settings FROM rule_settings WHERE user_id = ?`, userID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	_ = json.Unmarshal([]byte(raw), &st)
	return st, nil
}

// location is the zone received_time conditions use: the user's rule
// setting, else the time zone the user's apps report (account setting
// timeZone), else the Hub's local zone. Device engines use their own local
// zone (a device is normally where its user is). The rule setting is
// cached; the account setting is cached by the settings service.
func (s *Service) location(ctx context.Context, userID string) *time.Location {
	if s.client() {
		return time.Local
	}
	s.tzMu.Lock()
	loc, ok := s.tzCache[userID]
	s.tzMu.Unlock()
	if !ok {
		if st, err := s.ruleSettings(ctx, userID); err == nil && st.TimeZone != "" {
			if l, err := time.LoadLocation(st.TimeZone); err == nil {
				loc = l
			}
		}
		s.tzMu.Lock()
		s.tzCache[userID] = loc // nil: no rule time zone
		s.tzMu.Unlock()
	}
	if loc != nil {
		return loc
	}
	if s.d.Settings != nil {
		var tz string
		if _, err := s.d.Settings.AccountSetting(ctx, userID, "timeZone", &tz); err == nil && tz != "" && tz != "Local" {
			if l, err := time.LoadLocation(tz); err == nil {
				return l
			}
		}
	}
	return time.Local
}
