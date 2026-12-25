package automation

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	hubcore "postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/store"
)

// Alerts (RULES-PLAN §3.7, docs/dev/rules/PHASE-C.md): conditions of rule
// mail the user should know about, stored (GET /alerts, dismiss) and sent
// to the alert channels (ntfy, Discord, Gotify) and, once, as a device
// notification. One open alert per condition: raising it again while it is
// open only counts it (no stream of alerts for one problem); after a
// dismissal the next occurrence is a new alert.

// AlertRuleFailed: a rule action failed for good (e.g. a webhook out of
// retries).
const AlertRuleFailed = "rule_failed"

// alertKeep: dismissed alerts are kept this long.
var alertKeep = 30 * 24 * time.Hour

// Alert is protocol Alert.
type Alert struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Message     string `json:"message"`
	MailboxID   string `json:"mailboxId,omitempty"`
	RuleID      string `json:"ruleId,omitempty"`
	OutboundID  string `json:"outboundId,omitempty"`
	CreatedAt   string `json:"createdAt"`
	DismissedAt string `json:"dismissedAt,omitempty"`
}

// AlertChannels is protocol AlertChannels (secrets write-only).
type AlertChannels struct {
	Ntfy    NtfyChannel    `json:"ntfy"`
	Discord DiscordChannel `json:"discord"`
	Gotify  GotifyChannel  `json:"gotify"`
}

type NtfyChannel struct {
	Enabled         bool   `json:"enabled"`
	Server          string `json:"server"`
	Topic           string `json:"topic"`
	TokenConfigured bool   `json:"tokenConfigured"`
}

type DiscordChannel struct {
	Enabled           bool `json:"enabled"`
	WebhookConfigured bool `json:"webhookConfigured"`
}

type GotifyChannel struct {
	Enabled         bool   `json:"enabled"`
	Server          string `json:"server"`
	TokenConfigured bool   `json:"tokenConfigured"`
}

// alertChannelsInput is protocol AlertChannelsInput.
type alertChannelsInput struct {
	Ntfy *struct {
		Enabled *bool   `json:"enabled"`
		Server  *string `json:"server"`
		Topic   *string `json:"topic"`
		Token   *string `json:"token"`
	} `json:"ntfy"`
	Discord *struct {
		Enabled    *bool   `json:"enabled"`
		WebhookURL *string `json:"webhookUrl"`
	} `json:"discord"`
	Gotify *struct {
		Enabled *bool   `json:"enabled"`
		Server  *string `json:"server"`
		Token   *string `json:"token"`
	} `json:"gotify"`
}

const (
	chNtfy    = "ntfy"
	chDiscord = "discord"
	chGotify  = "gotify"

	defaultNtfyServer = "https://ntfy.sh"
)

var channelKinds = []string{chNtfy, chDiscord, chGotify}

// channelSettings is the stored (non-secret) part of the channels.
type channelSettings struct {
	NtfyEnabled    bool   `json:"ntfyEnabled,omitempty"`
	NtfyServer     string `json:"ntfyServer,omitempty"`
	NtfyTopic      string `json:"ntfyTopic,omitempty"`
	DiscordEnabled bool   `json:"discordEnabled,omitempty"`
	GotifyEnabled  bool   `json:"gotifyEnabled,omitempty"`
	GotifyServer   string `json:"gotifyServer,omitempty"`
}

// channelRow is a user's channels with the sealed secrets.
type channelRow struct {
	set                       channelSettings
	ntfyTok, discord, gotifyT []byte
}

func secretAAD(userID, kind string) string { return "alert-channel:" + userID + ":" + kind }

func (s *Service) loadChannels(ctx context.Context, userID string) (*channelRow, error) {
	var c channelRow
	var settings string
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT settings, ntfy_token, discord_webhook, gotify_token FROM rule_alert_channels WHERE user_id = ?`,
		userID).Scan(&settings, &c.ntfyTok, &c.discord, &c.gotifyT)
	if errors.Is(err, sql.ErrNoRows) {
		return &c, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(settings), &c.set)
	return &c, nil
}

func (c *channelRow) public() AlertChannels {
	server := c.set.NtfyServer
	if server == "" {
		server = defaultNtfyServer
	}
	return AlertChannels{
		Ntfy:    NtfyChannel{Enabled: c.set.NtfyEnabled, Server: server, Topic: c.set.NtfyTopic, TokenConfigured: len(c.ntfyTok) > 0},
		Discord: DiscordChannel{Enabled: c.set.DiscordEnabled, WebhookConfigured: len(c.discord) > 0},
		Gotify:  GotifyChannel{Enabled: c.set.GotifyEnabled, Server: c.set.GotifyServer, TokenConfigured: len(c.gotifyT) > 0},
	}
}

func (s *Service) openSecret(ctx context.Context, userID, kind string, sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return "", nil
	}
	b, err := s.d.Vault.Open(ctx, userID, sealed, secretAAD(userID, kind))
	return string(b), err
}

// ─── raising ───

// alertDedupeKey identifies the condition an alert is about.
func alertDedupeKey(kind string, d AlertDetail) string {
	switch kind {
	case AlertMailboxNeedsSignin:
		return kind + "|" + d.MailboxID
	case AlertSendingPaused:
		if strings.Contains(d.Message, "in a minute") { // the breaker pauses the whole mailbox
			return kind + "|" + d.MailboxID + "|breaker"
		}
	}
	return kind + "|" + d.MailboxID + "|" + d.RuleID
}

// RecordAlert is the RaiseAlert of a Hub: it stores the alert (or counts it
// on the open alert of the same condition) and, for a new alert, queues one
// delivery per enabled channel and sends a device notification.
func (s *Service) RecordAlert(ctx context.Context, userID, kind string, d AlertDetail) {
	if s.client() || userID == "" {
		return
	}
	ctx = context.WithoutCancel(ctx)
	key := alertDedupeKey(kind, d)
	now := store.FormatTime(s.now())
	msg := clip(strings.TrimSpace(d.Message), 1000)
	if msg == "" {
		msg = alertTitle(kind)
	}
	var id string
	created := false
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var open string
		err := tx.QueryRowContext(ctx, `SELECT id FROM rule_alerts WHERE user_id = ? AND dedupe_key = ? AND dismissed_at IS NULL`, userID, key).Scan(&open)
		if err == nil {
			id = open
			_, err = tx.Exec(`UPDATE rule_alerts SET count = count + 1, last_at = ? WHERE id = ?`, now, open)
			return err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		id, created = ids.New("alr"), true
		if _, err := tx.Exec(`INSERT INTO rule_alerts(id, user_id, kind, message, mailbox_id, rule_id, outbound_id, dedupe_key, created_at, last_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, userID, kind, msg, d.MailboxID, d.RuleID, d.OutboundID, key, now, now); err != nil {
			return err
		}
		return s.queueChannelDeliveriesTx(ctx, tx, userID, "alert:"+id, d.RuleID, channelPayload{Title: alertTitle(kind), Message: msg, Level: "warning"})
	})
	if err != nil {
		s.log.Warn("rules: record alert", "kind", kind, "err", err)
		return
	}
	if !created {
		return
	}
	s.kickJobs()
	s.core.Notify(ctx, hubcore.Notification{ID: "ntf_" + strings.TrimPrefix(id, "alr_"), UserID: userID, Kind: hubcore.NotifySystem,
		MailboxID: d.MailboxID, Title: alertTitle(kind), Snippet: msg, At: s.now()})
}

func alertTitle(kind string) string {
	switch kind {
	case AlertSendingPaused:
		return "Rule mail is paused"
	case AlertQueueNeedsAttention:
		return "Rule mail needs your attention"
	case AlertMailboxNeedsSignin:
		return "A mailbox needs you to sign in"
	case AlertRuleFailed:
		return "A rule action failed"
	}
	return "Postern"
}

// queueChannelDeliveries queues one job per enabled, complete channel.
func (s *Service) queueChannelDeliveries(ctx context.Context, userID, keyPrefix, ruleID string, p channelPayload) error {
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error { return s.queueChannelDeliveriesTx(ctx, tx, userID, keyPrefix, ruleID, p) })
	if err == nil {
		s.kickJobs()
	}
	return err
}

func (s *Service) queueChannelDeliveriesTx(ctx context.Context, tx *store.Tx, userID, keyPrefix, ruleID string, p channelPayload) error {
	c, err := s.loadChannelsTx(ctx, tx, userID)
	if err != nil {
		return err
	}
	for _, k := range c.ready() {
		if _, err := s.insertJobTx(tx, userID, keyPrefix+":"+k, jobChannel, ruleID, k, p); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) loadChannelsTx(ctx context.Context, tx *store.Tx, userID string) (*channelRow, error) {
	var c channelRow
	var settings string
	err := tx.QueryRowContext(ctx, `SELECT settings, ntfy_token, discord_webhook, gotify_token FROM rule_alert_channels WHERE user_id = ?`,
		userID).Scan(&settings, &c.ntfyTok, &c.discord, &c.gotifyT)
	if errors.Is(err, sql.ErrNoRows) {
		return &c, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(settings), &c.set)
	return &c, nil
}

// ready lists the channels that are enabled and complete.
func (c *channelRow) ready() []string {
	var out []string
	if c.set.NtfyEnabled && c.set.NtfyTopic != "" {
		out = append(out, chNtfy)
	}
	if c.set.DiscordEnabled && len(c.discord) > 0 {
		out = append(out, chDiscord)
	}
	if c.set.GotifyEnabled && c.set.GotifyServer != "" && len(c.gotifyT) > 0 {
		out = append(out, chGotify)
	}
	return out
}

// incomplete says what a channel still needs ("" = complete).
func (c *channelRow) incomplete(kind string) string {
	switch kind {
	case chNtfy:
		if c.set.NtfyTopic == "" {
			return "Add a topic first."
		}
	case chDiscord:
		if len(c.discord) == 0 {
			return "Add the webhook address first."
		}
	case chGotify:
		if c.set.GotifyServer == "" || len(c.gotifyT) == 0 {
			return "Add the server and an app token first."
		}
	}
	return ""
}

// ─── delivery ───

func (s *Service) deliverChannelJob(ctx context.Context, j *jobRow) error {
	var p channelPayload
	if err := json.Unmarshal([]byte(j.Payload), &p); err != nil {
		return errPermanent{err}
	}
	c, err := s.loadChannels(ctx, j.UserID)
	if err != nil {
		return err
	}
	if why := c.incomplete(j.Target); why != "" {
		return errPermanent{errors.New(why)}
	}
	return s.sendToChannel(ctx, j.UserID, c, j.Target, p)
}

// sendToChannel posts one message to one channel (MailManager's formats).
func (s *Service) sendToChannel(ctx context.Context, userID string, c *channelRow, kind string, p channelPayload) error {
	pol := s.hookPolicy()
	switch kind {
	case chNtfy:
		server := c.set.NtfyServer
		if server == "" {
			server = defaultNtfyServer
		}
		u := strings.TrimRight(server, "/") + "/" + url.PathEscape(c.set.NtfyTopic)
		if err := checkHookURL(u, pol); err != nil {
			return errPermanent{err}
		}
		tok, err := s.openSecret(ctx, userID, chNtfy, c.ntfyTok)
		if err != nil {
			return errPermanent{err}
		}
		prio := "default"
		if p.Level == "warning" {
			prio = "high"
		}
		hdr := map[string]string{"Title": headerSafe(p.Title), "Priority": prio, "Tags": map[bool]string{true: "warning", false: "envelope"}[p.Level == "warning"]}
		if tok != "" {
			hdr["Authorization"] = "Bearer " + tok
		}
		_, err = s.hookPost(ctx, u, "text/plain; charset=utf-8", []byte(p.Message), hdr)
		return err
	case chDiscord:
		u, err := s.openSecret(ctx, userID, chDiscord, c.discord)
		if err != nil {
			return errPermanent{err}
		}
		if err := checkHookURL(u, pol); err != nil {
			return errPermanent{err}
		}
		color := 0x0f6cbd
		if p.Level == "warning" {
			color = 0xf7630c
		}
		body, _ := json.Marshal(map[string]any{"username": "Postern",
			"embeds": []any{map[string]any{"title": p.Title, "description": clip(p.Message, 4000), "color": color}}})
		_, err = s.hookPost(ctx, u, "application/json", body, nil)
		return err
	case chGotify:
		u := strings.TrimRight(c.set.GotifyServer, "/") + "/message"
		if err := checkHookURL(u, pol); err != nil {
			return errPermanent{err}
		}
		tok, err := s.openSecret(ctx, userID, chGotify, c.gotifyT)
		if err != nil {
			return errPermanent{err}
		}
		prio := 4
		if p.Level == "warning" {
			prio = 7
		}
		body, _ := json.Marshal(map[string]any{"title": p.Title, "message": p.Message, "priority": prio})
		// The token goes in a header, not the URL (no tokens in logs).
		_, err = s.hookPost(ctx, u, "application/json", body, map[string]string{"X-Gotify-Key": tok})
		return err
	}
	return errPermanent{errors.New("unknown channel " + kind)}
}

// headerSafe encodes non-ASCII header text (RFC 2047), as ntfy reads titles
// from a header.
func headerSafe(v string) string {
	for _, r := range v {
		if r < 0x20 || r > 0x7e {
			return "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(v)) + "?="
		}
	}
	return v
}

// ─── HTTP ───

// handleListAlerts: GET /api/v1/alerts → {alerts: Alert[]} (open first,
// newest first, at most 200).
func (s *Service) handleListAlerts(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	rows, err := s.d.Store.R.QueryContext(r.Context(), `SELECT id, kind, message, mailbox_id, rule_id, outbound_id, count, created_at, last_at,
		COALESCE(dismissed_at, '') FROM rule_alerts WHERE user_id = ? ORDER BY dismissed_at IS NOT NULL, created_at DESC, id DESC LIMIT 200`, p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	defer rows.Close()
	out := []Alert{}
	for rows.Next() {
		var a Alert
		var count int
		var last string
		if err := rows.Scan(&a.ID, &a.Kind, &a.Message, &a.MailboxID, &a.RuleID, &a.OutboundID, &count, &a.CreatedAt, &last, &a.DismissedAt); err != nil {
			return httpx.Internal(err)
		}
		a.Message = httpx.Localize(r, a.Message)
		if count > 1 {
			a.Message += " (" + httpx.Localize(r, itoa(count)+" times") + ")"
		}
		out = append(out, a)
	}
	return httpx.OK(w, map[string]any{"alerts": out})
}

// handleDismissAlert: POST /api/v1/alerts/{id}/dismiss → 204 (idempotent).
func (s *Service) handleDismissAlert(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	id := r.PathValue("id")
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		var x int
		if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM rule_alerts WHERE id = ? AND user_id = ?`, id, p.UserID).Scan(&x); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE rule_alerts SET dismissed_at = ? WHERE id = ? AND user_id = ? AND dismissed_at IS NULL`,
			store.FormatTime(s.now()), id, p.UserID)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.NotFound("Alert")
	}
	if err != nil {
		return httpx.Internal(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// handleGetChannels: GET /api/v1/alerts/channels → AlertChannels.
func (s *Service) handleGetChannels(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	c, err := s.loadChannels(r.Context(), p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, c.public())
}

var ntfyTopicRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// discordWebhookRe: Discord's webhook addresses (any URL in development).
var discordWebhookRe = regexp.MustCompile(`^https://((ptb|canary)\.)?discord(app)?\.com/api/webhooks/\S+$`)

// channelServer validates a channel's server address.
func (s *Service) channelServer(field, v string) (string, error) {
	v = strings.TrimRight(strings.TrimSpace(v), "/")
	if v == "" {
		return "", nil
	}
	if len(v) > 500 {
		return "", httpx.BadRequest("%s: The address is too long", field)
	}
	u, err := url.Parse(v)
	if err != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", httpx.BadRequest("%s: Enter a web address that starts with https://", field)
	}
	if err := checkHookURL(v, s.hookPolicy()); err != nil {
		if errors.Is(err, ErrBlockedAddress) {
			return "", httpx.BadRequest("%s: This Hub doesn't send to addresses in a local network (the admin can allow it)", field)
		}
		return "", httpx.BadRequest("%s: Enter a web address that starts with https://", field)
	}
	return v, nil
}

func (s *Service) sealSecret(ctx context.Context, userID, kind, v string) ([]byte, error) {
	if v == "" {
		return nil, nil
	}
	return s.d.Vault.Seal(ctx, userID, []byte(v), secretAAD(userID, kind))
}

// handlePutChannels: PUT /api/v1/alerts/channels AlertChannelsInput →
// AlertChannels. Absent fields keep their value; a secret of "" clears it.
func (s *Service) handlePutChannels(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	var in alertChannelsInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	c, err := s.loadChannels(ctx, p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	if n := in.Ntfy; n != nil {
		if n.Enabled != nil {
			c.set.NtfyEnabled = *n.Enabled
		}
		if n.Server != nil {
			if c.set.NtfyServer, err = s.channelServer("ntfy.server", *n.Server); err != nil {
				return err
			}
		}
		if n.Topic != nil {
			t := strings.TrimSpace(*n.Topic)
			if t != "" && !ntfyTopicRe.MatchString(t) {
				return httpx.BadRequest("ntfy.topic: Use up to 64 letters, digits, - and _")
			}
			c.set.NtfyTopic = t
		}
		if n.Token != nil {
			if len(*n.Token) > 500 {
				return httpx.BadRequest("ntfy.token: The token is too long")
			}
			if c.ntfyTok, err = s.sealSecret(ctx, p.UserID, chNtfy, strings.TrimSpace(*n.Token)); err != nil {
				return httpx.Internal(err)
			}
		}
	}
	if d := in.Discord; d != nil {
		if d.Enabled != nil {
			c.set.DiscordEnabled = *d.Enabled
		}
		if d.WebhookURL != nil {
			v := strings.TrimSpace(*d.WebhookURL)
			if v != "" {
				pol := s.hookPolicy()
				if len(v) > 500 || (!pol.allowAll && !discordWebhookRe.MatchString(v)) || checkHookURL(v, pol) != nil {
					return httpx.BadRequest("discord.webhookUrl: Paste the webhook address from Discord")
				}
			}
			if c.discord, err = s.sealSecret(ctx, p.UserID, chDiscord, v); err != nil {
				return httpx.Internal(err)
			}
		}
	}
	if g := in.Gotify; g != nil {
		if g.Enabled != nil {
			c.set.GotifyEnabled = *g.Enabled
		}
		if g.Server != nil {
			if c.set.GotifyServer, err = s.channelServer("gotify.server", *g.Server); err != nil {
				return err
			}
		}
		if g.Token != nil {
			if len(*g.Token) > 500 {
				return httpx.BadRequest("gotify.token: The token is too long")
			}
			if c.gotifyT, err = s.sealSecret(ctx, p.UserID, chGotify, strings.TrimSpace(*g.Token)); err != nil {
				return httpx.Internal(err)
			}
		}
	}
	set, _ := json.Marshal(c.set)
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO rule_alert_channels(user_id, settings, ntfy_token, discord_webhook, gotify_token, updated_at)
			VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(user_id) DO UPDATE SET settings = excluded.settings, ntfy_token = excluded.ntfy_token,
			discord_webhook = excluded.discord_webhook, gotify_token = excluded.gotify_token, updated_at = excluded.updated_at`,
			p.UserID, string(set), nilIfEmpty(c.ntfyTok), nilIfEmpty(c.discord), nilIfEmpty(c.gotifyT), store.FormatTime(s.now()))
		return err
	})
	if err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, c.public())
}

func nilIfEmpty(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}

// handleTestChannel: POST /api/v1/alerts/channels/test {channel} →
// AlertTestResult. Sends one message now (whether or not the channel is
// enabled) and reports the outcome.
func (s *Service) handleTestChannel(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in struct {
		Channel string `json:"channel"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	known := false
	for _, k := range channelKinds {
		known = known || k == in.Channel
	}
	if !known {
		return httpx.BadRequest("channel: Unknown channel")
	}
	c, err := s.loadChannels(r.Context(), p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	if why := c.incomplete(in.Channel); why != "" {
		return httpx.OK(w, map[string]any{"ok": false, "error": httpx.Localize(r, why)})
	}
	err = s.sendToChannel(r.Context(), p.UserID, c, in.Channel, channelPayload{Title: "Postern test",
		Message: "This channel works. Alerts about your rules will arrive here.", Level: "info"})
	if err != nil {
		return httpx.OK(w, map[string]any{"ok": false, "error": httpx.Localize(r, testError(err))})
	}
	return httpx.OK(w, map[string]any{"ok": true})
}

func testError(err error) string {
	if errors.Is(err, ErrBlockedAddress) {
		return "This Hub doesn't send to addresses in a local network (the admin can allow it)."
	}
	var perm errPermanent
	if errors.As(err, &perm) {
		err = perm.error
	}
	return clip(err.Error(), 300)
}
