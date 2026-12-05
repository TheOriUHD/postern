package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"postern/hub/internal/store"
	"postern/hub/internal/version"
)

const (
	kvRelayHubID = "relay:hub_id"
	kvRelayURL   = "relay:url"
	secretRelay  = "relay"
)

type relayState struct {
	hubID, secret string
	healthAt      time.Time
	healthOK      bool
}

type relayMessage struct {
	Platform    string           `json:"platform"`
	Token       string           `json:"token"`
	Payload     RelayPushPayload `json:"payload"`
	CollapseKey string           `json:"collapseKey,omitempty"`
	Priority    string           `json:"priority"`
}

type relayResult struct {
	Token        string `json:"token"`
	OK           bool   `json:"ok"`
	Error        string `json:"error"`
	Unregistered bool   `json:"unregistered"`
}

var errRelayAuth = errors.New("relay rejected the hub credentials")

func (p *Platform) relayBase() string { return strings.TrimRight(p.cfg.RelayURL, "/") }

func relayPost(ctx context.Context, url, bearer string, body, dst any) (int, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Postern-Hub/"+version.Version)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := adminHTTPClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return resp.StatusCode, errRelayAuth
	}
	if resp.StatusCode/100 != 2 {
		return resp.StatusCode, fmt.Errorf("relay returned HTTP %d", resp.StatusCode)
	}
	if dst != nil {
		if err := json.Unmarshal(data, dst); err != nil {
			return resp.StatusCode, fmt.Errorf("relay: bad response: %w", err)
		}
	}
	return resp.StatusCode, nil
}

// relayCreds returns the Hub's relay registration, registering lazily on
// first use (and again when POSTERN_RELAY_URL changed). Network I/O happens
// outside any transaction.
func (p *Platform) relayCreds(ctx context.Context, force bool) (string, string, error) {
	p.relayMu.Lock()
	defer p.relayMu.Unlock()
	if !force && p.relay.hubID != "" && p.relay.secret != "" {
		return p.relay.hubID, p.relay.secret, nil
	}
	if !force {
		hubID, _ := p.d.Store.GetKV(ctx, kvRelayHubID)
		url, _ := p.d.Store.GetKV(ctx, kvRelayURL)
		secret, err := p.getSecret(ctx, secretRelay)
		if hubID != "" && err == nil && len(secret) > 0 && url == p.relayBase() {
			p.relay.hubID, p.relay.secret = hubID, string(secret)
			return hubID, string(secret), nil
		}
	}
	var reg struct {
		HubID     string `json:"hubId"`
		HubSecret string `json:"hubSecret"`
	}
	if _, err := relayPost(ctx, p.relayBase()+"/v1/register", "", map[string]string{
		"hubName": p.hubName(ctx), "version": version.Version,
	}, &reg); err != nil {
		return "", "", fmt.Errorf("register with relay: %w", err)
	}
	if reg.HubID == "" || reg.HubSecret == "" {
		return "", "", errors.New("register with relay: empty credentials")
	}
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if err := p.setSecretTx(tx, secretRelay, []byte(reg.HubSecret)); err != nil {
			return err
		}
		if err := store.SetKV(tx, kvRelayURL, p.relayBase()); err != nil {
			return err
		}
		return store.SetKV(tx, kvRelayHubID, reg.HubID)
	})
	if err != nil {
		return "", "", err
	}
	p.relay.hubID, p.relay.secret = reg.HubID, reg.HubSecret
	p.log.Info("registered with push relay", "relay", p.relayBase(), "hubId", reg.HubID)
	return reg.HubID, reg.HubSecret, nil
}

// relayPush sends messages through the relay (re-registering once if the
// relay no longer knows this Hub).
func (p *Platform) relayPush(ctx context.Context, msgs []relayMessage) ([]relayResult, error) {
	if p.cfg.RelayURL == "" {
		return nil, errors.New("relay not configured")
	}
	var out struct {
		Results []relayResult `json:"results"`
	}
	for attempt := 0; attempt < 2; attempt++ {
		hubID, secret, err := p.relayCreds(ctx, attempt > 0)
		if err != nil {
			return nil, err
		}
		_, err = relayPost(ctx, p.relayBase()+"/v1/push", secret, map[string]any{"hubId": hubID, "messages": msgs}, &out)
		if errors.Is(err, errRelayAuth) && attempt == 0 {
			continue
		}
		if err != nil {
			return nil, err
		}
		return out.Results, nil
	}
	return nil, errRelayAuth
}

// relayHealthy checks GET /healthz (cached for 5 minutes).
func (p *Platform) relayHealthy(ctx context.Context, maxAge time.Duration) bool {
	if p.cfg.RelayURL == "" {
		return false
	}
	p.relayMu.Lock()
	if !p.relay.healthAt.IsZero() && time.Since(p.relay.healthAt) < maxAge {
		ok := p.relay.healthOK
		p.relayMu.Unlock()
		return ok
	}
	p.relayMu.Unlock()
	ok := checkRelayHealth(ctx, p.relayBase())
	p.relayMu.Lock()
	p.relay.healthAt, p.relay.healthOK = time.Now(), ok
	p.relayMu.Unlock()
	return ok
}

func checkRelayHealth(ctx context.Context, base string) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/healthz", nil)
	if err != nil {
		return false
	}
	resp, err := adminHTTPClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
