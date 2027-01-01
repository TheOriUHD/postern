package mail

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/store"
)

// Copies of one message (delivered to several mailboxes, in several folders,
// the own Sent copy and the one a list sends back) are shown and handled as
// one. The Message-ID alone doesn't say so: form mailers, scanners and
// scripts reuse theirs, and hiding the second of two different mails would
// lose it for the person. So copies also agree on sender, subject and date,
// with room for what lists and gateways rewrite.

// copyDateWindow is how far the Date of two copies may differ.
const copyDateWindow = 5 * time.Minute

// copySubject is a subject as copies are compared: without reply prefixes and
// leading "[list]" tags, lower case, single spaces.
func copySubject(s string) string {
	for {
		s = subjectSortKey(s)
		if !strings.HasPrefix(s, "[") {
			break
		}
		i := strings.IndexByte(s, ']')
		if i < 0 {
			break
		}
		s = s[i+1:]
	}
	return strings.Join(strings.Fields(s), " ")
}

func sameCopySubject(a, b string) bool {
	a, b = copySubject(a), copySubject(b)
	if a == b {
		return true
	}
	if len(a) < len(b) {
		a, b = b, a
	}
	// A gateway's marker in front ("EXTERNAL: …", "*** SPAM *** …").
	if b == "" || !strings.HasSuffix(a, " "+b) {
		return false
	}
	mark := strings.TrimSpace(strings.TrimSuffix(a, b))
	return strings.HasSuffix(mark, ":") || strings.HasSuffix(mark, "*") || strings.HasSuffix(mark, "]")
}

func sameCopySender(a, b *msgRow) bool {
	if strings.EqualFold(a.FromEmail, b.FromEmail) {
		return true
	}
	// A list that rewrites From (DMARC): "Ann via Team" <team@list>.
	via := func(m *msgRow) bool {
		return m.ListID != "" && strings.Contains(strings.ToLower(m.FromName), " via ")
	}
	return via(a) || via(b)
}

func sameCopyDate(a, b string) bool {
	if a == b {
		return true
	}
	ta, errA := store.ParseTime(a)
	tb, errB := store.ParseTime(b)
	if errA != nil || errB != nil {
		return false
	}
	d := ta.Sub(tb)
	return d <= copyDateWindow && d >= -copyDateWindow
}

// sameMail reports that two rows with one Message-ID are copies of one mail.
func sameMail(a, b *msgRow) bool {
	// A draft keeps its Message-ID while it is rewritten.
	if a.Draft || b.Draft {
		return true
	}
	return sameCopySubject(a.Subject, b.Subject) && sameCopyDate(a.Date, b.Date) && sameCopySender(a, b)
}

// copyKeys maps each message id to the key of the mail it is a copy of.
func copyKeys(msgs []*msgRow) map[string]string {
	sorted := append([]*msgRow(nil), msgs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].N < sorted[j].N })
	out := make(map[string]string, len(msgs))
	mails := map[string][]*msgRow{} // by Message-ID: the first copy of each mail
	for _, m := range sorted {
		id := normMsgID(m.MessageIDHeader)
		if id == "" {
			out[m.ID] = "i:" + m.ID
			continue
		}
		found := -1
		for i, first := range mails[id] {
			if sameMail(first, m) {
				found = i
				break
			}
		}
		if found < 0 {
			found = len(mails[id])
			mails[id] = append(mails[id], m)
		}
		out[m.ID] = "m:" + id + "\x00" + strconv.Itoa(found)
	}
	return out
}

// ─── healing what was stored before ───

// healCopies recomputes, once, the conversations that counted different mails
// with one Message-ID as one. Nothing is downloaded or deleted: the rows were
// always there, only the views of them were merged.
const healCopiesName = "copies"

const healBatch = 100

func (s *Service) healCopies(ctx context.Context) error {
	var done int
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT 1 FROM mail_heal WHERE name = ?`, healCopiesName).Scan(&done)
	if err == nil || !isNoRows(err) {
		return err
	}
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT DISTINCT m.user_id, m.thread_id FROM mail_messages m
		JOIN (SELECT user_id, message_id_header FROM mail_messages WHERE message_id_header != ''
			GROUP BY user_id, message_id_header
			HAVING COUNT(*) > 1 AND (MIN(subject) != MAX(subject) OR MIN(from_email) != MAX(from_email) OR MIN(date) != MAX(date))) d
		ON d.user_id = m.user_id AND d.message_id_header = m.message_id_header
		ORDER BY m.user_id, m.thread_id`)
	if err != nil {
		return err
	}
	byUser := map[string][]string{}
	for rows.Next() {
		var u, t string
		if err := rows.Scan(&u, &t); err != nil {
			rows.Close()
			return err
		}
		byUser[u] = append(byUser[u], t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for user, threads := range byUser {
		screener := s.prefs(ctx, user).Screener
		for _, part := range chunks(threads, healBatch) {
			if err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
				res, err := s.recomputeThreads(ctx, tx, user, part, screener)
				if err != nil {
					return err
				}
				return s.emitRecomputedChanged(ctx, tx, user, res, nil)
			}); err != nil {
				return err
			}
		}
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT OR IGNORE INTO mail_heal(name, done_at) VALUES (?, ?)`, healCopiesName, store.Now())
		return err
	})
}
