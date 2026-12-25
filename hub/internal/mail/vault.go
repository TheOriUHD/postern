package mail

import (
	"fmt"
	"net/http"
	"strings"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/provider"
)

// The credentials vault (DIRECT-MODE.md §6): device engines fetch the
// mailbox credentials once and connect to the providers directly. Only
// native/desktop device sessions (bearer tokens) may read it; every read is
// recorded in the user's security log.

// microsoftIMAPScopes are the scopes device engines mint IMAP (doorbell)
// tokens with from the Microsoft refresh token.
var microsoftIMAPScopes = []string{"https://outlook.office.com/IMAP.AccessAsUser.All", "offline_access"}

// VaultOAuth is protocol VaultMailbox.oauth.
type VaultOAuth struct {
	TokenURL     string   `json:"tokenUrl"`
	ClientID     string   `json:"clientId"`
	ClientSecret string   `json:"clientSecret,omitempty"`
	RefreshToken string   `json:"refreshToken"`
	Scopes       []string `json:"scopes"`
	IMAPScopes   []string `json:"imapScopes,omitempty"`
}

// VaultMailbox is protocol VaultMailbox.
type VaultMailbox struct {
	MailboxID      string        `json:"mailboxId"`
	Provider       string        `json:"provider"`
	Email          string        `json:"email"`
	IMAP           *ServerConfig `json:"imap,omitempty"`
	SMTP           *ServerConfig `json:"smtp,omitempty"`
	Username       string        `json:"username,omitempty"`
	Password       string        `json:"password,omitempty"`
	JMAPSessionURL string        `json:"jmapSessionUrl,omitempty"`
	Token          string        `json:"token,omitempty"`
	OAuth          *VaultOAuth   `json:"oauth,omitempty"`
	UpdatedAt      string        `json:"updatedAt"`
	// GraphUser: a Microsoft shared mailbox, opened with the oauth of the
	// mailbox it is shared through (/users/{graphUser}).
	GraphUser string `json:"graphUser,omitempty"`
}

func vaultClient(p *core.Principal) bool {
	if p == nil || p.ViaCookie {
		return false
	}
	switch p.Client {
	case core.ClientDesktop, core.ClientIOS, core.ClientAndroid:
		return true
	}
	return false
}

func (s *Service) hVaultMailboxes(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	if !vaultClient(p) {
		return httpx.Forbidden("Mailbox credentials are only available to the desktop and mobile apps.")
	}
	// Reading credentials needs an app session that was signed in with a
	// credential or confirmed in the browser with one, not merely approved
	// from a browser session (hub-security audit HS-01).
	if !p.Trusted {
		return httpx.E(http.StatusForbidden, httpx.CodeReauthRequired,
			"Sign in on this device with your password, passkey or single sign-on to use your mailbox credentials here.")
	}
	ctx := r.Context()
	rows, err := s.listMailboxRows(ctx, s.d.Store.R, p.UserID)
	if err != nil {
		return err
	}
	out := make([]VaultMailbox, 0, len(rows))
	for _, m := range rows {
		creds, err := s.loadCreds(ctx, p.UserID, m.ID)
		if err != nil {
			return err
		}
		vm := VaultMailbox{MailboxID: m.ID, Provider: m.Provider, Email: m.Email}
		_ = s.d.Store.R.QueryRowContext(ctx, `SELECT updated_at FROM mail_mailboxes WHERE id = ?`, m.ID).Scan(&vm.UpdatedAt)
		if m.SharedVia != "" {
			// A shared mailbox: the parent's sign-in with its extras' scopes (shared.go).
			vm.GraphUser = m.Email
			if parent, err := s.loadMailbox(ctx, s.d.Store.R, p.UserID, m.SharedVia); err == nil {
				if pc, err := s.loadCreds(ctx, p.UserID, parent.ID); err == nil && pc.OAuth != nil {
					vm.OAuth = s.vaultOAuth(r, provider.KindMicrosoft, pc.OAuth.RefreshToken)
					vm.OAuth.Scopes = microsoftScopesFor(parent.Grants)
					vm.OAuth.IMAPScopes = nil
				}
			}
			out = append(out, vm)
			continue
		}
		switch provider.Kind(m.Provider) {
		case provider.KindIMAP:
			vm.IMAP, vm.SMTP, vm.Username, vm.Password = m.Config.IMAP, m.Config.SMTP, m.Config.Username, creds.Password
			if vm.Username == "" {
				vm.Username = m.Email
			}
			if creds.OAuth != nil {
				vm.OAuth = s.vaultOAuth(r, provider.KindGmail, creds.OAuth.RefreshToken)
			}
		case provider.KindJMAP:
			vm.JMAPSessionURL, vm.Token = m.Config.JMAPSessionURL, creds.Token
		case provider.KindGmail, provider.KindMicrosoft:
			if creds.OAuth != nil {
				vm.OAuth = s.vaultOAuth(r, provider.Kind(m.Provider), creds.OAuth.RefreshToken)
				if provider.Kind(m.Provider) == provider.KindMicrosoft {
					vm.OAuth.Scopes = microsoftScopesFor(m.Grants) // the device refreshes with the granted extras too
				}
			}
		}
		out = append(out, vm)
	}
	names := make([]string, 0, len(out))
	for _, vm := range out {
		names = append(names, vm.Email)
	}
	s.securityEvent(ctx, r, p.UserID, "vault_access", truncate(fmt.Sprintf("%d mailboxes: %s", len(out), strings.Join(names, ", ")), 300))
	return httpx.OK(w, map[string]any{"mailboxes": out})
}

func (s *Service) vaultOAuth(r *http.Request, kind provider.Kind, refresh string) *VaultOAuth {
	ctx := r.Context()
	switch kind {
	case provider.KindMicrosoft:
		app := s.microsoftApp(ctx)
		return &VaultOAuth{TokenURL: s.oauthEP.Microsoft(app.tenant).TokenURL, ClientID: app.clientID, ClientSecret: app.secret, RefreshToken: refresh,
			Scopes: append([]string(nil), microsoftScopes...), IMAPScopes: append([]string(nil), microsoftIMAPScopes...)}
	default:
		app := s.googleApp(ctx)
		return &VaultOAuth{TokenURL: s.oauthEP.Google.TokenURL, ClientID: app.clientID, ClientSecret: app.secret, RefreshToken: refresh,
			Scopes: append([]string(nil), googleScopes...)}
	}
}
