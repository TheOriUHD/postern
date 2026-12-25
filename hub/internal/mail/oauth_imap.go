package mail

import (
	"context"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/providers/microsoft"
	"postern/hub/internal/store"
)

// Microsoft IMAP doorbell (docs/dev/DIRECT-MODE.md §8). Graph has no push
// that works behind NAT, so the Microsoft adapter's Watch IDLEs on
// outlook.office365.com. IMAP is another resource (outlook.office.com) than
// Graph: the device-code request asks for consent to both, the token
// redemption keeps the Graph scopes (so the stored access token is a Graph
// token), and IMAP tokens are minted from the same refresh token with
// microsoft.IMAPScopes.

// microsoftConsentScopes are sent with the device-code request.
func microsoftConsentScopes() []string {
	return append(append([]string(nil), microsoftScopes...), microsoft.IMAPScope)
}

// microsoftIMAPTokenSource returns the token source for
// provider.Credentials.IMAPOAuth, or nil when there is no refresh token or
// no Microsoft app (the adapter then reports Caps.Watch=false). Mailboxes
// connected before the IMAP scope was requested get consent_required from
// the token endpoint; the doorbell then logs why and the engine polls.
func (s *Service) microsoftIMAPTokenSource(ctx context.Context, m *mailboxRow, tok *oauth2.Token) oauth2.TokenSource {
	if tok == nil || tok.RefreshToken == "" {
		return nil
	}
	app := s.microsoftApp(ctx)
	if app.clientID == "" {
		return nil
	}
	userID, mailboxID := m.UserID, m.ID
	var mu sync.Mutex
	prev := tok.RefreshToken
	return microsoft.IMAPTokenSource(microsoft.IMAPTokenConfig{
		TokenURL:     s.oauthEP.Microsoft(app.tenant).TokenURL,
		ClientID:     app.clientID,
		ClientSecret: app.secret,
		RefreshToken: tok.RefreshToken,
		HTTPClient:   s.httpClient,
		OnRefreshToken: func(rt string) {
			mu.Lock()
			old := prev
			prev = rt
			mu.Unlock()
			pctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := s.persistRotatedRefreshToken(pctx, userID, mailboxID, old, rt); err != nil {
				s.log.Warn("persist rotated refresh token", "mailbox", mailboxID, "err", err)
			}
		},
	})
}

// persistRotatedRefreshToken re-seals the mailbox credentials with a refresh
// token rotated by an IMAP token refresh. Only the refresh token changes
// (the stored access token stays the Graph one), and only while the stored
// refresh token is still oldRT and the row is unchanged: when the Graph
// source or a reconnect stored a newer token meanwhile, that one is kept
// (Microsoft keeps earlier refresh tokens valid, so either works).
func (s *Service) persistRotatedRefreshToken(ctx context.Context, userID, mailboxID, oldRT, newRT string) error {
	var blob []byte
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT credentials FROM mail_mailboxes WHERE id = ?`, mailboxID).Scan(&blob); err != nil {
		return err
	}
	if len(blob) == 0 {
		return nil
	}
	var creds mailboxCreds
	if err := s.d.Vault.OpenJSON(ctx, userID, blob, "mailbox-cred:"+mailboxID, &creds); err != nil {
		return err
	}
	if creds.OAuth == nil || creds.OAuth.RefreshToken != oldRT || oldRT == newRT {
		return nil
	}
	creds.OAuth.RefreshToken = newRT
	sealed, err := s.d.Vault.SealJSON(ctx, userID, creds, "mailbox-cred:"+mailboxID)
	if err != nil {
		return err
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE mail_mailboxes SET credentials = ? WHERE id = ? AND credentials = ?`, sealed, mailboxID, blob)
		return err
	})
}
