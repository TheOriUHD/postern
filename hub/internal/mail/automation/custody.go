package automation

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/mail/sanitize"
	"postern/hub/internal/store"
)

// The custody store (RULES-PLAN.md §3.3, docs/dev/rules/PHASE-B.md): copies
// of messages the Hub keeps for rules. A copy is vault-sealed, written to a
// temporary file that is fsynced, renamed and its directory synced, then
// read back and compared by SHA-256 before its row is committed. Rule jobs
// remove the source from the mailbox only after that row exists.

// custodyMeta describes where a kept message came from.
type custodyMeta struct {
	MailboxID, SourceMessageID, FolderID string
	Seen, Flagged, Answered              bool
	MessageIDHeader, Subject             string
	FromName, FromEmail, ReceivedAt      string
	RuleID, RuleName, OutboundID         string
}

type custodyRow struct {
	mailapi.RuleCustodyItem
	UserID, BlobPath, SHA256, SourceMessageID string
	Seen, Flagged, Answered                   bool
	OutboundID                                string
	// FinishedAt: when the rule job that used the copy finished (retention
	// counts from here); RestoringAt: a restore holds the lease (#6).
	FinishedAt, RestoringAt string
}

// custodyCols are the columns written on insert; custodySelect adds the
// state columns.
const custodyCols = `id, user_id, mailbox_id, kind, blob_path, sha256, size, source_message_id, original_folder_id, seen, flagged, answered,
	message_id_header, subject, from_name, from_email, received_at, rule_id, rule_name, outbound_id, created_at, restored_at`

const custodySelect = custodyCols + `, finished_at, restoring_at`

func scanCustody(sc interface{ Scan(...any) error }) (*custodyRow, error) {
	var c custodyRow
	var restored, finished, restoring sql.NullString
	if err := sc.Scan(&c.ID, &c.UserID, &c.MailboxID, &c.Kind, &c.BlobPath, &c.SHA256, &c.Size, &c.SourceMessageID, &c.OriginalFolderID,
		&c.Seen, &c.Flagged, &c.Answered, &c.MessageIDHeader, &c.Subject, &c.From.Name, &c.From.Email, &c.ReceivedAt, &c.RuleID,
		&c.RuleName, &c.OutboundID, &c.CreatedAt, &restored, &finished, &restoring); err != nil {
		return nil, err
	}
	c.RestoredAt, c.FinishedAt, c.RestoringAt = restored.String, finished.String, restoring.String
	return &c, nil
}

// custodyRel is the blob's path relative to the blob directory.
func custodyRel(userID, id string) string {
	shard := "00"
	if len(id) >= 2 {
		shard = id[len(id)-2:]
	}
	return filepath.Join("custody", userID, shard, id+".eml")
}

func (s *Service) blobDir() string { return s.d.Config.BlobDir() }

func custodyAAD(id string) string { return "rule-custody:" + id }

// saveCustody keeps raw as custody copy id (idempotent: saving the same id
// again rewrites the blob and keeps the row). It returns only after the
// copy is durable and verified.
func (s *Service) saveCustody(ctx context.Context, userID, id, kind string, raw []byte, meta custodyMeta) error {
	if len(raw) == 0 {
		return errors.New("custody: empty message")
	}
	sum := sha256.Sum256(raw)
	want := hex.EncodeToString(sum[:])
	sealed, err := s.d.Vault.Seal(ctx, userID, raw, custodyAAD(id))
	if err != nil {
		return fmt.Errorf("custody: seal: %w", err)
	}
	rel := custodyRel(userID, id)
	abs := filepath.Join(s.blobDir(), rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return err
	}
	if err := writeFileSync(abs, sealed); err != nil {
		return fmt.Errorf("custody: write: %w", err)
	}
	// Read back what is on disk and compare.
	if err := s.verifyCustodyBlob(ctx, userID, id, abs, want); err != nil {
		_ = os.Remove(abs)
		return err
	}
	now := store.FormatTime(s.now())
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO mail_custody(`+custodyCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)
			ON CONFLICT(id) DO UPDATE SET blob_path = excluded.blob_path, sha256 = excluded.sha256, size = excluded.size`,
			id, userID, meta.MailboxID, kind, rel, want, len(raw), meta.SourceMessageID, meta.FolderID, boolInt(meta.Seen), boolInt(meta.Flagged),
			boolInt(meta.Answered), meta.MessageIDHeader, clip(meta.Subject, 500), clip(meta.FromName, 200), meta.FromEmail, meta.ReceivedAt,
			meta.RuleID, meta.RuleName, meta.OutboundID, now)
		return err
	})
}

func (s *Service) verifyCustodyBlob(ctx context.Context, userID, id, abs, want string) error {
	b, err := os.ReadFile(abs)
	if err != nil {
		return fmt.Errorf("custody: read back: %w", err)
	}
	pt, err := s.d.Vault.Open(ctx, userID, b, custodyAAD(id))
	if err != nil {
		return fmt.Errorf("custody: read back: %w", err)
	}
	sum := sha256.Sum256(pt)
	if hex.EncodeToString(sum[:]) != want {
		return errors.New("custody: the copy read back differs from the message")
	}
	return nil
}

func (s *Service) loadCustody(ctx context.Context, q querier, userID, id string) (*custodyRow, error) {
	c, err := scanCustody(q.QueryRowContext(ctx, `SELECT `+custodySelect+` FROM mail_custody WHERE id = ? AND user_id = ?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, mailapi.ErrNotFound
	}
	return c, err
}

// readCustody returns the kept message, verified against its hash.
func (s *Service) readCustody(ctx context.Context, userID, id string) ([]byte, *custodyRow, error) {
	c, err := s.loadCustody(ctx, s.d.Store.R, userID, id)
	if err != nil {
		return nil, nil, err
	}
	b, err := os.ReadFile(filepath.Join(s.blobDir(), c.BlobPath))
	if err != nil {
		return nil, c, fmt.Errorf("custody: %w", err)
	}
	pt, err := s.d.Vault.Open(ctx, userID, b, custodyAAD(id))
	if err != nil {
		return nil, c, fmt.Errorf("custody: %w", err)
	}
	sum := sha256.Sum256(pt)
	if hex.EncodeToString(sum[:]) != c.SHA256 {
		return nil, c, errors.New("custody: the kept copy is damaged (hash mismatch)")
	}
	return pt, c, nil
}

// dropCustody deletes a copy (row first, then the blob).
func (s *Service) dropCustody(ctx context.Context, userID string, c *custodyRow) error {
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`DELETE FROM mail_custody WHERE id = ? AND user_id = ?`, c.ID, userID)
		return err
	})
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(s.blobDir(), c.BlobPath)); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Warn("custody: remove blob", "id", c.ID, "err", err)
	}
	return nil
}

// custodyInUse reports whether a rule job still needs the copy: it is not
// finished, or it bounced and waits for the user (Retry sends it again from
// the copy).
func (s *Service) custodyInUse(ctx context.Context, q querier, userID, id string) (string, bool) {
	var ob string
	err := q.QueryRowContext(ctx, `SELECT id FROM rule_outbound WHERE user_id = ? AND custody_id = ? AND `+custodyNeededSQL+` LIMIT 1`,
		userID, id).Scan(&ob)
	return ob, err == nil
}

// custodyNeededSQL: a rule_outbound row (no alias) that still needs its kept copy.
const custodyNeededSQL = `(stage != 'done' OR (bounce_at IS NOT NULL AND status = 'needs_attention'))`

// importCustody puts a kept message back into its mailbox (its original
// folder, else the inbox) with its flags and received date. A restore holds
// a lease (restoring_at) while it imports, so two clicks import once; the
// copy is marked restored only after the import succeeded. A failure
// releases the lease; a crash leaves it, and once it is older than
// restoreLease the worker resumes the restore (resumeRestores) or a new
// click takes it over (REVIEW-B #6).
func (s *Service) importCustody(ctx context.Context, userID, id string) (*custodyRow, error) {
	rm := s.ruleMailCore()
	if rm == nil {
		return nil, notImplemented("Restoring captured mail")
	}
	raw, c, err := s.readCustody(ctx, userID, id)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return nil, httpx.NotFound("Captured message")
		}
		return nil, httpx.Internal(err)
	}
	if c.RestoredAt != "" {
		return c, nil
	}
	now := s.now()
	nowS := store.FormatTime(now)
	claimed := false
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(`UPDATE mail_custody SET restoring_at = ? WHERE id = ? AND user_id = ? AND restored_at IS NULL
			AND (restoring_at IS NULL OR restoring_at < ?)`, nowS, id, userID, store.FormatTime(now.Add(-restoreLease)))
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
		cur, err := s.loadCustody(ctx, s.d.Store.R, userID, id)
		if err != nil {
			return nil, httpx.Internal(err)
		}
		if cur.RestoredAt != "" {
			return cur, nil
		}
		return nil, httpx.Conflict("This message is being put back right now. Try again in a moment.", nil)
	}
	done := func() (*custodyRow, error) {
		err := s.d.Store.Tx(context.WithoutCancel(ctx), func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE mail_custody SET restored_at = ?, restoring_at = NULL WHERE id = ? AND user_id = ?`, nowS, id, userID)
			return err
		})
		if err != nil {
			return nil, httpx.Internal(err)
		}
		c.RestoredAt, c.RestoringAt = nowS, ""
		return c, nil
	}
	if c.RestoringAt != "" && c.MessageIDHeader != "" {
		// An earlier restore was interrupted: it may have finished at the
		// provider. A message with this Message-ID in the mailbox is it.
		if ids, err := rm.MessagesByHeader(ctx, userID, c.MailboxID, c.MessageIDHeader); err == nil && len(ids) > 0 {
			return done()
		}
	}
	if h := s.hooks().BeforeImport; h != nil {
		if err := h(id); err != nil {
			return nil, httpx.Internal(err) // simulated crash: the lease stays
		}
	}
	opt := mailapi.ImportOptions{Seen: c.Seen, Flagged: c.Flagged, Answered: c.Answered}
	if t, err := store.ParseTime(c.ReceivedAt); err == nil {
		opt.Received = t
	}
	if err := rm.ImportMessage(ctx, userID, c.MailboxID, c.OriginalFolderID, raw, opt); err != nil {
		_ = s.d.Store.Tx(context.WithoutCancel(ctx), func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE mail_custody SET restoring_at = NULL WHERE id = ? AND user_id = ?`, id, userID)
			return err
		})
		if errors.Is(err, mailapi.ErrNotFound) {
			return nil, httpx.Conflict("The mailbox no longer exists. Download the message instead.", nil)
		}
		return nil, (&httpx.Error{Status: http.StatusBadGateway, Code: httpx.CodeProviderError,
			Message: "The mailbox didn't take the message back. The copy is still kept: try again, or download it."}).WithDetail(err)
	}
	return done()
}

// startResumeRestores runs resumeRestores in the background (once at a time).
func (s *Service) startResumeRestores(ctx context.Context) {
	s.rm.mu.Lock()
	if s.rm.restoring {
		s.rm.mu.Unlock()
		return
	}
	s.rm.restoring = true
	s.rm.mu.Unlock()
	s.rm.wg.Add(1)
	go func() {
		defer s.rm.wg.Done()
		defer func() {
			s.rm.mu.Lock()
			s.rm.restoring = false
			s.rm.mu.Unlock()
		}()
		s.resumeRestores(ctx)
	}()
}

// resumeRestores finishes restores a crash interrupted (their lease ran out)
// and returns how many it finished.
func (s *Service) resumeRestores(ctx context.Context) int {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id, user_id FROM mail_custody WHERE restoring_at IS NOT NULL AND restoring_at < ?
		AND restored_at IS NULL LIMIT 20`, store.FormatTime(s.now().Add(-restoreLease)))
	if err != nil {
		return 0
	}
	type pair struct{ id, user string }
	var ps []pair
	for rows.Next() {
		var p pair
		if rows.Scan(&p.id, &p.user) == nil {
			ps = append(ps, p)
		}
	}
	rows.Close()
	n := 0
	for _, p := range ps {
		if ctx.Err() != nil {
			break
		}
		if _, err := s.importCustody(ctx, p.user, p.id); err != nil {
			s.log.Warn("rules: resume an interrupted restore", "id", p.id, "err", err)
			continue
		}
		n++
	}
	return n
}

// restoreCustodyHook is Service.RestoreCustody (undo of an action that kept
// a custody copy). A copy still needed by a rule job is restored through
// the job (which also stops a pending send).
func (s *Service) restoreCustodyHook(ctx context.Context, userID, custodyID string) error {
	if ob, ok := s.custodyInUse(ctx, s.d.Store.R, userID, custodyID); ok {
		_, err := s.restoreOutbound(ctx, userID, ob)
		return err
	}
	var ob string
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT outbound_id FROM mail_custody WHERE id = ? AND user_id = ?`, custodyID, userID).Scan(&ob); err == nil && ob != "" {
		if _, err := s.restoreOutbound(ctx, userID, ob); err == nil {
			return nil
		} else if !errors.Is(err, mailapi.ErrNotFound) {
			return err
		}
	}
	_, err := s.importCustody(ctx, userID, custodyID)
	return err
}

// custodyExpiry is when a copy is deleted ("" = kept until deleted): the
// retention counted from when its rule job finished (not before it did; a
// job that may still need it, such as one in the bounce watch window, holds
// it longer).
func custodyExpiry(c *custodyRow, retentionDays int) string {
	if c.Kind == mailapi.CustodyCapture {
		return ""
	}
	base := c.FinishedAt
	if base == "" {
		base = c.CreatedAt
	}
	t, err := store.ParseTime(base)
	if err != nil {
		return ""
	}
	return store.FormatTime(t.AddDate(0, 0, retentionDays))
}

func (s *Service) custodyItem(c *custodyRow, retentionDays int) mailapi.RuleCustodyItem {
	it := c.RuleCustodyItem
	it.ExpiresAt = custodyExpiry(c, retentionDays)
	return it
}

// ─── HTTP ───

var custodyKinds = map[string]bool{mailapi.CustodyRedirectSource: true, mailapi.CustodyCapture: true, mailapi.CustodyDeleted: true, mailapi.CustodyOutgoing: true}

// handleListCaptured: GET /api/v1/rules/captured?kind=&mailboxId=&cursor=&limit=
// → {items: RuleCustodyItem[], nextCursor?}, newest first. Without kind, the
// originals kept for forwards ("outgoing") are left out.
func (s *Service) handleListCaptured(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	q := r.URL.Query()
	where := []string{"user_id = ?"}
	args := []any{p.UserID}
	if v := q.Get("kind"); v != "" {
		var kinds []any
		for _, k := range strings.Split(v, ",") {
			if !custodyKinds[k] {
				return httpx.BadRequest("Unknown kind %q", k)
			}
			kinds = append(kinds, k)
		}
		where, args = append(where, "kind IN ("+placeholders(len(kinds))+")"), append(args, kinds...)
	} else {
		where = append(where, "kind != 'outgoing'")
	}
	if v := q.Get("mailboxId"); v != "" {
		where, args = append(where, "mailbox_id = ?"), append(args, v)
	}
	if v := q.Get("cursor"); v != "" {
		at, id, ok := strings.Cut(v, "|")
		if !ok {
			return httpx.BadRequest("Invalid cursor")
		}
		where, args = append(where, "(created_at < ? OR (created_at = ? AND id < ?))"), append(args, at, at, id)
	}
	limit, err := pageLimit(q.Get("limit"))
	if err != nil {
		return err
	}
	st, err := s.ruleSettings(r.Context(), p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	rows, err := s.d.Store.R.QueryContext(r.Context(), `SELECT `+custodySelect+` FROM mail_custody WHERE `+strings.Join(where, " AND ")+
		` ORDER BY created_at DESC, id DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return httpx.Internal(err)
	}
	defer rows.Close()
	items := []mailapi.RuleCustodyItem{}
	var last *custodyRow
	for rows.Next() {
		c, err := scanCustody(rows)
		if err != nil {
			return httpx.Internal(err)
		}
		if len(items) == limit {
			out := map[string]any{"items": items, "nextCursor": last.CreatedAt + "|" + last.ID}
			return httpx.OK(w, out)
		}
		items = append(items, s.custodyItem(c, st.CustodyRetentionDays))
		last = c
	}
	if err := rows.Err(); err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, map[string]any{"items": items})
}

func pageLimit(v string) (int, error) {
	limit := activityDefaultLimit
	if v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return 0, httpx.BadRequest("Invalid limit")
		}
		limit = min(n, activityMaxLimit)
	}
	return limit, nil
}

// handleGetCaptured: GET /api/v1/rules/captured/{id} → RuleCustodyDetail.
func (s *Service) handleGetCaptured(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	raw, c, err := s.readCustody(r.Context(), p.UserID, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return httpx.NotFound("Captured message")
		}
		return httpx.Internal(err)
	}
	st, err := s.ruleSettings(r.Context(), p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	d := mailapi.RuleCustodyDetail{RuleCustodyItem: s.custodyItem(c, st.CustodyRetentionDays), To: []mailapi.Address{}, Cc: []mailapi.Address{},
		Attachments: []mailapi.RuleCustodyAttachment{}}
	if parsed, err := mailmime.Parse(raw); err == nil {
		d.To, d.Cc = addressList(parsed.Headers.Get("To")), addressList(parsed.Headers.Get("Cc"))
		d.Text = parsed.Text
		if d.Text == "" && parsed.HTML != "" {
			d.Text = mailmime.HTMLToText(parsed.HTML)
		}
		if parsed.HTML != "" {
			d.HTML = sanitize.HTML(parsed.HTML, sanitize.Options{}).HTML
		}
		for _, a := range parsed.Attachments {
			d.Attachments = append(d.Attachments, mailapi.RuleCustodyAttachment{Filename: a.Filename, ContentType: a.ContentType, Size: a.Size})
		}
	}
	return httpx.OK(w, d)
}

func addressList(v string) []mailapi.Address {
	out := []mailapi.Address{}
	if strings.TrimSpace(v) == "" {
		return out
	}
	list, err := mail.ParseAddressList(v)
	if err != nil {
		return out
	}
	for _, a := range list {
		out = append(out, mailapi.Address{Name: a.Name, Email: strings.ToLower(a.Address)})
	}
	return out
}

// handleCapturedEML: GET /api/v1/rules/captured/{id}/eml → the original message.
func (s *Service) handleCapturedEML(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	raw, c, err := s.readCustody(r.Context(), p.UserID, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return httpx.NotFound("Captured message")
		}
		return httpx.Internal(err)
	}
	writeEML(w, c.Subject, raw)
	return nil
}

func writeEML(w http.ResponseWriter, subject string, raw []byte) {
	name := emlFilename(subject)
	h := w.Header()
	h.Set("Content-Type", "message/rfc822")
	h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("Cache-Control", "private, no-store")
	_, _ = w.Write(raw)
}

func emlFilename(subject string) string {
	var b strings.Builder
	for _, r := range subject {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.', r == ' ':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
		if b.Len() >= 80 {
			break
		}
	}
	name := strings.TrimSpace(b.String())
	if name == "" {
		name = "message"
	}
	return name + ".eml"
}

// handleRestoreCaptured: POST /api/v1/rules/captured/{id}/restore → RuleCustodyItem.
func (s *Service) handleRestoreCaptured(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	id := r.PathValue("id")
	if _, err := s.loadCustody(r.Context(), s.d.Store.R, p.UserID, id); err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return httpx.NotFound("Captured message")
		}
		return httpx.Internal(err)
	}
	if err := s.restoreCustodyHook(r.Context(), p.UserID, id); err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return he
		}
		return httpx.Internal(err)
	}
	c, err := s.loadCustody(r.Context(), s.d.Store.R, p.UserID, id)
	if err != nil {
		return httpx.Internal(err)
	}
	st, _ := s.ruleSettings(r.Context(), p.UserID)
	return httpx.OK(w, s.custodyItem(c, st.CustodyRetentionDays))
}

// handleDeleteCaptured: DELETE /api/v1/rules/captured/{id} → 204. A copy a
// queued rule mail still needs is refused (409).
func (s *Service) handleDeleteCaptured(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	c, err := s.loadCustody(r.Context(), s.d.Store.R, p.UserID, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return httpx.NotFound("Captured message")
		}
		return httpx.Internal(err)
	}
	if _, busy := s.custodyInUse(r.Context(), s.d.Store.R, p.UserID, c.ID); busy {
		return httpx.Conflict("A queued rule mail still needs this copy. Restore it or let it send first.", nil)
	}
	if err := s.dropCustody(r.Context(), p.UserID, c); err != nil {
		return httpx.Internal(err)
	}
	return httpx.NoContent(w)
}

// pruneCustody deletes copies past each user's retention, user by user
// (REVIEW-B #14). Captures are kept until deleted. A copy expires
// custodyRetentionDays after its rule job finished, and never while a job
// may still need it (custodyRetainedSQL): unfinished, bounced and waiting
// for the user, sent within the bounce watch window, or being restored.
// The query returns only copies that are due, so copies that must be kept
// can never crowd out younger ones that expired.
func (s *Service) pruneCustody(ctx context.Context) {
	def := mailapi.DefaultRuleSettings().CustodyRetentionDays
	retention := map[string]int{}
	if rows, err := s.d.Store.R.QueryContext(ctx, `SELECT user_id, settings FROM rule_settings`); err == nil {
		for rows.Next() {
			var uid, raw string
			if rows.Scan(&uid, &raw) == nil {
				st := mailapi.DefaultRuleSettings()
				if jsonUnmarshal(raw, &st) == nil && st.CustodyRetentionDays > 0 {
					retention[uid] = st.CustodyRetentionDays
				}
			}
		}
		rows.Close()
	}
	users, err := queryStrings(ctx, s.d.Store.R, `SELECT DISTINCT user_id FROM mail_custody`)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("rules: prune custody", "err", err)
		}
		return
	}
	now := s.now()
	bounceSince := store.FormatTime(now.AddDate(0, 0, -bounceWatchDays))
	for _, uid := range users {
		days := def
		if d, ok := retention[uid]; ok {
			days = d
		}
		cut := store.FormatTime(now.AddDate(0, 0, -days))
		for ctx.Err() == nil {
			rows, err := s.d.Store.R.QueryContext(ctx, `SELECT `+custodySelect+` FROM mail_custody c WHERE c.user_id = ? AND c.kind != 'capture'
				AND COALESCE(c.finished_at, c.created_at) < ? AND c.restoring_at IS NULL
				AND NOT EXISTS (SELECT 1 FROM rule_outbound o WHERE o.user_id = c.user_id AND o.custody_id = c.id
					AND (o.stage != 'done' OR (o.bounce_at IS NOT NULL AND o.status = 'needs_attention') OR o.sent_at >= ?))
				ORDER BY c.created_at, c.id LIMIT 500`, uid, cut, bounceSince)
			if err != nil {
				if ctx.Err() == nil {
					s.log.Warn("rules: prune custody", "err", err)
				}
				return
			}
			var expired []*custodyRow
			for rows.Next() {
				if c, err := scanCustody(rows); err == nil {
					expired = append(expired, c)
				}
			}
			rows.Close()
			dropped := 0
			for _, c := range expired {
				if err := s.dropCustody(ctx, c.UserID, c); err != nil {
					s.log.Warn("rules: prune custody", "id", c.ID, "err", err)
					continue
				}
				dropped++
			}
			if len(expired) < 500 || dropped == 0 {
				break
			}
		}
	}
}

func queryStrings(ctx context.Context, q interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// writeFileSync writes data to path atomically and durably (the temporary
// file is synced before the rename, the directory after it).
func writeFileSync(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	return nil
}

func notImplemented(what string) *httpx.Error {
	return httpx.E(http.StatusNotImplemented, httpx.CodeNotImplemented, what+" is not available on this Hub yet")
}
