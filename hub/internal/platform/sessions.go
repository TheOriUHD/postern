package platform

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/store"
)

const (
	sessionCookie = "mc_session"
	cookieTTL     = 30 * 24 * time.Hour // web/desktop, sliding
	bearerTTL     = 90 * 24 * time.Hour // ios/android/watchos, sliding
	touchEvery    = time.Minute         // persist last-seen at most this often per session
)

func sessionTTL(client string) time.Duration {
	if client == core.ClientIOS || client == core.ClientAndroid || client == core.ClientWatchOS {
		return bearerTTL
	}
	return cookieTTL
}

func usesCookie(client string) bool { return client == core.ClientWeb || client == core.ClientDesktop }

// tokenFrom extracts the session token: Authorization: Bearer wins over the cookie.
func tokenFrom(r *http.Request) (token string, viaCookie bool) {
	if h := r.Header.Get("Authorization"); h != "" {
		if scheme, tok, ok := strings.Cut(h, " "); ok && strings.EqualFold(scheme, "Bearer") {
			return strings.TrimSpace(tok), false
		}
	}
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		return c.Value, true
	}
	return "", false
}

// Public endpoints where stale credentials are ignored, so a signed-out
// browser with an old cookie can still sign in again.
var (
	lenientExact = map[string]bool{
		"/api/v1/info":           true,
		"/api/v1/setup":          true,
		"/api/v1/auth/login":     true,
		"/api/v1/auth/register":  true,
		"/api/v1/auth/app-token": true,
		"/api/v1/pairing/claim":  true,
	}
	lenientPrefix = []string{
		"/api/v1/auth/passkeys/login/",
		"/api/v1/auth/oidc/",
		"/api/v1/auth/invites/",
		"/api/v1/pairing/claims/",
	}
)

func isLenient(path string) bool {
	if lenientExact[path] {
		return true
	}
	for _, p := range lenientPrefix {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// Authenticate implements core.Authenticator. It resolves the session cookie
// or bearer token. Last-seen is persisted at most once per minute per session.
func (p *Platform) Authenticate(r *http.Request) (*core.Principal, error) {
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		return nil, nil // the web app (static files) never needs a principal
	}
	token, viaCookie := tokenFrom(r)
	if token == "" {
		return nil, nil
	}
	pr, err := p.resolveToken(r.Context(), token, viaCookie, p.clientIP(r))
	if err != nil {
		if isLenient(r.URL.Path) {
			return nil, nil
		}
		return nil, err
	}
	if pr.Client == core.ClientWatchOS && !watchMay(r) {
		if isLenient(r.URL.Path) {
			return nil, nil
		}
		return nil, errNotOnWatch
	}
	p.noteLocale(pr.DeviceID, r)
	// The web app and the watch app both read mail from the Hub, so both need its full copy.
	if pr.ReadsThroughHub() && isWebAppUse(r.URL.Path) {
		p.noteWebActivity(pr.UserID)
	}
	return pr, nil
}

var errNotOnWatch = httpx.E(http.StatusForbidden, httpx.CodeForbidden, "This can't be done from Apple Watch. Use the iPhone app or the web app.")

// watchMay reports what an Apple Watch may ask for: what its app uses to read,
// write and file mail. Its sign-in hangs on the iPhone's and is the easiest to
// lose, so everything else (connecting devices, the account, mailboxes, rules,
// where alerts and AI requests go) is refused.
func watchMay(r *http.Request) bool {
	path, ok := strings.CutPrefix(r.URL.Path, "/api/v1/")
	if !ok {
		return false
	}
	switch path {
	case "auth/session", "auth/logout", "commands", "compose/prefill":
		return true
	}
	area, _, _ := strings.Cut(path, "/")
	switch area {
	case "drafts", "outbox":
		return true
	case "threads", "messages", "counts", "mailboxes", "settings", "templates", "attachments", "proxy", "sync":
		return r.Method == http.MethodGet
	}
	return false
}

var errSessionExpired = httpx.Unauthorized("Your session has expired. Please sign in again.")

// resolveToken looks up a session by token.
func (p *Platform) resolveToken(ctx context.Context, token string, viaCookie bool, ip string) (*core.Principal, error) {
	if len(token) < 20 || len(token) > 200 {
		return nil, errSessionExpired
	}
	var (
		pr       core.Principal
		expires  string
		authAt   sql.NullString
		created  string
		disabled int
		delReq   int
		parent   sql.NullString // companion devices: the parent device
		parentTo sql.NullString // ... and when its newest session expires
	)
	err := p.d.Store.R.QueryRowContext(ctx, `SELECT s.id, s.user_id, s.device_id, s.expires_at, s.auth_at, s.created_at, s.trusted, u.role, u.disabled, u.delete_requested, d.client,
			d.parent_device_id, (SELECT MAX(ps.expires_at) FROM sessions ps WHERE ps.device_id = d.parent_device_id)
		FROM sessions s JOIN users u ON u.id = s.user_id JOIN devices d ON d.id = s.device_id
		WHERE s.token_hash = ?`, ids.Hash(token)).Scan(&pr.SessionID, &pr.UserID, &pr.DeviceID, &expires, &authAt, &created, &pr.Trusted, &pr.Role, &disabled, &delReq, &pr.Client,
		&parent, &parentTo)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errSessionExpired
	}
	if err != nil {
		return nil, internal(err)
	}
	if exp, _ := store.ParseTime(expires); !exp.IsZero() && time.Now().After(exp) {
		return nil, errSessionExpired
	}
	// A companion (watch) is signed in only while its phone is: the phone's session
	// expiring or being revoked ends it at once, before the cleanup removes it.
	if parent.Valid {
		if !parentTo.Valid {
			return nil, errSessionExpired
		}
		if exp, _ := store.ParseTime(parentTo.String); exp.IsZero() || time.Now().After(exp) {
			return nil, errSessionExpired
		}
	}
	if disabled != 0 || delReq != 0 {
		return nil, httpx.Unauthorized("This account has been disabled.")
	}
	if pr.Client == core.ClientWeb && !viaCookie {
		// A browser's session lives in its cookie. Sent as a bearer token it
		// would pass for an app's and skip what browsers have to confirm.
		return nil, errSessionExpired
	}
	pr.ViaCookie = viaCookie
	pr.CreatedAt, _ = store.ParseTime(created)
	if authAt.Valid {
		pr.AuthAt, _ = store.ParseTime(authAt.String)
	}
	p.touch(pr.SessionID, pr.DeviceID, ip, sessionTTL(pr.Client))
	return &pr, nil
}

// touch persists last-seen asynchronously, throttled per session.
func (p *Platform) touch(sessionID, deviceID, ip string, ttl time.Duration) {
	now := time.Now()
	p.touchMu.Lock()
	if now.Sub(p.touched[sessionID]) < touchEvery {
		p.touchMu.Unlock()
		return
	}
	p.touched[sessionID] = now
	p.touchMu.Unlock()
	if p.ctx.Err() != nil {
		return
	}
	p.bg.Add(1)
	go func() {
		defer p.bg.Done()
		ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
		defer cancel()
		ts := store.FormatTime(now)
		err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
			if _, err := tx.Exec(`UPDATE sessions SET last_seen_at = ?, expires_at = ? WHERE id = ?`,
				ts, store.FormatTime(now.Add(ttl)), sessionID); err != nil {
				return err
			}
			_, err := tx.Exec(`UPDATE devices SET last_seen_at = ?, last_ip = ? WHERE id = ?`, ts, ip, deviceID)
			return err
		})
		if err != nil && p.ctx.Err() == nil {
			p.log.Debug("touch session", "err", err)
		}
	}()
}

func (p *Platform) sweepTouched() {
	cut := time.Now().Add(-2 * touchEvery)
	p.touchMu.Lock()
	for k, t := range p.touched {
		if t.Before(cut) {
			delete(p.touched, k)
		}
	}
	p.touchMu.Unlock()
}

// ─── cookies ───

func (p *Platform) secureRequest(r *http.Request) bool {
	return httpx.Scheme(r, p.cfg.TrustProxy) == "https"
}

func (p *Platform) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   int(cookieTTL / time.Second),
		HttpOnly: true,
		Secure:   p.secureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func (p *Platform) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   p.secureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// refreshCookie re-sets the cookie so its browser-side lifetime slides with
// the server-side expiry (called from session and bootstrap endpoints).
func (p *Platform) refreshCookie(w http.ResponseWriter, r *http.Request, pr *core.Principal) {
	if !pr.ViaCookie {
		return
	}
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		p.setSessionCookie(w, r, c.Value)
	}
}

// ─── issuing sessions ───

// AuthResult is the protocol AuthResult.
type AuthResult struct {
	User   User   `json:"user"`
	Device Device `json:"device"`
	Token  string `json:"token,omitempty"`
	// EdgeHeaders: gateway headers (Cloudflare Access service token) native
	// apps send on every request to this Hub. Only with Token.
	EdgeHeaders map[string]string `json:"edgeHeaders,omitempty"`
	// SealedAccountKey (app sign-in with a device key, zero-access): the
	// account key sealed to that key by the page that approved the sign-in.
	SealedAccountKey string `json:"sealedAccountKey,omitempty"`
}

// signInReq describes a sign-in to complete.
type signInReq struct {
	Client     string
	DeviceName string
	Method     string // security-event detail: "password", "passkey", "oidc", "pairing", ...
	Event      string // security-event kind (default "login")
	UserAgent  string
	IP         string
	// AuthAt: when the user last proved a credential for this sign-in (zero
	// = no credential, e.g. a device approved by a stale session).
	AuthAt time.Time
	// Trusted: the new session may read the credentials vault.
	Trusted bool
	// ParentDeviceID: set for a companion device (watch), signed out with its parent.
	ParentDeviceID string
}

// signInFrom describes a sign-in where the user just proved a credential
// (password, passkey, SSO, registration, setup): recent and trusted.
func (p *Platform) signInFrom(r *http.Request, client, deviceName, method string) signInReq {
	return signInReq{Client: client, DeviceName: deviceName, Method: method, UserAgent: r.UserAgent(), IP: p.clientIP(r),
		AuthAt: time.Now(), Trusted: true}
}

// issued is a freshly created device + session.
type issued struct {
	Result    AuthResult
	Token     string
	SessionID string
}

// createDeviceSession inserts a device and session inside tx, records the
// security event and appends the device change.
func (p *Platform) createDeviceSession(ctx context.Context, tx *store.Tx, userID string, si signInReq) (*issued, error) {
	u, err := getUser(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	if u.Disabled {
		return nil, httpx.Forbidden("This account has been disabled.")
	}
	now := time.Now()
	ts := store.FormatTime(now)
	name := cleanDeviceName(si.DeviceName, si.Client, si.UserAgent)
	devID := ids.New(ids.Device)
	var parent any // NULL unless a companion
	if si.ParentDeviceID != "" {
		parent = si.ParentDeviceID
	}
	if _, err := tx.Exec(`INSERT INTO devices(id, user_id, name, client, platform, user_agent, created_at, last_seen_at, last_ip, parent_device_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, devID, userID, name, si.Client, platformSummary(si.Client, si.UserAgent),
		truncate(si.UserAgent, 400), ts, ts, si.IP, parent); err != nil {
		return nil, err
	}
	token := ids.Token(32)
	sesID := ids.New(ids.Session)
	var authAt any // NULL when the sign-in carried no credential
	if !si.AuthAt.IsZero() {
		authAt = store.FormatTime(si.AuthAt)
	}
	if _, err := tx.Exec(`INSERT INTO sessions(id, user_id, device_id, token_hash, created_at, last_seen_at, expires_at, auth_at, trusted)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, sesID, userID, devID, ids.Hash(token), ts, ts,
		store.FormatTime(now.Add(sessionTTL(si.Client))), authAt, boolInt(si.Trusted)); err != nil {
		return nil, err
	}
	kind := si.Event
	if kind == "" {
		kind = "login"
	}
	if err := p.recordEvent(tx, userID, kind, name, si.IP, si.Method); err != nil {
		return nil, err
	}
	dev, err := getDevice(ctx, tx, userID, devID)
	if err != nil {
		return nil, err
	}
	if err := p.d.Changes.Upsert(tx, userID, "device", devID, dev.json("")); err != nil {
		return nil, err
	}
	uj, err := userJSON(ctx, tx, u)
	if err != nil {
		return nil, err
	}
	res := &issued{Result: AuthResult{User: uj, Device: dev.json(devID)}, Token: token, SessionID: sesID}
	tx.OnCommit(func() {
		p.touchMu.Lock()
		p.touched[sesID] = now
		p.touchMu.Unlock()
	})
	return res, nil
}

// signIn runs prepare (which returns the user to sign in) and creates the
// device + session in the same transaction.
func (p *Platform) signIn(ctx context.Context, si signInReq, prepare func(tx *store.Tx) (string, error)) (*issued, error) {
	var out *issued
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		userID, err := prepare(tx)
		if err != nil {
			return err
		}
		out, err = p.createDeviceSession(ctx, tx, userID, si)
		return err
	})
	return out, err
}

// writeAuth delivers an AuthResult: web/desktop get the HttpOnly cookie,
// ios/android get the bearer token in the body.
func (p *Platform) writeAuth(w http.ResponseWriter, r *http.Request, client string, is *issued, status int) error {
	res := is.Result
	if usesCookie(client) {
		p.setSessionCookie(w, r, is.Token)
	} else {
		res.Token, res.EdgeHeaders = is.Token, p.cfg.EdgeHeaders
	}
	httpx.WriteJSON(w, status, res)
	return nil
}

// ─── revocation ───

// revokeSessionsTx deletes sessions matching the WHERE clause inside tx and
// returns their ids (so WebSocket connections can be closed after commit).
func revokeSessionsTx(ctx context.Context, tx *store.Tx, where string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM sessions WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`DELETE FROM sessions WHERE `+where, args...); err != nil {
		return nil, err
	}
	return out, nil
}

// kickSessions notifies and disconnects WebSocket connections of the given
// sessions (call after the transaction committed).
func (p *Platform) kickSessions(sessionIDs []string) {
	for _, id := range sessionIDs {
		p.ws.revokeSession(id)
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
