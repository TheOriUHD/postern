package clientmode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/changelog"
	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers"
	"postern/hub/internal/providers/microsoft"
	"postern/hub/internal/store"
)

// Credentials on an offline-first device (DIRECT-MODE.md §11.4): new
// credentials a device obtains are uploaded to the Hub (PUT
// /vault/mailboxes/{id}, write-behind); while the Hub is unreachable the
// engine itself re-authenticates and adds password/JMAP mailboxes and runs
// the Microsoft device-code flow (client id and tenant from the cached
// vault): it verifies with the adapter, stores the credentials sealed,
// starts syncing and queues the Hub write. Google needs the Hub.

// queueVaultUpdate queues a credential upsync (only the newest per mailbox is kept).
func (e *Engine) queueVaultUpdate(ctx context.Context, mailboxID string, upd map[string]any) {
	upd["obtainedAt"] = store.FormatTime(e.clock())
	body, _ := json.Marshal(upd)
	if err := e.enqueue(ctx, queuedReq{Method: http.MethodPut, Path: "/api/v1/vault/mailboxes/" + mailboxID, Body: body,
		Kind: qVault, Entity: "vault", EntityID: mailboxID}); err != nil {
		e.log.Warn("queue a credential upsync", "mailbox", mailboxID, "err", err)
	}
}

// localCredsPending reports a mailbox whose local credentials are newer than
// the Hub's (an upsync or the mailbox itself is still queued): vault
// refreshes keep the local entry.
func (e *Engine) localCredsPending(ctx context.Context, mailboxID string) bool {
	return e.pendingFor(ctx, "vault", mailboxID) > 0 || e.pendingFor(ctx, "mailbox", mailboxID) > 0
}

// storeLocalVault writes a vault entry obtained on this device.
func (e *Engine) storeLocalVault(ctx context.Context, ent vaultMailbox) error {
	plain, err := json.Marshal(ent)
	if err != nil {
		return err
	}
	sealed, err := e.vault.SealHub(plain, aadVault+ent.MailboxID)
	if err != nil {
		return err
	}
	err = e.st.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO client_vault(mailbox_id, sealed, hub_updated_at, rotated_refresh, rotated_base, updated_at)
			VALUES (?, ?, ?, NULL, NULL, ?) ON CONFLICT(mailbox_id) DO UPDATE SET sealed = excluded.sealed,
			hub_updated_at = excluded.hub_updated_at, rotated_refresh = NULL, rotated_base = NULL, updated_at = excluded.updated_at`,
			ent.MailboxID, sealed, ent.UpdatedAt, store.Now())
		return err
	})
	e.dropCreds(ent.MailboxID)
	return err
}

func (e *Engine) registry() provider.Registry {
	if e.opts.Registry != nil {
		return e.opts.Registry
	}
	return providers.Registry()
}

// checkCreds verifies credentials with a throwaway adapter.
func (e *Engine) checkCreds(ctx context.Context, cfg provider.Config, host string) error {
	cfg.Logger = e.log
	a, err := e.registry().New(cfg)
	if err != nil {
		return httpx.BadRequest("Unsupported mailbox: %v", err)
	}
	defer a.Close()
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := a.Check(cctx); err != nil {
		if provider.IsAuthError(err) {
			return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: httpx.CodeAuthFailed, Err: err,
				Message: "The server rejected the sign-in. Check the username and password. Many providers require an app-specific password."}
		}
		msg := "Couldn't connect"
		if host != "" {
			msg += " to " + host
		}
		var ne net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
			msg += ": the connection timed out."
		} else {
			msg += ": " + truncate(err.Error(), 200)
		}
		return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: httpx.CodeProviderError, Message: msg, Err: err}
	}
	return nil
}

func validServer(c *provider.ServerConfig) bool {
	if c == nil || strings.TrimSpace(c.Host) == "" || c.Port <= 0 || c.Port > 65535 {
		return false
	}
	switch c.Security {
	case provider.SecurityTLS, provider.SecurityStartTLS, provider.SecurityNone:
		return true
	}
	return false
}

// localMailbox answers with the local Mailbox (mail-core's view).
func (e *Engine) localMailbox(w http.ResponseWriter, ctx context.Context, p *core.Principal, id string) error {
	cur, ok, err := e.localFind(ctx, p, "mailbox", id)
	if err != nil {
		return httpx.Internal(err)
	}
	if !ok {
		return httpx.NotFound("Mailbox")
	}
	return httpx.OK(w, cur)
}

// localCredentials: PUT /mailboxes/{id}/credentials while the Hub is away.
func (e *Engine) localCredentials(w http.ResponseWriter, r *http.Request, rt ctlRoute, body []byte) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req struct {
		Password *string                `json:"password"`
		Token    *string                `json:"token"`
		Username *string                `json:"username"`
		IMAP     *provider.ServerConfig `json:"imap"`
		SMTP     *provider.ServerConfig `json:"smtp"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return httpx.BadRequest("Invalid JSON body")
	}
	ent, _, ok, err := e.loadVault(ctx, rt.id)
	if err != nil {
		return httpx.Internal(err)
	}
	if !ok {
		return httpx.NotFound("Mailbox")
	}
	upd := map[string]any{}
	host := ""
	cfg := provider.Config{Kind: provider.Kind(ent.Provider), Email: ent.Email}
	switch provider.Kind(ent.Provider) {
	case provider.KindIMAP:
		if ent.OAuth != nil {
			return errUnreachable(errors.New("google mailbox"))
		}
		if req.Username != nil && strings.TrimSpace(*req.Username) != "" {
			ent.Username = strings.TrimSpace(*req.Username)
			upd["username"] = ent.Username
		}
		if req.IMAP != nil {
			if !validServer(req.IMAP) {
				return httpx.BadRequest("Invalid IMAP settings")
			}
			ent.IMAP, upd["imap"] = req.IMAP, req.IMAP
		}
		if req.SMTP != nil {
			if !validServer(req.SMTP) {
				return httpx.BadRequest("Invalid SMTP settings")
			}
			ent.SMTP, upd["smtp"] = req.SMTP, req.SMTP
		}
		if req.Password != nil && *req.Password != "" {
			ent.Password, upd["password"] = *req.Password, *req.Password
		}
		if ent.Username == "" {
			ent.Username = ent.Email
		}
		if ent.IMAP != nil {
			host = ent.IMAP.Host
		}
		cfg.IMAP, cfg.SMTP = ent.IMAP, ent.SMTP
		cfg.Creds = provider.Credentials{Username: ent.Username, Password: ent.Password}
	case provider.KindJMAP:
		if req.Token != nil && *req.Token != "" {
			ent.Token, upd["token"] = *req.Token, *req.Token
		}
		cfg.JMAPSessionURL, cfg.Creds = ent.JMAPSessionURL, provider.Credentials{Token: ent.Token}
	default:
		// OAuth mailboxes re-authenticate with the provider (Microsoft: the
		// device code flow; Google needs the Hub).
		return httpx.BadRequest("Reconnect this mailbox by signing in with the provider again")
	}
	if err := e.checkCreds(ctx, cfg, host); err != nil {
		return err
	}
	ent.UpdatedAt = store.FormatTime(e.clock())
	if err := e.storeLocalVault(ctx, ent); err != nil {
		return httpx.Internal(err)
	}
	e.queueVaultUpdate(ctx, rt.id, upd)
	e.reapplyMailboxes(ctx, []string{rt.id})
	return e.localMailbox(w, ctx, p, rt.id)
}

// localAddMailbox: POST /mailboxes (password / JMAP) while the Hub is away.
func (e *Engine) localAddMailbox(w http.ResponseWriter, r *http.Request, _ ctlRoute, body []byte) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req map[string]json.RawMessage
	if err := json.Unmarshal(body, &req); err != nil {
		return httpx.BadRequest("Invalid JSON body")
	}
	var in struct {
		Kind        string                 `json:"kind"`
		Email       string                 `json:"email"`
		DisplayName string                 `json:"displayName"`
		Username    string                 `json:"username"`
		Password    string                 `json:"password"`
		IMAP        *provider.ServerConfig `json:"imap"`
		SMTP        *provider.ServerConfig `json:"smtp"`
		SessionURL  string                 `json:"sessionUrl"`
		Token       string                 `json:"token"`
		Color       string                 `json:"color"`
	}
	_ = json.Unmarshal(body, &in)
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if !strings.Contains(email, "@") || strings.ContainsAny(email, " <>") {
		return httpx.BadRequest("Enter a valid email address")
	}
	id, identityID := ids.New(ids.Mailbox), ids.New(ids.Identity)
	ent := vaultMailbox{MailboxID: id, Email: email, UpdatedAt: store.FormatTime(e.clock())}
	cfg := provider.Config{Email: email}
	host, label := "", "IMAP"
	switch in.Kind {
	case "password":
		if in.Password == "" || !validServer(in.IMAP) || !validServer(in.SMTP) {
			return httpx.BadRequest("password, imap and smtp settings are required")
		}
		user := strings.TrimSpace(in.Username)
		if user == "" {
			user = email
		}
		ent.Provider, ent.IMAP, ent.SMTP, ent.Username, ent.Password = string(provider.KindIMAP), in.IMAP, in.SMTP, user, in.Password
		cfg.Kind, cfg.IMAP, cfg.SMTP = provider.KindIMAP, in.IMAP, in.SMTP
		cfg.Creds = provider.Credentials{Username: user, Password: in.Password}
		host = in.IMAP.Host
	case "jmap":
		u, err := url.Parse(in.SessionURL)
		if err != nil || (u.Scheme != "https" && !(u.Scheme == "http" && e.cfg.Dev)) || u.Host == "" || in.Token == "" {
			return httpx.BadRequest("A https sessionUrl and token are required")
		}
		ent.Provider, ent.JMAPSessionURL, ent.Token = string(provider.KindJMAP), in.SessionURL, in.Token
		cfg.Kind, cfg.JMAPSessionURL, cfg.Creds = provider.KindJMAP, in.SessionURL, provider.Credentials{Token: in.Token}
		host, label = u.Host, "JMAP"
	default:
		return httpx.BadRequest(`kind must be "password" or "jmap"`)
	}
	if dup := e.localMailboxByEmail(ctx, p, email, ent.Provider); dup != "" {
		return httpx.Conflict("This mailbox is already connected. Update its credentials instead.", map[string]string{"mailboxId": dup})
	}
	if err := e.checkCreds(ctx, cfg, host); err != nil {
		return err
	}
	req["id"], _ = json.Marshal(id)
	req["identityId"], _ = json.Marshal(identityID)
	replay, _ := json.Marshal(req)
	if err := e.createLocalMailbox(ctx, p, ent, label, in.DisplayName, in.Color, identityID); err != nil {
		return err
	}
	if err := e.enqueue(ctx, queuedReq{Method: http.MethodPost, Path: "/api/v1/mailboxes", Body: replay, Kind: qCreate, Entity: "mailbox", EntityID: id}); err != nil {
		return httpx.Internal(err)
	}
	return e.localMailbox(w, ctx, p, id)
}

func (e *Engine) localMailboxByEmail(ctx context.Context, p *core.Principal, email, kind string) string {
	list, _ := e.localList(ctx, p, "mailbox")
	for _, raw := range list {
		var m struct {
			ID, Email, Provider string
		}
		if json.Unmarshal(raw, &m) == nil && strings.EqualFold(m.Email, email) && m.Provider == kind {
			return m.ID
		}
	}
	return ""
}

// createLocalMailbox stores a mailbox added on this device (vault entry,
// mirrored Hub mailbox, mail-core mailbox + default identity).
func (e *Engine) createLocalMailbox(ctx context.Context, p *core.Principal, ent vaultMailbox, label, name, color, identityID string) error {
	if err := e.storeLocalVault(ctx, ent); err != nil {
		return httpx.Internal(err)
	}
	list, _ := e.localList(ctx, p, "mailbox")
	palette := []string{"#3b6cf6", "#30a46c", "#e5484d", "#f5a524", "#8e4ec6", "#12a594", "#d6409f", "#6e56cf", "#0090ff", "#ab4aba"}
	if color == "" {
		color = palette[len(list)%len(palette)]
	}
	mb := map[string]any{"id": ent.MailboxID, "email": ent.Email, "displayName": strings.TrimSpace(name), "provider": ent.Provider,
		"providerLabel": label, "color": color, "status": "connecting", "backfill": map[string]any{"done": false, "progress": 0},
		"notify": "default", "sortOrder": len(list), "createdAt": store.FormatTime(e.clock())}
	if ent.IMAP != nil {
		mb["imap"], mb["smtp"], mb["username"] = ent.IMAP, ent.SMTP, ent.Username
	}
	data, _ := json.Marshal(mb)
	if err := e.st.Tx(ctx, func(tx *store.Tx) error {
		_, err := e.mirrorPut(tx, p.UserID, entHubMailbox, ent.MailboxID, data, -1, false)
		return err
	}); err != nil {
		return httpx.Internal(err)
	}
	if err := e.mirror.ApplyControl(ctx, p.UserID, "mailbox", changelog.OpUpsert, ent.MailboxID, data); err != nil {
		return httpx.Internal(err)
	}
	idn, _ := json.Marshal(map[string]any{"id": identityID, "mailboxId": ent.MailboxID, "email": ent.Email, "name": strings.TrimSpace(name),
		"signatureHtml": "", "isDefault": true, "sortOrder": 0})
	if err := e.mirror.ApplyControl(ctx, p.UserID, "identity", changelog.OpUpsert, identityID, idn); err != nil {
		return httpx.Internal(err)
	}
	return nil
}

// ─── Microsoft device code flow without the Hub ───

type localFlow struct {
	mu        sync.Mutex
	status    string // pending | complete | expired | error
	message   string
	mailboxID string
	expires   time.Time
}

func (e *Engine) localFlow(id string) *localFlow {
	e.flowsMu.Lock()
	defer e.flowsMu.Unlock()
	return e.flows[id]
}

// microsoftApp finds the Microsoft app (client id, token URL, scopes) in the
// cached vault.
func (e *Engine) microsoftApp(ctx context.Context) (*vaultOAuth, bool) {
	rows, err := e.st.R.QueryContext(ctx, `SELECT mailbox_id FROM client_vault`)
	if err != nil {
		return nil, false
	}
	var mbs []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			mbs = append(mbs, id)
		}
	}
	rows.Close()
	for _, id := range mbs {
		ent, _, ok, err := e.loadVault(ctx, id)
		if err == nil && ok && ent.Provider == string(provider.KindMicrosoft) && ent.OAuth != nil && ent.OAuth.ClientID != "" && ent.OAuth.TokenURL != "" {
			return ent.OAuth, true
		}
	}
	return nil, false
}

func (e *Engine) localDeviceStart(w http.ResponseWriter, r *http.Request, _ ctlRoute, body []byte) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	var req struct {
		Provider  string `json:"provider"`
		LoginHint string `json:"loginHint"`
		MailboxID string `json:"mailboxId"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return httpx.BadRequest("Invalid JSON body")
	}
	if req.Provider != "microsoft" {
		return httpx.BadRequest(`provider must be "microsoft"`)
	}
	app, ok := e.microsoftApp(ctx)
	if !ok {
		return errUnreachable(errors.New("no cached Microsoft app"))
	}
	if req.MailboxID != "" {
		ent, _, ok, _ := e.loadVault(ctx, req.MailboxID)
		if !ok || ent.Provider != string(provider.KindMicrosoft) {
			return httpx.NotFound("Mailbox")
		}
	}
	oc := &oauth2.Config{ClientID: app.ClientID, ClientSecret: app.ClientSecret, Scopes: app.Scopes,
		Endpoint: oauth2.Endpoint{TokenURL: app.TokenURL, DeviceAuthURL: strings.TrimSuffix(app.TokenURL, "/token") + "/devicecode"}}
	octx := context.WithValue(ctx, oauth2.HTTPClient, e.oauthHTTPClient())
	scopes := append(append([]string(nil), app.Scopes...), app.IMAPScopes...)
	if len(app.IMAPScopes) == 0 {
		scopes = append(scopes, microsoft.IMAPScope)
	}
	da, err := oc.DeviceAuth(octx, oauth2.SetAuthURLParam("scope", strings.Join(uniqStrings(scopes), " ")))
	if err != nil {
		return &httpx.Error{Status: http.StatusBadGateway, Code: httpx.CodeProviderError, Message: "Microsoft didn't start the sign-in.", Err: err}
	}
	if da.Expiry.IsZero() {
		da.Expiry = e.clock().Add(15 * time.Minute)
	}
	if da.Interval <= 0 {
		da.Interval = 5
	}
	flowID := ids.New(ids.Flow)
	f := &localFlow{status: "pending", expires: da.Expiry}
	e.flowsMu.Lock()
	e.flows[flowID] = f
	e.flowsMu.Unlock()
	go e.pollLocalFlow(f, p, oc, da, app, req.MailboxID)
	verify := da.VerificationURI
	if verify == "" {
		verify = da.VerificationURIComplete
	}
	return httpx.OK(w, map[string]any{"flowId": flowID, "userCode": da.UserCode, "verificationUri": verify,
		"expiresAt": store.FormatTime(da.Expiry), "interval": int(da.Interval)})
}

func uniqStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func (e *Engine) pollLocalFlow(f *localFlow, p *core.Principal, oc *oauth2.Config, da *oauth2.DeviceAuthResponse, app *vaultOAuth, mailboxID string) {
	finish := func(status, msg, mbx string) {
		f.mu.Lock()
		f.status, f.message, f.mailboxID = status, msg, mbx
		f.mu.Unlock()
	}
	ctx, cancel := context.WithDeadline(e.ctx, da.Expiry)
	defer cancel()
	octx := context.WithValue(ctx, oauth2.HTTPClient, e.oauthHTTPClient())
	tok, err := oc.DeviceAccessToken(octx, da)
	if err != nil {
		var re *oauth2.RetrieveError
		switch {
		case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &re) && re.ErrorCode == "expired_token"):
			finish("expired", "The code expired. Start again.", "")
		case errors.As(err, &re) && re.ErrorCode == "access_denied":
			finish("error", "Sign-in was declined.", "")
		default:
			finish("error", "Microsoft sign-in failed.", "")
		}
		return
	}
	if tok.RefreshToken == "" {
		finish("error", "Microsoft didn't grant offline access.", "")
		return
	}
	email, err := e.graphEmail(ctx, tok)
	if err != nil || email == "" {
		finish("error", "Couldn't read the mailbox address of this Microsoft account.", "")
		return
	}
	bg := context.WithoutCancel(ctx)
	if mailboxID != "" {
		ent, _, ok, err := e.loadVault(bg, mailboxID)
		if err != nil || !ok {
			finish("error", "The mailbox is gone.", "")
			return
		}
		if !strings.EqualFold(ent.Email, email) {
			finish("error", fmt.Sprintf("You signed in as %s, but this mailbox is %s.", email, ent.Email), "")
			return
		}
		if ent.OAuth == nil {
			ent.OAuth = &vaultOAuth{TokenURL: app.TokenURL, ClientID: app.ClientID, Scopes: app.Scopes, IMAPScopes: app.IMAPScopes}
		}
		ent.OAuth.RefreshToken, ent.UpdatedAt = tok.RefreshToken, store.FormatTime(e.clock())
		if err := e.storeLocalVault(bg, ent); err != nil {
			finish("error", "Couldn't store the credentials.", "")
			return
		}
		e.queueVaultUpdate(bg, mailboxID, map[string]any{"oauth": map[string]string{"refreshToken": tok.RefreshToken}})
		e.reapplyMailboxes(bg, []string{mailboxID})
		finish("complete", "", mailboxID)
		return
	}
	if dup := e.localMailboxByEmail(bg, p, email, string(provider.KindMicrosoft)); dup != "" {
		finish("error", "This mailbox is already connected.", "")
		return
	}
	id, identityID := ids.New(ids.Mailbox), ids.New(ids.Identity)
	ent := vaultMailbox{MailboxID: id, Provider: string(provider.KindMicrosoft), Email: email, UpdatedAt: store.FormatTime(e.clock()),
		OAuth: &vaultOAuth{TokenURL: app.TokenURL, ClientID: app.ClientID, ClientSecret: app.ClientSecret, RefreshToken: tok.RefreshToken,
			Scopes: app.Scopes, IMAPScopes: app.IMAPScopes}}
	if err := e.createLocalMailbox(bg, p, ent, "Outlook", "", "", identityID); err != nil {
		finish("error", "Couldn't add the mailbox.", "")
		return
	}
	replay, _ := json.Marshal(map[string]any{"kind": "oauth", "provider": "microsoft", "email": email, "refreshToken": tok.RefreshToken,
		"id": id, "identityId": identityID})
	if err := e.enqueue(bg, queuedReq{Method: http.MethodPost, Path: "/api/v1/mailboxes", Body: replay, Kind: qCreate, Entity: "mailbox", EntityID: id}); err != nil {
		e.log.Warn("queue a new mailbox for the Hub", "err", err)
	}
	finish("complete", "", id)
}

func (e *Engine) graphEmail(ctx context.Context, tok *oauth2.Token) (string, error) {
	return microsoft.MailboxAddress(ctx, e.oauthHTTPClient(), tok, e.opts.GraphMeURL)
}

func (e *Engine) handleDeviceStatus(w http.ResponseWriter, r *http.Request, rt ctlRoute, _ []byte) error {
	p := httpx.MustPrincipal(r)
	f := e.localFlow(rt.id)
	if f == nil {
		return httpx.NotFound("Sign-in")
	}
	f.mu.Lock()
	status, msg, mbx, expires := f.status, f.message, f.mailboxID, f.expires
	f.mu.Unlock()
	out := map[string]any{"status": status}
	if msg != "" {
		out["message"] = msg
	}
	if status == "pending" && e.clock().After(expires) {
		out["status"], out["message"] = "expired", "The code expired. Start again."
	}
	if status == "complete" {
		if m, ok, _ := e.localFind(r.Context(), p, "mailbox", mbx); ok {
			out["mailbox"] = m
		}
	}
	return httpx.OK(w, out)
}

// ─── autodiscovery without the Hub ───

func (e *Engine) localDiscover(w http.ResponseWriter, r *http.Request, _ ctlRoute, body []byte) error {
	var req struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return httpx.BadRequest("Invalid JSON body")
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	at := strings.LastIndexByte(email, '@')
	if at <= 0 || at == len(email)-1 || strings.ContainsAny(email, " <>") {
		return httpx.BadRequest("Enter a valid email address")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	discover := e.opts.Discover
	if discover == nil {
		discover = providers.Discover
	}
	dr, err := discover(ctx, email)
	if err != nil || dr.Kind == "" {
		d := email[at+1:]
		dr = provider.DiscoverResult{Email: email, Kind: provider.KindIMAP, Label: "IMAP", AuthMethods: []provider.AuthMethod{provider.AuthPassword},
			IMAP: &provider.ServerConfig{Host: "imap." + d, Port: 993, Security: provider.SecurityTLS},
			SMTP: &provider.ServerConfig{Host: "smtp." + d, Port: 587, Security: provider.SecurityStartTLS},
			Help: "We couldn't detect the settings automatically; these are common defaults. Check your provider's help pages."}
	}
	_, msOK := e.microsoftApp(r.Context())
	out := map[string]any{"email": email, "provider": string(dr.Kind), "providerLabel": dr.Label, "authMethods": []string{}}
	methods := []string{}
	for _, m := range dr.AuthMethods {
		switch m {
		case provider.AuthOAuth:
			continue // Google sign-in lands on the Hub
		case provider.AuthOAuthDevice:
			if !msOK {
				continue
			}
		}
		methods = append(methods, string(m))
	}
	if len(methods) == 0 && dr.IMAP != nil {
		methods = []string{string(provider.AuthPassword)}
	}
	if len(methods) > 0 {
		switch provider.AuthMethod(methods[0]) {
		case provider.AuthPassword:
			out["provider"] = string(provider.KindIMAP)
		case provider.AuthToken:
			out["provider"] = string(provider.KindJMAP)
		}
	}
	out["authMethods"] = methods
	if out["providerLabel"] == "" {
		out["providerLabel"] = "IMAP"
	}
	for k, v := range map[string]any{"imap": dr.IMAP, "smtp": dr.SMTP} {
		if v.(*provider.ServerConfig) != nil {
			out[k] = v
		}
	}
	for k, v := range map[string]string{"jmapSessionUrl": dr.JMAPSessionURL, "appPasswordUrl": dr.AppPasswordURL,
		"usernameHint": dr.UsernameHint, "help": dr.Help} {
		if v != "" {
			out[k] = v
		}
	}
	return httpx.OK(w, out)
}
