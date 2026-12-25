package mail

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

var mailboxPalette = []string{"#3b6cf6", "#30a46c", "#e5484d", "#f5a524", "#8e4ec6", "#12a594", "#d6409f", "#6e56cf", "#0090ff", "#ab4aba"}

func domainOf(email string) string {
	_, d, _ := strings.Cut(lower(email), "@")
	return d
}

// providerLabel names the provider for the UI.
func providerLabel(kind provider.Kind, email, host string) string {
	d := domainOf(email)
	h := strings.ToLower(host)
	has := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(d, s) || strings.Contains(h, s) {
				return true
			}
		}
		return false
	}
	// The provider decides first: a Microsoft account can sign in with a
	// Gmail address, and its mailbox is still an Outlook one.
	switch kind {
	case provider.KindGmail:
		return "Gmail"
	case provider.KindMicrosoft:
		return "Outlook"
	}
	switch {
	case has("gmail.com", "googlemail.com", "google.com"):
		return "Gmail"
	case has("outlook.", "hotmail.", "live.com", "msn.com", "office365.com"):
		return "Outlook"
	case has("icloud.com", "me.com", "mac.com", "mail.me.com"):
		return "iCloud"
	case has("yahoo.", "aol.com", "ymail.com"):
		return "Yahoo"
	case has("fastmail"):
		return "Fastmail"
	case kind == provider.KindJMAP:
		return "JMAP"
	}
	return "IMAP"
}

func (s *Service) securityEvent(ctx context.Context, r *http.Request, userID, kind, detail string) {
	if rec, ok := s.d.Auth.(interface {
		RecordSecurityEvent(context.Context, *http.Request, string, string, string)
	}); ok && r != nil {
		rec.RecordSecurityEvent(ctx, r, userID, kind, detail)
	}
}

// ─── discovery ───

func (s *Service) hDiscover(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Email string `json:"email"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	email := lower(req.Email)
	if !validEmail(email) {
		return httpx.BadRequest("Enter a valid email address")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	dr, err := s.discover(ctx, email)
	if err != nil || dr.Kind == "" {
		dr = guessServers(email)
	}
	out := DiscoverResult{
		Email: email, Provider: string(dr.Kind), ProviderLabel: dr.Label, IMAP: dr.IMAP, SMTP: dr.SMTP,
		JMAPSessionURL: dr.JMAPSessionURL, AppPasswordURL: dr.AppPasswordURL, UsernameHint: dr.UsernameHint, Help: dr.Help,
		AuthMethods: []string{},
	}
	if out.ProviderLabel == "" {
		host := ""
		if dr.IMAP != nil {
			host = dr.IMAP.Host
		}
		out.ProviderLabel = providerLabel(dr.Kind, email, host)
	}
	googleOK := s.googleOAuthUsable(r)
	msOK := s.microsoftConfigured(r.Context())
	for _, m := range dr.AuthMethods {
		switch m {
		case provider.AuthOAuth:
			if !googleOK {
				continue
			}
		case provider.AuthOAuthDevice:
			if !msOK {
				continue
			}
		}
		out.AuthMethods = append(out.AuthMethods, string(m))
	}
	// Microsoft: the browser sign-in comes first when the Hub has an https
	// address; the code sign-in stays as the fallback (security defaults
	// block it in many work tenants).
	if dr.Kind == provider.KindMicrosoft && msOK && s.microsoftOAuthUsable(r) {
		for i, m := range out.AuthMethods {
			if m == string(provider.AuthOAuthDevice) {
				out.AuthMethods = append(out.AuthMethods[:i], append([]string{string(provider.AuthOAuth)}, out.AuthMethods[i:]...)...)
				break
			}
		}
	}
	if len(out.AuthMethods) == 0 && dr.IMAP != nil {
		out.AuthMethods = []string{string(provider.AuthPassword)}
	}
	if len(out.AuthMethods) > 0 {
		switch provider.AuthMethod(out.AuthMethods[0]) {
		case provider.AuthPassword:
			out.Provider = string(provider.KindIMAP)
		case provider.AuthToken:
			out.Provider = string(provider.KindJMAP)
		}
	}
	if out.Provider == string(provider.KindGmail) && !googleOK && len(out.AuthMethods) == 0 {
		out.Help = "Gmail sign-in needs a Google OAuth client configured by the Hub admin (and an HTTPS address). You can use an app password with IMAP instead."
	}
	out.Help = httpx.Localize(r, out.Help)
	out.ProviderLabel = httpx.Localize(r, out.ProviderLabel)
	return httpx.OK(w, out)
}

// guessServers is the fallback when autodiscovery fails.
func guessServers(email string) provider.DiscoverResult {
	d := domainOf(email)
	return provider.DiscoverResult{
		Email: email, Kind: provider.KindIMAP, Label: providerLabel(provider.KindIMAP, email, ""),
		AuthMethods: []provider.AuthMethod{provider.AuthPassword},
		IMAP:        &provider.ServerConfig{Host: "imap." + d, Port: 993, Security: provider.SecurityTLS},
		SMTP:        &provider.ServerConfig{Host: "smtp." + d, Port: 587, Security: provider.SecurityStartTLS},
		Help:        "We couldn't detect the settings automatically; these are common defaults. Check your provider's help pages.",
		Source:      "guess",
	}
}

// ─── creating mailboxes ───

type newMailbox struct {
	ID          string // "" = new id
	IdentityID  string // "" = new id
	Kind        provider.Kind
	Email       string
	DisplayName string
	Color       string
	Config      mailboxConfig
	Creds       mailboxCreds
	Caps        provider.Caps
	// SharedVia: the mailbox whose sign-in opens this one (shared.go).
	SharedVia string
}

// createMailbox stores a verified mailbox with its default identity and
// starts its worker.
func (s *Service) createMailbox(ctx context.Context, userID string, nm newMailbox) (*mailboxRow, error) {
	id := nm.ID
	if id == "" {
		id = ids.New(ids.Mailbox)
	}
	sealed, err := s.d.Vault.SealJSON(ctx, userID, nm.Creds, "mailbox-cred:"+id)
	if err != nil {
		return nil, err
	}
	host := ""
	if nm.Config.IMAP != nil {
		host = nm.Config.IMAP.Host
	}
	if nm.Config.JMAPSessionURL != "" {
		if u, err := url.Parse(nm.Config.JMAPSessionURL); err == nil {
			host = u.Host
		}
	}
	label := providerLabel(nm.Kind, nm.Email, host)
	name := strings.TrimSpace(nm.DisplayName)
	var row *mailboxRow
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_mailboxes WHERE user_id = ?`, userID).Scan(&n); err != nil {
			return err
		}
		if s.d.Hosted != nil {
			var total int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_mailboxes`).Scan(&total); err != nil {
				return err
			}
			if err := s.d.Hosted.AllowMailbox(ctx, total); err != nil {
				return err
			}
		}
		color := nm.Color
		if color == "" || !validColor(color) {
			color = mailboxPalette[n%len(mailboxPalette)]
		}
		now := store.FormatTime(s.nowUTC())
		if _, err := tx.Exec(`INSERT INTO mail_mailboxes(id, user_id, email, display_name, provider, provider_label, color, status,
			sort_order, config, credentials, caps, created_at, updated_at, shared_via) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, userID, nm.Email, name, string(nm.Kind), label, color, StatusConnecting, n, jsonString(nm.Config), sealed,
			jsonString(nm.Caps), now, now, nm.SharedVia); err != nil {
			return err
		}
		if nm.IdentityID != "" {
			var x int
			if err := tx.QueryRowContext(ctx, `SELECT 1 FROM mail_identities WHERE id = ?`, nm.IdentityID).Scan(&x); err == nil {
				nm.IdentityID = "" // taken: use a new one
			}
		}
		ident := mailapi.Identity{ID: nm.IdentityID, MailboxID: id, Email: nm.Email, Name: name, IsDefault: true}
		if nm.SharedVia != "" {
			ident.Delegation = delegationSendAs // a shared mailbox sends as its own address
		}
		if _, err := s.createIdentity(ctx, tx, userID, ident); err != nil {
			return err
		}
		if err := s.emitMailbox(ctx, tx, userID, id); err != nil {
			return err
		}
		var err error
		row, err = s.loadMailbox(ctx, tx, userID, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.startWorker(id, userID)
	return row, nil
}

// checkConnection builds a throwaway adapter and verifies the credentials.
func (s *Service) checkConnection(ctx context.Context, cfg provider.Config) (provider.Caps, error) {
	a, err := s.providers.New(cfg)
	if err != nil {
		return provider.Caps{}, err
	}
	defer a.Close()
	cctx, cancel := context.WithTimeout(ctx, s.checkTimeout)
	defer cancel()
	if err := a.Check(cctx); err != nil {
		return provider.Caps{}, err
	}
	return a.Caps(), nil
}

// connectError turns a Check failure into a 422 with guidance.
func connectError(err error, host string) error {
	if provider.IsAuthError(err) {
		return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: httpx.CodeAuthFailed, Err: err,
			Message: "The server rejected the sign-in. Check the username and password. Gmail, iCloud, Yahoo and many others " +
				"require an app-specific password when two-step verification is on."}
	}
	var ne net.Error
	msg := "Couldn't connect"
	if host != "" {
		msg += " to " + host
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		msg += ": the connection timed out. Check the server name, port and security setting."
	default:
		msg += ": " + truncate(err.Error(), 200)
	}
	return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: httpx.CodeProviderError, Message: msg, Err: err}
}

func providerErr(err error, msg string) error {
	if provider.IsAuthError(err) {
		return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: httpx.CodeAuthFailed, Message: "The provider rejected the mailbox credentials.", Err: err}
	}
	if errors.Is(err, mailapi.ErrNotFound) {
		return httpx.NotFound("Mailbox")
	}
	return &httpx.Error{Status: http.StatusBadGateway, Code: httpx.CodeProviderError, Message: msg + ": " + truncate(err.Error(), 200), Err: err}
}

func validServer(c *ServerConfig) bool {
	if c == nil || strings.TrimSpace(c.Host) == "" || c.Port <= 0 || c.Port > 65535 {
		return false
	}
	switch c.Security {
	case provider.SecurityTLS, provider.SecurityStartTLS, provider.SecurityNone:
		return true
	}
	return false
}

func (s *Service) hAddMailbox(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req AddMailboxRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	email := lower(req.Email)
	if !validEmail(email) {
		return httpx.BadRequest("Enter a valid email address")
	}
	ctx := r.Context()
	if err := checkClientID(req.ID, ids.Mailbox); err != nil {
		return err
	}
	if err := checkClientID(req.IdentityID, ids.Identity); err != nil {
		return err
	}
	if req.ID != "" {
		found, err := s.existingByID(ctx, s.d.Store.R, "mail_mailboxes", p.UserID, req.ID)
		if err != nil {
			return err
		}
		if found { // repeated create (offline-first replay)
			m, err := s.loadMailbox(ctx, s.d.Store.R, p.UserID, req.ID)
			if err != nil {
				return err
			}
			return httpx.OK(w, s.localMailbox(ctx, p.UserID, m.api()))
		}
	}
	nm := newMailbox{ID: req.ID, IdentityID: req.IdentityID, Email: email, DisplayName: req.DisplayName, Color: req.Color}
	var cfg provider.Config
	var host string
	switch req.Kind {
	case "password":
		if req.Password == "" || !validServer(req.IMAP) || !validServer(req.SMTP) {
			return httpx.BadRequest("password, imap and smtp settings are required")
		}
		user := strings.TrimSpace(req.Username)
		if user == "" {
			user = email
		}
		nm.Kind = provider.KindIMAP
		nm.Config = mailboxConfig{IMAP: req.IMAP, SMTP: req.SMTP, Username: user}
		nm.Creds = mailboxCreds{Password: req.Password}
		host = req.IMAP.Host
		cfg = provider.Config{Kind: provider.KindIMAP, Email: email, IMAP: req.IMAP, SMTP: req.SMTP,
			Creds: provider.Credentials{Username: user, Password: req.Password}, Logger: s.log, Now: s.now}
	case "jmap":
		u, err := url.Parse(req.SessionURL)
		if err != nil || (u.Scheme != "https" && !(u.Scheme == "http" && s.d.Config.Dev)) || u.Host == "" || req.Token == "" {
			return httpx.BadRequest("A https sessionUrl and token are required")
		}
		nm.Kind = provider.KindJMAP
		nm.Config = mailboxConfig{JMAPSessionURL: req.SessionURL}
		nm.Creds = mailboxCreds{Token: req.Token}
		host = u.Host
		cfg = provider.Config{Kind: provider.KindJMAP, Email: email, JMAPSessionURL: req.SessionURL,
			Creds: provider.Credentials{Token: req.Token}, Logger: s.log, Now: s.now}
	case "oauth":
		// A device engine added a Microsoft mailbox with the device code flow
		// while the Hub was unreachable (DIRECT-MODE.md §11.4) and replays it
		// with the refresh token it obtained.
		return s.addOAuthMailboxFromDevice(w, r, p.UserID, req)
	default:
		return httpx.BadRequest(`kind must be "password" or "jmap"`)
	}
	var dup string
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT id FROM mail_mailboxes WHERE user_id = ? AND lower(email) = ? AND provider = ?`,
		p.UserID, email, string(nm.Kind)).Scan(&dup); err == nil {
		return httpx.Conflict("This mailbox is already connected. Update its credentials instead.", map[string]string{"mailboxId": dup})
	}
	caps, err := s.checkConnection(ctx, cfg)
	if err != nil {
		return connectError(err, host)
	}
	nm.Caps = caps
	m, err := s.createMailbox(ctx, p.UserID, nm)
	if err != nil {
		return err
	}
	s.kickContactSync(m.ID) // look for its address book (provcontacts.go)
	s.securityEvent(ctx, r, p.UserID, "mailbox_added", email)
	return httpx.OK(w, s.localMailbox(r.Context(), p.UserID, m.api()))
}

func (s *Service) hListMailboxes(w http.ResponseWriter, r *http.Request) error {
	ms, err := s.mailboxesAPI(r.Context(), httpx.MustPrincipal(r).UserID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	for i := range ms {
		if worker := s.workers[ms[i].ID]; worker != nil {
			ms[i].CheckPending = worker.pendingChecks.Load() != 0
		}
	}
	s.mu.Unlock()
	return httpx.OK(w, map[string]any{"mailboxes": ms})
}

func (s *Service) mailboxesAPI(ctx context.Context, userID string) ([]Mailbox, error) {
	rows, err := s.listMailboxRows(ctx, s.d.Store.R, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Mailbox, 0, len(rows))
	for _, m := range rows {
		out = append(out, s.localMailbox(ctx, userID, m.api()))
	}
	return out, nil
}

func (s *Service) hPatchMailbox(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req UpdateMailboxRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	id := r.PathValue("id")
	var out Mailbox
	var wake bool
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		m, err := s.loadMailbox(r.Context(), tx, p.UserID, id)
		if err != nil {
			return httpx.NotFound("Mailbox")
		}
		if req.DisplayName != nil {
			m.DisplayName = strings.TrimSpace(*req.DisplayName)
		}
		if req.Color != nil {
			if !validColor(*req.Color) || *req.Color == "" {
				return httpx.BadRequest("Invalid color")
			}
			m.Color = *req.Color
		}
		if req.Notify != nil {
			switch *req.Notify {
			case "default", "all", "vip", "people", "none":
				m.Notify = *req.Notify
			default:
				return httpx.BadRequest("Invalid notify value")
			}
		}
		if req.Sound != nil {
			if !validSound(*req.Sound) {
				return httpx.BadRequest("Invalid sound")
			}
			m.Sound = *req.Sound
		}
		if req.SortOrder != nil {
			m.SortOrder = *req.SortOrder
		}
		if req.Paused != nil && *req.Paused != m.Paused {
			m.Paused = *req.Paused
			wake = true
		}
		if _, err := tx.Exec(`UPDATE mail_mailboxes SET display_name = ?, color = ?, notify = ?, sound = ?, sort_order = ?, paused = ?, updated_at = ? WHERE id = ?`,
			m.DisplayName, m.Color, m.Notify, m.Sound, m.SortOrder, b2i(m.Paused), store.Now(), id); err != nil {
			return err
		}
		out = m.api()
		return s.d.Changes.Upsert(tx, p.UserID, entMailbox, id, s.emittedMailbox(r.Context(), p.UserID, out))
	})
	if err != nil {
		return err
	}
	if wake {
		s.getWorker(id, p.UserID).wake()
	}
	return httpx.OK(w, s.localMailbox(r.Context(), p.UserID, out))
}

func (s *Service) hDeleteMailbox(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	m, err := s.loadMailbox(r.Context(), s.d.Store.R, p.UserID, r.PathValue("id"))
	if errors.Is(err, mailapi.ErrNotFound) {
		return httpx.NoContent(w) // already gone: deletes are idempotent
	}
	if err != nil {
		return httpx.NotFound("Mailbox")
	}
	// Shared mailboxes opened with its sign-in go with it (shared.go).
	kids, err := s.sharedChildren(r.Context(), p.UserID, m.ID)
	if err != nil {
		return err
	}
	for _, k := range append(kids, m) {
		if err := s.deleteMailbox(r.Context(), k); err != nil {
			return err
		}
		s.securityEvent(r.Context(), r, p.UserID, "mailbox_removed", k.Email)
	}
	return httpx.NoContent(w)
}

// deleteMailbox removes everything the Hub stored for a mailbox (nothing is
// deleted at the provider).
func (s *Service) deleteMailbox(ctx context.Context, m *mailboxRow) error {
	s.stopWorker(m.ID)
	userID := m.UserID
	var msgIDs []string
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var err error
		msgIDs, err = queryStrings(ctx, tx, `SELECT id FROM mail_messages WHERE mailbox_id = ?`, m.ID)
		if err != nil {
			return err
		}
		threads, err := queryStrings(ctx, tx, `SELECT DISTINCT thread_id FROM mail_messages WHERE mailbox_id = ?`, m.ID)
		if err != nil {
			return err
		}
		folders, err := queryStrings(ctx, tx, `SELECT id FROM mail_folders WHERE mailbox_id = ?`, m.ID)
		if err != nil {
			return err
		}
		idents, err := queryStrings(ctx, tx, `SELECT id FROM mail_identities WHERE mailbox_id = ?`, m.ID)
		if err != nil {
			return err
		}
		// Added again later, its mail must not count as new (notify.go).
		if err := s.rememberRemovedMailbox(tx, m); err != nil {
			return err
		}
		if err := deleteProviderContacts(tx, m.ID); err != nil {
			return err
		}
		for _, q := range []string{
			`DELETE FROM mail_fts WHERE rowid IN (SELECT n FROM mail_messages WHERE mailbox_id = ?)`,
			`DELETE FROM mail_message_folders WHERE message_id IN (SELECT id FROM mail_messages WHERE mailbox_id = ?)`,
			`DELETE FROM mail_message_tags WHERE message_id IN (SELECT id FROM mail_messages WHERE mailbox_id = ?)`,
			`DELETE FROM mail_attachments WHERE message_id IN (SELECT id FROM mail_messages WHERE mailbox_id = ?)`,
			`DELETE FROM mail_outlook_reactions WHERE message_id IN (SELECT id FROM mail_messages WHERE mailbox_id = ?)`,
			`DELETE FROM mail_messages WHERE mailbox_id = ?`,
			`DELETE FROM mail_folders WHERE mailbox_id = ?`,
			`DELETE FROM mail_identities WHERE mailbox_id = ?`,
			`DELETE FROM mail_ops WHERE mailbox_id = ?`,
			`DELETE FROM mail_unsettled WHERE mailbox_id = ?`,
			`DELETE FROM mail_tag_remotes WHERE mailbox_id = ?`,
			`DELETE FROM mail_thread_keys WHERE key LIKE 'p:' || ? || ':%'`,
			`DELETE FROM mail_mailboxes WHERE id = ?`,
		} {
			if _, err := tx.Exec(q, m.ID); err != nil {
				return err
			}
		}
		for _, f := range folders {
			if err := s.d.Changes.Delete(tx, userID, entFolder, f); err != nil {
				return err
			}
		}
		for _, i := range idents {
			if err := s.d.Changes.Delete(tx, userID, entIdentity, i); err != nil {
				return err
			}
		}
		sp, err := s.listSpacesTx(ctx, tx, userID)
		if err != nil {
			return err
		}
		for _, x := range sp {
			var rest []string
			for _, id := range x.MailboxIDs {
				if id != m.ID {
					rest = append(rest, id)
				}
			}
			if len(rest) != len(x.MailboxIDs) {
				x.MailboxIDs = nonNil(rest)
				if _, err := tx.Exec(`UPDATE mail_spaces SET mailbox_ids = ? WHERE id = ?`, jsonString(x.MailboxIDs), x.ID); err != nil {
					return err
				}
				if err := s.d.Changes.Upsert(tx, userID, entSpace, x.ID, x); err != nil {
					return err
				}
			}
		}
		res, err := s.recomputeThreads(ctx, tx, userID, threads, s.prefs(ctx, userID).Screener)
		if err != nil {
			return err
		}
		if len(threads) <= 500 {
			if err := s.emitRecomputed(ctx, tx, userID, res, nil); err != nil {
				return err
			}
		} else if err := s.emitInvalidate(tx, userID, m.ID); err != nil {
			return err
		}
		return s.d.Changes.Delete(tx, userID, entMailbox, m.ID)
	})
	if err != nil {
		return err
	}
	for _, id := range msgIDs {
		s.removeBlobs(userID, id)
	}
	return nil
}

func (s *Service) listSpacesTx(ctx context.Context, q querier, userID string) ([]Space, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, color, icon, mailbox_ids, sort_order FROM mail_spaces WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Space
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

// ─── credentials & resync ───

func (s *Service) hUpdateCredentials(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req UpdateCredentialsRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	m, err := s.loadMailbox(ctx, s.d.Store.R, p.UserID, r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("Mailbox")
	}
	creds, err := s.loadCreds(ctx, p.UserID, m.ID)
	if err != nil {
		return err
	}
	cfgM := m.Config
	var cfg provider.Config
	host := ""
	switch provider.Kind(m.Provider) {
	case provider.KindIMAP:
		if req.Username != nil && strings.TrimSpace(*req.Username) != "" {
			cfgM.Username = strings.TrimSpace(*req.Username)
		}
		if req.IMAP != nil {
			if !validServer(req.IMAP) {
				return httpx.BadRequest("Invalid IMAP settings")
			}
			cfgM.IMAP = req.IMAP
		}
		if req.SMTP != nil {
			if !validServer(req.SMTP) {
				return httpx.BadRequest("Invalid SMTP settings")
			}
			cfgM.SMTP = req.SMTP
		}
		if req.Password != nil && *req.Password != "" {
			creds.Password = *req.Password
		}
		if cfgM.IMAP != nil {
			host = cfgM.IMAP.Host
		}
		user := cfgM.Username
		if user == "" {
			user = m.Email
		}
		cfg = provider.Config{Kind: provider.KindIMAP, Email: m.Email, IMAP: cfgM.IMAP, SMTP: cfgM.SMTP,
			Creds: provider.Credentials{Username: user, Password: creds.Password}, Logger: s.log, Now: s.now}
	case provider.KindJMAP:
		if req.Token != nil && *req.Token != "" {
			creds.Token = *req.Token
		}
		cfg = provider.Config{Kind: provider.KindJMAP, Email: m.Email, JMAPSessionURL: cfgM.JMAPSessionURL,
			Creds: provider.Credentials{Token: creds.Token}, Logger: s.log, Now: s.now}
	default:
		return httpx.BadRequest("Reconnect this mailbox by signing in with the provider again")
	}
	if _, err := s.checkConnection(ctx, cfg); err != nil {
		return connectError(err, host)
	}
	if err := s.saveCredentials(ctx, m, cfgM, creds); err != nil {
		return err
	}
	m, err = s.loadMailbox(ctx, s.d.Store.R, p.UserID, m.ID)
	if err != nil {
		return err
	}
	return httpx.OK(w, s.localMailbox(r.Context(), p.UserID, m.api()))
}

// saveCredentials stores new credentials, resets the auth state and wakes the worker.
func (s *Service) saveCredentials(ctx context.Context, m *mailboxRow, cfg mailboxConfig, creds mailboxCreds) error {
	sealed, err := s.d.Vault.SealJSON(ctx, m.UserID, creds, "mailbox-cred:"+m.ID)
	if err != nil {
		return err
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE mail_mailboxes SET config = ?, credentials = ?, creds_version = creds_version + 1, auth_notified = 0,
			status = CASE WHEN status IN ('auth_error', 'degraded') THEN 'connecting' ELSE status END, status_message = '',
			creds_obtained_at = ?, updated_at = ? WHERE id = ?`, jsonString(cfg), sealed, store.Now(), store.Now(), m.ID); err != nil {
			return err
		}
		return s.emitMailbox(ctx, tx, m.UserID, m.ID)
	})
	if err != nil {
		return err
	}
	s.getWorker(m.ID, m.UserID).wake()
	return nil
}

// persistToken re-seals a refreshed OAuth token (outside any transaction).
func (s *Service) persistToken(ctx context.Context, userID, mailboxID string, tok *oauth2.Token) error {
	creds, err := s.loadCreds(ctx, userID, mailboxID)
	if err != nil {
		return err
	}
	creds.OAuth = tok
	sealed, err := s.d.Vault.SealJSON(ctx, userID, creds, "mailbox-cred:"+mailboxID)
	if err != nil {
		return err
	}
	if err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE mail_mailboxes SET credentials = ? WHERE id = ?`, sealed, mailboxID)
		return err
	}); err != nil {
		return err
	}
	return nil
}

// hCheckMail serves POST /api/v1/mailboxes/check {mailboxId?}: "check for
// new mail now" (pull to refresh). It wakes the sync loop of one mailbox or of
// all of the user's and returns at once; what the check finds arrives through
// the change feed. Every engine serves it (a device checks the providers
// itself).
func (s *Service) hCheckMail(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var req struct {
		MailboxID string `json:"mailboxId"`
	}
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(r, &req); err != nil {
			return err
		}
	}
	rows, err := s.listMailboxRows(r.Context(), s.d.Store.R, p.UserID)
	if err != nil {
		return err
	}
	checking := []string{}
	found := req.MailboxID == ""
	for _, m := range rows {
		if req.MailboxID != "" && m.ID != req.MailboxID {
			continue
		}
		found = true
		if m.Paused || m.waitingForCredentials() {
			continue // nothing to ask until it is resumed or reconnected
		}
		worker := s.getWorker(m.ID, m.UserID)
		worker.pendingChecks.Add(1)
		worker.wake()
		checking = append(checking, m.ID)
	}
	if !found {
		return httpx.NotFound("Mailbox")
	}
	return httpx.OK(w, map[string]any{"mailboxIds": checking})
}

func (s *Service) hResync(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	id := r.PathValue("id")
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		now := store.FormatTime(s.nowUTC())
		res, err := tx.Exec(`UPDATE mail_mailboxes SET sync_state = NULL, full_sync_state = NULL, resyncing = 1, bulk_since = ?, updated_at = ?
			WHERE id = ? AND user_id = ?`, now, now, id, p.UserID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return httpx.NotFound("Mailbox")
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.getWorker(id, p.UserID).wake()
	return httpx.NoContent(w)
}

// MailboxEmail implements mailapi.Core.
func (s *Service) MailboxEmail(ctx context.Context, userID, mailboxID string) (string, error) {
	m, err := s.loadMailbox(ctx, s.d.Store.R, userID, mailboxID)
	if err != nil {
		return "", err
	}
	return m.Email, nil
}

var _ = fmt.Sprint

// addOAuthMailboxFromDevice creates a Microsoft mailbox from a refresh token
// a device obtained (native device sessions only).
func (s *Service) addOAuthMailboxFromDevice(w http.ResponseWriter, r *http.Request, userID string, req AddMailboxRequest) error {
	p := httpx.MustPrincipal(r)
	if !vaultClient(p) {
		return httpx.Forbidden("Only the desktop and mobile apps can add mailboxes this way.")
	}
	if req.Provider != string(provider.KindMicrosoft) || req.RefreshToken == "" {
		return httpx.BadRequest(`provider "microsoft" and refreshToken are required`)
	}
	ctx := r.Context()
	email := lower(req.Email)
	oc, err := s.microsoftConfig(ctx)
	if err != nil {
		return err
	}
	tok, err := oc.TokenSource(s.oauthCtx(ctx), &oauth2.Token{RefreshToken: req.RefreshToken}).Token()
	if err != nil {
		return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: httpx.CodeAuthFailed, Message: "Microsoft rejected the sign-in.", Err: err}
	}
	if tok.RefreshToken == "" {
		tok.RefreshToken = req.RefreshToken
	}
	m, err := s.connectOAuthMailboxWithIDs(ctx, r, userID, provider.KindMicrosoft, email, tok, req.ID, req.IdentityID)
	if err != nil {
		return err
	}
	return httpx.OK(w, s.localMailbox(r.Context(), p.UserID, m.api()))
}

// validSound reports a protocol MailboxSound.
func validSound(s string) bool {
	switch s {
	case "default", "chime", "bell", "ping", "none":
		return true
	}
	return false
}
