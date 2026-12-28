// Package apns sends notifications through the Apple Push Notification
// service over HTTP/2 with token-based (.p8, ES256 JWT) authentication.
package apns

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"postern/relay/internal/push"
)

// Hosts of the APNs provider API.
const (
	ProductionURL = "https://api.push.apple.com"
	SandboxURL    = "https://api.sandbox.push.apple.com"
)

// MaxPayloadBytes is the APNs limit for alert notifications.
const MaxPayloadBytes = 4096

// Apple accepts a provider token for one hour and rejects refreshes more often
// than every 20 minutes. Refresh well inside that window.
const tokenLifetime = 40 * time.Minute

// Config configures a Client.
type Config struct {
	KeyPEM  []byte // contents of the .p8 file (PKCS#8 EC private key)
	KeyID   string // 10-character key id
	TeamID  string // 10-character team id
	Topic   string // app bundle id
	Sandbox bool

	BaseURL    string       // overrides the host (tests)
	HTTPClient *http.Client // overrides the HTTP/2 client (tests)
	Now        func() time.Time
	RetryDelay time.Duration // delay before the single retry (default 500ms)
}

// Client is an APNs sender. It is safe for concurrent use.
type Client struct {
	cfg   Config
	key   *ecdsa.PrivateKey
	base  string
	hc    *http.Client
	now   func() time.Time
	delay time.Duration

	mu        sync.Mutex
	jwt       string
	jwtIssued time.Time
}

// LoadConfig reads the key file and returns a Config.
func LoadConfig(keyFile, keyID, teamID, topic string, sandbox bool) (Config, error) {
	b, err := os.ReadFile(keyFile)
	if err != nil {
		return Config{}, fmt.Errorf("apns: read key file: %w", err)
	}
	return Config{KeyPEM: b, KeyID: keyID, TeamID: teamID, Topic: topic, Sandbox: sandbox}, nil
}

// New validates the configuration and parses the signing key.
func New(cfg Config) (*Client, error) {
	if cfg.KeyID == "" || cfg.TeamID == "" || cfg.Topic == "" {
		return nil, errors.New("apns: key id, team id and topic are required")
	}
	key, err := ParseKey(cfg.KeyPEM)
	if err != nil {
		return nil, err
	}
	c := &Client{cfg: cfg, key: key, base: cfg.BaseURL, hc: cfg.HTTPClient, now: cfg.Now, delay: cfg.RetryDelay}
	if c.base == "" {
		c.base = ProductionURL
		if cfg.Sandbox {
			c.base = SandboxURL
		}
	}
	if c.hc == nil {
		c.hc = newHTTP2Client()
	}
	if c.now == nil {
		c.now = time.Now
	}
	if c.delay == 0 {
		c.delay = 500 * time.Millisecond
	}
	return c, nil
}

// Host returns the APNs base URL in use.
func (c *Client) Host() string { return c.base }

func newHTTP2Client() *http.Client {
	tr := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:   true, // APNs only speaks HTTP/2
		MaxIdleConns:        16,
		IdleConnTimeout:     5 * time.Minute,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	return &http.Client{Transport: tr, Timeout: 20 * time.Second}
}

// ParseKey parses an APNs .p8 auth key (PEM-encoded PKCS#8 P-256 key).
func ParseKey(pemBytes []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("apns: key file is not PEM")
	}
	var parsed any
	var err error
	if parsed, err = x509.ParsePKCS8PrivateKey(block.Bytes); err != nil {
		if parsed, err = x509.ParseECPrivateKey(block.Bytes); err != nil {
			return nil, fmt.Errorf("apns: parse key: %w", err)
		}
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("apns: key is not an ECDSA key")
	}
	if key.Curve.Params().BitSize != 256 {
		return nil, errors.New("apns: key must be P-256")
	}
	return key, nil
}

// providerToken returns a cached ES256 JWT, minting a new one when it is
// old. stale is the token Apple just rejected (ExpiredProviderToken): if it is
// still the cached one, a new token is minted; if another goroutine already
// replaced it, the newer token is reused. That keeps refreshes rare, well
// clear of Apple's TooManyProviderTokenUpdates throttle.
func (c *Client) providerToken(stale string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	fresh := c.jwt != "" && now.Sub(c.jwtIssued) < tokenLifetime
	if fresh && (stale == "" || stale != c.jwt) {
		return c.jwt, nil
	}
	tok, err := signES256(c.key, c.cfg.KeyID, c.cfg.TeamID, now)
	if err != nil {
		return "", err
	}
	c.jwt, c.jwtIssued = tok, now
	return tok, nil
}

func signES256(key *ecdsa.PrivateKey, keyID, teamID string, now time.Time) (string, error) {
	enc := base64.RawURLEncoding
	header, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": keyID})
	claims, _ := json.Marshal(map[string]any{"iss": teamID, "iat": now.Unix()})
	signing := enc.EncodeToString(header) + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signing))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", fmt.Errorf("apns: sign token: %w", err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signing + "." + enc.EncodeToString(sig), nil
}

// VerifyES256 checks a JWT produced by signES256 (used by tests and fakes).
func VerifyES256(pub *ecdsa.PublicKey, jwt string) bool {
	parts := bytes.Split([]byte(jwt), []byte("."))
	if len(parts) != 3 {
		return false
	}
	sig, err := base64.RawURLEncoding.DecodeString(string(parts[2]))
	if err != nil || len(sig) != 64 {
		return false
	}
	sum := sha256.Sum256(append(append(parts[0], '.'), parts[1]...))
	r := new(big.Int).SetBytes(sig[:32])
	s := new(big.Int).SetBytes(sig[32:])
	return ecdsa.Verify(pub, sum[:], r, s)
}

// aps is the Apple-defined part of the payload.
type aps struct {
	Alert            *alert `json:"alert,omitempty"`
	Badge            *int   `json:"badge,omitempty"`
	Sound            string `json:"sound,omitempty"`
	ThreadID         string `json:"thread-id,omitempty"`
	Category         string `json:"category,omitempty"`
	MutableContent   int    `json:"mutable-content,omitempty"`
	ContentAvailable int    `json:"content-available,omitempty"`
}

type alert struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Body     string `json:"body,omitempty"`
}

// notification is the full APNs JSON body. Custom keys sit next to "aps" and
// are read by the app / its notification service extension.
type notification struct {
	APS      aps    `json:"aps"`
	Type     string `json:"type"`
	HubID    string `json:"hubId,omitempty"`
	ThreadID string `json:"threadId,omitempty"`
	// MessageIDHeader: for apps that keep their own copy of the mail.
	MessageIDHeader string `json:"messageIdHeader,omitempty"`
	SenderEmail     string `json:"senderEmail,omitempty"`
	Sealed          string `json:"sealed,omitempty"`
	Reason          string `json:"reason,omitempty"`
	MailboxID       string `json:"mailboxId,omitempty"`
	MessageID       string `json:"messageId,omitempty"`
	Sound           string `json:"sound,omitempty"`
	Count           int    `json:"count,omitempty"`
}

// BuildPayload returns the JSON body, the apns-push-type and the apns-priority
// for a message.
//
//   - type "mail": a visible alert with mutable-content, so the app's
//     notification service extension can fetch details from the Hub. Without a
//     preview the title is a generic "New mail".
//   - type "wake": a background (content-available) push. Apple requires
//     priority 5 for background pushes.
//   - type "badge": the app icon's number only; nothing is shown or played.
func BuildPayload(hubID string, m push.Message) (body []byte, pushType, priority string, err error) {
	p := m.Payload
	n := notification{Type: p.Type, HubID: hubID, ThreadID: p.ThreadID, MessageIDHeader: p.MessageIDHeader, SenderEmail: p.SenderEmail,
		Sealed: p.Sealed, Reason: p.Reason, MailboxID: p.MailboxID, MessageID: p.MessageID, Sound: p.Sound, Count: p.Count}
	switch p.Type {
	case push.TypeMail:
		title := p.Title
		if title == "" {
			title = push.DefaultAlertTitle
		}
		alertBody := p.Body
		// Apple's notification service extension requires an alert dictionary
		// with both title and body. A sealed preview has no plaintext body;
		// keep the fallback generic so the extension can replace it locally.
		if p.Sealed != "" && alertBody == "" {
			alertBody = "Open Postern to view your mail."
		}
		n.APS = aps{
			Alert:          &alert{Title: title, Subtitle: p.Subtitle, Body: alertBody},
			Badge:          p.Badge,
			Sound:          apnsSound(p.Sound),
			ThreadID:       p.ThreadID,
			Category:       "mail", // the app's Archive / Mark as Read buttons
			MutableContent: 1,
			// Wakes the app briefly too, so it fetches the mail before
			// anyone opens it.
			ContentAvailable: 1,
		}
		pushType, priority = "alert", "10"
		if !m.High() {
			priority = "5"
		}
	case push.TypeBadge:
		// An alert push with nothing but the number: the system applies it at
		// once and shows nothing.
		// content-available also wakes the app briefly, so it can clear
		// notifications for mail that was read elsewhere.
		n.APS = aps{Badge: p.Badge, ContentAvailable: 1}
		pushType, priority = "alert", "10"
	case push.TypeWake:
		n.APS = aps{ContentAvailable: 1, Badge: p.Badge}
		pushType, priority = "background", "5"
	default:
		return nil, "", "", fmt.Errorf("unknown payload type %q", p.Type)
	}
	body, err = json.Marshal(n)
	if err != nil {
		return nil, "", "", err
	}
	if len(body) > MaxPayloadBytes {
		return nil, "", "", errTooLarge
	}
	return body, pushType, priority, nil
}

var errTooLarge = errors.New("payload too large")

type apnsError struct {
	Reason string `json:"reason"`
}

// Send delivers one message. It retries once on a stale provider token, on 5xx
// responses and on network errors.
func (c *Client) Send(ctx context.Context, hubID string, m push.Message) push.Outcome {
	body, pushType, priority, err := BuildPayload(hubID, m)
	if err != nil {
		if errors.Is(err, errTooLarge) {
			return push.Outcome{Err: push.ErrTooLarge}
		}
		return push.Outcome{Err: push.ErrInvalid}
	}
	stale := ""
	var last push.Outcome
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return push.Outcome{Err: push.ErrUnavailable}
			case <-time.After(c.delay):
			}
		}
		out, used, retry := c.do(ctx, m, body, pushType, priority, stale)
		if !retry {
			return out
		}
		last = out
		stale = ""
		if out.Err == "ExpiredProviderToken" || out.Err == "InvalidProviderToken" {
			stale = used
		}
	}
	return last
}

// do performs one request. It returns the outcome, the provider token it
// used and whether a retry may help.
func (c *Client) do(ctx context.Context, m push.Message, body []byte, pushType, priority, stale string) (push.Outcome, string, bool) {
	jwt, err := c.providerToken(stale)
	if err != nil {
		return push.Outcome{Err: push.ErrInternal}, "", false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/3/device/"+m.Token, bytes.NewReader(body))
	if err != nil {
		return push.Outcome{Err: push.ErrInvalidToken, Unregistered: true}, jwt, false
	}
	h := req.Header
	h.Set("authorization", "bearer "+jwt)
	h.Set("content-type", "application/json")
	h.Set("apns-topic", c.cfg.Topic)
	h.Set("apns-push-type", pushType)
	h.Set("apns-priority", priority)
	h.Set("apns-expiration", strconv.FormatInt(c.now().Add(24*time.Hour).Unix(), 10))
	if m.CollapseKey != "" {
		h.Set("apns-collapse-id", m.CollapseKey)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return push.Outcome{Err: push.ErrUnavailable}, jwt, ctx.Err() == nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	if resp.StatusCode == http.StatusOK {
		return push.Outcome{OK: true, Status: resp.StatusCode}, jwt, false
	}
	var ae apnsError
	_ = json.Unmarshal(raw, &ae)
	out, retry := classify(resp.StatusCode, ae.Reason)
	return out, jwt, retry
}

// classify maps an APNs error response to an outcome and whether to retry.
func classify(status int, reason string) (push.Outcome, bool) {
	out := push.Outcome{Status: status, Err: reason}
	if out.Err == "" {
		out.Err = "http_" + strconv.Itoa(status)
	}
	switch {
	case status == http.StatusGone || reason == "Unregistered" || reason == "ExpiredToken":
		out.Unregistered = true
	case reason == "BadDeviceToken":
		// The token is malformed or belongs to the other APNs environment.
		// Check APNS_SANDBOX if this happens for every device.
		out.Unregistered = true
	case reason == "ExpiredProviderToken" || reason == "InvalidProviderToken":
		return out, true
	case status == http.StatusTooManyRequests:
		out.Err = push.ErrRateLimited
	case status >= 500:
		out.Err = push.ErrUnavailable
		return out, true
	case status == http.StatusForbidden:
		// Certificate / key problems on the relay side, not the device's fault.
		if reason == "" {
			out.Err = push.ErrAuth
		}
	}
	return out, false
}

// apnsSound is aps.sound for a payload's sound: "" (silent) for "none", a
// bundled file name as is, the default sound otherwise.
func apnsSound(s string) string {
	switch {
	case s == "none":
		return ""
	case s == "" || s == "default":
		return "default"
	case validSoundFile(s):
		return s
	}
	return "default"
}

// validSoundFile accepts short plain file names like "chime.wav".
func validSoundFile(s string) bool {
	if len(s) > 32 || !strings.HasSuffix(s, ".wav") && !strings.HasSuffix(s, ".caf") && !strings.HasSuffix(s, ".aiff") {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}
