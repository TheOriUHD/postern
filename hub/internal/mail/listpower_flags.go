package mail

import (
	"context"
	"strings"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// isFlagWithOptions reports a thread.flag that touches state the Hub owns
// (colour, due date, or clearing both): a device engine sends it to the Hub's
// marks first (execControlCommand).
func isFlagWithOptions(c mailapi.Command) bool {
	return c.Type == "thread.flag" && (c.Color.Set || c.DueAt.Set || (c.Flagged != nil && !*c.Flagged))
}

// flagMail is the mail side of thread.flag: it flags or unflags the messages
// and keeps the $MailFlagBit keywords of the flagged ones in step with the
// colour. msgs are the messages of c.ThreadIDs.
func (s *Service) flagMail(ctx context.Context, tx *store.Tx, userID string, c mailapi.Command, msgs []*msgRow) error {
	flagged, err := needBool(c.Flagged, "flagged")
	if err != nil {
		return err
	}
	already := filter(msgs, func(m *msgRow) bool { return m.Flagged })
	target := already
	if flagged {
		byThread := map[string]bool{}
		for _, m := range already {
			byThread[m.ThreadID] = true
		}
		var latest []*msgRow
		for _, m := range latestByThread(msgs) {
			if !byThread[m.ThreadID] {
				latest = append(latest, m)
			}
		}
		if len(latest) > 0 {
			if target, err = s.withCopies(ctx, tx, userID, latest); err != nil {
				return err
			}
		} else {
			target = nil
		}
	}
	switch {
	case !flagged || (c.Color.Set && c.Color.V == nil):
		if err := s.setFlagKeywords(ctx, tx, userID, c.ID, already, -1); err != nil {
			return err
		}
	case c.Color.Set:
		both := append(append([]*msgRow(nil), already...), target...)
		if err := s.setFlagKeywords(ctx, tx, userID, c.ID, both, *c.Color.V); err != nil {
			return err
		}
	}
	if err := s.applyToMessages(ctx, tx, userID, c.ID, target, provider.OpSetFlagged, opParams{Value: flagged}); err != nil {
		return err
	}
	if c.Color.Set || c.DueAt.Set {
		// Idempotent changes (only a colour) still confirm the threads.
		_, err = s.touchThreads(ctx, tx, userID, c.ThreadIDs, nil)
	}
	return err
}

// setFlagKeywords makes the flagged messages carry the $MailFlagBit keywords
// of colour (-1: none), locally and at the provider (a provider without
// keywords keeps the colour in the Hub's marks only).
func (s *Service) setFlagKeywords(ctx context.Context, tx *store.Tx, userID, commandID string, msgs []*msgRow, color int) error {
	type opKey struct {
		mailbox, keyword string
		add              bool
	}
	ids := map[opKey][]string{}
	var order []opKey
	seen := map[string]bool{}
	now := store.FormatTime(s.nowUTC())
	for _, m := range msgs {
		if seen[m.ID] || m.Deleting {
			continue
		}
		seen[m.ID] = true
		var add, remove []string
		if color < 0 {
			for _, k := range m.Keywords {
				for _, b := range flagBitKeywords {
					if strings.EqualFold(k, b) {
						remove = append(remove, k)
					}
				}
			}
		} else {
			add, remove = flagKeywordsFor(m.Keywords, color)
		}
		if len(add) == 0 && len(remove) == 0 {
			continue
		}
		kept := make([]string, 0, len(m.Keywords)+len(add))
		for _, k := range m.Keywords {
			drop := false
			for _, r := range remove {
				drop = drop || k == r
			}
			if !drop {
				kept = append(kept, k)
			}
		}
		m.Keywords = append(kept, add...)
		if _, err := tx.Exec(`UPDATE mail_messages SET keywords = ?, updated_at = ? WHERE id = ?`, jsonString(m.Keywords), now, m.ID); err != nil {
			return err
		}
		for _, kw := range add {
			k := opKey{m.MailboxID, kw, true}
			if _, ok := ids[k]; !ok {
				order = append(order, k)
			}
			ids[k] = append(ids[k], m.ID)
		}
		for _, kw := range remove {
			k := opKey{m.MailboxID, kw, false}
			if _, ok := ids[k]; !ok {
				order = append(order, k)
			}
			ids[k] = append(ids[k], m.ID)
		}
	}
	for _, k := range order {
		for _, ch := range chunks(ids[k], 500) {
			op := pendingOp{payload: opPayload{Kind: opRemoteTag, MessageIDs: ch, Value: k.add, RemoteKind: "keyword", Remote: k.keyword}}
			if err := s.enqueueOps(ctx, tx, userID, k.mailbox, commandID, []pendingOp{op}); err != nil {
				return err
			}
		}
	}
	return nil
}

// moveMessages is message.move: the messages go into the folder (in another
// mailbox they are copied there and the originals trashed, as for threads).
func (s *Service) moveMessages(ctx context.Context, tx *store.Tx, userID string, c mailapi.Command, msgs []*msgRow) (any, error) {
	if c.FolderID == "" {
		return nil, badCmd("folderId is required")
	}
	f, err := s.loadFolder(ctx, tx, userID, c.FolderID)
	if err != nil {
		return nil, notFoundCmd("Folder")
	}
	if !f.Selectable {
		return nil, badCmd("Mail can't be moved into this folder")
	}
	inMailbox := filter(msgs, func(m *msgRow) bool { return m.MailboxID == f.MailboxID && !m.Draft })
	other := filter(msgs, func(m *msgRow) bool { return m.MailboxID != f.MailboxID && !m.Draft })
	if len(inMailbox) == 0 && len(other) == 0 {
		return nil, badCmd("There's nothing to move")
	}
	if len(other) > 0 {
		ids := make([]string, len(other))
		for i, m := range other {
			ids[i] = m.ID
		}
		folderID := f.ID
		tx.OnCommit(func() {
			s.bgWG.Add(1)
			go func() {
				defer s.bgWG.Done()
				s.crossMove(s.background(context.Background()), userID, ids, folderID)
			}()
		})
	}
	if len(inMailbox) > 0 {
		if err := s.applyToMessages(ctx, tx, userID, c.ID, inMailbox, provider.OpMove, opParams{TargetFolderID: f.ID}); err != nil {
			return nil, err
		}
	}
	if len(other) > 0 {
		return map[string]any{"crossMailbox": len(other)}, nil
	}
	return nil, nil
}

// emptyView is view.empty: it permanently deletes every message in Trash or
// Spam (of one mailbox when the list is filtered to it). data.count is the
// number of conversations deleted.
func (s *Service) emptyView(ctx context.Context, tx *store.Tx, userID string, c mailapi.Command) (any, error) {
	col := ""
	switch c.View {
	case "trash":
		col = "m.in_trash"
	case "spam":
		col = "m.in_spam"
	default:
		return nil, badCmd("view must be trash or spam")
	}
	where := `+m.user_id = ? AND ` + col + ` = 1 AND m.deleting = 0`
	args := []any{userID}
	mbx, err := s.filterMailboxes(ctx, userID, c.Space, c.Mailbox)
	if err != nil {
		return nil, notFoundCmd("Mailbox")
	}
	if mbx != nil {
		if len(mbx) == 0 {
			return map[string]any{"count": 0}, nil
		}
		where += ` AND m.mailbox_id IN (` + placeholders(len(mbx)) + `)`
		args = append(args, anyArgs(mbx)...)
	}
	msgs, err := s.loadMessagesLite(ctx, tx, where, args...)
	if err != nil {
		return nil, err
	}
	threads := map[string]bool{}
	for _, m := range msgs {
		threads[m.ThreadID] = true
	}
	if err := s.applyToMessages(ctx, tx, userID, c.ID, msgs, provider.OpDelete, opParams{}); err != nil {
		return nil, err
	}
	return map[string]any{"count": len(threads)}, nil
}

var subjectPrefixes = []string{"re:", "fwd:", "fw:", "aw:", "wg:", "sv:", "antw:"}

// subjectSortKey is the subject as lists sort it: lower case, without leading
// Re:/Fwd:/Fw:/AW:/WG:/SV:/Antw: (repeated).
func subjectSortKey(subject string) string {
	s := strings.ToLower(strings.TrimSpace(subject))
	for again := true; again; {
		again = false
		for _, p := range subjectPrefixes {
			if strings.HasPrefix(s, p) {
				s, again = strings.TrimSpace(s[len(p):]), true
				break
			}
		}
	}
	return s
}
