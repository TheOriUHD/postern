package mail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"postern/hub/internal/httpx"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Microsoft shared and delegated mailboxes (capability "sharedMailboxes").
// POST /mailboxes/{id}/shared adds the mailbox `email` as a mailbox of its
// own (sharedVia = {id}) that has no sign-in of its own: its adapter uses the
// parent's token and Graph's /users/{email} instead of /me for everything
// (sync, folders, bodies, changes, sending, imports). The IMAP doorbell signs
// in as the user, so shared mailboxes are polled. The parent needs the
// "sharedMailboxes" extra (Mail.ReadWrite.Shared, Mail.Send.Shared); removing
// it removes its shared mailboxes. Device engines get the parent's refresh
// token for them through the vault (VaultMailbox.graphUser).
//
// Gmail has nothing like it: the Gmail API can't open a delegator's mailbox
// with the delegate's token, so Gmail delegation isn't offered; Gmail "send
// mail as" addresses come from alias discovery instead.

// AddSharedMailboxRequest is protocol AddSharedMailboxRequest.
type AddSharedMailboxRequest struct {
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
}

func (s *Service) hAddSharedMailbox(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req AddSharedMailboxRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	parent, err := s.loadMailbox(ctx, s.d.Store.R, p.UserID, r.PathValue("id"))
	if err != nil || parent.Provider != string(provider.KindMicrosoft) || parent.SharedVia != "" {
		return httpx.NotFound("Mailbox")
	}
	if !parent.hasGrant(provider.GrantShared) {
		return httpx.Forbidden("Allow shared mailboxes for " + parent.Email + " first.")
	}
	email := lower(req.Email)
	if !validEmail(email) {
		return httpx.BadRequest("Enter a valid email address")
	}
	if strings.EqualFold(email, parent.Email) {
		return httpx.BadRequest("That's the address of the mailbox itself.")
	}
	var dup string
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT id FROM mail_mailboxes WHERE user_id = ? AND lower(email) = ? AND provider = ?`,
		p.UserID, email, string(provider.KindMicrosoft)).Scan(&dup); err == nil {
		return httpx.Conflict("This mailbox is already connected.", map[string]string{"mailboxId": dup})
	}
	cfg, err := s.sharedConfig(ctx, parent, email)
	if err != nil {
		return err
	}
	caps, err := s.checkConnection(ctx, cfg)
	if err != nil {
		return sharedAccessError(err, email)
	}
	m, err := s.createMailbox(ctx, p.UserID, newMailbox{Kind: provider.KindMicrosoft, Email: email, DisplayName: req.DisplayName,
		Caps: caps, SharedVia: parent.ID})
	if err != nil {
		return err
	}
	s.securityEvent(ctx, r, p.UserID, "mailbox_added", email+" (shared via "+parent.Email+")")
	return httpx.OK(w, m.api())
}

// sharedAccessError explains why Graph didn't open the shared mailbox.
func sharedAccessError(err error, email string) error {
	msg := err.Error()
	switch {
	case provider.IsAuthError(err):
		return &httpx.Error{Status: http.StatusForbidden, Code: httpx.CodeForbidden, Message: "You don't have access to " + email + ".", Err: err}
	case strings.Contains(msg, "404") || strings.Contains(msg, "ErrorInvalidUser") || strings.Contains(msg, "ResourceNotFound") ||
		strings.Contains(msg, "MailboxNotEnabledForRESTAPI"):
		return &httpx.Error{Status: http.StatusNotFound, Code: httpx.CodeNotFound, Message: "There's no mailbox " + email + " that you can open.", Err: err}
	}
	return providerErr(err, "Couldn't open the mailbox")
}

// sharedConfig is the adapter configuration of a shared mailbox: the
// parent's sign-in, the shared address as the Graph user.
func (s *Service) sharedConfig(ctx context.Context, parent *mailboxRow, email string) (provider.Config, error) {
	creds, err := s.loadCreds(ctx, parent.UserID, parent.ID)
	if err != nil {
		return provider.Config{}, err
	}
	if creds.OAuth == nil {
		return provider.Config{}, &provider.AuthError{Err: errors.New("the mailbox it is shared through has no sign-in")}
	}
	ts, err := s.tokenSource(ctx, parent, creds.OAuth)
	if err != nil {
		return provider.Config{}, err
	}
	return provider.Config{Kind: provider.KindMicrosoft, Email: email, GraphUser: email,
		Creds: provider.Credentials{OAuth: ts}, Logger: s.log.With("mailbox", parent.ID, "shared", email), Now: s.now,
		QuotaShare: hubQuotaShare}, nil
}

// buildSharedAdapter builds the adapter of a shared mailbox (Hub mode).
func (s *Service) buildSharedAdapter(ctx context.Context, m *mailboxRow) (provider.Adapter, error) {
	parent, err := s.loadMailbox(ctx, s.d.Store.R, m.UserID, m.SharedVia)
	if err != nil {
		return nil, &provider.AuthError{Err: errors.New("the mailbox it is shared through is gone")}
	}
	cfg, err := s.sharedConfig(ctx, parent, m.Email)
	if err != nil {
		return nil, err
	}
	cfg.Logger = s.log.With("mailbox", m.ID, "provider", m.Provider)
	return s.providers.New(cfg)
}

// sharedChildren lists the shared mailboxes opened through mailbox id.
func (s *Service) sharedChildren(ctx context.Context, userID, id string) ([]*mailboxRow, error) {
	ids, err := queryStrings(ctx, s.d.Store.R, `SELECT id FROM mail_mailboxes WHERE user_id = ? AND shared_via = ?`, userID, id)
	if err != nil {
		return nil, err
	}
	var out []*mailboxRow
	for _, cid := range ids {
		if m, err := s.loadMailbox(ctx, s.d.Store.R, userID, cid); err == nil {
			out = append(out, m)
		}
	}
	return out, nil
}

// wakeShared: the parent signed in again; its shared mailboxes try again too.
func (s *Service) wakeShared(ctx context.Context, parent *mailboxRow) {
	kids, err := s.sharedChildren(ctx, parent.UserID, parent.ID)
	if err != nil {
		return
	}
	for _, k := range kids {
		_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
			if _, err := tx.Exec(`UPDATE mail_mailboxes SET creds_version = creds_version + 1, auth_notified = 0,
				status = CASE WHEN status IN ('auth_error', 'degraded') THEN 'connecting' ELSE status END, status_message = '' WHERE id = ?`, k.ID); err != nil {
				return err
			}
			return s.emitMailbox(ctx, tx, k.UserID, k.ID)
		})
		s.getWorker(k.ID, k.UserID).wake()
	}
}

// ─── alias discovery ───

// DiscoveredAlias is protocol DiscoveredAlias.
type DiscoveredAlias struct {
	Email       string `json:"email"`
	Name        string `json:"name,omitempty"`
	Verified    bool   `json:"verified"`
	Primary     bool   `json:"primary"`
	HasIdentity bool   `json:"hasIdentity"`
}

func (s *Service) gmailBase() string {
	if s.oauthEP.GmailBase != "" {
		return s.oauthEP.GmailBase
	}
	return "https://gmail.googleapis.com"
}

// hAliases serves GET /mailboxes/{id}/aliases (capability "aliasDiscovery"):
// Gmail "send mail as" (users.settings.sendAs, allowed by the mail scope),
// Microsoft proxy addresses (/me, User.Read), JMAP identities. IMAP has no
// such list (supported=false).
func (s *Service) hAliases(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	m, err := s.loadMailbox(ctx, s.d.Store.R, p.UserID, r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("Mailbox")
	}
	aliases, supported, err := s.discoverAliases(ctx, m)
	if err != nil {
		return providerErr(err, "Couldn't read the addresses")
	}
	idents, err := scanIdentities(ctx, s.d.Store.R, `user_id = ? AND mailbox_id = ?`, p.UserID, m.ID)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, i := range idents {
		have[lower(i.Email)] = true
	}
	out := []DiscoveredAlias{}
	seen := map[string]bool{}
	for _, a := range aliases {
		a.Email = lower(a.Email)
		if !validEmail(a.Email) || seen[a.Email] {
			continue
		}
		seen[a.Email] = true
		a.Primary = a.Primary || a.Email == lower(m.Email)
		a.HasIdentity = have[a.Email]
		out = append(out, a)
	}
	return httpx.OK(w, map[string]any{"aliases": out, "supported": supported})
}

func (s *Service) discoverAliases(ctx context.Context, m *mailboxRow) ([]DiscoveredAlias, bool, error) {
	switch provider.Kind(m.Provider) {
	case provider.KindGmail:
		creds, err := s.loadCreds(ctx, m.UserID, m.ID)
		if err != nil {
			return nil, true, err
		}
		hc, err := s.oauthClient(ctx, m, creds)
		if err != nil {
			return nil, true, err
		}
		var out struct {
			SendAs []struct {
				SendAsEmail        string `json:"sendAsEmail"`
				DisplayName        string `json:"displayName"`
				IsPrimary          bool   `json:"isPrimary"`
				VerificationStatus string `json:"verificationStatus"`
			} `json:"sendAs"`
		}
		if err := getJSON(ctx, hc, s.gmailBase()+"/gmail/v1/users/me/settings/sendAs", "", &out); err != nil {
			return nil, true, err
		}
		var list []DiscoveredAlias
		for _, a := range out.SendAs {
			list = append(list, DiscoveredAlias{Email: a.SendAsEmail, Name: a.DisplayName, Primary: a.IsPrimary,
				Verified: a.IsPrimary || strings.EqualFold(a.VerificationStatus, "accepted")})
		}
		return list, true, nil
	case provider.KindMicrosoft:
		if m.SharedVia != "" {
			// Reading another mailbox's proxy addresses needs directory access.
			return []DiscoveredAlias{{Email: m.Email, Primary: true, Verified: true}}, true, nil
		}
		creds, err := s.loadCreds(ctx, m.UserID, m.ID)
		if err != nil {
			return nil, true, err
		}
		hc, err := s.oauthClient(ctx, m, creds)
		if err != nil {
			return nil, true, err
		}
		var me struct {
			Mail              string   `json:"mail"`
			UserPrincipalName string   `json:"userPrincipalName"`
			ProxyAddresses    []string `json:"proxyAddresses"`
		}
		if err := getJSON(ctx, hc, s.graphBase()+"/me?$select=proxyAddresses,mail,userPrincipalName", "", &me); err != nil {
			return nil, true, err
		}
		var list []DiscoveredAlias
		for _, pa := range me.ProxyAddresses {
			kind, addr, ok := strings.Cut(pa, ":")
			if !ok || !strings.EqualFold(kind, "smtp") {
				continue
			}
			list = append(list, DiscoveredAlias{Email: addr, Primary: kind == "SMTP", Verified: true})
		}
		for _, a := range []string{me.Mail, me.UserPrincipalName} {
			if strings.Contains(a, "@") {
				list = append(list, DiscoveredAlias{Email: a, Primary: strings.EqualFold(a, m.Email), Verified: true})
			}
		}
		return list, true, nil
	case provider.KindJMAP:
		creds, err := s.loadCreds(ctx, m.UserID, m.ID)
		if err != nil {
			return nil, true, err
		}
		return s.jmapIdentities(ctx, m.Config.JMAPSessionURL, "Bearer "+creds.Token)
	}
	return []DiscoveredAlias{}, false, nil
}

// jmapIdentities runs Identity/get (RFC 8621 §6).
func (s *Service) jmapIdentities(ctx context.Context, sessionURL, auth string) ([]DiscoveredAlias, bool, error) {
	var sess struct {
		APIURL          string            `json:"apiUrl"`
		PrimaryAccounts map[string]string `json:"primaryAccounts"`
	}
	if err := getJSON(ctx, s.httpClient, sessionURL, auth, &sess); err != nil {
		return nil, true, err
	}
	acct := sess.PrimaryAccounts["urn:ietf:params:jmap:submission"]
	if acct == "" {
		return []DiscoveredAlias{}, false, nil
	}
	su, err1 := url.Parse(sessionURL)
	au, err2 := url.Parse(sess.APIURL)
	if err1 != nil || err2 != nil {
		return nil, true, errors.New("jmap: bad apiUrl")
	}
	au = su.ResolveReference(au)
	if au.Scheme != su.Scheme || au.Host != su.Host {
		return nil, true, errors.New("jmap: apiUrl on another host")
	}
	body, _ := json.Marshal(map[string]any{
		"using":       []string{"urn:ietf:params:jmap:core", "urn:ietf:params:jmap:submission"},
		"methodCalls": []any{[]any{"Identity/get", map[string]any{"accountId": acct, "ids": nil}, "0"}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, au.String(), strings.NewReader(string(body)))
	if err != nil {
		return nil, true, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", auth)
	var out struct {
		MethodResponses []json.RawMessage `json:"methodResponses"`
	}
	if err := doJSON(s.httpClient, req, &out); err != nil {
		return nil, true, err
	}
	var list []DiscoveredAlias
	for _, raw := range out.MethodResponses {
		var call []json.RawMessage
		if json.Unmarshal(raw, &call) != nil || len(call) < 2 {
			continue
		}
		var res struct {
			List []struct {
				Name  string `json:"name"`
				Email string `json:"email"`
			} `json:"list"`
		}
		if json.Unmarshal(call[1], &res) != nil {
			continue
		}
		for _, i := range res.List {
			if strings.HasPrefix(i.Email, "*@") {
				continue // a wildcard identity: any address of the domain
			}
			list = append(list, DiscoveredAlias{Email: i.Email, Name: i.Name, Verified: true})
		}
	}
	return list, true, nil
}

// statusError is a provider answer other than 2xx.
type statusError struct {
	Status int
	Body   string
}

func (e *statusError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Status, e.Body) }

func getJSON(ctx context.Context, hc *http.Client, u, auth string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	return doJSON(hc, req, out)
}

func doJSON(hc *http.Client, req *http.Request, out any) error {
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		e := &statusError{Status: resp.StatusCode, Body: truncate(strings.TrimSpace(string(b)), 200)}
		if resp.StatusCode == http.StatusUnauthorized {
			return &provider.AuthError{Err: e}
		}
		return e
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}
