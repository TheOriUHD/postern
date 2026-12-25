package mail

import (
	"context"
	"net/http"
	"strings"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/phish"
	"postern/hub/internal/store"
)

// Senders (docs/dev/DIRECT-MODE.md §5) are the per-sender decisions the Hub
// owns: VIP, blocked, remote images and the Screener decision. Contact
// statistics (message counts, "known") stay local to each engine in
// mail_contacts.

const entSender = "sender"

type senderRow struct {
	Email                     string
	VIP, Blocked, AllowImages bool
	Screening                 string
	NotSpam                   bool
	UpdatedAt                 string
}

func (r *senderRow) empty() bool {
	return !r.VIP && !r.Blocked && !r.AllowImages && (r.Screening == "" || r.Screening == "none") && !r.NotSpam
}

func (r *senderRow) same(o *senderRow) bool {
	return r.VIP == o.VIP && r.Blocked == o.Blocked && r.AllowImages == o.AllowImages && r.screening() == o.screening() && r.NotSpam == o.NotSpam
}

func (r *senderRow) screening() string {
	if r.Screening == "" {
		return "none"
	}
	return r.Screening
}

func (r *senderRow) api() mailapi.Sender {
	return mailapi.Sender{ID: SenderID(r.Email), Email: r.Email, VIP: r.VIP, Blocked: r.Blocked, AllowImages: r.AllowImages,
		Screening: r.screening(), NotSpam: r.NotSpam, UpdatedAt: r.UpdatedAt}
}

func validScreening(v string) bool {
	switch v {
	case "allowed", "blocked", "pending", "none":
		return true
	}
	return false
}

func (s *Service) querySenders(ctx context.Context, q querier, where string, args ...any) ([]*senderRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT email, vip, blocked, allow_images, screening, not_spam, updated_at FROM mail_senders WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*senderRow
	for rows.Next() {
		var r senderRow
		if err := rows.Scan(&r.Email, &r.VIP, &r.Blocked, &r.AllowImages, &r.Screening, &r.NotSpam, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, &r)
	}
	return out, rows.Err()
}

func (s *Service) loadSenders(ctx context.Context, q querier, userID string, emails []string) (map[string]*senderRow, error) {
	out := map[string]*senderRow{}
	var norm []string
	for _, e := range emails {
		if e = lower(e); e != "" {
			norm = append(norm, e)
		}
	}
	for _, ch := range chunks(uniq(norm), 400) {
		rs, err := s.querySenders(ctx, q, `user_id = ? AND email IN (`+placeholders(len(ch))+`)`, append([]any{userID}, anyArgs(ch)...)...)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			out[r.Email] = r
		}
	}
	return out, nil
}

func (s *Service) listSenders(ctx context.Context, q querier, userID string) ([]mailapi.Sender, error) {
	rs, err := s.querySenders(ctx, q, `user_id = ? ORDER BY email`, userID)
	if err != nil {
		return nil, err
	}
	out := make([]mailapi.Sender, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.api())
	}
	return out, nil
}

// writeSender stores r (deleting the row when no decision is left) and
// emits the sender change plus the contact carrying its flags.
func (s *Service) writeSender(ctx context.Context, tx *store.Tx, userID string, r *senderRow) error {
	r.Email = lower(r.Email)
	if r.Email == "" {
		return nil
	}
	if r.UpdatedAt == "" {
		r.UpdatedAt = store.FormatTime(s.nowUTC())
	}
	if r.empty() {
		res, err := tx.Exec(`DELETE FROM mail_senders WHERE user_id = ? AND email = ?`, userID, r.Email)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			if err := s.d.Changes.Delete(tx, userID, entSender, SenderID(r.Email)); err != nil {
				return err
			}
		}
	} else {
		if _, err := tx.Exec(`INSERT INTO mail_senders(user_id, email, id, vip, blocked, allow_images, screening, not_spam, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT(user_id, email) DO UPDATE SET vip = excluded.vip, blocked = excluded.blocked,
			allow_images = excluded.allow_images, screening = excluded.screening, not_spam = excluded.not_spam, updated_at = excluded.updated_at`,
			userID, r.Email, SenderID(r.Email), b2i(r.VIP), b2i(r.Blocked), b2i(r.AllowImages), r.screening(), b2i(r.NotSpam), r.UpdatedAt); err != nil {
			return err
		}
		if err := s.d.Changes.Upsert(tx, userID, entSender, SenderID(r.Email), r.api()); err != nil {
			return err
		}
	}
	return s.emitContactOf(ctx, tx, userID, r.Email)
}

// emitContactOf emits the contact that has email (its flags come from senders).
func (s *Service) emitContactOf(ctx context.Context, tx *store.Tx, userID, email string) error {
	var id string
	err := tx.QueryRowContext(ctx, `SELECT contact_id FROM mail_contact_emails WHERE user_id = ? AND email = ?`, userID, email).Scan(&id)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	c, err := s.loadContact(ctx, tx, userID, id)
	if err != nil {
		return err
	}
	return s.d.Changes.Upsert(tx, userID, entContact, c.ID, c)
}

// applySenderUpdate validates and applies a SenderUpdate inside tx: the
// sender is written and emitted, the sender's threads are recomputed and
// (Hub) a screener decision releases the sender's held messages.
func (s *Service) applySenderUpdate(ctx context.Context, tx *store.Tx, userID string, u mailapi.SenderUpdate) (*senderRow, error) {
	email := lower(u.Email)
	if isDomainKey(email) {
		// A whole domain ("@amazon.de"): only "always load images" applies.
		if u.VIP != nil || u.Blocked != nil || u.Screening != nil || u.NotSpam != nil {
			return nil, badCmd("Only images can be allowed for a whole domain")
		}
		if phish.Freemail(phish.Registrable(email[1:])) {
			return nil, badCmd("Images can't be allowed for a whole public mail service")
		}
	} else if email == "" || !validEmail(email) {
		return nil, badCmd("A valid email is required")
	}
	if u.Screening != nil && !validScreening(*u.Screening) {
		return nil, badCmd(`screening must be "allowed", "blocked", "pending" or "none"`)
	}
	cur, err := s.loadSenders(ctx, tx, userID, []string{email})
	if err != nil {
		return nil, err
	}
	r := cur[email]
	if r == nil {
		r = &senderRow{Email: email, Screening: "none"}
	}
	before := *r
	if u.VIP != nil {
		r.VIP = *u.VIP
	}
	if u.Blocked != nil {
		r.Blocked = *u.Blocked
	}
	if u.AllowImages != nil {
		r.AllowImages = *u.AllowImages
	}
	if u.Screening != nil {
		r.Screening = *u.Screening
	}
	if u.NotSpam != nil {
		r.NotSpam = *u.NotSpam
	}
	if r.Blocked {
		r.NotSpam = false
	}
	if r.same(&before) {
		if r.UpdatedAt == "" {
			r.UpdatedAt = store.FormatTime(s.nowUTC())
		}
		return r, nil
	}
	r.UpdatedAt = ""
	if err := s.writeSender(ctx, tx, userID, r); err != nil {
		return nil, err
	}
	if err := s.afterSenderChange(ctx, tx, userID, &before, r); err != nil {
		return nil, err
	}
	return r, nil
}

// afterSenderChange recomputes the sender's threads; on the Hub a screener
// decision also clears the screened marks of the sender's messages.
func (s *Service) afterSenderChange(ctx context.Context, tx *store.Tx, userID string, before, after *senderRow) error {
	if !s.client() && before.screening() != after.screening() && (after.screening() == "allowed" || after.screening() == "blocked") {
		if err := s.clearScreenedFrom(ctx, tx, userID, after.Email); err != nil {
			return err
		}
	}
	if before.VIP != after.VIP || before.screening() != after.screening() || before.Blocked != after.Blocked {
		return s.touchSenderThreads(ctx, tx, userID, []string{after.Email})
	}
	return nil
}

// replaceSender stores a sender exactly as given (mirrored from the Hub or
// the Hub's answer to PutSender).
func (s *Service) replaceSender(ctx context.Context, tx *store.Tx, userID string, in mailapi.Sender) error {
	r := &senderRow{Email: lower(in.Email), VIP: in.VIP, Blocked: in.Blocked, AllowImages: in.AllowImages, Screening: in.Screening,
		NotSpam: in.NotSpam, UpdatedAt: in.UpdatedAt}
	if r.Email == "" {
		return nil
	}
	if !validScreening(r.screening()) {
		r.Screening = "none"
	}
	cur, err := s.loadSenders(ctx, tx, userID, []string{r.Email})
	if err != nil {
		return err
	}
	before := cur[r.Email]
	if before == nil {
		before = &senderRow{Email: r.Email, Screening: "none"}
		if r.empty() {
			return nil
		}
	} else if before.same(r) {
		return nil
	}
	if err := s.writeSender(ctx, tx, userID, r); err != nil {
		return err
	}
	return s.afterSenderChange(ctx, tx, userID, before, r)
}

// ─── HTTP (Hub) ───

func (s *Service) hListSenders(w http.ResponseWriter, r *http.Request) error {
	out, err := s.listSenders(r.Context(), s.d.Store.R, httpx.MustPrincipal(r).UserID)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]any{"senders": out})
}

func (s *Service) hPostSender(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in mailapi.SenderUpdate
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	var out *senderRow
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		var err error
		out, err = s.applySenderUpdate(r.Context(), tx, p.UserID, in)
		return err
	})
	if err != nil {
		if ce, ok := err.(*cmdError); ok {
			return httpx.BadRequest("%s", ce.msg)
		}
		return err
	}
	return httpx.OK(w, out.api())
}

var _ = strings.TrimSpace
