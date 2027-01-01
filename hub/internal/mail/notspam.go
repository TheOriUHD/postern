package mail

import (
	"context"
	"errors"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/phish"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// "Not spam" is remembered. Taking mail out of Spam (the button, moving or
// dragging it to the Inbox) tells the provider, but what it learns from that
// is up to it, and Microsoft learns nothing from a move. So the sender is
// remembered too (Sender.notSpam, shared by all devices), and later mail from
// exactly that address is taken out of Spam when it arrives. Only when the
// receiving provider verified that it really comes from there and the Hub's
// checks don't call it a scam: otherwise anyone could write in that name.
// "Report spam" or blocking the sender takes it back.

// genuineSender reports mail that verifiably comes from its sender's domain
// and isn't probably fake.
func (s *Service) genuineSender(ctx context.Context, q querier, mbx *mailboxRow, email string, h map[string][]string, ws []mailapi.SecurityWarning) bool {
	reg := phish.Registrable(lower(email))
	return reg != "" && phish.Risk(ws) != phish.RiskDangerous && s.verifiedSender(ctx, q, mbx, h, reg)
}

func msgTime(v string) time.Time {
	t, _ := store.ParseTime(v)
	return t
}

// toInbox moves messages to the Inbox; those in Spam as "not spam", which IMAP
// and JMAP servers learn from.
func (s *Service) toInbox(ctx context.Context, tx *store.Tx, userID, commandID string, msgs []*msgRow) error {
	if err := s.applyToMessages(ctx, tx, userID, commandID, filter(msgs, func(m *msgRow) bool { return m.InSpam }), provider.OpNotSpam, opParams{}); err != nil {
		return err
	}
	return s.applyToMessages(ctx, tx, userID, commandID, filter(msgs, func(m *msgRow) bool { return !m.InSpam }), provider.OpMoveToInbox, opParams{})
}

// spamLesson is what one command says about senders.
type spamLesson struct {
	cmd     int
	emails  []string
	notSpam bool
}

// spamLessons reads, before the commands run, whose mail they take out of
// Spam (true) or put into it (false).
func (s *Service) spamLessons(ctx context.Context, userID string, cmds []mailapi.Command) []spamLesson {
	var out []spamLesson
	for i, c := range cmds {
		notSpam := true
		switch c.Type {
		case "thread.moveToInbox", "message.moveToInbox":
		case "thread.spam", "message.spam":
			if c.Spam == nil {
				continue
			}
			notSpam = !*c.Spam
		case "thread.reportPhishing":
			notSpam = false
		case "thread.move", "message.move":
			f, err := s.loadFolder(ctx, s.d.Store.R, userID, c.FolderID)
			if err != nil || f.Role != "inbox" && f.Role != "spam" {
				continue
			}
			notSpam = f.Role == "inbox"
		case "command.restore":
			out = append(out, s.restoreLessons(ctx, userID, i, c.CommandID)...)
			continue
		default:
			continue
		}
		var msgs []*msgRow
		var err error
		if len(c.MessageIDs) > 0 {
			msgs, err = s.loadMessagesByIDs(ctx, s.d.Store.R, userID, c.MessageIDs)
		} else {
			msgs, err = s.threadMessageRows(ctx, s.d.Store.R, userID, c.ThreadIDs)
		}
		if err != nil {
			continue
		}
		var emails []string
		for _, m := range msgs {
			if m.InSpam == notSpam && !m.Outgoing && !m.Draft && m.FromEmail != "" {
				emails = append(emails, lower(m.FromEmail))
			}
		}
		if emails = uniq(emails); len(emails) > 0 {
			out = append(out, spamLesson{cmd: i, emails: emails, notSpam: notSpam})
		}
	}
	return out
}

// learnSpam remembers the lessons of the commands that worked. It never fails
// them: the mail has moved either way.
func (s *Service) learnSpam(ctx context.Context, userID string, lessons []spamLesson, res []mailapi.CommandResult) {
	for _, l := range lessons {
		if !res[l.cmd].OK {
			continue
		}
		cur, err := s.loadSenders(ctx, s.d.Store.R, userID, l.emails)
		if err != nil {
			s.log.Warn("remember not spam", "err", err)
			return
		}
		for _, e := range l.emails {
			if r := cur[e]; (r != nil && r.NotSpam) == l.notSpam || r != nil && r.Blocked {
				continue
			}
			if err := s.putSender(ctx, userID, mailapi.SenderUpdate{Email: e, NotSpam: &l.notSpam}); err != nil {
				s.log.Warn("remember not spam", "err", err)
			}
		}
	}
}

// putSender applies a sender update the way a command would: on the Hub
// directly; on a device the Hub is written first, or later when it is away.
func (s *Service) putSender(ctx context.Context, userID string, u mailapi.SenderUpdate) error {
	var snd mailapi.Sender
	queued := !s.client()
	if s.client() {
		var err error
		if snd, err = s.opts.Control.PutSender(ctx, u); err != nil && !errors.Is(err, mailapi.ErrQueued) {
			return err
		}
		queued = err != nil
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if queued {
			_, err := s.applySenderUpdate(ctx, tx, userID, u)
			return err
		}
		return s.replaceSender(ctx, tx, userID, snd)
	})
}

// rescueDelay: a device leaves a minute for the Hub, which does this itself
// while it syncs the Spam folder (not in watch mode, syncmode.go).
var rescueDelay = time.Minute

// rescueLater takes messages out of Spam on a device unless that happened meanwhile.
func (s *Service) rescueLater(tx *store.Tx, userID string, msgs []*msgRow) {
	ids := make([]string, len(msgs))
	for i, m := range msgs {
		ids[i] = m.ID
	}
	tx.OnCommit(func() {
		s.bgWG.Add(1)
		go func() {
			defer s.bgWG.Done()
			ctx := s.background(context.Background())
			select {
			case <-ctx.Done():
				return
			case <-time.After(rescueDelay):
			}
			no := false
			if _, err := s.Exec(ctx, userID, "rules", []mailapi.Command{{ID: "nsp_" + ids[0], Type: "message.spam", MessageIDs: ids, Spam: &no}}); err != nil {
				s.log.Warn("take known sender out of Spam", "err", err)
			}
		}()
	})
}

// restoreLessons is spamLessons for taking a command back: what it put into
// Spam comes out again, and the other way round.
func (s *Service) restoreLessons(ctx context.Context, userID string, cmd int, commandID string) []spamLesson {
	rows, err := s.undoRows(ctx, s.d.Store.R, `user_id = ? AND command_id = ?`, userID, commandID)
	if err != nil {
		return nil
	}
	isSpam := map[string]bool{}
	spam := func(ids []string) bool {
		for _, id := range ids {
			v, ok := isSpam[id]
			if !ok {
				f, err := s.loadFolder(ctx, s.d.Store.R, userID, id)
				v = err == nil && f.Role == "spam"
				isSpam[id] = v
			}
			if v {
				return true
			}
		}
		return false
	}
	emails := map[bool][]string{}
	for _, r := range rows {
		was, is := spam(r.before), spam(r.after)
		if was == is {
			continue
		}
		m, err := s.loadMessage(ctx, s.d.Store.R, userID, r.messageID)
		if err != nil || m.Outgoing || m.Draft || m.FromEmail == "" {
			continue
		}
		emails[is] = append(emails[is], lower(m.FromEmail))
	}
	var out []spamLesson
	for _, notSpam := range []bool{true, false} {
		if e := uniq(emails[notSpam]); len(e) > 0 {
			out = append(out, spamLesson{cmd: cmd, emails: e, notSpam: notSpam})
		}
	}
	return out
}
