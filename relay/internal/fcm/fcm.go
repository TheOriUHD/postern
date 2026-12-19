// Package fcm sends messages through the Firebase Cloud Messaging HTTP v1 API,
// authenticating with a Google service account (RS256 JWT → OAuth2 access token).
package fcm

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"postern/relay/internal/push"
)

// Defaults of the Google endpoints.
const (
	DefaultBaseURL  = "https://fcm.googleapis.com"
	DefaultTokenURI = "https://oauth2.googleapis.com/token"
	Scope           = "https://www.googleapis.com/auth/firebase.messaging"
)

// Credentials is the subset of a service-account JSON key file we need.
type Credentials struct {
	Type         string `json:"type"`
	ProjectID    string `json:"project_id"`
	PrivateKeyID string `json:"private_key_id"`
	PrivateKey   string `json:"private_key"`
	ClientEmail  string `json:"client_email"`
	TokenURI     string `json:"token_uri"`
}

// Config configures a Client.
type Config struct {
	Credentials Credentials
	ProjectID   string // overrides Credentials.ProjectID

	BaseURL    string       // overrides https://fcm.googleapis.com (tests)
	HTTPClient *http.Client // overrides the HTTP client (tests)
	Now        func() time.Time
	RetryDelay time.Duration // delay before the single retry (default 500ms)
}

// LoadCredentials reads a service-account JSON key file.
func LoadCredentials(path string) (Credentials, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Credentials{}, fmt.Errorf("fcm: read credentials: %w", err)
	}
	var c Credentials
	if err := json.Unmarshal(b, &c); err != nil {
		return Credentials{}, fmt.Errorf("fcm: parse credentials: %w", err)
	}
	return c, nil
}

// Client is an FCM sender. It is safe for concurrent use.
type Client struct {
	creds     Credentials
	key       *rsa.PrivateKey
	projectID string
	base      string
	tokenURI  string
	hc        *http.Client
	now       func() time.Time
	delay     time.Duration

	mu        sync.Mutex
	access    string
	accessExp time.Time
}

// New validates the configuration and parses the service-account key.
func New(cfg Config) (*Client, error) {
	cr := cfg.Credentials
	if cr.Type != "" && cr.Type != "service_account" {
		return nil, fmt.Errorf("fcm: credentials type is %q, want service_account", cr.Type)
	}
	if cr.ClientEmail == "" || cr.PrivateKey == "" {
		return nil, errors.New("fcm: credentials need client_email and private_key")
	}
	key, err := parseRSAKey([]byte(cr.PrivateKey))
	if err != nil {
		return nil, err
	}
	c := &Client{
		creds: cr, key: key,
		projectID: cfg.ProjectID, base: cfg.BaseURL, tokenURI: cr.TokenURI,
		hc: cfg.HTTPClient, now: cfg.Now, delay: cfg.RetryDelay,
	}
	if c.projectID == "" {
		c.projectID = cr.ProjectID
	}
	if c.projectID == "" {
		return nil, errors.New("fcm: project id missing (set FCM_PROJECT_ID)")
	}
	if c.base == "" {
		c.base = DefaultBaseURL
	}
	if c.tokenURI == "" {
		c.tokenURI = DefaultTokenURI
	}
	if c.hc == nil {
		c.hc = &http.Client{Timeout: 20 * time.Second}
	}
	if c.now == nil {
		c.now = time.Now
	}
	if c.delay == 0 {
		c.delay = 500 * time.Millisecond
	}
	return c, nil
}

// ProjectID returns the Firebase project in use.
func (c *Client) ProjectID() string { return c.projectID }

func parseRSAKey(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("fcm: private_key is not PEM")
	}
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		if rk, ok := k.(*rsa.PrivateKey); ok {
			return rk, nil
		}
		return nil, errors.New("fcm: private_key is not an RSA key")
	}
	k, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("fcm: parse private_key: %w", err)
	}
	return k, nil
}

// assertion builds the signed JWT exchanged for an access token.
func (c *Client) assertion(now time.Time) (string, error) {
	enc := base64.RawURLEncoding
	hdr := map[string]string{"alg": "RS256", "typ": "JWT"}
	if c.creds.PrivateKeyID != "" {
		hdr["kid"] = c.creds.PrivateKeyID
	}
	header, _ := json.Marshal(hdr)
	claims, _ := json.Marshal(map[string]any{
		"iss":   c.creds.ClientEmail,
		"scope": Scope,
		"aud":   c.tokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	})
	signing := enc.EncodeToString(header) + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, c.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", fmt.Errorf("fcm: sign assertion: %w", err)
	}
	return signing + "." + enc.EncodeToString(sig), nil
}

// AccessToken returns a cached OAuth2 access token. stale is a token FCM just
// rejected with 401; it is replaced unless another goroutine already did.
func (c *Client) AccessToken(ctx context.Context, stale string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if c.access != "" && now.Before(c.accessExp) && (stale == "" || stale != c.access) {
		return c.access, nil
	}
	jwt, err := c.assertion(now)
	if err != nil {
		return "", err
	}
	form := url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"},
		"assertion":  {jwt},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.tokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("fcm: token request: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		return "", fmt.Errorf("fcm: token endpoint returned %d %s", resp.StatusCode, e.Error)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &tok); err != nil || tok.AccessToken == "" {
		return "", errors.New("fcm: token endpoint returned no access_token")
	}
	if tok.ExpiresIn <= 0 {
		tok.ExpiresIn = 3600
	}
	c.access = tok.AccessToken
	// Refresh a minute early so a token never expires mid-request.
	c.accessExp = now.Add(time.Duration(tok.ExpiresIn)*time.Second - time.Minute)
	return c.access, nil
}

// Wire format of projects.messages.send.
type sendRequest struct {
	Message message `json:"message"`
}

type message struct {
	Token        string            `json:"token"`
	Data         map[string]string `json:"data,omitempty"`
	Notification *notification     `json:"notification,omitempty"`
	Android      android           `json:"android"`
}

type notification struct {
	Title string `json:"title,omitempty"`
	Body  string `json:"body,omitempty"`
}

type android struct {
	Priority     string               `json:"priority"` // HIGH | NORMAL
	CollapseKey  string               `json:"collapse_key,omitempty"`
	TTL          string               `json:"ttl,omitempty"`
	Notification *androidNotification `json:"notification,omitempty"`
}

type androidNotification struct {
	Tag               string `json:"tag,omitempty"`
	NotificationCount *int   `json:"notification_count,omitempty"`
}

// BuildMessage converts a relay message to the FCM v1 body.
//
//   - type "mail": data + notification. Without a preview the notification
//     title is a generic "New mail"; the app can replace it with details
//     fetched from the Hub. The collapse key doubles as the notification tag
//     so a newer notification for the same thread replaces the older one.
//   - type "wake": data only, so the app wakes up silently.
//
// Data values are strings (FCM requirement): type, hubId, threadId, badge,
// and title/body when the Hub sent a preview.
func BuildMessage(hubID string, m push.Message) ([]byte, error) {
	p := m.Payload
	data := map[string]string{"type": p.Type, "hubId": hubID}
	if p.ThreadID != "" {
		data["threadId"] = p.ThreadID
	}
	if p.Badge != nil {
		data["badge"] = strconv.Itoa(*p.Badge)
	}
	if p.Title != "" {
		data["title"] = p.Title
	}
	if p.Body != "" {
		data["body"] = p.Body
	}
	// Zero-access: a sealed preview only the app can open, and why a wake push came.
	if p.Sealed != "" {
		data["sealed"] = p.Sealed
	}
	if p.Reason != "" {
		data["reason"] = p.Reason
	}
	for k, v := range map[string]string{"mailboxId": p.MailboxID, "messageId": p.MessageID, "sound": p.Sound} {
		if v != "" {
			data[k] = v
		}
	}
	if p.Count > 0 {
		data["count"] = strconv.Itoa(p.Count)
	}
	msg := message{
		Token: m.Token,
		Data:  data,
		Android: android{
			Priority:    "HIGH",
			CollapseKey: m.CollapseKey,
			TTL:         "86400s",
		},
	}
	if !m.High() {
		msg.Android.Priority = "NORMAL"
	}
	switch p.Type {
	case push.TypeMail:
		if p.Sealed != "" {
			// Only the app can open the preview: a data-only message its
			// handler turns into the notification (only apps that registered
			// a device key get sealed pushes, so they all have that handler).
			break
		}
		title := p.Title
		if title == "" {
			title = push.DefaultAlertTitle
		}
		msg.Notification = &notification{Title: title, Body: p.Body}
		msg.Android.Notification = &androidNotification{Tag: m.CollapseKey, NotificationCount: p.Badge}
	case push.TypeWake:
	default:
		return nil, fmt.Errorf("unknown payload type %q", p.Type)
	}
	return json.Marshal(sendRequest{Message: msg})
}

type fcmError struct {
	Error struct {
		Code    int    `json:"code"`
		Status  string `json:"status"`
		Details []struct {
			Type      string `json:"@type"`
			ErrorCode string `json:"errorCode"`
		} `json:"details"`
	} `json:"error"`
}

// Send delivers one message. It retries once on a rejected access token, on
// 5xx responses and on network errors.
func (c *Client) Send(ctx context.Context, hubID string, m push.Message) push.Outcome {
	body, err := BuildMessage(hubID, m)
	if err != nil {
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
		out, used, retry := c.do(ctx, body, stale)
		if !retry {
			return out
		}
		last = out
		stale = ""
		if out.Status == http.StatusUnauthorized {
			stale = used
		}
	}
	return last
}

func (c *Client) do(ctx context.Context, body []byte, stale string) (push.Outcome, string, bool) {
	access, err := c.AccessToken(ctx, stale)
	if err != nil {
		return push.Outcome{Err: push.ErrAuth}, "", ctx.Err() == nil && stale == ""
	}
	u := c.base + "/v1/projects/" + url.PathEscape(c.projectID) + "/messages:send"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return push.Outcome{Err: push.ErrInternal}, access, false
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := c.hc.Do(req)
	if err != nil {
		return push.Outcome{Err: push.ErrUnavailable}, access, ctx.Err() == nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode == http.StatusOK {
		return push.Outcome{OK: true, Status: resp.StatusCode}, access, false
	}
	var fe fcmError
	_ = json.Unmarshal(raw, &fe)
	code := ""
	for _, d := range fe.Error.Details {
		if d.ErrorCode != "" {
			code = d.ErrorCode
			break
		}
	}
	out, retry := classify(resp.StatusCode, fe.Error.Status, code)
	return out, access, retry
}

// classify maps an FCM error response to an outcome and whether to retry.
func classify(status int, apiStatus, errorCode string) (push.Outcome, bool) {
	reason := errorCode
	if reason == "" {
		reason = apiStatus
	}
	if reason == "" {
		reason = "http_" + strconv.Itoa(status)
	}
	out := push.Outcome{Status: status, Err: reason}
	switch {
	case errorCode == "UNREGISTERED" || (status == http.StatusNotFound && errorCode == ""):
		// The app was uninstalled or the token expired.
		out.Unregistered = true
	case status == http.StatusUnauthorized:
		out.Err = push.ErrAuth
		return out, true
	case status == http.StatusTooManyRequests:
		out.Err = push.ErrRateLimited
	case status >= 500:
		out.Err = push.ErrUnavailable
		return out, true
	}
	return out, false
}
