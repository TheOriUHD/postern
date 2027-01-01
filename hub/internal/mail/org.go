package mail

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/query"
	"postern/hub/internal/mail/sanitize"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)

func validColor(c string) bool { return c == "" || hexColor.MatchString(c) }

// slugify turns a tag name into an IMAP-keyword-safe slug.
func slugify(name string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(strings.ToLower(strings.TrimSpace(name))) {
		switch {
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '_' || r == '/' || r == '.':
			if s := b.String(); s != "" && !strings.HasSuffix(s, "-") {
				b.WriteByte('-')
			}
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = "tag"
	}
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

// ─── identities ───

const identityCols = `id, mailbox_id, email, name, signature_html, reply_to, is_default, sort_order,
	signatures, signature_new, signature_reply, signature_placement, delegation, compose_font, compose_font_size`

func scanIdentities(ctx context.Context, q querier, where string, args ...any) ([]mailapi.Identity, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+identityCols+` FROM mail_identities WHERE `+where+` ORDER BY sort_order, created_at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []mailapi.Identity{}
	for rows.Next() {
		var i mailapi.Identity
		var sigs string
		if err := rows.Scan(&i.ID, &i.MailboxID, &i.Email, &i.Name, &i.SignatureHTML, &i.ReplyTo, &i.IsDefault, &i.SortOrder,
			&sigs, &i.SignatureNewID, &i.SignatureReplyID, &i.SignaturePlacement, &i.Delegation, &i.ComposeFont, &i.ComposeFontSize); err != nil {
			return nil, err
		}
		legacy := sigs == ""
		if !legacy && json.Unmarshal([]byte(sigs), &i.Signatures) != nil {
			legacy = true
		}
		i.NormalizeSignatures(legacy)
		out = append(out, i)
	}
	return out, rows.Err()
}

// Identities implements mailapi.Core.
func (s *Service) Identities(ctx context.Context, userID string) ([]mailapi.Identity, error) {
	return scanIdentities(ctx, s.d.Store.R, `user_id = ?`, userID)
}

// Identity implements mailapi.Core.
func (s *Service) Identity(ctx context.Context, userID, identityID string) (mailapi.Identity, error) {
	is, err := scanIdentities(ctx, s.d.Store.R, `user_id = ? AND id = ?`, userID, identityID)
	if err != nil {
		return mailapi.Identity{}, err
	}
	if len(is) == 0 {
		return mailapi.Identity{}, mailapi.ErrNotFound
	}
	return is[0], nil
}

func cleanSignature(html string) string {
	if strings.TrimSpace(html) == "" {
		return ""
	}
	return sanitize.HTML(html, sanitize.Options{Remote: true, ProxyURL: func(u string) string { return u },
		LocalImage: signatureImageRe.MatchString}).HTML
}

// signatureImageRe matches a signature picture stored on the Hub (an upload
// kept for signatures; sending makes it a cid: part).
var signatureImageRe = regexp.MustCompile(`^/api/v1/uploads/` + ids.Upload + `_[0-9a-z]+$`)

func (s *Service) createIdentity(ctx context.Context, tx *store.Tx, userID string, in mailapi.Identity) (mailapi.Identity, error) {
	if in.ID == "" {
		in.ID = ids.New(ids.Identity)
	}
	if in.SortOrder == 0 {
		var n int
		_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_identities WHERE user_id = ?`, userID).Scan(&n)
		in.SortOrder = n
	}
	if in.IsDefault {
		if err := s.clearDefaultIdentity(ctx, tx, userID, in.MailboxID); err != nil {
			return in, err
		}
	}
	in.NormalizeSignatures(false)
	if _, err := tx.Exec(`INSERT INTO mail_identities(id, user_id, mailbox_id, email, name, signature_html, reply_to, is_default, sort_order, created_at,
		signatures, signature_new, signature_reply, signature_placement, delegation)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, in.ID, userID, in.MailboxID, in.Email, in.Name, in.SignatureHTML, in.ReplyTo,
		b2i(in.IsDefault), in.SortOrder, store.Now(), signaturesJSON(in.Signatures), in.SignatureNewID, in.SignatureReplyID,
		in.SignaturePlacement, in.Delegation); err != nil {
		return in, err
	}
	// Its signatures (if any) are in the library already.
	if _, err := tx.Exec(`UPDATE mail_identities SET signature_library = 1 WHERE id = ?`, in.ID); err != nil {
		return in, err
	}
	if err := setIdentityComposeFont(tx, userID, in); err != nil {
		return in, err
	}
	return in, s.d.Changes.Upsert(tx, userID, entIdentity, in.ID, in)
}

func (s *Service) clearDefaultIdentity(ctx context.Context, tx *store.Tx, userID, mailboxID string) error {
	prev, err := scanIdentities(ctx, tx, `user_id = ? AND mailbox_id = ? AND is_default = 1`, userID, mailboxID)
	if err != nil {
		return err
	}
	for _, p := range prev {
		if _, err := tx.Exec(`UPDATE mail_identities SET is_default = 0 WHERE id = ?`, p.ID); err != nil {
			return err
		}
		p.IsDefault = false
		if err := s.d.Changes.Upsert(tx, userID, entIdentity, p.ID, p); err != nil {
			return err
		}
	}
	return nil
}

type identityInput struct {
	ID            string  `json:"id"` // client-generated id (create only)
	MailboxID     *string `json:"mailboxId"`
	Email         *string `json:"email"`
	Name          *string `json:"name"`
	SignatureHTML *string `json:"signatureHtml"`
	ReplyTo       *string `json:"replyTo"`
	IsDefault     *bool   `json:"isDefault"`
	SortOrder     *int    `json:"sortOrder"`
	// Several signatures (replace the whole list), which one is for new
	// mail and which for replies/forwards, and the placement in replies.
	Signatures         *[]mailapi.Signature `json:"signatures"`
	SignatureNewID     *string              `json:"signatureNewId"`
	SignatureReplyID   *string              `json:"signatureReplyId"`
	SignaturePlacement *string              `json:"signaturePlacement"`
	Delegation         *string              `json:"delegation"`

	ComposeFont     *string `json:"composeFont"`
	ComposeFontSize *int    `json:"composeFontSize"`
}

const (
	maxSignatures       = 20
	maxSignatureNameLen = 60
)

var signatureIDRe = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)

// applySignatures takes what a client says about an address's signatures.
// Older clients send the whole list (or only signatureHtml): an entry they
// write edits the library entry of that id or adds one, and one they leave out
// is only unassigned. Newer ones only send which entry is assigned.
func (in identityInput) applySignatures(i *mailapi.Identity, l *library) error {
	switch {
	case in.Signatures != nil:
		if len(*in.Signatures) > maxSignatures {
			return httpx.BadRequest("An address can have at most %d signatures", maxSignatures)
		}
		seen := map[string]bool{}
		renamed := map[string]string{}
		list := make([]mailapi.Signature, 0, len(*in.Signatures))
		for n, sg := range *in.Signatures {
			if sg.ID == "" {
				sg.ID = newSignatureID()
			}
			sg.ID = strings.ToLower(sg.ID)
			if !signatureIDRe.MatchString(sg.ID) || seen[sg.ID] {
				return httpx.BadRequest("Invalid or repeated signature id %q", sg.ID)
			}
			seen[sg.ID] = true
			if len(sg.HTML) > maxSignatureHTMLLen {
				return httpx.E(http.StatusRequestEntityTooLarge, "too_large", "This signature is too large")
			}
			sg.Name = cleanSignatureName(sg.Name, n+1)
			sg.HTML = cleanSignature(sg.HTML)
			cur, ok := l.get(sg.ID)
			_, held := i.SignatureByID(sg.ID)
			differs := cur.Name != sg.Name || (cur.HTML != sg.HTML && cleanSignature(cur.HTML) != sg.HTML)
			// "sig_main" is the id every client gives an address's first
			// signature: another address's one is not this one.
			if ok && !held && differs && sg.ID == "sig_main" {
				renamed[sg.ID] = newSignatureID()
				sg.ID, ok = renamed[sg.ID], false
			}
			switch {
			case !ok:
				if err := l.add(sg.ID, sg.Name, sg.HTML, i.Email); err != nil {
					return err
				}
			case differs:
				cur.Name, cur.HTML = sg.Name, sg.HTML
				l.put(cur)
			}
			list = append(list, sg)
		}
		i.Signatures = list
		// The references follow a renamed id.
		for _, ref := range []*string{&i.SignatureNewID, &i.SignatureReplyID} {
			if renamed[*ref] != "" {
				*ref = renamed[*ref]
			}
		}
		for _, ref := range []**string{&in.SignatureNewID, &in.SignatureReplyID} {
			if *ref != nil && renamed[**ref] != "" {
				id := renamed[**ref]
				*ref = &id
			}
		}
	case in.SignatureHTML != nil:
		// The oldest clients edit "the" signature: the one for new mail.
		if len(*in.SignatureHTML) > maxSignatureHTMLLen {
			return httpx.E(http.StatusRequestEntityTooLarge, "too_large", "This signature is too large")
		}
		html := cleanSignature(*in.SignatureHTML)
		cur, ok := l.get(i.SignatureNewID)
		switch {
		case html == "":
			if ok && i.SignatureReplyID == i.SignatureNewID {
				i.SignatureReplyID = ""
			}
			i.SignatureNewID = ""
		case ok && cur.HTML != html && cleanSignature(cur.HTML) != html:
			cur.HTML = html
			l.put(cur)
		case !ok:
			id := "sig_main"
			if _, taken := l.get(id); taken {
				id = newSignatureID()
			}
			if err := l.add(id, "Signature", html, i.Email); err != nil {
				return err
			}
			i.SignatureNewID = id
			if i.SignatureReplyID == "" {
				i.SignatureReplyID = id
			}
		}
	}
	if in.SignatureNewID != nil {
		i.SignatureNewID = *in.SignatureNewID
	}
	if in.SignatureReplyID != nil {
		i.SignatureReplyID = *in.SignatureReplyID
	}
	for _, ref := range []string{i.SignatureNewID, i.SignatureReplyID} {
		// A client that sends the whole list means its own entries.
		_, ok := l.get(ref)
		if in.Signatures != nil {
			_, ok = i.SignatureByID(ref)
		}
		if ref != "" && !ok {
			return httpx.BadRequest("There is no signature %q", ref)
		}
	}
	return nil
}

// apply writes the input onto the identity; signatures go to the library l.
func (in identityInput) apply(i *mailapi.Identity, l *library) error {
	if in.Email != nil {
		e := lower(*in.Email)
		if !validEmail(e) {
			return httpx.BadRequest("Invalid email address")
		}
		i.Email = e
	}
	if in.Name != nil {
		i.Name = strings.TrimSpace(*in.Name)
	}
	if err := in.applySignatures(i, l); err != nil {
		return err
	}
	if in.SignaturePlacement != nil {
		switch *in.SignaturePlacement {
		case mailapi.SignatureAbove, mailapi.SignatureBelow:
			i.SignaturePlacement = *in.SignaturePlacement
		default:
			return httpx.BadRequest("signaturePlacement must be \"above\" or \"below\"")
		}
	}
	assignSignatures(i, l)
	if in.ReplyTo != nil {
		r := lower(*in.ReplyTo)
		if r != "" && !validEmail(r) {
			return httpx.BadRequest("Invalid reply-to address")
		}
		i.ReplyTo = r
	}
	if in.IsDefault != nil {
		i.IsDefault = *in.IsDefault
	}
	if in.SortOrder != nil {
		i.SortOrder = *in.SortOrder
	}
	if in.Delegation != nil {
		switch *in.Delegation {
		case "", delegationSendAs, delegationOnBehalf:
			i.Delegation = *in.Delegation
		default:
			return httpx.BadRequest(`delegation must be "sendAs" or "onBehalf"`)
		}
	}
	return in.applyComposeFont(i)
}

const (
	delegationSendAs   = "sendAs"
	delegationOnBehalf = "onBehalf"
)

// checkDelegation: only Microsoft mailboxes send for someone else.
func checkDelegation(m *mailboxRow, i mailapi.Identity) error {
	if i.Delegation != "" && m.Provider != string(provider.KindMicrosoft) {
		return httpx.BadRequest("Sending for someone else works with Microsoft mailboxes only.")
	}
	return nil
}

func (s *Service) hListIdentities(w http.ResponseWriter, r *http.Request) error {
	if err := s.adoptSignatures(r.Context(), httpx.MustPrincipal(r).UserID); err != nil {
		return err
	}
	is, err := s.Identities(r.Context(), httpx.MustPrincipal(r).UserID)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]any{"identities": is})
}

func (s *Service) hCreateIdentity(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in identityInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	if in.MailboxID == nil || in.Email == nil {
		return httpx.BadRequest("mailboxId and email are required")
	}
	if err := checkClientID(in.ID, ids.Identity); err != nil {
		return err
	}
	var out mailapi.Identity
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		if in.ID != "" {
			found, err := s.existingByID(r.Context(), tx, "mail_identities", p.UserID, in.ID)
			if err != nil || found {
				if found {
					is, err := scanIdentities(r.Context(), tx, `user_id = ? AND id = ?`, p.UserID, in.ID)
					if err == nil && len(is) == 1 {
						out = is[0]
					}
					return err
				}
				return err
			}
		}
		mb, err := s.loadMailbox(r.Context(), tx, p.UserID, *in.MailboxID)
		if err != nil {
			return httpx.NotFound("Mailbox")
		}
		id := mailapi.Identity{ID: in.ID, MailboxID: *in.MailboxID}
		if err := s.adoptSignaturesTx(r.Context(), tx, p.UserID); err != nil {
			return err
		}
		rows, err := loadSignatureLibrary(r.Context(), tx, p.UserID)
		if err != nil {
			return err
		}
		lib := newLibrary(rows)
		if err := in.apply(&id, lib); err != nil {
			return err
		}
		if err := checkDelegation(mb, id); err != nil {
			return err
		}
		if err := s.saveLibrary(r.Context(), tx, p.UserID, lib, ""); err != nil {
			return err
		}
		out, err = s.createIdentity(r.Context(), tx, p.UserID, id)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, out)
}

func (s *Service) hPatchIdentity(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in identityInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	var out mailapi.Identity
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		if err := s.adoptSignaturesTx(r.Context(), tx, p.UserID); err != nil {
			return err
		}
		is, err := scanIdentities(r.Context(), tx, `user_id = ? AND id = ?`, p.UserID, r.PathValue("id"))
		if err != nil {
			return err
		}
		if len(is) == 0 {
			return httpx.NotFound("Identity")
		}
		id := is[0]
		wasDefault := id.IsDefault
		rows, err := loadSignatureLibrary(r.Context(), tx, p.UserID)
		if err != nil {
			return err
		}
		lib := newLibrary(rows)
		if err := in.apply(&id, lib); err != nil {
			return err
		}
		if err := s.saveLibrary(r.Context(), tx, p.UserID, lib, id.ID); err != nil {
			return err
		}
		if in.MailboxID != nil && *in.MailboxID != id.MailboxID {
			return httpx.BadRequest("An identity can't be moved to another mailbox")
		}
		if in.Delegation != nil {
			mb, err := s.loadMailbox(r.Context(), tx, p.UserID, id.MailboxID)
			if err != nil {
				return httpx.NotFound("Mailbox")
			}
			if err := checkDelegation(mb, id); err != nil {
				return err
			}
		}
		if id.IsDefault && !wasDefault {
			if err := s.clearDefaultIdentity(r.Context(), tx, p.UserID, id.MailboxID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`UPDATE mail_identities SET email = ?, name = ?, signature_html = ?, reply_to = ?, is_default = ?, sort_order = ?,
			signatures = ?, signature_new = ?, signature_reply = ?, signature_placement = ?, delegation = ?
			WHERE id = ?`, id.Email, id.Name, id.SignatureHTML, id.ReplyTo, b2i(id.IsDefault), id.SortOrder,
			signaturesJSON(id.Signatures), id.SignatureNewID, id.SignatureReplyID, id.SignaturePlacement, id.Delegation, id.ID); err != nil {
			return err
		}
		if err := setIdentityComposeFont(tx, p.UserID, id); err != nil {
			return err
		}
		out = id
		return s.d.Changes.Upsert(tx, p.UserID, entIdentity, id.ID, id)
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, out)
}

func (s *Service) hDeleteIdentity(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		is, err := scanIdentities(r.Context(), tx, `user_id = ? AND id = ?`, p.UserID, r.PathValue("id"))
		if err != nil {
			return err
		}
		if len(is) == 0 {
			return nil // already gone: deletes are idempotent
		}
		id := is[0]
		rest, err := scanIdentities(r.Context(), tx, `user_id = ? AND mailbox_id = ? AND id <> ?`, p.UserID, id.MailboxID, id.ID)
		if err != nil {
			return err
		}
		if len(rest) == 0 {
			return httpx.BadRequest("Every mailbox needs at least one identity")
		}
		if _, err := tx.Exec(`DELETE FROM mail_identities WHERE id = ?`, id.ID); err != nil {
			return err
		}
		if id.IsDefault {
			n := rest[0]
			n.IsDefault = true
			if _, err := tx.Exec(`UPDATE mail_identities SET is_default = 1 WHERE id = ?`, n.ID); err != nil {
				return err
			}
			if err := s.d.Changes.Upsert(tx, p.UserID, entIdentity, n.ID, n); err != nil {
				return err
			}
		}
		return s.d.Changes.Delete(tx, p.UserID, entIdentity, id.ID)
	})
	if err != nil {
		return err
	}
	return httpx.NoContent(w)
}

// ─── spaces ───

func (s *Service) listSpaces(ctx context.Context, userID string) ([]Space, error) {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id, name, color, icon, mailbox_ids, sort_order FROM mail_spaces WHERE user_id = ? ORDER BY sort_order, created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Space{}
	for rows.Next() {
		var sp Space
		var mb string
		if err := rows.Scan(&sp.ID, &sp.Name, &sp.Color, &sp.Icon, &mb, &sp.SortOrder); err != nil {
			return nil, err
		}
		sp.MailboxIDs = nonNil(parseJSON[[]string](mb))
		out = append(out, sp)
	}
	return out, rows.Err()
}

type spaceInput struct {
	ID         string    `json:"id"` // client-generated id (create only)
	Name       *string   `json:"name"`
	Color      *string   `json:"color"`
	Icon       *string   `json:"icon"`
	MailboxIDs *[]string `json:"mailboxIds"`
	SortOrder  *int      `json:"sortOrder"`
}

func (s *Service) applySpace(ctx context.Context, q querier, userID string, in spaceInput, sp *Space) error {
	if in.Name != nil {
		sp.Name = strings.TrimSpace(*in.Name)
	}
	if sp.Name == "" {
		return httpx.BadRequest("name is required")
	}
	if in.Color != nil {
		if !validColor(*in.Color) {
			return httpx.BadRequest("Invalid color")
		}
		sp.Color = *in.Color
	}
	if in.Icon != nil {
		sp.Icon = truncate(*in.Icon, 64)
	}
	if in.SortOrder != nil {
		sp.SortOrder = *in.SortOrder
	}
	if in.MailboxIDs != nil {
		ids := uniq(*in.MailboxIDs)
		for _, id := range ids {
			if _, err := s.loadMailbox(ctx, q, userID, id); err != nil {
				return httpx.BadRequest("Unknown mailbox %s", id)
			}
		}
		sp.MailboxIDs = ids
	}
	sp.MailboxIDs = nonNil(sp.MailboxIDs)
	return nil
}

func (s *Service) hListSpaces(w http.ResponseWriter, r *http.Request) error {
	sp, err := s.listSpaces(r.Context(), httpx.MustPrincipal(r).UserID)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]any{"spaces": sp})
}

func (s *Service) hCreateSpace(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in spaceInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	if err := checkClientID(in.ID, ids.Space); err != nil {
		return err
	}
	var sp Space
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		if in.ID != "" {
			found, err := s.existingByID(r.Context(), tx, "mail_spaces", p.UserID, in.ID)
			if err != nil {
				return err
			}
			if found {
				var mb string
				if err := tx.QueryRowContext(r.Context(), `SELECT id, name, color, icon, mailbox_ids, sort_order FROM mail_spaces WHERE id = ?`,
					in.ID).Scan(&sp.ID, &sp.Name, &sp.Color, &sp.Icon, &mb, &sp.SortOrder); err != nil {
					return err
				}
				sp.MailboxIDs = nonNil(parseJSON[[]string](mb))
				return nil
			}
		}
		var n int
		_ = tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM mail_spaces WHERE user_id = ?`, p.UserID).Scan(&n)
		sp = Space{ID: in.ID, SortOrder: n}
		if sp.ID == "" {
			sp.ID = ids.New(ids.Space)
		}
		if err := s.applySpace(r.Context(), tx, p.UserID, in, &sp); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO mail_spaces(id, user_id, name, color, icon, mailbox_ids, sort_order, created_at) VALUES (?,?,?,?,?,?,?,?)`,
			sp.ID, p.UserID, sp.Name, sp.Color, sp.Icon, jsonString(sp.MailboxIDs), sp.SortOrder, store.Now()); err != nil {
			return err
		}
		return s.d.Changes.Upsert(tx, p.UserID, entSpace, sp.ID, sp)
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, sp)
}

func (s *Service) hPatchSpace(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in spaceInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	var sp Space
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		var mb string
		err := tx.QueryRowContext(r.Context(), `SELECT id, name, color, icon, mailbox_ids, sort_order FROM mail_spaces WHERE id = ? AND user_id = ?`,
			r.PathValue("id"), p.UserID).Scan(&sp.ID, &sp.Name, &sp.Color, &sp.Icon, &mb, &sp.SortOrder)
		if isNoRows(err) {
			return httpx.NotFound("Space")
		}
		if err != nil {
			return err
		}
		sp.MailboxIDs = parseJSON[[]string](mb)
		if err := s.applySpace(r.Context(), tx, p.UserID, in, &sp); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE mail_spaces SET name = ?, color = ?, icon = ?, mailbox_ids = ?, sort_order = ? WHERE id = ?`,
			sp.Name, sp.Color, sp.Icon, jsonString(sp.MailboxIDs), sp.SortOrder, sp.ID); err != nil {
			return err
		}
		return s.d.Changes.Upsert(tx, p.UserID, entSpace, sp.ID, sp)
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, sp)
}

func (s *Service) hDeleteSpace(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		res, err := tx.Exec(`DELETE FROM mail_spaces WHERE id = ? AND user_id = ?`, r.PathValue("id"), p.UserID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil // already gone: deletes are idempotent
		}
		return s.d.Changes.Delete(tx, p.UserID, entSpace, r.PathValue("id"))
	})
	if err != nil {
		return err
	}
	return httpx.NoContent(w)
}

// ─── tags ───

func (s *Service) listTags(ctx context.Context, userID string) ([]Tag, error) {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id, name, color, sort_order FROM mail_tags WHERE user_id = ? ORDER BY sort_order, name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Tag{}
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.Name, &t.Color, &t.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

var tagPalette = []string{"#3b6cf6", "#e5484d", "#30a46c", "#f5a524", "#8e4ec6", "#12a594", "#d6409f", "#6e56cf"}

// ensureTag returns the tag with that name (by slug), creating it.
func (s *Service) ensureTag(ctx context.Context, tx *store.Tx, userID, name string) (string, error) {
	return s.ensureTagID(ctx, tx, userID, name, "")
}

// ensureTagID is ensureTag with a client-generated id for a new tag.
func (s *Service) ensureTagID(ctx context.Context, tx *store.Tx, userID, name, newID string) (string, error) {
	name = strings.TrimSpace(name)
	slug := slugify(name)
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM mail_tags WHERE user_id = ? AND slug = ?`, userID, slug).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !isNoRows(err) {
		return "", err
	}
	var n int
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_tags WHERE user_id = ?`, userID).Scan(&n)
	if newID == "" {
		newID = ids.New(ids.Tag)
	}
	t := Tag{ID: newID, Name: name, Color: tagPalette[n%len(tagPalette)], SortOrder: n}
	if _, err := tx.Exec(`INSERT INTO mail_tags(id, user_id, name, slug, color, sort_order, created_at) VALUES (?,?,?,?,?,?,?)`,
		t.ID, userID, t.Name, slug, t.Color, t.SortOrder, store.Now()); err != nil {
		return "", err
	}
	return t.ID, s.d.Changes.Upsert(tx, userID, entTag, t.ID, t)
}

type tagInput struct {
	ID        string  `json:"id"` // client-generated id (create only)
	Name      *string `json:"name"`
	Color     *string `json:"color"`
	SortOrder *int    `json:"sortOrder"`
}

// placementOf validates a placement from a client ("" = inbox).
func placementOf(p *string) (string, error) {
	if p == nil {
		return "", nil
	}
	switch *p {
	case "", "inbox":
		return "", nil
	case "sidebar":
		return "sidebar", nil
	}
	return "", httpx.BadRequest("placement must be inbox or sidebar")
}

func (s *Service) hListTags(w http.ResponseWriter, r *http.Request) error {
	t, err := s.listTags(r.Context(), httpx.MustPrincipal(r).UserID)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]any{"tags": t})
}

func (s *Service) hCreateTag(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in tagInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	if in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		return httpx.BadRequest("name is required")
	}
	if in.Color != nil && !validColor(*in.Color) {
		return httpx.BadRequest("Invalid color")
	}
	if err := checkClientID(in.ID, ids.Tag); err != nil {
		return err
	}
	var t Tag
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		if in.ID != "" {
			found, err := s.existingByID(r.Context(), tx, "mail_tags", p.UserID, in.ID)
			if err != nil {
				return err
			}
			if found {
				return tx.QueryRowContext(r.Context(), `SELECT id, name, color, sort_order FROM mail_tags WHERE id = ?`, in.ID).
					Scan(&t.ID, &t.Name, &t.Color, &t.SortOrder)
			}
		}
		var x int
		if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM mail_tags WHERE user_id = ? AND slug = ?`, p.UserID, slugify(*in.Name)).Scan(&x); err == nil {
			return httpx.Conflict("A tag with this name already exists", nil)
		}
		id, err := s.ensureTagID(r.Context(), tx, p.UserID, *in.Name, in.ID)
		if err != nil {
			return err
		}
		if in.Color != nil || in.SortOrder != nil {
			if in.Color != nil {
				if _, err := tx.Exec(`UPDATE mail_tags SET color = ? WHERE id = ?`, *in.Color, id); err != nil {
					return err
				}
			}
			if in.SortOrder != nil {
				if _, err := tx.Exec(`UPDATE mail_tags SET sort_order = ? WHERE id = ?`, *in.SortOrder, id); err != nil {
					return err
				}
			}
		}
		if err := tx.QueryRowContext(r.Context(), `SELECT id, name, color, sort_order FROM mail_tags WHERE id = ?`, id).Scan(&t.ID, &t.Name, &t.Color, &t.SortOrder); err != nil {
			return err
		}
		return s.d.Changes.Upsert(tx, p.UserID, entTag, t.ID, t)
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, t)
}

func (s *Service) hPatchTag(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in tagInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	var t Tag
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		err := tx.QueryRowContext(r.Context(), `SELECT id, name, color, sort_order FROM mail_tags WHERE id = ? AND user_id = ?`, r.PathValue("id"), p.UserID).
			Scan(&t.ID, &t.Name, &t.Color, &t.SortOrder)
		if isNoRows(err) {
			return httpx.NotFound("Tag")
		}
		if err != nil {
			return err
		}
		oldName := t.Name
		if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
			t.Name = strings.TrimSpace(*in.Name)
		}
		if in.Color != nil {
			if !validColor(*in.Color) {
				return httpx.BadRequest("Invalid color")
			}
			t.Color = *in.Color
		}
		if in.SortOrder != nil {
			t.SortOrder = *in.SortOrder
		}
		// The slug (and the $MC_ keyword) stays stable on rename. Outlook
		// categories are the tag's name: the messages get the new one.
		if t.Name != oldName {
			if err := s.renameTagRemotes(r.Context(), tx, p.UserID, t.ID, oldName, t.Name); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`UPDATE mail_tags SET name = ?, color = ?, sort_order = ? WHERE id = ?`, t.Name, t.Color, t.SortOrder, t.ID); err != nil {
			return err
		}
		return s.d.Changes.Upsert(tx, p.UserID, entTag, t.ID, t)
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, t)
}

func (s *Service) hDeleteTag(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	id := r.PathValue("id")
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		var x int
		if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM mail_tags WHERE id = ? AND user_id = ?`, id, p.UserID).Scan(&x); err != nil {
			if isNoRows(err) {
				return nil // already gone: deletes are idempotent
			}
			return err
		}
		tids, err := queryStrings(r.Context(), tx, `SELECT DISTINCT m.thread_id FROM mail_message_tags mt JOIN mail_messages m ON m.id = mt.message_id WHERE mt.tag_id = ?`, id)
		if err != nil {
			return err
		}
		// The provider loses the tag too: its label or keyword comes off the
		// messages (otherwise the next sync brings the tag back).
		remotes, err := s.tagRemotes(r.Context(), tx, id)
		if err != nil {
			return err
		}
		for _, rr := range remotes {
			if err := s.queueRemoteTag(r.Context(), tx, p.UserID, id, rr, false); err != nil {
				return err
			}
		}
		for _, q := range []string{`DELETE FROM mail_message_tags WHERE tag_id = ?`, `DELETE FROM mail_tag_remotes WHERE tag_id = ?`, `DELETE FROM mail_tags WHERE id = ?`} {
			if _, err := tx.Exec(q, id); err != nil {
				return err
			}
		}
		if _, err := s.touchThreads(r.Context(), tx, p.UserID, tids, nil); err != nil {
			return err
		}
		return s.d.Changes.Delete(tx, p.UserID, entTag, id)
	})
	if err != nil {
		return err
	}
	return httpx.NoContent(w)
}

// tagRemote is how a tag appears in one mailbox (mail_tag_remotes).
type tagRemoteRow struct{ mailboxID, kind, remote string }

func (s *Service) tagRemotes(ctx context.Context, tx *store.Tx, tagID string) ([]tagRemoteRow, error) {
	rows, err := tx.QueryContext(ctx, `SELECT mailbox_id, kind, remote FROM mail_tag_remotes WHERE tag_id = ? ORDER BY mailbox_id`, tagID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []tagRemoteRow
	for rows.Next() {
		var r tagRemoteRow
		if err := rows.Scan(&r.mailboxID, &r.kind, &r.remote); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// queueRemoteTag adds (or removes) a tag's provider form on every message
// of the mailbox that carries the tag.
func (s *Service) queueRemoteTag(ctx context.Context, tx *store.Tx, userID, tagID string, r tagRemoteRow, add bool) error {
	if r.remote == "" || (r.kind != "label" && r.kind != "keyword") {
		return nil
	}
	mids, err := queryStrings(ctx, tx, `SELECT m.id FROM mail_message_tags mt JOIN mail_messages m ON m.id = mt.message_id
		WHERE mt.tag_id = ? AND m.mailbox_id = ? AND m.deleting = 0 ORDER BY m.id`, tagID, r.mailboxID)
	if err != nil || len(mids) == 0 {
		return err
	}
	for _, ch := range chunks(mids, 500) {
		op := pendingOp{payload: opPayload{Kind: opRemoteTag, MessageIDs: ch, Value: add, RemoteKind: r.kind, Remote: r.remote}}
		if err := s.enqueueOps(ctx, tx, userID, r.mailboxID, ids.New("cmd"), []pendingOp{op}); err != nil {
			return err
		}
	}
	return nil
}

// renameTagRemotes pushes a tag rename where the provider form is the name
// (Outlook categories): the messages lose the old category and get the new
// one. $MC_ keywords keep the slug, so other apps' tags stay put; a Gmail
// label or JMAP mailbox keeps its old name at the provider until folders
// can be renamed there.
func (s *Service) renameTagRemotes(ctx context.Context, tx *store.Tx, userID, tagID, oldName, newName string) error {
	remotes, err := s.tagRemotes(ctx, tx, tagID)
	if err != nil {
		return err
	}
	for _, r := range remotes {
		if r.kind != "keyword" || strings.HasPrefix(r.remote, "$") || r.remote != oldName {
			continue
		}
		if err := s.queueRemoteTag(ctx, tx, userID, tagID, r, false); err != nil {
			return err
		}
		next := tagRemoteRow{mailboxID: r.mailboxID, kind: r.kind, remote: newName}
		if err := s.queueRemoteTag(ctx, tx, userID, tagID, next, true); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE mail_tag_remotes SET remote = ? WHERE tag_id = ? AND mailbox_id = ?`, newName, tagID, r.mailboxID); err != nil {
			return err
		}
	}
	return nil
}

// ─── folders ───

func (s *Service) allFolders(ctx context.Context, userID string) ([]Folder, error) {
	rows, err := s.listFolderRows(ctx, s.d.Store.R, userID, "")
	if err != nil {
		return nil, err
	}
	return s.foldersAPI(ctx, s.d.Store.R, rows)
}

func (s *Service) hListFolders(w http.ResponseWriter, r *http.Request) error {
	f, err := s.allFolders(r.Context(), httpx.MustPrincipal(r).UserID)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]any{"folders": nonNil(f)})
}

func (s *Service) folderAPI(ctx context.Context, userID, id string) (*Folder, error) {
	f, err := s.loadFolder(ctx, s.d.Store.R, userID, id)
	if err != nil {
		return nil, err
	}
	all, err := s.listFolderRows(ctx, s.d.Store.R, userID, f.MailboxID)
	if err != nil {
		return nil, err
	}
	api, err := s.foldersAPI(ctx, s.d.Store.R, all)
	if err != nil {
		return nil, err
	}
	for i := range api {
		if api[i].ID == id {
			return &api[i], nil
		}
	}
	return nil, mailapi.ErrNotFound
}

func (s *Service) hCreateFolder(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in struct {
		MailboxID string `json:"mailboxId"`
		Name      string `json:"name"`
		ParentID  string `json:"parentId"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.MailboxID == "" {
		return httpx.BadRequest("mailboxId and name are required")
	}
	if err := validFolderName(in.Name); err != nil {
		return err
	}
	ctx := r.Context()
	w0, err := s.workerFor(ctx, p.UserID, in.MailboxID)
	if err != nil {
		return httpx.NotFound("Mailbox")
	}
	parentRemote := ""
	if in.ParentID != "" {
		pf, err := s.loadFolder(ctx, s.d.Store.R, p.UserID, in.ParentID)
		if err != nil || pf.MailboxID != in.MailboxID {
			return httpx.NotFound("Parent folder")
		}
		if m, err := s.loadMailbox(ctx, s.d.Store.R, p.UserID, in.MailboxID); err == nil &&
			!parentAllowed(pf.Role, s.capsOf(ctx, m).Labels || m.Provider == string(provider.KindGmail)) {
			return httpx.BadRequest("Folders can't go inside this folder")
		}
		parentRemote = pf.RemoteID
	}
	if all, err := s.listFolderRows(ctx, s.d.Store.R, p.UserID, in.MailboxID); err == nil {
		for _, o := range all {
			if o.ParentRemoteID == parentRemote && strings.EqualFold(o.Name, in.Name) && (parentRemote != "" || o.Role == "custom") {
				return httpx.Conflict("There's already a folder with that name here", nil)
			}
		}
	}
	var created provider.Folder
	err = w0.do(ctx, func(a provider.Adapter, caps provider.Caps) error {
		if !caps.FolderCreate {
			return provider.ErrNotSupported
		}
		cctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		var err error
		created, err = a.CreateFolder(cctx, in.Name, parentRemote)
		return err
	})
	if err != nil {
		if err == provider.ErrNotSupported {
			return httpx.BadRequest("This provider doesn't support creating folders")
		}
		return providerErr(err, "Couldn't create the folder")
	}
	if err := s.storeFolders(ctx, w0, []provider.Folder{created}, false); err != nil {
		return err
	}
	var id string
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT id FROM mail_folders WHERE mailbox_id = ? AND remote_id = ?`, in.MailboxID, created.RemoteID).Scan(&id); err != nil {
		return err
	}
	f, err := s.folderAPI(ctx, p.UserID, id)
	if err != nil {
		return err
	}
	return httpx.OK(w, f)
}

// ─── splits ───

var builtinSplits = []Split{
	{ID: "people", Name: "People", Builtin: true, Enabled: true, SortOrder: 0},
	{ID: "notifications", Name: "Notifications", Builtin: true, Enabled: true, SortOrder: 1},
	{ID: "newsletters", Name: "Newsletters", Builtin: true, Enabled: true, SortOrder: 2},
}

func (s *Service) listSplits(ctx context.Context, userID string) ([]Split, error) {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id, name, builtin, query, enabled, sort_order, placement FROM mail_splits WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	stored := map[string]Split{}
	var custom []Split
	for rows.Next() {
		var sp Split
		if err := rows.Scan(&sp.ID, &sp.Name, &sp.Builtin, &sp.Query, &sp.Enabled, &sp.SortOrder, &sp.Placement); err != nil {
			return nil, err
		}
		if sp.Placement != "sidebar" || sp.Builtin {
			sp.Placement = ""
		}
		if sp.Builtin {
			sp.Query = ""
			stored[sp.ID] = sp
		} else {
			custom = append(custom, sp)
		}
	}
	out := make([]Split, 0, len(builtinSplits)+len(custom))
	for _, b := range builtinSplits {
		if sp, ok := stored[b.ID]; ok {
			out = append(out, sp)
		} else {
			out = append(out, b)
		}
	}
	out = append(out, custom...)
	sortSplits(out)
	return out, rows.Err()
}

func sortSplits(sp []Split) {
	for i := 1; i < len(sp); i++ {
		for j := i; j > 0 && sp[j].SortOrder < sp[j-1].SortOrder; j-- {
			sp[j], sp[j-1] = sp[j-1], sp[j]
		}
	}
}

func (s *Service) hListSplits(w http.ResponseWriter, r *http.Request) error {
	sp, err := s.listSplits(r.Context(), httpx.MustPrincipal(r).UserID)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]any{"splits": sp})
}

type splitInput struct {
	ID        string  `json:"id"` // client-generated id (create only)
	Name      *string `json:"name"`
	Query     *string `json:"query"`
	Enabled   *bool   `json:"enabled"`
	SortOrder *int    `json:"sortOrder"`
	Placement *string `json:"placement"`
}

func (s *Service) saveSplit(ctx context.Context, tx *store.Tx, userID string, sp Split) error {
	placement := "inbox"
	if sp.Sidebar() && !sp.Builtin {
		placement = "sidebar"
	} else {
		sp.Placement = ""
	}
	if _, err := tx.Exec(`INSERT INTO mail_splits(user_id, id, name, builtin, query, enabled, sort_order, placement, created_at) VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(user_id, id) DO UPDATE SET name = excluded.name, query = excluded.query, enabled = excluded.enabled,
		sort_order = excluded.sort_order, placement = excluded.placement`, userID, sp.ID, sp.Name, b2i(sp.Builtin), sp.Query, b2i(sp.Enabled), sp.SortOrder, placement, store.Now()); err != nil {
		return err
	}
	return s.d.Changes.Upsert(tx, userID, entSplit, sp.ID, sp)
}

func validateQuery(q string) error {
	if strings.TrimSpace(q) == "" {
		return httpx.BadRequest("query is required")
	}
	if _, err := query.Parse(q); err != nil {
		return queryError(err)
	}
	return nil
}

func (s *Service) hCreateSplit(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in splitInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	if in.Name == nil || strings.TrimSpace(*in.Name) == "" || in.Query == nil {
		return httpx.BadRequest("name and query are required")
	}
	if err := validateQuery(*in.Query); err != nil {
		return err
	}
	if err := checkClientID(in.ID, ids.Split); err != nil {
		return err
	}
	existing, err := s.listSplits(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	if in.ID != "" {
		for _, sp := range existing {
			if sp.ID == in.ID {
				return httpx.OK(w, sp) // repeated create (offline-first replay)
			}
		}
	}
	placement, err := placementOf(in.Placement)
	if err != nil {
		return err
	}
	sp := Split{ID: in.ID, Name: strings.TrimSpace(*in.Name), Query: *in.Query, Enabled: true, SortOrder: len(existing), Placement: placement}
	if sp.ID == "" {
		sp.ID = ids.New(ids.Split)
	}
	if in.Enabled != nil {
		sp.Enabled = *in.Enabled
	}
	if in.SortOrder != nil {
		sp.SortOrder = *in.SortOrder
	}
	if err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error { return s.saveSplit(r.Context(), tx, p.UserID, sp) }); err != nil {
		return err
	}
	return httpx.OK(w, sp)
}

func (s *Service) hPatchSplit(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in splitInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	all, err := s.listSplits(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	var sp *Split
	for i := range all {
		if all[i].ID == r.PathValue("id") {
			sp = &all[i]
		}
	}
	if sp == nil {
		return httpx.NotFound("Split")
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		sp.Name = strings.TrimSpace(*in.Name)
	}
	if in.Enabled != nil {
		sp.Enabled = *in.Enabled
	}
	if in.SortOrder != nil {
		sp.SortOrder = *in.SortOrder
	}
	if in.Placement != nil {
		pl, err := placementOf(in.Placement)
		if err != nil {
			return err
		}
		if sp.Builtin && pl != "" {
			return httpx.BadRequest("Built-in splits stay in the inbox")
		}
		sp.Placement = pl
	}
	if in.Query != nil {
		if sp.Builtin {
			return httpx.BadRequest("Built-in splits have no query")
		}
		if err := validateQuery(*in.Query); err != nil {
			return err
		}
		sp.Query = *in.Query
	}
	if err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error { return s.saveSplit(r.Context(), tx, p.UserID, *sp) }); err != nil {
		return err
	}
	return httpx.OK(w, sp)
}

func (s *Service) hDeleteSplit(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	id := r.PathValue("id")
	if validCategory(id) {
		return httpx.BadRequest("Built-in splits can't be deleted; disable them instead")
	}
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		res, err := tx.Exec(`DELETE FROM mail_splits WHERE user_id = ? AND id = ? AND builtin = 0`, p.UserID, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil // already gone: deletes are idempotent
		}
		return s.d.Changes.Delete(tx, p.UserID, entSplit, id)
	})
	if err != nil {
		return err
	}
	return httpx.NoContent(w)
}

// checkClientID validates a client-generated id for a create (offline-first
// devices, DIRECT-MODE.md §11.1); "" means the Hub picks one.
func checkClientID(id, prefix string) error {
	if id != "" && !ids.Valid(id, prefix) {
		return httpx.BadRequest("Invalid id %q (expected %s_ followed by 26 lowercase letters or digits)", id, prefix)
	}
	return nil
}

// existingByID reports whether a row with this id exists for the user (a
// repeated create); another user's row with the same id is a conflict.
func (s *Service) existingByID(ctx context.Context, q querier, table, userID, id string) (bool, error) {
	var owner string
	err := q.QueryRowContext(ctx, `SELECT user_id FROM `+table+` WHERE id = ?`, id).Scan(&owner)
	if isNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if owner != userID {
		return false, httpx.Conflict("This id is already in use", nil)
	}
	return true, nil
}

func signaturesJSON(l []mailapi.Signature) string {
	if l == nil {
		l = []mailapi.Signature{}
	}
	b, _ := json.Marshal(l)
	return string(b)
}
