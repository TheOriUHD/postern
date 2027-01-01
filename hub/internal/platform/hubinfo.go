package platform

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
	"postern/hub/internal/version"
)

const (
	kvHubName      = "hub:name"
	kvRegistration = "hub:registration"
	defaultHubName = version.ProductName
)

// HubInfo is the protocol HubInfo.
type HubInfo struct {
	Name          string   `json:"name"`
	Version       string   `json:"version"`
	APIVersion    int      `json:"apiVersion"`
	Capabilities  []string `json:"capabilities"`
	SetupRequired bool     `json:"setupRequired"`
	// SetupCodeRequired: setup from this browser needs the one-time code
	// from the Hub's log (`postern-hub setup-code`).
	SetupCodeRequired bool    `json:"setupCodeRequired,omitempty"`
	PublicURL         *string `json:"publicUrl"`
	Auth              hubAuth `json:"auth"`
	WebPushPublicKey  *string `json:"webPushPublicKey"`
	// Updating: the Hub is installing an update and restarts in a moment.
	Updating bool `json:"updating,omitempty"`
	// Hosted: a Postern+ Hub; PlusPortal is the customer portal (account,
	// plan, sign-in) and the only way to sign in (single sign-on).
	Hosted     bool   `json:"hosted,omitempty"`
	PlusPortal string `json:"plusPortal,omitempty"`
	// MaxUploadBytes: the largest file, and the most all files of one message may
	// add up to (POSTERN_MAX_UPLOAD_MB), so apps can say so before uploading.
	MaxUploadBytes int64 `json:"maxUploadBytes,omitempty"`
}

type hubAuth struct {
	Password     bool     `json:"password"`
	Passkeys     bool     `json:"passkeys"`
	OIDC         *hubOIDC `json:"oidc"`
	Registration string   `json:"registration"`
}

type hubOIDC struct {
	Name string `json:"name"`
}

func (p *Platform) hubName(ctx context.Context) string {
	if p.hostedOn() {
		if v, err := p.d.Store.GetKV(ctx, kvHubName); err == nil && strings.TrimSpace(v) != "" {
			return v
		}
		return "Postern+"
	}
	if v, err := p.d.Store.GetKV(ctx, kvHubName); err == nil && strings.TrimSpace(v) != "" {
		return v
	}
	return defaultHubName
}

func (p *Platform) registrationMode(ctx context.Context) string {
	if v, err := p.d.Store.GetKV(ctx, kvRegistration); err == nil && (v == "invite" || v == "closed") {
		return v
	}
	return "invite"
}

// mailCapabilities are the features implemented by the mail subsystem that is
// compiled into every Hub. Configuration-dependent ones are added by their
// owners through RegisterCapabilities. "ai": every user brings their own key
// (Settings → AI assist), so there is nothing for an admin to turn on.
var mailCapabilities = []string{
	"search", "rules", "splits", "screener", "sendLater", "undoSend", "snooze", "followUp",
	"templates", "imageProxy", "calendarInvites", "sendWithDraft", "mailboxSets", "ai", "viewMarkAllRead",
	"searchTop", "searchServer", "savedSearches", "attachmentList", "listPower", "threadColor", "localizedText",
	"scamCheck", "aiScreening", "listColumns",
	// command.restore: undo that puts every message back (mail/restore.go).
	"commandRestore",
	"sendAndArchive", "readReceipts", "templateAttachments", "nudges", "threadCleanup", "reactions",
	// Provider extras (mail/grants.go, provcontacts.go, shared.go, cloudlinks.go).
	"providerContacts", "sharedMailboxes", "aliasDiscovery", "cloudLinks",
	// One signature library per person (mail/signature_library.go).
	"signatureLibrary",
}

// isLocalHost reports whether host (no port) is a loopback name, which
// browsers treat as a secure context.
func isLocalHost(host string) bool {
	h := strings.ToLower(strings.Trim(host, "[]"))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// baseURL is the public base URL for r (POSTERN_PUBLIC_URL or derived).
func (p *Platform) baseURL(r *http.Request) string { return httpx.BaseURL(r, p.cfg) }

// passkeysAvailable: WebAuthn needs a secure context (HTTPS or localhost)
// and a domain name as relying-party ID (IP addresses are not allowed).
func (p *Platform) passkeysAvailable(r *http.Request) bool {
	return passkeyCapableURL(p.baseURL(r))
}

func passkeyCapableURL(base string) bool {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || net.ParseIP(u.Hostname()) != nil {
		return false
	}
	return u.Scheme == "https" || isLocalHost(u.Hostname())
}

func (p *Platform) googleConfigured(ctx context.Context) bool {
	if p.cfg.Google.ClientID != "" && p.cfg.Google.ClientSecret != "" {
		return true
	}
	v, err := p.d.Store.GetKV(ctx, "providers:google_client_id")
	return err == nil && v != ""
}

func (p *Platform) microsoftConfigured(ctx context.Context) bool {
	if p.cfg.Microsoft.ClientID != "" {
		return true
	}
	v, err := p.d.Store.GetKV(ctx, "providers:microsoft_client_id")
	return err == nil && v != ""
}

func (p *Platform) oidcConfigured() bool {
	return p.cfg.OIDC.Issuer != "" && p.cfg.OIDC.ClientID != ""
}

// hubInfo assembles HubInfo for the request r (r may be nil: then passkeys
// availability is derived from POSTERN_PUBLIC_URL only).
func (p *Platform) hubInfo(ctx context.Context, r *http.Request) (HubInfo, error) {
	n, err := countUsers(ctx, p.d.Store.R)
	if err != nil {
		return HubInfo{}, err
	}
	passkeys := false
	if r != nil {
		passkeys = p.passkeysAvailable(r)
	} else if p.cfg.PublicURL != "" {
		passkeys = passkeyCapableURL(p.cfg.PublicURL)
	}
	caps := map[string]bool{"totp": true, "pairing": true, "invites": true, "companionDevices": true}
	for _, c := range mailCapabilities {
		caps[c] = true
	}
	if passkeys {
		caps["passkeys"] = true
	}
	var oidc *hubOIDC
	if p.oidcConfigured() {
		caps["oidc"] = true
		oidc = &hubOIDC{Name: p.cfg.OIDC.Name}
	}
	pub := p.vapidPublicKey()
	if pub != nil {
		caps["webPush"] = true
	}
	if p.cfg.RelayURL != "" {
		caps["relayPush"] = true
	}
	if p.googleConfigured(ctx) {
		caps["gmailOAuth"] = true
	}
	if p.microsoftConfigured(ctx) {
		caps["microsoftOAuth"] = true
	}
	p.capsMu.Lock()
	for c := range p.extraCaps {
		caps[c] = true
	}
	p.capsMu.Unlock()
	list := make([]string, 0, len(caps))
	for c := range caps {
		list = append(list, c)
	}
	sort.Strings(list)
	var publicURL *string
	if p.cfg.PublicURL != "" {
		v := p.cfg.PublicURL
		publicURL = &v
	}
	if p.hostedOn() {
		info := HubInfo{
			Name:             p.hubName(ctx),
			Version:          version.Version,
			APIVersion:       version.APIVersion,
			Capabilities:     list,
			PublicURL:        publicURL,
			Auth:             hubAuth{Password: false, Passkeys: false, OIDC: oidc, Registration: "closed"},
			WebPushPublicKey: pub,
			Updating:         p.updating.Load(),
			Hosted:           true,
			PlusPortal:       p.cfg.Hosted.PlusURL,
			MaxUploadBytes:   p.maxUploadBytes(),
		}
		for i, c := range info.Capabilities {
			if c == "passkeys" || c == "invites" || c == "totp" {
				info.Capabilities[i] = ""
			}
		}
		caps := info.Capabilities[:0]
		for _, c := range info.Capabilities {
			if c != "" {
				caps = append(caps, c)
			}
		}
		info.Capabilities = append(caps, "plus")
		sort.Strings(info.Capabilities)
		return info, nil
	}
	return HubInfo{
		Name:              p.hubName(ctx),
		Version:           version.Version,
		APIVersion:        version.APIVersion,
		Capabilities:      list,
		SetupRequired:     n == 0,
		SetupCodeRequired: n == 0 && !p.setupFromThisMachine(r),
		PublicURL:         publicURL,
		Auth: hubAuth{
			Password:     true,
			Passkeys:     passkeys,
			OIDC:         oidc,
			Registration: p.registrationMode(ctx),
		},
		WebPushPublicKey: pub,
		Updating:         p.updating.Load(),
		MaxUploadBytes:   p.maxUploadBytes(),
	}, nil
}

// maxUploadBytes is POSTERN_MAX_UPLOAD_MB in bytes (25 MB when unset), as the
// compose service enforces it.
func (p *Platform) maxUploadBytes() int64 {
	mb := 25
	if p.cfg != nil && p.cfg.MaxUploadMB > 0 {
		mb = p.cfg.MaxUploadMB
	}
	return int64(mb) << 20
}

func (p *Platform) handleInfo(w http.ResponseWriter, r *http.Request) error {
	info, err := p.hubInfo(r.Context(), r)
	if err != nil {
		return internal(err)
	}
	return httpx.OK(w, info)
}

// ─── setup ───

type setupRequest struct {
	HubName    string `json:"hubName"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Password   string `json:"password"`
	Client     string `json:"client"`
	DeviceName string `json:"deviceName"`
	SetupCode  string `json:"setupCode"`
}

func checkHubName(raw string) (string, error) {
	n := strings.TrimSpace(raw)
	if n == "" {
		return "", httpx.BadRequest("Hub name must not be empty")
	}
	if len([]rune(n)) > 80 {
		return "", httpx.BadRequest("Hub name is too long (max 80 characters)")
	}
	return n, nil
}

var errSetupDone = httpx.E(http.StatusConflict, httpx.CodeConflict, "This Hub is already set up")

func (p *Platform) handleSetup(w http.ResponseWriter, r *http.Request) error {
	if err := p.limitIP(w, r, p.limits.register, "setup"); err != nil {
		return err
	}
	ctx := r.Context()
	if n, err := countUsers(ctx, p.d.Store.R); err != nil {
		return internal(err)
	} else if n > 0 {
		return errSetupDone
	}
	var req setupRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	// Whoever sets up the Hub becomes its administrator: from anywhere but
	// this machine, prove access to the server with the code from its log.
	if !p.checkSetupCode(r, req.SetupCode) {
		msg := "Enter the setup code from your Hub's log (or run 'postern-hub setup-code' on the server)."
		if strings.TrimSpace(req.SetupCode) != "" {
			msg = "That setup code isn't right. Copy it from your Hub's log, or run 'postern-hub setup-code' on the server."
		}
		return &httpx.Error{Status: http.StatusForbidden, Code: httpx.CodeForbidden, Message: msg, Details: map[string]bool{"setupCode": true}}
	}
	name, err := checkName(req.Name)
	if err != nil {
		return err
	}
	email, err := checkEmail(req.Email)
	if err != nil {
		return err
	}
	if err := checkPassword(req.Password); err != nil {
		return err
	}
	if err := checkClient(req.Client); err != nil {
		return err
	}
	hubName := ""
	if req.HubName != "" {
		if hubName, err = checkHubName(req.HubName); err != nil {
			return err
		}
	}
	hash, err := hashPassword(req.Password)
	if err != nil {
		return internal(err)
	}
	si := p.signInFrom(r, req.Client, req.DeviceName, "setup")
	is, err := p.signIn(ctx, si, func(tx *store.Tx) (string, error) {
		n, err := countUsers(ctx, tx)
		if err != nil {
			return "", err
		}
		if n > 0 {
			return "", errSetupDone
		}
		if hubName != "" {
			if err := store.SetKV(tx, kvHubName, hubName); err != nil {
				return "", err
			}
		}
		u, err := p.createUser(ctx, tx, newUser{Email: email, Name: name, Role: core.RoleAdmin, PasswordHash: hash})
		if err != nil {
			return "", err
		}
		return u.ID, nil
	})
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return he
		}
		return internal(err)
	}
	removeSetupCode(p.cfg)
	p.log.Info("hub set up", "admin", email)
	return p.writeAuth(w, r, req.Client, is, http.StatusOK)
}
