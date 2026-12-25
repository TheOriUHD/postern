package mail

import (
	"context"
	"net/textproto"
	"slices"
	"strings"
	"time"

	"postern/hub/internal/i18n"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/phish"
	"postern/hub/internal/store"
)

// Fake-mail warnings (capability "scamCheck"): what automation needs to have
// new mail rated by the user's AI provider, and the one-time look at mail
// that arrived before this version.

// ScreenCandidates returns those of the given messages that AI screening
// looks at: received mail outside Spam and Trash from people the user has
// never written to, marked as VIP or shares an organisation with.
func (s *Service) ScreenCandidates(ctx context.Context, userID string, messageIDs []string) ([]mailapi.Message, error) {
	msgs, err := s.loadMessagesByIDs(ctx, s.d.Store.R, userID, messageIDs)
	if err != nil || len(msgs) == 0 {
		return nil, err
	}
	if err := s.addMarks(ctx, s.d.Store.R, userID, msgs); err != nil {
		return nil, err
	}
	my, err := s.myAddresses(ctx, s.d.Store.R, userID)
	if err != nil {
		return nil, err
	}
	var mine []string
	for a := range my {
		if d := phish.Registrable(a); d != "" && !phish.Freemail(d) {
			mine = append(mine, d)
		}
	}
	var out []mailapi.Message
	for _, m := range msgs {
		if m.Outgoing || m.Draft || m.InSpam || m.InTrash || m.FromEmail == "" || m.mark != nil && (m.mark.AICheck != nil || m.mark.MarkedSafe) {
			continue
		}
		if slices.Contains(mine, phish.Registrable(m.FromEmail)) {
			continue
		}
		known, err := s.knownSender(ctx, userID, m.FromEmail)
		if err != nil {
			return nil, err
		}
		if !known {
			out = append(out, m.api(nil))
		}
	}
	return out, nil
}

// knownSender reports whether the user has written to an address, or marked it as VIP or allowed it in the Screener.
func (s *Service) knownSender(ctx context.Context, userID, email string) (bool, error) {
	var n int
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM mail_contacts c JOIN mail_contact_emails e ON e.contact_id = c.id WHERE c.user_id = ? AND e.email = ? AND c.known = 1) +
		(SELECT COUNT(*) FROM mail_senders WHERE user_id = ? AND email = ? AND (vip = 1 OR screening = 'allowed'))`,
		userID, lower(email), userID, lower(email)).Scan(&n)
	return n > 0, err
}

// SetAICheck stores an AI model's answer about a message on its mark, for
// all devices. header is the message's Message-ID, so that it also works for
// mail only a device holds; ErrNotFound when it has none.
func (s *Service) SetAICheck(ctx context.Context, userID, messageID, header string, c mailapi.AICheck) error {
	key := normMsgID(header)
	if messageID != "" {
		msgs, err := s.loadMessagesLite(ctx, s.d.Store.R, `m.id = ? AND +m.user_id = ?`, messageID, userID)
		if err != nil {
			return err
		}
		if len(msgs) > 0 {
			key = markKey(msgs[0])
		}
	}
	if key == "" {
		return mailapi.ErrNotFound
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := s.applyMarkUpdates(ctx, tx, userID, []markUpdate{{keys: []string{key}, aiCheck: mailapi.OptAICheck{Set: true, V: validAICheck(&c)}}})
		return err
	})
}

// ForgetOldAIChecks drops answers that found nothing after a month: every
// device holds all marks, and these say nothing worth keeping.
func (s *Service) ForgetOldAIChecks(ctx context.Context, userID string) error {
	cutoff := store.FormatTime(s.nowUTC().Add(-30 * 24 * time.Hour))
	marks, err := s.queryMarks(ctx, s.d.Store.R, `user_id = ? AND ai_check != '' AND updated_at < ?`, userID, cutoff)
	if err != nil {
		return err
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		for _, m := range marks {
			if m.AICheck != nil && m.AICheck.Verdict != "legit" {
				continue
			}
			m.AICheck = nil
			if err := s.writeMark(ctx, tx, userID, m); err != nil {
				return err
			}
		}
		return nil
	})
}

// ─── mail from before ───

// scamChecksVersion goes up when the checks changed enough to look at recent mail again.
const (
	scamChecksVersion = "1"
	kvScamChecks      = "mail:scam_checks:"
	scamRecheckDays   = 60
)

// recheckRecentMail runs the current sender checks once over the mail of the
// last weeks, so that fake mail that is already there gets its warning too.
// Whether a sender was new can't be told afterwards: that and the warnings
// about links stay as they were.
func (s *Service) recheckRecentMail(ctx context.Context, userID string) error {
	if v, err := s.d.Store.GetKV(ctx, kvScamChecks+userID); err == nil && v == scamChecksVersion {
		return nil
	}
	since := store.FormatTime(s.nowUTC().AddDate(0, 0, -scamRecheckDays))
	ids, err := queryStrings(ctx, s.d.Store.R, `SELECT id FROM mail_messages WHERE user_id = ? AND received_at >= ? AND outgoing = 0 AND draft = 0 AND deleting = 0`, userID, since)
	if err != nil {
		return err
	}
	env, err := s.recheckEnv(ctx, userID)
	if err != nil {
		return err
	}
	lang := s.userLang(ctx, userID)
	for _, ch := range chunks(ids, 200) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msgs, err := s.loadMessages(ctx, s.d.Store.R, `m.id IN (`+placeholders(len(ch))+`) AND +m.user_id = ?`, append(anyArgs(ch), userID)...)
		if err != nil {
			return err
		}
		err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			var threads, changed []string
			for _, m := range msgs {
				next := recheck(m, env, lang)
				if jsonString(nonNil(next)) == jsonString(nonNil(m.Warnings)) {
					if phish.Risk(next) != "" { // from before conversations had a risk
						threads = append(threads, m.ThreadID)
					}
					continue
				}
				if _, err := tx.Exec(`UPDATE mail_messages SET warnings = ? WHERE id = ?`, jsonString(nonNil(next)), m.ID); err != nil {
					return err
				}
				threads, changed = append(threads, m.ThreadID), append(changed, m.ID)
			}
			if len(threads) == 0 {
				return nil
			}
			_, err := s.touchThreads(ctx, tx, userID, uniq(threads), changed)
			return err
		})
		if err != nil {
			return err
		}
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error { return store.SetKV(tx, kvScamChecks+userID, scamChecksVersion) })
}

type recheckEnv struct{ known, mine []string }

func (s *Service) recheckEnv(ctx context.Context, userID string) (recheckEnv, error) {
	var env recheckEnv
	my, err := s.myAddresses(ctx, s.d.Store.R, userID)
	if err != nil {
		return env, err
	}
	for a := range my {
		if _, d, ok := strings.Cut(a, "@"); ok {
			env.mine = append(env.mine, d)
		}
	}
	env.known, err = s.knownDomains(ctx, s.d.Store.R, &mbxEnv{mbx: &mailboxRow{UserID: userID}})
	return env, err
}

// recheckLoop runs recheckRecentMail for every user, one after the other. A
// user whose data is locked is tried again every hour.
func (s *Service) recheckLoop(ctx context.Context) {
	wait := time.Minute // after the start's first sync
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = time.Hour
		users, err := queryStrings(ctx, s.d.Store.R, `SELECT DISTINCT user_id FROM mail_mailboxes`)
		for _, u := range users {
			if e := s.recheckRecentMail(ctx, u); e != nil && err == nil {
				err = e
			}
		}
		if err == nil {
			return
		}
		if ctx.Err() == nil {
			s.log.Warn("check recent mail for fakes", "err", err)
		}
	}
}

func recheck(m *msgRow, env recheckEnv, lang i18n.Lang) []mailapi.SecurityWarning {
	first := slices.ContainsFunc(m.Warnings, func(w mailapi.SecurityWarning) bool { return w.Kind == phish.KindFirstTimeSender })
	var out []mailapi.SecurityWarning
	for _, w := range phish.Check(phish.Input{From: m.from(), ReplyTo: m.ReplyTo, Headers: textproto.MIMEHeader(canonicalHeaders(m.Headers)),
		KnownDomains: env.known, MyDomains: env.mine, FirstTime: first}) {
		// The other checks ran when the message arrived.
		if w.Kind == phish.KindBrand || w.Kind == phish.KindSuspiciousDomain {
			out = append(out, localWarnings(lang, []mailapi.SecurityWarning{w})...)
		}
	}
	for _, w := range m.Warnings {
		if w.Kind != phish.KindBrand && w.Kind != phish.KindSuspiciousDomain {
			out = append(out, w)
		}
	}
	return out
}
