package mail

import (
	"context"
	"time"

	"postern/hub/internal/mail/mailapi"
)

// notifyExtra is what notifyDecisionFull knows beyond notifyDecision.
type notifyExtra struct {
	// watched: the user asked to be notified about replies in this thread.
	watched bool
	// folderNotify: the message landed in a folder with notifications on.
	folderNotify bool
}

// notifyDecisionFull adds "Notify me about replies", "People only" and
// per-folder notifications to notifyDecision.
func notifyDecisionFull(m *msgRow, t *threadRow, mbxNotify string, prefs userPrefs, c contactFlags, o mailapi.RuleOutcome, now time.Time, x notifyExtra) bool {
	if o.Notify == "never" || m.Seen || m.InSpam || m.InTrash || c.blocked || (m.Outgoing && !m.InInbox) || m.Draft {
		return false
	}
	// A watched conversation notifies whatever the mode, the mailbox or the
	// folder say; muting, the Screener and a snooze still win, and quiet
	// hours still hold (VIPs excepted, as for other mail).
	if x.watched && o.Notify != "always" {
		if t == nil || t.Muted || t.Screened || t.SnoozedUntil != "" {
			return false
		}
		return !inQuietHours(prefs.QuietHours, now, prefs.Location) || c.vip
	}
	if !m.InInbox && x.folderNotify {
		cp := *m
		cp.InInbox = true
		m = &cp
	}
	mode := mbxNotify
	if mode == "" || mode == "default" {
		mode = prefs.NotifyMode
	}
	if mode == "people" && o.Notify != "always" && !c.vip && m.effectiveCategory() != "people" {
		return false
	}
	return notifyDecision(m, t, mbxNotify, prefs, c, o, now)
}

// notifyExtras works out notifyExtra for one new message.
func (s *Service) notifyExtras(ctx context.Context, q querier, userID string, m *msgRow, t *threadRow) notifyExtra {
	var x notifyExtra
	x.watched = t != nil && t.NotifyReplies
	if !x.watched {
		x.watched = s.notifyRepliesByMarks(ctx, q, userID, m)
	}
	if !m.InInbox && len(m.FolderIDs) > 0 {
		if prefs, err := s.loadFolderPrefs(ctx, q, userID, m.FolderIDs); err == nil {
			for _, p := range prefs {
				if p.Notify {
					x.folderNotify = true
					break
				}
			}
		}
	}
	return x
}

// mailboxSound is the notification sound of a mailbox ("default" when unset).
func (s *Service) mailboxSound(ctx context.Context, q querier, userID, mailboxID string) string {
	mb, err := s.loadMailbox(ctx, q, userID, mailboxID)
	if err != nil || !validSound(mb.Sound) {
		return "default"
	}
	return mb.Sound
}
