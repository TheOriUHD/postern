package mail

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// The signature library (capability "signatureLibrary"): every person has one
// list of named signatures; an address refers to entries by id, one for new
// mail and one for replies and forwards. The identity row keeps a copy of the
// entries the address uses or used (Identity.signatures), which is what
// sending reads and what older clients read and write: editing an entry there
// edits the library, leaving one out only unassigns it.

const (
	maxLibrarySignatures = 100
	maxSignatureHTMLLen  = 1 << 20
)

type signatureRow struct {
	mailapi.LibrarySignature
	createdAt string
}

func loadSignatureLibrary(ctx context.Context, q querier, userID string) ([]signatureRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, html, sort_order, updated_at, created_at FROM mail_signature_library
		WHERE user_id = ? ORDER BY sort_order, created_at, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []signatureRow{}
	for rows.Next() {
		var r signatureRow
		if err := rows.Scan(&r.ID, &r.Name, &r.HTML, &r.SortOrder, &r.UpdatedAt, &r.createdAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// library is one person's signature library while a write works on it.
type library struct {
	list    []mailapi.LibrarySignature
	changed map[string]bool // ids to store
}

func newLibrary(rows []signatureRow) *library {
	l := &library{changed: map[string]bool{}}
	for _, r := range rows {
		l.list = append(l.list, r.LibrarySignature)
	}
	return l
}

func (l *library) index(id string) int {
	return slices.IndexFunc(l.list, func(s mailapi.LibrarySignature) bool { return s.ID == id })
}

func (l *library) get(id string) (mailapi.LibrarySignature, bool) {
	if n := l.index(id); n >= 0 {
		return l.list[n], true
	}
	return mailapi.LibrarySignature{}, false
}

func (l *library) put(sg mailapi.LibrarySignature) {
	sg.UpdatedAt = store.Now()
	if n := l.index(sg.ID); n >= 0 {
		l.list[n] = sg
	} else {
		l.list = append(l.list, sg)
	}
	l.changed[sg.ID] = true
}

// add puts a new entry at the end; a name another entry has gets the address added.
func (l *library) add(id, name, html, email string) error {
	if len(l.list) >= maxLibrarySignatures {
		return httpx.BadRequest("You can have at most %d signatures", maxLibrarySignatures)
	}
	l.put(mailapi.LibrarySignature{ID: id, Name: l.freeName(name, email), HTML: html, SortOrder: l.nextSortOrder()})
	return nil
}

func (l *library) nextSortOrder() int {
	n := 0
	for _, s := range l.list {
		n = max(n, s.SortOrder+1)
	}
	return n
}

func (l *library) nameTaken(name string) bool {
	return slices.ContainsFunc(l.list, func(s mailapi.LibrarySignature) bool { return strings.EqualFold(s.Name, name) })
}

// freeName is name, or name with the address (and a number) when another
// entry is called that.
func (l *library) freeName(name, email string) string {
	if !l.nameTaken(name) {
		return name
	}
	suffix := ""
	if email != "" {
		suffix = " (" + email + ")"
	}
	for n := 1; ; n++ {
		end := suffix
		if n > 1 || suffix == "" {
			end = suffix + " " + strconv.Itoa(n+1)
		}
		r := []rune(name)
		if keep := max(maxSignatureNameLen-len([]rune(end)), 1); len(r) > keep {
			r = r[:keep]
		}
		out := []rune(strings.TrimSpace(string(r)) + end)
		if len(out) > maxSignatureNameLen {
			out = out[:maxSignatureNameLen]
		}
		if !l.nameTaken(string(out)) || n > maxLibrarySignatures {
			return string(out)
		}
	}
}

func newSignatureID() string { return ids.New("sig") }

func cleanSignatureName(name string, n int) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Signature"
		if n > 0 {
			name += " " + strconv.Itoa(n)
		}
	}
	if r := []rune(name); len(r) > maxSignatureNameLen {
		name = string(r[:maxSignatureNameLen])
	}
	return name
}

// assignSignatures makes the identity's copy match the library: the entries it
// holds (with their current names and content) plus the ones it now refers to.
// At most maxSignatures are kept; unassigned ones go first.
func assignSignatures(i *mailapi.Identity, l *library) {
	var held []string
	for _, s := range i.Signatures {
		held = append(held, s.ID)
	}
	for _, ref := range []string{i.SignatureNewID, i.SignatureReplyID} {
		if ref != "" && !slices.Contains(held, ref) {
			held = append(held, ref)
		}
	}
	for n := 0; len(held) > maxSignatures && n < len(held); {
		if held[n] == i.SignatureNewID || held[n] == i.SignatureReplyID {
			n++
			continue
		}
		held = slices.Delete(held, n, n+1)
	}
	list := []mailapi.Signature{}
	for _, id := range held {
		if s, ok := l.get(id); ok {
			list = append(list, mailapi.Signature{ID: s.ID, Name: s.Name, HTML: s.HTML})
		}
	}
	i.Signatures = list
	i.NormalizeSignatures(false)
}

// saveLibrary stores the changed entries, emits them, and rewrites the copies
// of every other address that holds one (skipIdentity is written by the caller).
func (s *Service) saveLibrary(ctx context.Context, tx *store.Tx, userID string, l *library, skipIdentity string) error {
	var changed []string
	for _, sg := range l.list {
		if !l.changed[sg.ID] {
			continue
		}
		changed = append(changed, sg.ID)
		if err := s.writeSignature(tx, userID, sg); err != nil {
			return err
		}
	}
	l.changed = map[string]bool{}
	return s.refreshIdentitySignatures(ctx, tx, userID, changed, skipIdentity)
}

func (s *Service) writeSignature(tx *store.Tx, userID string, sg mailapi.LibrarySignature) error {
	if _, err := tx.Exec(`INSERT INTO mail_signature_library(user_id, id, name, html, sort_order, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(user_id, id) DO UPDATE SET name = excluded.name, html = excluded.html,
		sort_order = excluded.sort_order, updated_at = excluded.updated_at`,
		userID, sg.ID, sg.Name, sg.HTML, sg.SortOrder, store.Now(), sg.UpdatedAt); err != nil {
		return err
	}
	return s.d.Changes.Upsert(tx, userID, entSignature, sg.ID, sg)
}

// refreshIdentitySignatures brings the addresses that hold one of the changed
// entries up to date; an entry that is gone is dropped and unassigned.
func (s *Service) refreshIdentitySignatures(ctx context.Context, tx *store.Tx, userID string, changed []string, skipIdentity string) error {
	if len(changed) == 0 {
		return nil
	}
	rows, err := loadSignatureLibrary(ctx, tx, userID)
	if err != nil {
		return err
	}
	l := newLibrary(rows)
	identities, err := scanIdentities(ctx, tx, `user_id = ?`, userID)
	if err != nil {
		return err
	}
	for _, i := range identities {
		if i.ID == skipIdentity {
			continue
		}
		before := signaturesJSON(i.Signatures) + "\x00" + i.SignatureNewID + "\x00" + i.SignatureReplyID
		list := i.Signatures[:0]
		for _, sg := range i.Signatures {
			if slices.Contains(changed, sg.ID) {
				cur, ok := l.get(sg.ID)
				if !ok {
					continue
				}
				sg = mailapi.Signature{ID: cur.ID, Name: cur.Name, HTML: cur.HTML}
			}
			list = append(list, sg)
		}
		i.Signatures = list
		i.NormalizeSignatures(false)
		if before == signaturesJSON(i.Signatures)+"\x00"+i.SignatureNewID+"\x00"+i.SignatureReplyID {
			continue
		}
		if err := s.storeIdentitySignatures(tx, userID, i); err != nil {
			return err
		}
	}
	return nil
}

// storeIdentitySignatures writes an identity's signature columns and emits it.
func (s *Service) storeIdentitySignatures(tx *store.Tx, userID string, i mailapi.Identity) error {
	if _, err := tx.Exec(`UPDATE mail_identities SET signature_html = ?, signatures = ?, signature_new = ?, signature_reply = ?
		WHERE id = ? AND user_id = ?`, i.SignatureHTML, signaturesJSON(i.Signatures), i.SignatureNewID, i.SignatureReplyID,
		i.ID, userID); err != nil {
		return err
	}
	return s.d.Changes.Upsert(tx, userID, entIdentity, i.ID, i)
}

// removeSignature deletes an entry and unassigns it everywhere.
func (s *Service) removeSignature(ctx context.Context, tx *store.Tx, userID, id string) error {
	res, err := tx.Exec(`DELETE FROM mail_signature_library WHERE user_id = ? AND id = ?`, userID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	if err := s.d.Changes.Delete(tx, userID, entSignature, id); err != nil {
		return err
	}
	return s.refreshIdentitySignatures(ctx, tx, userID, []string{id}, "")
}

// ─── moving the per-address signatures into the library ───

// adoptSignatures moves the signatures that addresses still keep for
// themselves (from before the library) into it. Every entry keeps its id and
// content; equal ones (same cleaned HTML) of several addresses become one; a
// clashing id gets a new one and the address's references follow; a name that
// is already taken gets the address added. Running it again changes nothing.
// A device engine never does this: its identities are the Hub's.
func (s *Service) adoptSignatures(ctx context.Context, userID string) error {
	if s.client() {
		return nil
	}
	var x int
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT 1 FROM mail_identities WHERE user_id = ? AND signature_library = 0 LIMIT 1`, userID).Scan(&x)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error { return s.adoptSignaturesTx(ctx, tx, userID) })
}

func (s *Service) adoptSignaturesTx(ctx context.Context, tx *store.Tx, userID string) error {
	if s.client() {
		return nil
	}
	pending, err := scanIdentities(ctx, tx, `user_id = ? AND signature_library = 0`, userID)
	if err != nil || len(pending) == 0 {
		return err
	}
	rows, err := loadSignatureLibrary(ctx, tx, userID)
	if err != nil {
		return err
	}
	l := newLibrary(rows)
	same := func(a, b mailapi.LibrarySignature, name string) bool {
		x := strings.TrimSpace(cleanSignature(a.HTML))
		// Empty ones are only the same signature under the same name.
		return x == strings.TrimSpace(cleanSignature(b.HTML)) && (x != "" || strings.EqualFold(a.Name, name))
	}
	for _, i := range pending {
		renamed := map[string]string{}
		used := map[string]bool{} // entries this address already stands for
		list := []mailapi.Signature{}
		for n, sg := range i.Signatures {
			name := cleanSignatureName(sg.Name, n+1)
			mine := mailapi.LibrarySignature{HTML: sg.HTML}
			id := ""
			// An equal signature of another address.
			if cur, ok := l.get(sg.ID); ok && !used[cur.ID] && same(cur, mine, name) {
				id = cur.ID
			} else {
				for _, cur := range l.list {
					if !used[cur.ID] && same(cur, mine, name) {
						id = cur.ID
						break
					}
				}
			}
			if id == "" {
				id = sg.ID
				if _, taken := l.get(id); taken || !signatureIDRe.MatchString(id) {
					id = newSignatureID()
				}
				// Past the limit too: nothing may be lost.
				l.put(mailapi.LibrarySignature{ID: id, Name: l.freeName(name, i.Email), HTML: sg.HTML, SortOrder: l.nextSortOrder()})
			}
			used[id] = true
			renamed[sg.ID] = id
			cur, _ := l.get(id)
			list = append(list, mailapi.Signature{ID: id, Name: cur.Name, HTML: cur.HTML})
		}
		i.Signatures = list
		i.SignatureNewID, i.SignatureReplyID = renamed[i.SignatureNewID], renamed[i.SignatureReplyID]
		i.NormalizeSignatures(false)
		if _, err := tx.Exec(`UPDATE mail_identities SET signature_library = 1 WHERE id = ? AND user_id = ?`, i.ID, userID); err != nil {
			return err
		}
		if err := s.storeIdentitySignatures(tx, userID, i); err != nil {
			return err
		}
	}
	for _, sg := range l.list {
		if l.changed[sg.ID] {
			if err := s.writeSignature(tx, userID, sg); err != nil {
				return err
			}
		}
	}
	return nil
}

// adoptAllSignatures runs the move for everyone (at start).
func (s *Service) adoptAllSignatures(ctx context.Context) error {
	users, err := queryStrings(ctx, s.d.Store.R, `SELECT DISTINCT user_id FROM mail_identities WHERE signature_library = 0`)
	if err != nil {
		return err
	}
	for _, u := range users {
		if err := s.adoptSignatures(ctx, u); err != nil {
			return err
		}
	}
	return nil
}

// ─── routes ───

// Signatures lists the person's library.
func (s *Service) Signatures(ctx context.Context, userID string) ([]mailapi.LibrarySignature, error) {
	if err := s.adoptSignatures(ctx, userID); err != nil {
		return nil, err
	}
	rows, err := loadSignatureLibrary(ctx, s.d.Store.R, userID)
	if err != nil {
		return nil, err
	}
	out := []mailapi.LibrarySignature{}
	for _, r := range rows {
		out = append(out, r.LibrarySignature)
	}
	return out, nil
}

type signatureInput struct {
	ID        string  `json:"id"` // client-generated id (create only)
	Name      *string `json:"name"`
	HTML      *string `json:"html"`
	SortOrder *int    `json:"sortOrder"`
}

func (in signatureInput) apply(sg *mailapi.LibrarySignature) error {
	if in.Name != nil {
		sg.Name = cleanSignatureName(*in.Name, 0)
	}
	if in.HTML != nil {
		if len(*in.HTML) > maxSignatureHTMLLen {
			return httpx.E(http.StatusRequestEntityTooLarge, "too_large", "This signature is too large")
		}
		sg.HTML = cleanSignature(*in.HTML)
	}
	if in.SortOrder != nil {
		sg.SortOrder = *in.SortOrder
	}
	return nil
}

func (s *Service) hListSignatures(w http.ResponseWriter, r *http.Request) error {
	list, err := s.Signatures(r.Context(), httpx.MustPrincipal(r).UserID)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]any{"signatures": list})
}

// writeLibrary runs fn on the person's library in a transaction.
func (s *Service) writeLibrary(ctx context.Context, userID string, fn func(tx *store.Tx, l *library) error) error {
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if err := s.adoptSignaturesTx(ctx, tx, userID); err != nil {
			return err
		}
		rows, err := loadSignatureLibrary(ctx, tx, userID)
		if err != nil {
			return err
		}
		return fn(tx, newLibrary(rows))
	})
}

func (s *Service) hCreateSignature(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in signatureInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	if in.ID != "" && !signatureIDRe.MatchString(in.ID) {
		return httpx.BadRequest("Invalid signature id %q", in.ID)
	}
	var out mailapi.LibrarySignature
	err := s.writeLibrary(r.Context(), p.UserID, func(tx *store.Tx, l *library) error {
		if cur, ok := l.get(in.ID); ok {
			out = cur // a repeated create
			return nil
		}
		if len(l.list) >= maxLibrarySignatures {
			return httpx.BadRequest("You can have at most %d signatures", maxLibrarySignatures)
		}
		sg := mailapi.LibrarySignature{ID: in.ID, Name: "Signature", SortOrder: l.nextSortOrder()}
		if sg.ID == "" {
			sg.ID = newSignatureID()
		}
		if err := in.apply(&sg); err != nil {
			return err
		}
		l.put(sg)
		out, _ = l.get(sg.ID)
		return s.saveLibrary(r.Context(), tx, p.UserID, l, "")
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, out)
}

func (s *Service) hPatchSignature(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in signatureInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	var out mailapi.LibrarySignature
	err := s.writeLibrary(r.Context(), p.UserID, func(tx *store.Tx, l *library) error {
		sg, ok := l.get(r.PathValue("id"))
		if !ok {
			return httpx.NotFound("Signature")
		}
		if err := in.apply(&sg); err != nil {
			return err
		}
		l.put(sg)
		out, _ = l.get(sg.ID)
		return s.saveLibrary(r.Context(), tx, p.UserID, l, "")
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, out)
}

func (s *Service) hDeleteSignature(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	err := s.writeLibrary(r.Context(), p.UserID, func(tx *store.Tx, _ *library) error {
		return s.removeSignature(r.Context(), tx, p.UserID, r.PathValue("id"))
	})
	if err != nil {
		return err
	}
	return httpx.NoContent(w)
}

// ─── mirror (device engines) ───

func (s *Service) mirrorSignature(ctx context.Context, tx *store.Tx, userID string, sg mailapi.LibrarySignature) error {
	if err := s.writeSignature(tx, userID, sg); err != nil {
		return err
	}
	return s.refreshIdentitySignatures(ctx, tx, userID, []string{sg.ID}, "")
}

// completeIdentitySignatures adds library entries an identity refers to but
// doesn't carry yet (a device assigned one while the Hub was away).
func completeIdentitySignatures(ctx context.Context, tx *store.Tx, userID string, i *mailapi.Identity) error {
	missing := func(ref string) bool {
		_, ok := i.SignatureByID(ref)
		return ref != "" && !ok
	}
	if !missing(i.SignatureNewID) && !missing(i.SignatureReplyID) {
		return nil
	}
	rows, err := loadSignatureLibrary(ctx, tx, userID)
	if err != nil {
		return err
	}
	l := newLibrary(rows)
	for _, ref := range []string{i.SignatureNewID, i.SignatureReplyID} {
		if sg, ok := l.get(ref); ok && missing(ref) {
			i.Signatures = append(i.Signatures, mailapi.Signature{ID: sg.ID, Name: sg.Name, HTML: sg.HTML})
		}
	}
	return nil
}
