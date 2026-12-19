package clientmode

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
	"postern/hub/internal/providers/microsoft"
	"postern/hub/internal/store"
)

// vaultMailbox is protocol VaultMailbox (GET {hub}/api/v1/vault/mailboxes).
type vaultMailbox struct {
	MailboxID      string                 `json:"mailboxId"`
	Provider       string                 `json:"provider"`
	Email          string                 `json:"email"`
	IMAP           *provider.ServerConfig `json:"imap,omitempty"`
	SMTP           *provider.ServerConfig `json:"smtp,omitempty"`
	Username       string                 `json:"username,omitempty"`
	Password       string                 `json:"password,omitempty"`
	JMAPSessionURL string                 `json:"jmapSessionUrl,omitempty"`
	Token          string                 `json:"token,omitempty"`
	OAuth          *vaultOAuth            `json:"oauth,omitempty"`
	UpdatedAt      string                 `json:"updatedAt"`
	// GraphUser: a Microsoft shared mailbox, opened with the oauth of the
	// mailbox it is shared through.
	GraphUser string `json:"graphUser,omitempty"`
}

type vaultOAuth struct {
	TokenURL     string   `json:"tokenUrl"`
	ClientID     string   `json:"clientId"`
	ClientSecret string   `json:"clientSecret,omitempty"`
	RefreshToken string   `json:"refreshToken"`
	Scopes       []string `json:"scopes"`
	IMAPScopes   []string `json:"imapScopes,omitempty"`
}

const (
	aadVault   = "engine-vault:"   // + mailbox id
	aadRefresh = "engine-refresh:" // + mailbox id

	// vaultMinInterval throttles re-fetches triggered by mailbox changes
	// (every Hub vault call is recorded as a security event).
	vaultMinInterval = 30 * time.Second
	// vaultMissInterval throttles re-fetches for mailboxes missing from the cache.
	vaultMissInterval = 10 * time.Second
)

// cachedCreds are the token sources built for one cache entry version.
type cachedCreds struct {
	version   string // hub updatedAt + refresh token hash
	oauth     oauth2.TokenSource
	imapOAuth oauth2.TokenSource
}

var _ mailapi.CredentialSource = (*Engine)(nil)

// refreshVault fetches every vault entry from the Hub and updates the sealed
// local cache. It returns the IDs of mailboxes whose entry changed (new,
// updated or removed).
func (e *Engine) refreshVault(ctx context.Context) ([]string, error) {
	e.vaultMu.Lock()
	defer e.vaultMu.Unlock()
	entries, err := e.hub.vault(ctx)
	e.lastVault = time.Now()
	if err != nil {
		e.noteHubErr(err)
		return nil, err
	}
	e.setHubOnline(true)
	var changed []string
	err = e.st.Tx(ctx, func(tx *store.Tx) error {
		existing := map[string]bool{}
		rows, err := tx.Query(`SELECT mailbox_id FROM client_vault`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			existing[id] = true
		}
		rows.Close()
		for id := range existing {
			if e.localCredsPending(ctx, id) {
				delete(existing, id) // added or re-authenticated here; the Hub doesn't have it yet
			}
		}
		for _, ent := range entries {
			if ent.MailboxID == "" {
				continue
			}
			delete(existing, ent.MailboxID)
			if e.localCredsPending(ctx, ent.MailboxID) {
				continue // newer local credentials wait for their upsync
			}
			plain, err := json.Marshal(ent)
			if err != nil {
				return err
			}
			var oldSealed []byte
			var rotatedBase sql.NullString
			err = tx.QueryRow(`SELECT sealed, rotated_base FROM client_vault WHERE mailbox_id = ?`, ent.MailboxID).Scan(&oldSealed, &rotatedBase)
			if err == nil {
				if old, oerr := e.vault.OpenHub(oldSealed, aadVault+ent.MailboxID); oerr == nil && bytes.Equal(old, plain) {
					continue // unchanged
				}
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			sealed, err := e.vault.SealHub(plain, aadVault+ent.MailboxID)
			if err != nil {
				return err
			}
			// A different Hub refresh token (re-authorized on the Hub) wins
			// over a locally rotated one.
			keepRotated := ent.OAuth != nil && rotatedBase.Valid && rotatedBase.String == ids.Hash(ent.OAuth.RefreshToken)
			if keepRotated {
				_, err = tx.Exec(`INSERT INTO client_vault(mailbox_id, sealed, hub_updated_at, updated_at) VALUES (?, ?, ?, ?)
					ON CONFLICT(mailbox_id) DO UPDATE SET sealed = excluded.sealed, hub_updated_at = excluded.hub_updated_at,
					updated_at = excluded.updated_at`, ent.MailboxID, sealed, ent.UpdatedAt, store.Now())
			} else {
				_, err = tx.Exec(`INSERT INTO client_vault(mailbox_id, sealed, hub_updated_at, rotated_refresh, rotated_base, updated_at)
					VALUES (?, ?, ?, NULL, NULL, ?)
					ON CONFLICT(mailbox_id) DO UPDATE SET sealed = excluded.sealed, hub_updated_at = excluded.hub_updated_at,
					rotated_refresh = NULL, rotated_base = NULL, updated_at = excluded.updated_at`,
					ent.MailboxID, sealed, ent.UpdatedAt, store.Now())
			}
			if err != nil {
				return err
			}
			changed = append(changed, ent.MailboxID)
		}
		for id := range existing {
			if _, err := tx.Exec(`DELETE FROM client_vault WHERE mailbox_id = ?`, id); err != nil {
				return err
			}
			changed = append(changed, id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, id := range changed {
		e.dropCreds(id)
	}
	return changed, nil
}

// vaultRefreshDue reports how long until a throttled vault refresh may run.
func (e *Engine) vaultRefreshWait() time.Duration {
	e.vaultMu.Lock()
	defer e.vaultMu.Unlock()
	if w := vaultMinInterval - time.Since(e.lastVault); w > 0 {
		return w
	}
	return 0
}

// scheduleVaultRefresh asks the Hub link to re-fetch the vault (throttled).
func (e *Engine) scheduleVaultRefresh() {
	select {
	case e.vaultKick <- struct{}{}:
	default:
	}
}

// refreshVaultAndReapply runs a scheduled vault refresh and re-applies
// mailboxes whose credentials changed so mail-core reconnects them.
func (e *Engine) refreshVaultAndReapply(ctx context.Context) {
	changed, err := e.refreshVault(ctx)
	if err != nil {
		if !isUnreachable(err) {
			e.log.Warn("refresh mailbox credentials", "err", err)
		}
		return
	}
	e.reapplyMailboxes(ctx, changed)
}

func (e *Engine) reapplyMailboxes(ctx context.Context, idsChanged []string) {
	p := e.principal.Load()
	for _, id := range idsChanged {
		raw, ok := e.mirrorGet(ctx, entHubMailbox, id)
		if !ok {
			continue
		}
		// New credentials: ask mail-core to reconnect ("connecting"), unless
		// the mailbox is paused on the Hub.
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) == nil && string(m["status"]) != `"paused"` {
			m["status"] = json.RawMessage(`"connecting"`)
			if b, err := json.Marshal(m); err == nil {
				raw = b
			}
		}
		if err := e.mirror.ApplyControl(ctx, p.UserID, "mailbox", "upsert", id, raw); err != nil {
			e.mirrorErr("mailbox", err)
		}
	}
}

func (e *Engine) vaultCached(ctx context.Context, mailboxID string) bool {
	var n int
	_ = e.st.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM client_vault WHERE mailbox_id = ?`, mailboxID).Scan(&n)
	return n > 0
}

// loadVault reads a cached entry and the effective refresh token.
func (e *Engine) loadVault(ctx context.Context, mailboxID string) (vaultMailbox, string, bool, error) {
	var sealed, rotated []byte
	var rotatedBase sql.NullString
	var ent vaultMailbox
	err := e.st.R.QueryRowContext(ctx, `SELECT sealed, rotated_refresh, rotated_base FROM client_vault WHERE mailbox_id = ?`, mailboxID).
		Scan(&sealed, &rotated, &rotatedBase)
	if errors.Is(err, sql.ErrNoRows) {
		return ent, "", false, nil
	}
	if err != nil {
		return ent, "", false, err
	}
	plain, err := e.vault.OpenHub(sealed, aadVault+mailboxID)
	if err != nil {
		return ent, "", false, fmt.Errorf("open cached credentials: %w", err)
	}
	if err := json.Unmarshal(plain, &ent); err != nil {
		return ent, "", false, err
	}
	refresh := ""
	if ent.OAuth != nil {
		refresh = ent.OAuth.RefreshToken
		if len(rotated) > 0 && rotatedBase.Valid && rotatedBase.String == ids.Hash(refresh) {
			if rt, err := e.vault.OpenHub(rotated, aadRefresh+mailboxID); err == nil && len(rt) > 0 {
				refresh = string(rt)
			}
		}
	}
	return ent, refresh, true, nil
}

// MailboxConfig implements mailapi.CredentialSource: the adapter config for a
// mailbox from the (cached) Hub vault entry.
func (e *Engine) MailboxConfig(ctx context.Context, mailboxID string) (provider.Config, error) {
	ent, refresh, ok, err := e.loadVault(ctx, mailboxID)
	if err != nil {
		return provider.Config{}, err
	}
	if !ok {
		e.vaultMu.Lock()
		recent := time.Since(e.lastVault) < vaultMissInterval
		e.vaultMu.Unlock()
		if !recent {
			if _, err := e.refreshVault(ctx); err != nil && !isUnreachable(err) {
				e.log.Warn("fetch mailbox credentials from the Hub vault", "err", err)
			}
		}
		if ent, refresh, ok, err = e.loadVault(ctx, mailboxID); err != nil {
			return provider.Config{}, err
		}
		if !ok {
			return provider.Config{}, fmt.Errorf("no credentials for mailbox %s from the Hub vault yet", mailboxID)
		}
	}
	cfg := provider.Config{
		Kind:           provider.Kind(ent.Provider),
		Email:          ent.Email,
		IMAP:           ent.IMAP,
		SMTP:           ent.SMTP,
		JMAPSessionURL: ent.JMAPSessionURL,
		GraphUser:      ent.GraphUser,
		Creds: provider.Credentials{
			Username: ent.Username,
			Password: ent.Password,
			Token:    ent.Token,
		},
	}
	if ent.OAuth != nil && refresh != "" {
		cc := e.tokenSources(mailboxID, ent, refresh)
		cfg.Creds.OAuth = cc.oauth
		cfg.Creds.IMAPOAuth = cc.imapOAuth
	}
	return cfg, nil
}

// tokenSources returns (cached) token sources for the entry.
func (e *Engine) tokenSources(mailboxID string, ent vaultMailbox, refresh string) *cachedCreds {
	ver := ent.UpdatedAt + "|" + ids.Hash(ent.OAuth.RefreshToken)
	e.credMu.Lock()
	defer e.credMu.Unlock()
	if cc := e.sources[mailboxID]; cc != nil && cc.version == ver {
		return cc
	}
	base := ids.Hash(ent.OAuth.RefreshToken)
	octx := context.WithValue(e.ctx, oauth2.HTTPClient, e.oauthHTTPClient())
	save := func(rt string) { e.saveRotated(mailboxID, base, rt) }
	mk := func(scopes []string) oauth2.TokenSource {
		conf := &oauth2.Config{
			ClientID:     ent.OAuth.ClientID,
			ClientSecret: ent.OAuth.ClientSecret,
			Endpoint:     oauth2.Endpoint{TokenURL: ent.OAuth.TokenURL},
			Scopes:       scopes,
		}
		return newPersistingSource(refresh, save, func(rt string, _ func(string)) oauth2.TokenSource {
			return conf.TokenSource(octx, &oauth2.Token{RefreshToken: rt})
		})
	}
	// Microsoft's sources report rotated refresh tokens themselves.
	msSource := func(scopes []string) oauth2.TokenSource {
		return newPersistingSource(refresh, nil, func(rt string, rotated func(string)) oauth2.TokenSource {
			return microsoft.IMAPTokenSource(microsoft.IMAPTokenConfig{
				TokenURL:     ent.OAuth.TokenURL,
				ClientID:     ent.OAuth.ClientID,
				ClientSecret: ent.OAuth.ClientSecret,
				RefreshToken: rt,
				HTTPClient:   e.oauthHTTPClient(),
				Scopes:       scopes,
				OnRefreshToken: func(rt string) {
					rotated(rt)
					go e.saveRotated(mailboxID, base, rt)
				},
			})
		})
	}
	cc := &cachedCreds{version: ver, oauth: mk(ent.OAuth.Scopes)}
	if provider.Kind(ent.Provider) == provider.KindMicrosoft && len(ent.OAuth.Scopes) > 0 {
		// Graph too: a refresh without scope may come back as a token for
		// the IMAP resource, which Graph rejects.
		cc.oauth = msSource(ent.OAuth.Scopes)
	}
	if provider.Kind(ent.Provider) == provider.KindMicrosoft {
		// The IMAP doorbell needs a token for another resource; x/oauth2 sends
		// no scope on refresh (it would return a Graph token), so use the
		// adapter's IMAP token source (scopes microsoft.IMAPScopes, which the
		// vault entry's imapScopes mirror).
		cc.imapOAuth = msSource(nil)
	}
	e.sources[mailboxID] = cc
	return cc
}

func (e *Engine) oauthHTTPClient() *http.Client {
	c := &http.Client{Timeout: 30 * time.Second}
	if e.opts.Transport != nil {
		c.Transport = e.opts.Transport
	}
	return c
}

func (e *Engine) dropCreds(mailboxID string) {
	e.credMu.Lock()
	delete(e.sources, mailboxID)
	e.credMu.Unlock()
}

// saveRotated persists a refresh token the provider rotated (sealed).
func (e *Engine) saveRotated(mailboxID, base, rt string) {
	if e.ctx.Err() != nil {
		return
	}
	sealed, err := e.vault.SealHub([]byte(rt), aadRefresh+mailboxID)
	if err != nil {
		e.log.Warn("seal rotated refresh token", "err", err)
		return
	}
	err = e.st.Tx(e.ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE client_vault SET rotated_refresh = ?, rotated_base = ?, updated_at = ? WHERE mailbox_id = ?`,
			sealed, base, store.Now(), mailboxID)
		return err
	})
	if err != nil {
		if e.ctx.Err() == nil {
			e.log.Warn("store rotated refresh token", "mailbox", mailboxID, "err", err)
		}
		return
	}
	// Upsync (DIRECT-MODE.md §11.4): the Hub keeps the newest token.
	e.queueVaultUpdate(e.ctx, mailboxID, map[string]any{"oauth": map[string]string{"refreshToken": rt}})
}

// persistingSource reports rotated refresh tokens so they survive restarts
// (save nil = the wrapped source persists them itself), turns rejected
// refresh tokens into provider.AuthError (mailbox status auth_error), and can
// drop its cached access token (provider.TokenInvalidator).
type persistingSource struct {
	save func(refreshToken string)
	// make builds the wrapped source for a refresh token; rotated tells this
	// source about a refresh token the wrapped one received.
	make func(refreshToken string, rotated func(string)) oauth2.TokenSource

	mu   sync.Mutex
	src  oauth2.TokenSource
	last string // the newest refresh token
}

func newPersistingSource(refresh string, save func(string), make func(string, func(string)) oauth2.TokenSource) *persistingSource {
	p := &persistingSource{save: save, make: make, last: refresh}
	p.src = make(refresh, p.noteRefresh)
	return p
}

func (p *persistingSource) noteRefresh(rt string) {
	p.mu.Lock()
	p.last = rt
	p.mu.Unlock()
}

// InvalidateToken starts over from the newest refresh token: the next Token
// gets a new access token.
func (p *persistingSource) InvalidateToken() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.src = p.make(p.last, p.noteRefresh)
}

func (p *persistingSource) Token() (*oauth2.Token, error) {
	p.mu.Lock()
	src := p.src
	p.mu.Unlock()
	t, err := src.Token()
	if err != nil {
		var re *oauth2.RetrieveError
		if errors.As(err, &re) && (re.ErrorCode == "invalid_grant" || re.Response != nil && re.Response.StatusCode == http.StatusUnauthorized) {
			return nil, &provider.AuthError{Err: err}
		}
		return nil, err
	}
	if p.save == nil {
		return t, nil
	}
	p.mu.Lock()
	rotated := t.RefreshToken != "" && t.RefreshToken != p.last
	if rotated {
		p.last = t.RefreshToken
	}
	p.mu.Unlock()
	if rotated {
		// Asynchronously: Token may be called while the caller holds locks.
		go p.save(t.RefreshToken)
	}
	return t, nil
}
