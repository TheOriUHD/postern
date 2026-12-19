package mail

import (
	"bytes"
	"context"
	"strings"
	"time"

	"postern/hub/internal/ids"
	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// reportPhishing is thread.reportPhishing: the threads move to spam like
// thread.spam. A Microsoft (Graph) mailbox reports them to Microsoft on the
// way (OpSpam with Value, see providers/microsoft); for the others the newest
// message of each thread is forwarded as an attachment to the user's
// phishingReportAddress, when they set one. data: {reported, forwarded}.
func (s *Service) reportPhishing(ctx context.Context, tx *store.Tx, userID string, c mailapi.Command) (any, error) {
	msgs, err := s.threadMessages(ctx, tx, userID, c.ThreadIDs)
	if err != nil {
		return nil, err
	}
	target := filter(msgs, func(m *msgRow) bool { return !m.Draft && !m.Outgoing })
	if len(target) == 0 {
		return map[string]int{"reported": 0, "forwarded": 0}, nil
	}
	if err := s.applyToMessages(ctx, tx, userID, c.ID, filter(target, func(m *msgRow) bool { return !m.InSpam }),
		provider.OpSpam, opParams{Value: true}); err != nil {
		return nil, err
	}
	addr := ""
	s.accountSetting(ctx, userID, "phishingReportAddress", &addr)
	addr = strings.TrimSpace(addr)
	reported, forward := 0, []*msgRow{}
	kinds := map[string]string{}
	for _, m := range latestByThread(target) {
		kind, ok := kinds[m.MailboxID]
		if !ok {
			if mb, err := s.loadMailbox(ctx, tx, userID, m.MailboxID); err == nil {
				kind = mb.Provider
			}
			kinds[m.MailboxID] = kind
		}
		switch {
		case kind == string(provider.KindMicrosoft):
			reported++
		case addr != "":
			reported++
			forward = append(forward, m)
		}
	}
	if len(forward) > 0 {
		tx.OnCommit(func() {
			s.bgWG.Add(1)
			go func() {
				defer s.bgWG.Done()
				bctx, cancel := context.WithTimeout(s.background(context.Background()), 3*time.Minute)
				defer cancel()
				for _, m := range forward {
					if err := s.forwardPhishReport(bctx, userID, m, addr); err != nil {
						s.log.Warn("forward phishing report", "msg", m.ID, "err", err)
					}
				}
			}()
		})
	}
	return map[string]int{"reported": reported, "forwarded": len(forward)}, nil
}

// forwardPhishReport sends m, unchanged, as a message/rfc822 attachment to
// addr from the mailbox it arrived at.
func (s *Service) forwardPhishReport(ctx context.Context, userID string, m *msgRow, addr string) error {
	raw, _, err := s.rawMessage(ctx, userID, m.ID)
	if err != nil {
		return err
	}
	mb, err := s.loadMailbox(ctx, s.d.Store.R, userID, m.MailboxID)
	if err != nil {
		return err
	}
	from := mailapi.Address{Name: mb.DisplayName, Email: mb.Email}
	domain := mb.Email[strings.LastIndexByte(mb.Email, '@')+1:]
	subject := "Phishing report"
	if m.Subject != "" {
		subject += ": " + m.Subject
	}
	out, err := mimebuild.Build(&mimebuild.Message{
		From:      from,
		To:        []mailapi.Address{{Email: addr}},
		Subject:   subject,
		Date:      s.nowUTC(),
		MessageID: strings.ToLower(ids.New("rpt")) + "@" + domain,
		Headers:   [][2]string{{"Auto-Submitted", "auto-generated"}},
		Text:      "This message was reported as phishing. The original is attached unchanged.\n",
		Attachments: []mimebuild.Part{{Filename: "reported-message.eml", ContentType: "message/rfc822",
			Data: crlf(raw)}},
	})
	if err != nil {
		return err
	}
	return s.WithAdapter(ctx, userID, m.MailboxID, func(a provider.Adapter, _ provider.Caps) error {
		_, err := a.Send(ctx, provider.OutgoingMessage{From: from, Recipients: []string{addr}, Raw: out})
		return err
	})
}

// crlf turns bare LF line ends into CRLF.
func crlf(b []byte) []byte {
	if bytes.Count(b, []byte("\n")) == bytes.Count(b, []byte("\r\n")) {
		return b
	}
	return bytes.ReplaceAll(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))
}
