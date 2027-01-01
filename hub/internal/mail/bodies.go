package mail

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/i18n"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/attext"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/mailmime"
	"postern/hub/internal/mail/phish"
	"postern/hub/internal/mail/proxy"
	"postern/hub/internal/mail/sanitize"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
)

// Bodies: the raw RFC 5322 message and its decoded content are stored per
// user, vault-sealed, under <BlobDir>/mail/<userID>/. Attachments are cut
// from the raw message on demand.

type storedContent struct {
	Text    string              `json:"text"`
	HTML    string              `json:"html"`
	ICS     string              `json:"ics,omitempty"`
	Headers map[string][]string `json:"headers"`
	// Signed: the source may carry a signature (checked when read); nil
	// for content stored before this was recorded.
	Signed *bool `json:"signed,omitempty"`
	// Encrypted: "smime" or "pgp" when the content can't be read here.
	Encrypted string `json:"encrypted,omitempty"`
}

func (s *Service) userBlobDir(userID string) string {
	return filepath.Join(s.d.Config.BlobDir(), "mail", userID)
}

func (s *Service) blobPath(userID, msgID, kind string) string {
	shard := "00"
	if len(msgID) >= 2 {
		shard = msgID[len(msgID)-2:]
	}
	return filepath.Join(s.userBlobDir(userID), shard, msgID+"."+kind)
}

func (s *Service) writeBlob(ctx context.Context, userID, msgID, kind string, data []byte) error {
	sealed, err := s.d.Vault.Seal(ctx, userID, data, "mail-"+kind+":"+msgID)
	if err != nil {
		return err
	}
	p := s.blobPath(userID, msgID, kind)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return writeFileSync(p, sealed)
}

// writeFileSync writes data to path atomically and durably: the temporary
// file is synced before the rename and the directory after it, so a power
// loss never leaves an empty or truncated blob behind a committed
// body_state = 'available' (HS-04). Each write has its own temporary file:
// the same body can be stored twice at once (a download someone waits for and
// the sync storing it too), and a shared one fails the rename of the second.
func writeFileSync(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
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
	return syncDir(filepath.Dir(path))
}

// syncDir makes a rename in dir durable (a no-op where directories cannot be
// synced).
func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil // directories cannot be opened for syncing; NTFS journals renames
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	return nil
}

// blobBroken reports a stored blob that cannot be read back: missing, or
// empty or truncated after a power loss (decryption fails).
func blobBroken(err error) bool {
	return errors.Is(err, vault.ErrDecrypt) || errors.Is(err, os.ErrNotExist)
}

// dropBrokenBody forgets a stored body that cannot be read back, so the
// next ensureBody downloads it again instead of failing for good.
func (s *Service) dropBrokenBody(ctx context.Context, userID, msgID string, cause error) error {
	s.log.Warn("stored message body unreadable; fetching it again", "msg", msgID, "err", cause)
	s.removeBlobs(userID, msgID)
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE mail_messages SET body_state = 'fetchable' WHERE id = ? AND user_id = ? AND body_state = 'available'`,
			msgID, userID)
		return err
	})
}

// readBodyBlob reads the stored body blob kind ("json", "eml"), fetching the
// body again once when the stored copy is unreadable.
func (s *Service) readBodyBlob(ctx context.Context, userID, msgID, kind string) ([]byte, error) {
	b, err := s.readBlob(ctx, userID, msgID, kind)
	if err == nil || !blobBroken(err) {
		return b, err
	}
	if err := s.dropBrokenBody(ctx, userID, msgID, err); err != nil {
		return nil, err
	}
	if _, err := s.ensureBody(ctx, userID, msgID); err != nil {
		return nil, err
	}
	return s.readBlob(ctx, userID, msgID, kind)
}

func (s *Service) readBlob(ctx context.Context, userID, msgID, kind string) ([]byte, error) {
	b, err := os.ReadFile(s.blobPath(userID, msgID, kind))
	if err != nil {
		return nil, err
	}
	return s.d.Vault.Open(ctx, userID, b, "mail-"+kind+":"+msgID)
}

func (s *Service) removeBlobs(userID, msgID string) {
	s.bodyCache.dropMessage(userID, msgID)
	for _, k := range []string{"eml", "json"} {
		_ = os.Remove(s.blobPath(userID, msgID, k))
	}
	// Parts fetched on demand (partBlob) and thumbnails (thumbBlob).
	for _, pat := range []string{"part*", "thumb*"} {
		if parts, err := filepath.Glob(s.blobPath(userID, msgID, pat)); err == nil {
			for _, p := range parts {
				_ = os.Remove(p)
			}
		}
	}
}

// partBlob is the blob kind of an attachment part fetched on demand.
func partBlob(index int) string { return "part" + strconv.Itoa(index) }

// bodyEmit says what storing a body announces on the change feed.
type bodyEmit int

const (
	// bodySilent: nothing (history stored during a backfill; the periodic
	// invalidation covers it).
	bodySilent bodyEmit = iota
	// bodyBackground: only a thread whose summary changed (bodies fetched
	// ahead of time: nobody is looking at the message yet, and a change per
	// prefetched body would make every client refetch its counts each time).
	bodyBackground
	// bodyOpened: the message (its body state, attachments, warnings) and
	// its thread if the summary changed (someone opened it).
	bodyOpened
)

// bareMax bounds the messages remembered by noteBare.
const bareMax = 4096

// noteBare remembers the messages of msgs whose body is not stored yet: they
// were just handed to a client (a thread opened) without their attachments,
// which exist only once the body is stored. When a download started ahead of
// time stores such a body, the message is announced if its attachments
// changed; other bodies fetched ahead of time stay quiet (no client holds a
// copy without them, and a change per prefetched body would flood the feed).
func (s *Service) noteBare(userID string, msgs []mailapi.Message) {
	s.bareMu.Lock()
	defer s.bareMu.Unlock()
	for _, m := range msgs {
		if m.BodyState != "fetchable" {
			continue
		}
		key := userID + "\x00" + m.ID
		if _, ok := s.bare[key]; ok {
			continue
		}
		if s.bare == nil {
			s.bare = map[string]struct{}{}
		}
		s.bare[key] = struct{}{}
		s.bareOrder = append(s.bareOrder, key)
	}
	for len(s.bareOrder) > bareMax {
		delete(s.bare, s.bareOrder[0])
		s.bareOrder = s.bareOrder[1:]
	}
}

// isBare reports whether noteBare saw the message.
func (s *Service) isBare(userID, msgID string) bool {
	s.bareMu.Lock()
	defer s.bareMu.Unlock()
	_, ok := s.bare[userID+"\x00"+msgID]
	return ok
}

// takeBare forgets the message, reporting whether noteBare had seen it.
func (s *Service) takeBare(userID, msgID string) bool {
	s.bareMu.Lock()
	defer s.bareMu.Unlock()
	key := userID + "\x00" + msgID
	_, ok := s.bare[key]
	delete(s.bare, key)
	return ok
}

// forgetBare forgets the message once its body is stored.
func (s *Service) forgetBare(userID, msgID string) {
	s.bareMu.Lock()
	defer s.bareMu.Unlock()
	delete(s.bare, userID+"\x00"+msgID) // its slot in bareOrder ages out
}

// storeBody parses and stores a raw message, updating attachments, invite,
// link warnings, snippet and the full-text index.
func (s *Service) storeBody(ctx context.Context, userID, msgID string, raw []byte, live bool) error {
	emit := bodySilent
	if live {
		emit = bodyOpened
	}
	return s.storeBodyEmit(ctx, userID, msgID, raw, emit)
}

func (s *Service) storeBodyEmit(ctx context.Context, userID, msgID string, raw []byte, emit bodyEmit) error {
	return s.storeBodyParts(ctx, userID, msgID, raw, emit, nil)
}

// storeBodyParts is storeBodyEmit for a source whose omitted parts are not
// in raw (provider.PartialFetcher): they are recorded with their section and
// fetched when opened.
func (s *Service) storeBodyParts(ctx context.Context, userID, msgID string, raw []byte, emit bodyEmit, omitted []provider.OmittedPart) error {
	parsed, err := mailmime.Parse(raw)
	if err != nil {
		return err
	}
	text := parsed.Text
	if text == "" && parsed.HTML != "" {
		text = mailmime.HTMLToText(parsed.HTML)
	}
	signed := looksSigned(raw)
	content := storedContent{Text: text, HTML: parsed.HTML, ICS: parsed.ICS, Headers: parsed.Headers, Signed: &signed, Encrypted: parsed.Encrypted}
	cb, err := json.Marshal(content)
	if err != nil {
		return err
	}
	if err := s.writeBlob(ctx, userID, msgID, "eml", raw); err != nil {
		return err
	}
	if err := s.writeBlob(ctx, userID, msgID, "json", cb); err != nil {
		return err
	}
	m, err := s.loadMessage(ctx, s.d.Store.R, userID, msgID)
	if err != nil {
		return err
	}
	s.learnPGPKeys(ctx, userID, m, raw)
	my, err := s.myAddresses(ctx, s.d.Store.R, userID)
	if err != nil {
		return err
	}
	var invite *mailapi.CalendarInvite
	if parsed.ICS != "" {
		var mine []string
		for a := range my {
			mine = append(mine, a)
		}
		if inv, err := mailmime.ParseInvite(parsed.ICS, mine); err == nil {
			invite = inv
		}
	}
	var links []phish.Link
	if parsed.HTML != "" {
		res := sanitize.HTML(parsed.HTML, sanitize.Options{})
		for _, l := range res.Links {
			links = append(links, phish.Link{Text: l.Text, Href: l.Href})
		}
	}
	hasLink := len(links) > 0 || strings.Contains(text, "http://") || strings.Contains(text, "https://")
	warnings := withoutLinkWarnings(m.Warnings)
	if !m.Outgoing {
		found := phish.CheckLinks(links)
		if w, ok := disguisedFile(parsed.Attachments); ok {
			found = append(found, w)
		}
		warnings = append(warnings, localWarnings(s.userLang(ctx, userID), found)...)
	}
	snippet := m.Snippet
	if snippet == "" {
		snippet = mailmime.Snippet(text, 200)
	}
	if parsed.Encrypted != "" {
		// The list says what it is, not the armour or nothing.
		snippet = i18n.Translate(s.userLang(ctx, userID), "Encrypted message")
	}
	var names []string
	hasAtt := m.HasAttachments && !parsed.Signed // a provider may count the signature as a file
	for _, a := range parsed.Attachments {
		if a.Calendar {
			continue
		}
		if a.Filename != "" {
			names = append(names, strings.ToLower(a.Filename))
		}
		if !a.Inline {
			hasAtt = true
		}
	}
	attText := attachmentText(raw, parsed.Attachments, omitted)
	// A client was handed the message before its body was stored, so without
	// its attachments (noteBare).
	bare := s.isBare(userID, msgID)
	if bare && emit == bodySilent {
		// Stored quietly (history), but a client holds the message without
		// its attachments: it must learn them.
		emit = bodyBackground
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		existing := map[int]string{}
		oldAtts, newAtts := map[string]bool{}, map[string]bool{}
		rows, err := tx.QueryContext(ctx, `SELECT part, id, filename, content_type, inline FROM mail_attachments WHERE message_id = ?`, msgID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var p int
			var id, name, ct string
			var inline bool
			if err := rows.Scan(&p, &id, &name, &ct, &inline); err != nil {
				rows.Close()
				return err
			}
			existing[p] = id
			oldAtts[attKey(p, name, ct, inline)] = true
		}
		rows.Close()
		for _, a := range parsed.Attachments {
			newAtts[attKey(a.Index, a.Filename, a.ContentType, a.Inline)] = true
		}
		if _, err := tx.Exec(`DELETE FROM mail_attachments WHERE message_id = ?`, msgID); err != nil {
			return err
		}
		left := map[int]provider.OmittedPart{}
		for _, o := range omitted {
			left[o.Index] = o
		}
		for _, a := range parsed.Attachments {
			id := existing[a.Index]
			if id == "" {
				id = ids.New(ids.Attachment)
			}
			var section any
			if o, ok := left[a.Index]; ok {
				section, a.Size = o.Section, o.Size
			}
			if _, err := tx.Exec(`INSERT INTO mail_attachments(id, user_id, message_id, part, filename, content_type, size, inline, content_id, section)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, userID, msgID, a.Index, a.Filename, a.ContentType, a.Size, b2i(a.Inline), a.ContentID, section); err != nil {
				return err
			}
		}
		var inv any
		if invite != nil {
			inv = jsonString(invite)
		}
		m.AttachmentNames = strings.Join(names, "\n")
		if _, err := tx.Exec(`UPDATE mail_messages SET body_state = 'available', has_link = ?, has_invite = ?, invite = ?,
			attachment_names = ?, snippet = ?, warnings = ?, has_attachments = ? WHERE id = ?`,
			b2i(hasLink), b2i(invite != nil), inv, m.AttachmentNames, snippet, jsonString(nonNil(warnings)), b2i(hasAtt), msgID); err != nil {
			return err
		}
		summaryInputs := snippet != m.Snippet || hasAtt != m.HasAttachments || phish.Risk(warnings) != phish.Risk(m.Warnings)
		m.Snippet = snippet
		if err := s.indexMessage(tx, m, text, attText); err != nil {
			return err
		}
		// A reaction mail: the message it reacts to shows it from now on.
		target, err := s.recordReaction(ctx, tx, userID, m, parsed)
		if err != nil {
			return err
		}
		if target != "" && emit != bodySilent {
			res, err := s.recomputeThreads(ctx, tx, userID, []string{m.ThreadID}, s.prefs(ctx, userID).Screener)
			if err != nil {
				return err
			}
			if err := s.emitRecomputedChanged(ctx, tx, userID, res, []string{target, msgID}); err != nil {
				return err
			}
		}
		// Fetched ahead of time for a message a client holds without its
		// attachments: it learns them like when the message is opened.
		announce := emit == bodyOpened || emit == bodyBackground && bare && !maps.Equal(oldAtts, newAtts)
		late := !announce && !maps.Equal(oldAtts, newAtts)
		tx.OnCommit(func() {
			s.bodyCache.dropMessage(userID, msgID)
			if s.takeBare(userID, msgID) && late {
				// A client was handed the message without its attachments
				// while this body was being stored: announce it after all.
				s.bgWG.Add(1)
				go func() {
					defer s.bgWG.Done()
					if err := s.announceMessage(s.background(context.Background()), userID, msgID); err != nil {
						s.log.Warn("announce message", "msg", msgID, "err", err)
					}
				}()
			}
		})
		if !announce && !summaryInputs {
			return nil // the thread's aggregate cannot have changed
		}
		res, err := s.recomputeThreads(ctx, tx, userID, []string{m.ThreadID}, s.prefs(ctx, userID).Screener)
		if err != nil || emit == bodySilent {
			return err
		}
		var msgs []string
		if announce {
			msgs = []string{msgID}
		}
		return s.emitRecomputedChanged(ctx, tx, userID, res, msgs)
	})
}

// maxAttachmentText is the most attachment text indexed for one message.
const maxAttachmentText = 256 << 10

// attachmentText returns the searchable text inside the message's files (PDF,
// Office, OpenDocument, plain text) that are part of raw. Parts the provider
// left out (omitted, fetched when opened) are not read.
func attachmentText(raw []byte, parts []mailmime.Part, omitted []provider.OmittedPart) string {
	skip := map[int]bool{}
	for _, o := range omitted {
		skip[o.Index] = true
	}
	var b strings.Builder
	for _, a := range parts {
		if b.Len() >= maxAttachmentText {
			break
		}
		if a.Inline || skip[a.Index] || a.Size > attext.MaxInput || attext.Kind(a.Filename, a.ContentType) == "" {
			continue
		}
		_, data, err := mailmime.OpenPart(raw, a.Index)
		if err != nil {
			continue
		}
		if t := attext.Extract(a.Filename, a.ContentType, data); t != "" {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(t)
		}
	}
	out := b.String()
	if len(out) > maxAttachmentText {
		out = strings.ToValidUTF8(out[:maxAttachmentText], "")
	}
	return out
}

// notInvite leaves the invitation listed for forwarding (mailmime
// Part.Calendar) out of lists of files.
const notInvite = `NOT (a.filename = 'invite.ics' AND a.content_type = 'text/calendar' AND a.content_id = '')`

// attKey identifies an attachment row as a client sees it.
func attKey(part int, filename, contentType string, inline bool) string {
	return fmt.Sprintf("%d\x00%s\x00%s\x00%t", part, filename, contentType, inline)
}

func withoutLinkWarnings(in []mailapi.SecurityWarning) []mailapi.SecurityWarning {
	out := make([]mailapi.SecurityWarning, 0, len(in))
	for _, w := range in {
		if !phish.IsLinkKind(w.Kind) && w.Kind != phish.KindDisguisedFile {
			out = append(out, w)
		}
	}
	return out
}

// disguisedFile warns of a program whose name pretends to be a document.
func disguisedFile(parts []mailmime.Part) (mailapi.SecurityWarning, bool) {
	for _, a := range parts {
		if a.Disguised {
			return phish.DisguisedFile(a.Filename), true
		}
	}
	return mailapi.SecurityWarning{}, false
}

var errBodyUnavailable = errors.New("message body unavailable")

// bodyFetchTimeout bounds one download of a raw message.
const bodyFetchTimeout = 5 * time.Minute

// bodyFlight is one download of a body in progress, shared by everyone who
// asks for that message meanwhile.
type bodyFlight struct {
	done chan struct{}
	err  error
	// emit is the strongest reason anyone asked for the body (flightMu): a
	// person opening the message joins a download started ahead of time, and
	// storing it must then announce it like an opened one. stored is what
	// storing announced (set before done closes).
	emit, stored bodyEmit
}

// storeEmit returns what storing f's body announces, and remembers it.
func (s *Service) storeEmit(f *bodyFlight) bodyEmit {
	s.flightMu.Lock()
	defer s.flightMu.Unlock()
	f.stored = f.emit
	return f.emit
}

// ensureBody makes sure the message's body is stored, fetching it from the
// provider when needed (someone is waiting to read it).
func (s *Service) ensureBody(ctx context.Context, userID, msgID string) (*msgRow, error) {
	return s.ensureBodyFor(ctx, userID, msgID, bodyOpened)
}

// ensureBodyFor is ensureBody with the reason for the fetch (emit).
//
// The download does not belong to the request that started it: it runs to
// its end on its own context, on the mailbox's fetch connection (never behind
// a sync step), and every request for the same message joins it. A client
// that gives up after 30 seconds and asks again does not start over, it
// waits for the same download.
func (s *Service) ensureBodyFor(ctx context.Context, userID, msgID string, emit bodyEmit) (*msgRow, error) {
	m, err := s.loadMessage(ctx, s.d.Store.R, userID, msgID)
	if err != nil {
		return nil, err
	}
	if m.BodyState == "available" {
		// An empty blob is what a power loss leaves of an unsynced write.
		if fi, err := os.Stat(s.blobPath(userID, msgID, "json")); err == nil && fi.Size() > 0 {
			if emit == bodyOpened && s.isBare(userID, msgID) {
				// A client was handed the message without its attachments
				// while a download ahead of time stored the body: opening
				// it must still bring them.
				s.forgetBare(userID, msgID)
				if err := s.announceMessage(ctx, userID, msgID); err != nil {
					s.log.Warn("announce opened message", "msg", msgID, "err", err)
				}
			}
			return m, nil
		}
	}
	if m.BodyState == "unavailable" {
		return m, errBodyUnavailable
	}
	if m.Stale {
		return m, &httpx.Error{Status: http.StatusServiceUnavailable, Code: httpx.CodeProviderError,
			Message: "This message is being re-synced; try again in a moment."}
	}
	key := userID + "\x00" + msgID
	s.flightMu.Lock()
	f := s.flights[key]
	if f == nil {
		f = &bodyFlight{done: make(chan struct{}), emit: emit}
		s.flights[key] = f
		fctx, cancel := context.WithTimeout(s.background(ctx), bodyFetchTimeout)
		s.bgWG.Add(1)
		go func() {
			defer s.bgWG.Done()
			defer cancel()
			f.err = s.fetchBody(fctx, m, emit, f)
			s.flightMu.Lock()
			delete(s.flights, key)
			s.flightMu.Unlock()
			close(f.done)
		}()
	} else if emit > f.emit {
		f.emit = emit
	}
	s.flightMu.Unlock()
	select {
	case <-f.done:
	case <-ctx.Done():
		return m, ctx.Err()
	}
	if errors.Is(f.err, provider.ErrTooLarge) && provider.FetchLimit(ctx) == 0 {
		// Joined a fetch ahead of time that gave up on the size: this caller
		// wants the message whatever its size.
		return s.ensureBodyFor(ctx, userID, msgID, emit)
	}
	if f.err != nil {
		return m, f.err
	}
	if emit == bodyOpened && f.stored != bodyOpened {
		// Joined just after the body was stored as fetched ahead of time.
		if err := s.announceMessage(ctx, userID, msgID); err != nil {
			s.log.Warn("announce opened message", "msg", msgID, "err", err)
		}
	}
	return s.loadMessage(ctx, s.d.Store.R, userID, msgID)
}

// announceMessage puts the message (and its thread when its summary changed)
// on the change feed, as storing an opened body does.
func (s *Service) announceMessage(ctx context.Context, userID, msgID string) error {
	m, err := s.loadMessage(ctx, s.d.Store.R, userID, msgID)
	if err != nil {
		return err
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		res, err := s.recomputeThreads(ctx, tx, userID, []string{m.ThreadID}, s.prefs(ctx, userID).Screener)
		if err != nil {
			return err
		}
		return s.emitRecomputedChanged(ctx, tx, userID, res, []string{msgID})
	})
}

// fetchBody downloads and stores the body of m (the download f, started for
// emit: how urgent it is).
func (s *Service) fetchBody(ctx context.Context, m *msgRow, emit bodyEmit, f *bodyFlight) error {
	// A device asks its Hub first: the Hub usually has the message already
	// (one fast request on the Hub's connection) while the provider fetch
	// waits behind this device's own download of the mailbox.
	if raw := s.sourceFromHub(ctx, m, emit == bodyOpened); raw != nil {
		if err := s.storeBodyParts(ctx, m.UserID, m.ID, raw, s.storeEmit(f), nil); err == nil {
			return nil
		}
	}
	w := s.getWorker(m.MailboxID, m.UserID)
	raw, omitted, err := w.fetchSource(ctx, m.ref(), emit == bodyOpened)
	if err != nil {
		if provider.IsPermanent(err) {
			_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
				_, err := tx.Exec(`UPDATE mail_messages SET body_state = 'unavailable' WHERE id = ?`, m.ID)
				return err
			})
			return errBodyUnavailable
		}
		return err
	}
	return s.storeBodyParts(ctx, m.UserID, m.ID, raw, s.storeEmit(f), omitted)
}

// background returns a context for work that outlives the request that
// started it: it carries ctx's values, ignores its cancellation and ends
// when the service stops.
func (s *Service) background(ctx context.Context) context.Context {
	s.mu.Lock()
	stop := s.bgCtx
	s.mu.Unlock()
	out, cancel := context.WithCancel(context.WithoutCancel(ctx))
	context.AfterFunc(stop, cancel)
	return out
}

// ─── the second connection ───
//
// Work that a person is waiting for (downloading a body, sending a message)
// goes through a second adapter per mailbox. The first one belongs to the
// sync loop, which holds it across the provider calls and the database write
// of a whole step (many seconds during a backfill); opening or sending a
// message must not wait for that. The second adapter is built on first use
// and closed after fetchIdleClose without one, so an idle mailbox keeps a
// single connection.

const fetchIdleClose = 2 * time.Minute

// fetchShareFor: after the second connection failed (a server that allows
// only one or two connections per account answers the extra login with an
// error), interactive work shares the sync connection for this long instead
// of trying again on every message opened.
const fetchShareFor = 10 * time.Minute

// interactive runs fn with the second adapter, serialized with its other
// users. waiting marks the caller as someone waiting (bodies fetched ahead of
// time step aside for them). idempotent says fn may run twice: when the
// second connection fails, fn is repeated once on the sync connection
// (downloads; never a send, which the outbox retries on its own terms).
func (w *worker) interactive(ctx context.Context, waiting, idempotent bool, fn func(a provider.Adapter, caps provider.Caps) error) error {
	if waiting {
		w.fetchWaiting.Add(1)
		defer w.fetchWaiting.Add(-1)
	}
	w.mu.Lock()
	stopped := w.stopCtx
	shared := w.s.now().Before(w.fetchSharedUntil)
	w.mu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(stopped, cancel)()
	if shared {
		return w.do(ctx, fn)
	}
	err := w.onFetchConn(ctx, fn)
	if err == nil || provider.IsPermanent(err) || provider.IsAuthError(err) || ctx.Err() != nil {
		return err
	}
	// The second connection failed: maybe the provider allows no more
	// connections. Share the sync connection for a while.
	w.mu.Lock()
	w.fetchSharedUntil = w.s.now().Add(fetchShareFor)
	w.mu.Unlock()
	w.s.log.Info("second provider connection failed; sharing the sync connection", "mailbox", w.id, "for", fetchShareFor.String(), "err", err)
	if !idempotent {
		return err
	}
	return w.do(ctx, fn)
}

// sharingSyncConn reports whether interactive work currently goes through
// the sync connection (the second one failed recently).
func (w *worker) sharingSyncConn() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.s.now().Before(w.fetchSharedUntil)
}

// onFetchConn runs fn on the second adapter, under fetchSem.
func (w *worker) onFetchConn(ctx context.Context, fn func(a provider.Adapter, caps provider.Caps) error) error {
	select {
	case w.fetchSem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-w.fetchSem }()
	a, err := w.ensureFetchAdapter(ctx)
	if err != nil {
		return err
	}
	err = fn(a, a.Caps())
	w.mu.Lock()
	if err != nil && !provider.IsPermanent(err) && !provider.IsAuthError(err) && w.fetchAdapter == a {
		// The connection may be gone: the next use starts a new one.
		w.fetchAdapter = nil
		defer a.Close()
	}
	if w.fetchIdle != nil {
		w.fetchIdle.Stop()
	}
	w.fetchIdle = time.AfterFunc(fetchIdleClose, w.closeFetchAdapter)
	w.mu.Unlock()
	return err
}

// fetchRaw downloads a raw message on the second connection.
func (w *worker) fetchRaw(ctx context.Context, ref provider.MessageRef, waiting bool) ([]byte, error) {
	var raw []byte
	err := w.interactive(ctx, waiting, true, func(a provider.Adapter, _ provider.Caps) error {
		var err error
		raw, err = a.FetchRaw(ctx, ref)
		return err
	})
	return raw, err
}

// fetchSource downloads a message to store: without its large attachment
// parts when the adapter can (provider.PartialFetcher), whole otherwise.
func (w *worker) fetchSource(ctx context.Context, ref provider.MessageRef, waiting bool) ([]byte, []provider.OmittedPart, error) {
	var raw []byte
	var omitted []provider.OmittedPart
	err := w.interactive(ctx, waiting, true, func(a provider.Adapter, _ provider.Caps) error {
		var err error
		if pf, ok := a.(provider.PartialFetcher); ok {
			raw, omitted, err = pf.FetchText(ctx, ref)
			return err
		}
		raw, err = a.FetchRaw(ctx, ref)
		return err
	})
	return raw, omitted, err
}

// fetchPart downloads one part left out of a stored source.
func (w *worker) fetchPart(ctx context.Context, ref provider.MessageRef, section string) ([]byte, error) {
	var data []byte
	err := w.interactive(ctx, true, true, func(a provider.Adapter, _ provider.Caps) error {
		pf, ok := a.(provider.PartialFetcher)
		if !ok {
			return &provider.PermanentError{Err: errors.New("provider cannot fetch single parts")}
		}
		var err error
		data, err = pf.FetchPart(ctx, ref, section)
		return err
	})
	return data, err
}

// ensureFetchAdapter returns the fetch adapter, (re)building it when the
// credentials changed. Caller holds fetchSem.
func (w *worker) ensureFetchAdapter(ctx context.Context) (provider.Adapter, error) {
	m, err := w.s.loadMailbox(ctx, w.s.d.Store.R, "", w.id)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	a, ver := w.fetchAdapter, w.fetchCreds
	w.mu.Unlock()
	if a != nil && ver == m.CredsVersion {
		return a, nil
	}
	if a != nil {
		_ = a.Close()
	}
	na, err := w.s.buildAdapter(ctx, m)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	w.fetchAdapter, w.fetchCreds = na, m.CredsVersion
	w.mu.Unlock()
	return na, nil
}

// closeFetchAdapter closes an idle fetch adapter (also on stop).
func (w *worker) closeFetchAdapter() {
	select {
	case w.fetchSem <- struct{}{}:
	default:
		return // in use: the fetch re-arms the timer
	}
	w.mu.Lock()
	a := w.fetchAdapter
	w.fetchAdapter = nil
	w.mu.Unlock()
	<-w.fetchSem
	if a != nil {
		_ = a.Close()
	}
}

func (s *Service) loadContent(ctx context.Context, userID, msgID string) (*storedContent, error) {
	b, err := s.readBodyBlob(ctx, userID, msgID, "json")
	if err != nil {
		return nil, err
	}
	var c storedContent
	return &c, json.Unmarshal(b, &c)
}

func (s *Service) rawMessage(ctx context.Context, userID, msgID string) ([]byte, *msgRow, error) {
	m, err := s.ensureBody(ctx, userID, msgID)
	if err != nil {
		return nil, m, err
	}
	raw, err := s.readBodyBlob(ctx, userID, msgID, "eml")
	return raw, m, err
}

// kickPrefetch downloads bodies of recent messages in the background, on
// the fetch connection: also while a backfill runs (newest first), so the
// mail someone opens first is usually there already. One run per mailbox at
// a time.
func (w *worker) kickPrefetch(ctx context.Context) {
	if w.watch || !w.prefetching.CompareAndSwap(false, true) {
		return
	}
	w.s.bgWG.Add(1)
	go func() {
		defer w.s.bgWG.Done()
		defer w.prefetching.Store(false)
		w.prefetchBodies(ctx)
	}()
}

// prefetchBodies downloads bodies of recent messages (lowest priority: it
// steps aside while someone waits for a body of this mailbox).
func (w *worker) prefetchBodies(ctx context.Context) {
	s := w.s
	days := 30
	if s.d.Config != nil {
		days = s.d.Config.BodyCacheDays
	}
	if days <= 0 {
		return
	}
	since := store.FormatTime(s.nowUTC().AddDate(0, 0, -days))
	failed := map[string]bool{}
	for round := 0; round < 400; round++ {
		if ctx.Err() != nil {
			return
		}
		// Large messages are not fetched ahead (SY-08): the whole message is
		// held in memory while it is parsed and sealed, and a small Hub (1 GB)
		// cannot afford several of them at once. size 0 is unknown (Graph):
		// the fetch itself gives up above the limit (provider.ErrTooLarge).
		rows, err := s.loadMessagesLite(ctx, s.d.Store.R, `m.mailbox_id = ? AND m.body_state = 'fetchable' AND m.stale = 0
			AND m.deleting = 0 AND m.received_at >= ? AND m.size <= ? ORDER BY m.received_at DESC LIMIT ?`,
			w.id, since, prefetchMaxSize, prefetchBatch+len(failed))
		if err != nil {
			return
		}
		progressed := false
		for _, m := range rows {
			if failed[m.ID] {
				continue
			}
			if w.sharingSyncConn() {
				return // no second connection: nothing is fetched ahead
			}
			for w.fetchWaiting.Load() > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(50 * time.Millisecond):
				}
			}
			select {
			case s.bodySem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			// provider.Background: a quota-metered provider (Gmail) serves
			// these after anything a person waits for.
			_, err := s.ensureBodyFor(provider.WithFetchLimit(provider.Background(ctx), prefetchMaxSize), w.userID, m.ID, bodyBackground)
			<-s.bodySem
			if errors.Is(err, provider.ErrTooLarge) {
				failed[m.ID] = true // left for when someone opens it
				continue
			}
			if err != nil {
				failed[m.ID] = true
				// Only a message that cannot be fetched is skipped. Anything
				// else (connection, provider, credentials) ends the run: going
				// on would log in again for every message, and a server that
				// counts failed logins may lock the account.
				if !errors.Is(err, errBodyUnavailable) || ctx.Err() != nil {
					return
				}
				continue
			}
			progressed = true
		}
		if !progressed {
			return
		}
	}
}

// prefetchMaxSize: bodies larger than this are fetched only when opened.
const prefetchMaxSize = 8 << 20

// readAheadMax bounds the bodies fetched ahead when a thread is opened, and
// readAheadSize the size of a message worth fetching unasked.
const (
	readAheadMax  = 4
	readAheadSize = 1 << 20
)

// readAhead fetches the bodies of a thread someone just opened (newest
// first), so expanding a message does not wait for the provider. Requests for
// the same body join the download.
func (s *Service) readAhead(ctx context.Context, userID string, msgs []mailapi.Message) {
	var ids []string
	for i := len(msgs) - 1; i >= 0 && len(ids) < readAheadMax; i-- {
		if m := msgs[i]; m.BodyState == "fetchable" && m.Size <= readAheadSize {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	bg := s.background(ctx)
	s.bgWG.Add(1)
	go func() {
		defer s.bgWG.Done()
		for _, id := range ids {
			select {
			case s.bodySem <- struct{}{}:
			case <-bg.Done():
				return
			}
			_, err := s.ensureBodyFor(bg, userID, id, bodyBackground)
			<-s.bodySem
			if err != nil && bg.Err() != nil {
				return
			}
		}
	}()
}

// ─── HTTP ───

func (s *Service) remoteAllowed(ctx context.Context, userID string, m *msgRow, param string) bool {
	switch param {
	case "load":
		return true
	case "block":
		return false
	}
	if m.Outgoing {
		return true
	}
	switch s.prefs(ctx, userID).RemoteImages {
	case "allow":
		return true
	case "block":
		return false
	}
	return s.imagesFromKnownSender(ctx, userID, m) // images.go
}

func (s *Service) messageBody(ctx context.Context, userID, msgID, remote string) (*MessageBody, error) {
	return s.messageBodyFormat(ctx, userID, msgID, remote, "")
}

// messageBodyFormat is messageBody; format "text" returns the plain text
// only (the text/plain part, else the HTML converted to text).
func (s *Service) messageBodyFormat(ctx context.Context, userID, msgID, remote, format string) (*MessageBody, error) {
	m, err := s.ensureBody(ctx, userID, msgID)
	if errors.Is(err, errBodyUnavailable) {
		return &MessageBody{MessageID: msgID, Text: m.Snippet, RemoteContent: "none"}, nil
	}
	if err != nil {
		return nil, err
	}
	// The sanitized result depends on the stored content, on whether remote
	// content is let through and on the signed URLs (which change once a
	// day): reopening a message serves it from memory instead of decrypting,
	// decoding and sanitizing it again. The signature check also depends on
	// the keys known (pgpGen).
	allowed := s.remoteAllowed(ctx, userID, m, remote)
	strip := true
	s.accountSetting(ctx, userID, "stripLinkTracking", &strip)
	key := fmt.Sprintf("body\x00%s\x00%s\x00%t\x00%t\x00%d\x00%s\x00%d", userID, msgID, allowed, strip, s.urlExpiry().Unix(), format, s.pgpGen.Load())
	if v, ok := s.bodyCache.get(key); ok {
		b := v.(MessageBody)
		b.ReadReceipt = s.readReceiptFor(ctx, userID, m, b.receiptTo)
		return &b, nil
	}
	content, err := s.loadContent(ctx, userID, msgID)
	if err != nil {
		return nil, err
	}
	out := &MessageBody{MessageID: msgID, Text: content.Text, RemoteContent: "none", Encrypted: content.Encrypted}
	if i := sanitize.QuoteLine(content.Text); i >= 0 {
		out.QuoteLine = &i
	}
	if content.HTML != "" && format != "text" {
		atts, err := s.loadAttachments(ctx, s.d.Store.R, []string{msgID})
		if err != nil {
			return nil, err
		}
		proxyURL, cidURL := s.bodyURLs(userID, atts[msgID])
		res := sanitize.HTML(content.HTML, sanitize.Options{
			Remote:   allowed,
			ProxyURL: proxyURL,
			CIDURL:   cidURL,
			// Tracking parameters go before anyone can click.
			StripLinkTracking: strip,
		})
		out.HTML, out.RemoteContent, out.TrackersBlocked = res.HTML, res.RemoteContent, res.TrackersBlocked
		out.Trackers, out.LinksCleaned = res.Trackers, res.LinksCleaned
	}
	if format != "text" {
		out.Signature = s.messageSignature(ctx, userID, m, content)
	}
	if h := textproto.MIMEHeader(content.Headers); h.Get("List-Id") == "" && h.Get("List-Unsubscribe") == "" {
		out.receiptTo = mailmime.ReadReceiptTo(h) // mailing lists get no read receipts
	}
	s.bodyCache.put(key, userID, msgID, *out, len(out.HTML)+len(out.Text))
	out.ReadReceipt = s.readReceiptFor(ctx, userID, m, out.receiptTo)
	return out, nil
}

func (s *Service) hMessageBody(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	format := r.URL.Query().Get("format")
	switch format {
	case "", "html":
		format = ""
	case "text":
	default:
		return httpx.BadRequest("format must be text or html")
	}
	b, err := s.messageBodyFormat(r.Context(), p.UserID, r.PathValue("id"), r.URL.Query().Get("remote"), format)
	if err != nil {
		return bodyErr(err)
	}
	return httpx.OK(w, b)
}

func bodyErr(err error) error {
	if errors.Is(err, mailapi.ErrNotFound) {
		return httpx.NotFound("Message")
	}
	var he *httpx.Error
	if errors.As(err, &he) {
		return he
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	if provider.IsAuthError(err) {
		return httpx.E(http.StatusBadGateway, httpx.CodeAuthFailed, "The provider rejected the mailbox credentials.")
	}
	return &httpx.Error{Status: http.StatusBadGateway, Code: httpx.CodeProviderError, Message: "Couldn't download the message from the provider.", Err: err}
}

// safeFilename is a download's name: no invisible characters or separators,
// at most 150 bytes with its ending kept.
func safeFilename(name, fallback string) string {
	name = strings.Map(func(r rune) rune {
		if r == '"' || r == '\\' || r == '/' {
			return '_'
		}
		return r
	}, name)
	name = mailmime.CleanFilename(name)
	if name == "" {
		return fallback
	}
	if len(name) > 150 {
		ext := path.Ext(name)
		if len(ext) > 16 {
			ext = ""
		}
		name = strings.ToValidUTF8(name[:150-len(ext)], "") + ext
	}
	return name
}

func contentDisposition(kind, filename string) string {
	ascii := strings.Map(func(r rune) rune {
		if r > 0x7e {
			return '_'
		}
		return r
	}, filename)
	return fmt.Sprintf(`%s; filename="%s"; filename*=UTF-8''%s`, kind, ascii, url.PathEscape(filename))
}

func (s *Service) hMessageRaw(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	raw, m, err := s.rawMessage(r.Context(), p.UserID, r.PathValue("id"))
	if err != nil {
		return bodyErr(err)
	}
	if s.hasOmittedParts(r.Context(), m.ID) {
		// The stored source lacks its large parts: the original is fetched
		// whole for the download (not stored).
		if raw, err = s.getWorker(m.MailboxID, m.UserID).fetchRaw(r.Context(), m.ref(), true); err != nil {
			if provider.IsPermanent(err) {
				return bodyErr(errBodyUnavailable)
			}
			return bodyErr(err)
		}
	}
	name := safeFilename(m.Subject, "message") + ".eml"
	h := w.Header()
	h.Set("Content-Type", "message/rfc822")
	h.Set("Content-Disposition", contentDisposition("attachment", name))
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("Cache-Control", "private, no-store")
	_, _ = w.Write(raw)
	return nil
}

// MessageHeaders is protocol MessageHeaders: where a message came from, and
// its header lines for "show original".
type MessageHeaders struct {
	Origin  phish.Origin `json:"origin"`
	Headers []HeaderLine `json:"headers"`
}

// HeaderLine is protocol HeaderLine.
type HeaderLine struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// hMessageHeaders answers from the stored source, whose header is always
// whole (only large parts are left out of it).
func (s *Service) hMessageHeaders(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	raw, _, err := s.rawMessage(r.Context(), p.UserID, r.PathValue("id"))
	if err != nil {
		return bodyErr(err)
	}
	lines, h, err := phish.Headers(raw)
	if err != nil {
		return bodyErr(errBodyUnavailable)
	}
	out := MessageHeaders{Origin: phish.MessageOrigin(h), Headers: make([]HeaderLine, 0, len(lines))}
	for _, l := range lines {
		out.Headers = append(out.Headers, HeaderLine{Name: l[0], Value: mailmime.FixText(l[1])})
	}
	w.Header().Set("Cache-Control", "private, no-store")
	return httpx.OK(w, out)
}

// Signed URLs: bodies reference images and attachments with URLs that work
// without a session (native WebViews can't add auth headers to <img>). They
// are bound to the user and expire.

const signedURLTTL = 7 * 24 * time.Hour

func (s *Service) urlExpiry() time.Time {
	// Day-aligned so a body yields stable URLs (client caches) for a while.
	return s.nowUTC().Add(signedURLTTL).Truncate(24 * time.Hour)
}

func (s *Service) attachmentMAC(id, userID string, exp int64) []byte {
	m := hmac.New(sha256.New, s.urlKey)
	m.Write([]byte("attachment\x00" + id + "\x00" + userID + "\x00" + strconv.FormatInt(exp, 10)))
	return m.Sum(nil)
}

func (s *Service) signedAttachmentURL(id, userID string, exp time.Time) string {
	e := exp.Unix()
	return "/api/v1/attachments/" + url.PathEscape(id) + "?exp=" + strconv.FormatInt(e, 10) +
		"&sig=" + base64.RawURLEncoding.EncodeToString(s.attachmentMAC(id, userID, e))
}

func (s *Service) validAttachmentSig(id, owner, expS, sig string) bool {
	exp, err := strconv.ParseInt(expS, 10, 64)
	if err != nil || s.nowUTC().Unix() > exp {
		return false
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	return err == nil && hmac.Equal(got, s.attachmentMAC(id, owner, exp))
}

// bodyURLs returns the sanitizer callbacks for a message's signed URLs.
func (s *Service) bodyURLs(userID string, atts []mailapi.Attachment) (proxyURL func(string) string, cidURL func(string) (string, bool)) {
	exp := s.urlExpiry()
	cids := map[string]string{}
	for _, a := range atts {
		if a.ContentID != "" {
			cids[strings.ToLower(strings.Trim(a.ContentID, "<>"))] = s.signedAttachmentURL(a.ID, userID, exp)
		}
	}
	return func(remote string) string { return s.signer.UserURL(remote, userID, exp) },
		func(cid string) (string, bool) {
			u, ok := cids[strings.ToLower(strings.Trim(cid, "<>"))]
			return u, ok
		}
}

// hProxy serves /api/v1/proxy/image: user-bound signed URLs work without a
// session; legacy (unbound) signatures require one.
func (s *Service) hProxy(w http.ResponseWriter, r *http.Request) {
	if !r.URL.Query().Has("u") && httpx.PrincipalFrom(r.Context()) == nil {
		httpx.WriteError(w, r, s.log, httpx.Unauthorized("Sign in required"))
		return
	}
	s.proxy.ServeHTTP(w, r)
}

// hSiteIcon serves GET /api/v1/proxy/site-icon?site=amazon.de: the icon of a
// company's site for sender pictures, fetched by the Hub (through the image
// proxy, with its SSRF guard and cache) so the device never tells a third
// party which sites its user hears from. Only a registrable domain that is
// not a public mail service is accepted.
func (s *Service) hSiteIcon(w http.ResponseWriter, r *http.Request) error {
	site := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("site")))
	if !validIconSite(site) {
		return httpx.BadRequest("site must be a company's domain, like example.com")
	}
	remote := "https://icons.duckduckgo.com/ip3/" + site + ".ico"
	signed := s.signer.URL(remote)
	r2 := r.Clone(r.Context())
	r2.URL.RawQuery = signed[strings.IndexByte(signed, '?')+1:]
	s.proxy.ServeHTTP(w, r2)
	return nil
}

func validIconSite(site string) bool {
	if len(site) < 4 || len(site) > 253 || !strings.Contains(site, ".") || strings.HasPrefix(site, ".") || strings.HasSuffix(site, ".") {
		return false
	}
	for _, c := range site {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.') {
			return false
		}
	}
	if tld := site[strings.LastIndexByte(site, '.')+1:]; strings.Trim(tld, "0123456789") == "" {
		return false // an IP address
	}
	return phish.Registrable(site) == site && !phish.Freemail(site)
}

// downloadContentType is the Content-Type an attachment is downloaded with.
// The sender chooses the declared type; one the browser would run as a
// script or a stylesheet from this origin (script-src 'self' trusts it) or
// render as a document is replaced by application/octet-stream, so a
// downloaded attachment can never serve as same-origin code.
func downloadContentType(ct string) string {
	if !strings.Contains(ct, "/") || strings.ContainsAny(ct, "\r\n") {
		return "application/octet-stream"
	}
	essence := strings.TrimSpace(strings.ToLower(strings.SplitN(ct, ";", 2)[0]))
	switch {
	case strings.Contains(essence, "javascript"), strings.Contains(essence, "ecmascript"),
		strings.Contains(essence, "jscript"), strings.Contains(essence, "livescript"),
		strings.Contains(essence, "html"), strings.Contains(essence, "xml"),
		strings.Contains(essence, "svg"), essence == "text/css", essence == "application/wasm",
		strings.HasPrefix(essence, "multipart/"), strings.HasPrefix(essence, "message/"):
		return "application/octet-stream"
	}
	return ct
}

var inlineTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "image/bmp": true, "image/avif": true,
	"application/pdf": true,
}

// OpenAttachment implements mailapi.Core. A nested id (embedded.go) opens a
// part of an attached message.
func (s *Service) OpenAttachment(ctx context.Context, userID, attachmentID string) (io.ReadCloser, mailapi.AttachmentMeta, error) {
	base, path, ok := splitAttachmentID(attachmentID)
	if !ok {
		return nil, mailapi.AttachmentMeta{}, mailapi.ErrNotFound
	}
	if len(path) == 0 {
		return s.openAttachment(ctx, userID, base)
	}
	rc, meta, err := s.openAttachment(ctx, userID, base)
	if err != nil {
		return nil, meta, err
	}
	data, err := io.ReadAll(io.LimitReader(rc, maxEmbeddedSize+1))
	rc.Close()
	if err != nil {
		return nil, meta, err
	}
	if len(data) > maxEmbeddedSize {
		return nil, meta, mailapi.ErrNotFound
	}
	data, meta, err = openNested(data, meta, path)
	if err != nil {
		return nil, meta, err
	}
	return io.NopCloser(bytes.NewReader(data)), meta, nil
}

func (s *Service) openAttachment(ctx context.Context, userID, attachmentID string) (io.ReadCloser, mailapi.AttachmentMeta, error) {
	var meta mailapi.AttachmentMeta
	var msgID string
	var part int
	var section sql.NullString
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT message_id, part, filename, content_type, size, inline, content_id, section
		FROM mail_attachments WHERE id = ? AND user_id = ?`, attachmentID, userID).
		Scan(&msgID, &part, &meta.Filename, &meta.ContentType, &meta.Size, &meta.Inline, &meta.ContentID, &section)
	if isNoRows(err) {
		return nil, meta, mailapi.ErrNotFound
	}
	if err != nil {
		return nil, meta, err
	}
	if section.Valid && section.String != "" {
		data, err := s.openOmittedPart(ctx, userID, msgID, part, section.String)
		if err != nil {
			return nil, meta, err
		}
		meta.Size = int64(len(data))
		return io.NopCloser(bytes.NewReader(data)), meta, nil
	}
	// A message with ten inline images is asked for ten parts in a row: the
	// decrypted source is kept for a moment instead of being unsealed each time.
	key := "raw\x00" + userID + "\x00" + msgID
	var raw []byte
	if v, ok := s.bodyCache.get(key); ok {
		raw = v.([]byte)
	} else {
		if raw, _, err = s.rawMessage(ctx, userID, msgID); err != nil {
			return nil, meta, err
		}
		s.bodyCache.put(key, userID, msgID, raw, len(raw))
	}
	_, data, err := mailmime.OpenPart(raw, part)
	if err != nil {
		return nil, meta, err
	}
	meta.Size = int64(len(data))
	return io.NopCloser(bytes.NewReader(data)), meta, nil
}

// openOmittedPart returns a part that the stored source left out: from its
// own blob once it was downloaded, from the provider the first time.
// Requests for the same part join one download.
func (s *Service) openOmittedPart(ctx context.Context, userID, msgID string, index int, section string) ([]byte, error) {
	kind := partBlob(index)
	if data, err := s.readBlob(ctx, userID, msgID, kind); err == nil {
		return data, nil
	}
	m, err := s.loadMessage(ctx, s.d.Store.R, userID, msgID)
	if err != nil {
		return nil, err
	}
	if m.Stale {
		return nil, &httpx.Error{Status: http.StatusServiceUnavailable, Code: httpx.CodeProviderError,
			Message: "This message is being re-synced; try again in a moment."}
	}
	key := userID + "\x00" + msgID + "\x00" + kind
	s.flightMu.Lock()
	f := s.flights[key]
	if f == nil {
		f = &bodyFlight{done: make(chan struct{})}
		s.flights[key] = f
		fctx, cancel := context.WithTimeout(s.background(ctx), bodyFetchTimeout)
		s.bgWG.Add(1)
		go func() {
			defer s.bgWG.Done()
			defer cancel()
			data, err := s.getWorker(m.MailboxID, m.UserID).fetchPart(fctx, m.ref(), section)
			if err == nil {
				err = s.writeBlob(fctx, userID, msgID, kind, data)
			}
			if err == nil {
				if serr := s.storePartSize(fctx, userID, msgID, index, int64(len(data))); serr != nil {
					s.log.Warn("store attachment size", "msg", msgID, "part", index, "err", serr)
				}
			}
			f.err = err
			s.flightMu.Lock()
			delete(s.flights, key)
			s.flightMu.Unlock()
			close(f.done)
		}()
	}
	s.flightMu.Unlock()
	select {
	case <-f.done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if f.err != nil {
		if provider.IsPermanent(f.err) {
			return nil, errBodyUnavailable
		}
		return nil, f.err
	}
	return s.readBlob(ctx, userID, msgID, kind)
}

// storePartSize replaces the estimated size of a part fetched on demand with
// its real size and emits the message: its attachment is no longer an
// estimate (sizeEstimated clears once the part's blob exists).
func (s *Service) storePartSize(ctx context.Context, userID, msgID string, index int, size int64) error {
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE mail_attachments SET size = ? WHERE user_id = ? AND message_id = ? AND part = ?`,
			size, userID, msgID, index); err != nil {
			return err
		}
		m, err := s.loadMessage(ctx, tx, userID, msgID)
		if err != nil {
			return err
		}
		res, err := s.recomputeThreads(ctx, tx, userID, []string{m.ThreadID}, s.prefs(ctx, userID).Screener)
		if err != nil {
			return err
		}
		return s.emitRecomputedChanged(ctx, tx, userID, res, []string{msgID})
	})
}

// hasOmittedParts reports whether the stored source of a message lacks
// parts (the download of the original then fetches it whole).
func (s *Service) hasOmittedParts(ctx context.Context, msgID string) bool {
	var n int
	_ = s.d.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_attachments WHERE message_id = ? AND section IS NOT NULL`, msgID).Scan(&n)
	return n > 0
}

func (s *Service) hAttachment(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	userID := ""
	if sig := r.URL.Query().Get("sig"); sig != "" {
		var owner string
		base, _, _ := splitAttachmentID(id)
		err := s.d.Store.R.QueryRowContext(r.Context(), `SELECT user_id FROM mail_attachments WHERE id = ?`, base).Scan(&owner)
		if err == nil && s.validAttachmentSig(id, owner, r.URL.Query().Get("exp"), sig) {
			userID = owner
		} else if httpx.PrincipalFrom(r.Context()) == nil {
			return httpx.Forbidden("Invalid or expired link")
		}
	}
	if userID == "" {
		p := httpx.PrincipalFrom(r.Context())
		if p == nil {
			return httpx.Unauthorized("Sign in required")
		}
		userID = p.UserID
	}
	rc, meta, err := s.OpenAttachment(r.Context(), userID, id)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return httpx.NotFound("Attachment")
		}
		return bodyErr(err)
	}
	defer rc.Close()
	ct := strings.ToLower(meta.ContentType)
	if ct == "" {
		ct = "application/octet-stream"
	}
	name := safeFilename(meta.Filename, "attachment")
	h := w.Header()
	h.Set("Cache-Control", "private, max-age=86400")
	if v := r.URL.Query().Get("thumb"); v != "" {
		px, ok := thumbSize(v)
		if !ok {
			return httpx.BadRequest("thumb must be a positive number of pixels")
		}
		if meta.Size <= thumbMaxSource {
			src, err := io.ReadAll(io.LimitReader(rc, thumbMaxSource+1))
			if err != nil {
				return bodyErr(err)
			}
			if out, otype, ok := s.thumbnail(r.Context(), userID, id, src, ct, px); ok {
				h.Set("Content-Type", otype)
				h.Set("Content-Disposition", contentDisposition("inline", name))
				h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
				h.Set("Content-Length", fmt.Sprint(len(out)))
				_, _ = w.Write(out)
				return nil
			}
			rc = io.NopCloser(bytes.NewReader(src)) // the original, already read
			meta.Size = int64(len(src))
		}
	}
	if inlineTypes[ct] && r.URL.Query().Get("download") != "1" {
		h.Set("Content-Type", ct)
		h.Set("Content-Disposition", contentDisposition("inline", name))
		if strings.HasPrefix(ct, "image/") {
			h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		}
	} else {
		h.Set("Content-Type", downloadContentType(ct))
		h.Set("Content-Disposition", contentDisposition("attachment", name))
		h.Set("Content-Security-Policy", "sandbox")
	}
	h.Set("Content-Length", fmt.Sprint(meta.Size))
	_, _ = io.Copy(w, rc)
	return nil
}

// contentHeaders returns the message headers from the stored content (or the
// sync metadata when the body was not parsed).
func contentHeaders(c *storedContent, m *msgRow) textproto.MIMEHeader {
	h := textproto.MIMEHeader{}
	for k, v := range m.Headers {
		h[k] = v
	}
	if c != nil {
		for k, v := range c.Headers {
			h[textproto.CanonicalMIMEHeaderKey(k)] = v
		}
	}
	return h
}

// hProxyRemote serves GET /api/v1/proxy/remote?url=… for device engines
// with "Load images through my Hub" (DeviceSettings.imagesThroughHub).
func (s *Service) hProxyRemote(w http.ResponseWriter, r *http.Request) {
	if httpx.PrincipalFrom(r.Context()) == nil {
		httpx.WriteError(w, r, s.log, httpx.Unauthorized("Sign in required"))
		return
	}
	s.proxy.ServeRemote(w, r)
}

// SetImageUpstream lets a device engine fetch remote images elsewhere (its
// Hub) instead of from the device's own address.
func (s *Service) SetImageUpstream(u proxy.Upstream) { s.proxy.SetUpstream(u) }
