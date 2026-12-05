package platform

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	webpush "github.com/SherClockHolmes/webpush-go"

	"postern/hub/internal/store"
)

const (
	kvVAPIDPublic  = "webpush:vapid_public"
	secretVAPID    = "vapid_private"
	kvSecretPrefix = "secret:"
)

// getSecret reads a vault-sealed hub secret (kv "secret:<name>").
func (p *Platform) getSecret(ctx context.Context, name string) ([]byte, error) {
	v, err := p.d.Store.GetKV(ctx, kvSecretPrefix+name)
	if err != nil {
		return nil, err
	}
	blob, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return nil, err
	}
	return p.d.Vault.OpenHub(blob, name)
}

// setSecretTx writes a vault-sealed hub secret inside tx.
func (p *Platform) setSecretTx(tx *store.Tx, name string, plaintext []byte) error {
	blob, err := p.d.Vault.SealHub(plaintext, name)
	if err != nil {
		return err
	}
	return store.SetKV(tx, kvSecretPrefix+name, base64.StdEncoding.EncodeToString(blob))
}

// ensureVAPID loads the Web Push VAPID key pair, generating it on first start.
func (p *Platform) ensureVAPID(ctx context.Context) error {
	pub, err := p.d.Store.GetKV(ctx, kvVAPIDPublic)
	if err == nil && pub != "" {
		priv, err := p.getSecret(ctx, secretVAPID)
		if err != nil {
			return err
		}
		p.vapidMu.Lock()
		p.vapidPublic, p.vapidPrivate = pub, string(priv)
		p.vapidMu.Unlock()
		return nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return err
	}
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if err := p.setSecretTx(tx, secretVAPID, []byte(priv)); err != nil {
			return err
		}
		return store.SetKV(tx, kvVAPIDPublic, pub)
	})
	if err != nil {
		return err
	}
	p.vapidMu.Lock()
	p.vapidPublic, p.vapidPrivate = pub, priv
	p.vapidMu.Unlock()
	return nil
}

func (p *Platform) vapidPublicKey() *string {
	p.vapidMu.RLock()
	defer p.vapidMu.RUnlock()
	if p.vapidPublic == "" {
		return nil
	}
	v := p.vapidPublic
	return &v
}

// vapidSubscriber is the VAPID "sub" contact: the HTTPS public URL, or the
// oldest admin's email address.
func (p *Platform) vapidSubscriber(ctx context.Context) string {
	if strings.HasPrefix(p.cfg.PublicURL, "https://") {
		return p.cfg.PublicURL
	}
	var email string
	_ = p.d.Store.R.QueryRowContext(ctx, `SELECT email FROM users WHERE role = 'admin' ORDER BY created_at LIMIT 1`).Scan(&email)
	if email == "" {
		email = "admin@localhost"
	}
	return email
}

func (p *Platform) sendWebPush(ctx context.Context, t pushTarget, mn MailNotification) {
	p.vapidMu.RLock()
	pub, priv := p.vapidPublic, p.vapidPrivate
	p.vapidMu.RUnlock()
	if pub == "" {
		return
	}
	payload, _ := json.Marshal(map[string]any{"type": "notification", "notification": mn})
	sub := &webpush.Subscription{Endpoint: t.Endpoint, Keys: webpush.Keys{P256dh: t.P256dh, Auth: t.Auth}}
	resp, err := webpush.SendNotificationWithContext(ctx, payload, sub, &webpush.Options{
		HTTPClient:      p.pushHTTPClient(),
		Subscriber:      p.vapidSubscriber(ctx),
		VAPIDPublicKey:  pub,
		VAPIDPrivateKey: priv,
		TTL:             24 * 3600,
		Urgency:         webpush.UrgencyHigh,
	})
	if err != nil {
		p.log.Debug("web push delivery failed", "err", err)
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		p.dropRegistration(t.DeviceID, t.Endpoint)
	case resp.StatusCode >= 400:
		p.log.Debug("web push rejected", "status", resp.StatusCode)
	}
}
