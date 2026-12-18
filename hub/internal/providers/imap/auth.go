package imap

import (
	"errors"
	"fmt"
	"strings"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-sasl"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

// xoauth2Client implements Google/Microsoft's XOAUTH2 SASL mechanism
// (also used for SMTP).
type xoauth2Client struct {
	user, token string
	errResp     []byte
}

func (x *xoauth2Client) Start() (string, []byte, error) {
	return "XOAUTH2", []byte("user=" + x.user + "\x01auth=Bearer " + x.token + "\x01\x01"), nil
}

// Next answers the JSON error challenge with an empty response, after which
// the server fails the exchange.
func (x *xoauth2Client) Next(challenge []byte) ([]byte, error) {
	x.errResp = challenge
	return []byte{}, nil
}

func hasAuth(caps goimap.CapSet, mech string) bool {
	return caps.Has(goimap.Cap("AUTH=" + mech))
}

func (a *Adapter) authenticate(c *imapclient.Client) error {
	creds := a.cfg.Creds
	caps := c.Caps()
	var err error
	switch {
	case creds.OAuth != nil:
		tok, terr := restutil.AccessToken(creds.OAuth)
		if terr != nil {
			return terr
		}
		switch {
		case hasAuth(caps, "XOAUTH2"):
			err = c.Authenticate(&xoauth2Client{user: a.user, token: tok})
		case hasAuth(caps, "OAUTHBEARER"):
			err = c.Authenticate(sasl.NewOAuthBearerClient(&sasl.OAuthBearerOptions{Username: a.user, Token: tok, Host: a.cfg.IMAP.Host, Port: a.cfg.IMAP.Port}))
		default:
			return &provider.AuthError{Err: errors.New("imap: server offers no OAuth mechanism (XOAUTH2/OAUTHBEARER)")}
		}
	case creds.Password != "":
		switch {
		case hasAuth(caps, "PLAIN"):
			err = c.Authenticate(sasl.NewPlainClient("", a.user, creds.Password))
		case caps.Has(goimap.CapLoginDisabled):
			return &provider.AuthError{Err: errors.New("imap: server disabled LOGIN on this connection (TLS required?)")}
		default:
			err = c.Login(a.user, creds.Password).Wait()
		}
	default:
		return &provider.AuthError{Err: errors.New("imap: no credentials configured")}
	}
	if err == nil {
		return nil
	}
	return mapAuthError(err)
}

// Gmail can report its per-account connection limit as an ALERT instead of LIMIT.
func connectionLimit(text string) bool {
	return strings.Contains(strings.ToLower(text), "too many simultaneous connections")
}

// mapAuthError treats a NO to LOGIN/AUTHENTICATE as bad credentials unless
// the server says the failure is temporary.
func mapAuthError(err error) error {
	if isConnError(err) {
		return fmt.Errorf("imap: login: %w", err)
	}
	var ie *goimap.Error
	if errors.As(err, &ie) {
		switch ie.Code {
		case goimap.ResponseCodeUnavailable, goimap.ResponseCodeServerBug, goimap.ResponseCodeInUse, goimap.ResponseCodeLimit:
			return fmt.Errorf("imap: login temporarily failed: %w", err)
		case goimap.ResponseCodeAlert, "":
			if connectionLimit(ie.Text) {
				return fmt.Errorf("imap: login temporarily failed: %w", err)
			}
		}
		if ie.Type == goimap.StatusResponseTypeNo || ie.Type == goimap.StatusResponseTypeBad {
			// Keep the response code and a short server text (useful
			// hints such as "Application-specific password required");
			// credentials are never part of it.
			msg := "login rejected"
			if ie.Code != "" {
				msg += " [" + string(ie.Code) + "]"
			}
			if t := strings.TrimSpace(ie.Text); t != "" && len(t) < 200 {
				msg += ": " + t
			}
			return &provider.AuthError{Err: errors.New(msg)}
		}
	}
	return &provider.AuthError{Err: err}
}
