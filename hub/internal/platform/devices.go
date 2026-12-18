package platform

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
	"postern/hub/internal/zakeys"
)

// Device is the protocol Device.
type Device struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Client      string `json:"client"`
	Platform    string `json:"platform"`
	CreatedAt   string `json:"createdAt"`
	LastSeenAt  string `json:"lastSeenAt"`
	LastIP      string `json:"lastIp,omitempty"`
	Current     bool   `json:"current"`
	PushEnabled bool   `json:"pushEnabled"`
	// ParentID: for a companion device (a watch), the phone it was connected through.
	ParentID string `json:"parentId,omitempty"`
}

type deviceRow struct {
	ID, UserID, Name, Client, Platform string
	Settings                           string
	CreatedAt, LastSeenAt, LastIP      string
	PushKind                           sql.NullString
	ParentID                           sql.NullString
}

// json converts the row; currentID marks the requesting device. Change-log
// payloads pass "" (each client compares ids itself).
func (d *deviceRow) json(currentID string) Device {
	return Device{
		ID:          d.ID,
		Name:        d.Name,
		Client:      d.Client,
		Platform:    d.Platform,
		CreatedAt:   d.CreatedAt,
		LastSeenAt:  d.LastSeenAt,
		LastIP:      d.LastIP,
		Current:     currentID != "" && d.ID == currentID,
		PushEnabled: d.PushKind.Valid,
		ParentID:    d.ParentID.String,
	}
}

const deviceSelect = `SELECT d.id, d.user_id, d.name, d.client, d.platform, d.settings, d.created_at, d.last_seen_at, d.last_ip, pr.kind, d.parent_device_id
	FROM devices d LEFT JOIN push_registrations pr ON pr.device_id = d.id`

func scanDevice(s scanner) (*deviceRow, error) {
	var d deviceRow
	err := s.Scan(&d.ID, &d.UserID, &d.Name, &d.Client, &d.Platform, &d.Settings, &d.CreatedAt, &d.LastSeenAt, &d.LastIP, &d.PushKind, &d.ParentID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	return &d, err
}

func getDevice(ctx context.Context, q queryer, userID, deviceID string) (*deviceRow, error) {
	return scanDevice(q.QueryRowContext(ctx, deviceSelect+` WHERE d.user_id = ? AND d.id = ?`, userID, deviceID))
}

func listDevices(ctx context.Context, q queryer, userID string) ([]*deviceRow, error) {
	rows, err := q.QueryContext(ctx, deviceSelect+` WHERE d.user_id = ? ORDER BY d.last_seen_at DESC, d.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*deviceRow
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (p *Platform) emitDevice(ctx context.Context, tx *store.Tx, userID, deviceID string) error {
	d, err := getDevice(ctx, tx, userID, deviceID)
	if err != nil {
		return err
	}
	return p.d.Changes.Upsert(tx, userID, "device", deviceID, d.json(""))
}

// ─── handlers ───

func (p *Platform) handleDeviceList(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	rows, err := listDevices(r.Context(), p.d.Store.R, pr.UserID)
	if err != nil {
		return internal(err)
	}
	out := make([]Device, 0, len(rows))
	for _, d := range rows {
		out = append(out, d.json(pr.DeviceID))
	}
	return httpx.OK(w, map[string]any{"devices": out})
}

func deviceIDParam(r *http.Request, pr *core.Principal) string {
	id := r.PathValue("id")
	if id == "current" {
		return pr.DeviceID
	}
	return id
}

func (p *Platform) handleDeviceRename(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	id := deviceIDParam(r, pr)
	var req struct {
		Name *string `json:"name"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if req.Name == nil || strings.TrimSpace(*req.Name) == "" {
		return httpx.BadRequest("name is required")
	}
	name := cleanDeviceName(*req.Name, "", "")
	ctx := r.Context()
	var out Device
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(`UPDATE devices SET name = ? WHERE id = ? AND user_id = ?`, name, id, pr.UserID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return httpx.NotFound("Device")
		}
		if err := p.emitDevice(ctx, tx, pr.UserID, id); err != nil {
			return err
		}
		d, err := getDevice(ctx, tx, pr.UserID, id)
		if err != nil {
			return err
		}
		out = d.json(pr.DeviceID)
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.OK(w, out)
}

func (p *Platform) handleDeviceRevoke(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	id := deviceIDParam(r, pr)
	if err := p.revokeDevice(r.Context(), pr.UserID, id, "device_revoked", p.eventDeviceName(r.Context(), pr), p.clientIP(r)); err != nil {
		return err
	}
	if id == pr.DeviceID && pr.ViaCookie {
		p.clearSessionCookie(w, r)
	}
	return httpx.NoContent(w)
}

// revokeDevice deletes a device (its sessions and push registration cascade)
// and its companion devices (a phone's watch), records the event and
// disconnects their WebSocket connections.
func (p *Platform) revokeDevice(ctx context.Context, userID, deviceID, eventKind, actorDevice, ip string) error {
	var sessions, companions []string
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		d, err := getDevice(ctx, tx, userID, deviceID)
		if err != nil {
			return notFoundIfMissing(err, "Device")
		}
		var kicked []string
		if companions, kicked, err = p.revokeCompanionsTx(ctx, tx, userID, d, ip); err != nil {
			return err
		}
		if sessions, err = revokeSessionsTx(ctx, tx, `device_id = ?`, deviceID); err != nil {
			return err
		}
		sessions = append(sessions, kicked...)
		if _, err := tx.Exec(`DELETE FROM devices WHERE id = ? AND user_id = ?`, deviceID, userID); err != nil {
			return err
		}
		if eventKind == "logout" {
			actorDevice = d.Name
		}
		if err := p.recordEvent(tx, userID, eventKind, actorDevice, ip, d.Name); err != nil {
			return err
		}
		if err := p.d.Changes.Delete(tx, userID, "device", deviceID); err != nil {
			return err
		}
		return p.d.Changes.Delete(tx, userID, "deviceSettings", deviceID)
	})
	if err != nil {
		return err
	}
	p.kickSessions(sessions)
	p.ws.revokeDevice(deviceID)
	for _, c := range companions {
		p.ws.revokeDevice(c)
	}
	return nil
}

// eventDeviceName returns the name of the principal's device for security events.
func (p *Platform) eventDeviceName(ctx context.Context, pr *core.Principal) string {
	if pr == nil {
		return ""
	}
	var n string
	_ = p.d.Store.R.QueryRowContext(ctx, `SELECT name FROM devices WHERE id = ?`, pr.DeviceID).Scan(&n)
	return n
}

// ─── push registration ───

type pushRegistration struct {
	Kind     string `json:"kind"`
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
	Platform string `json:"platform"`
	Token    string `json:"token"`
}

func (p *Platform) checkPushEndpoint(raw string) error {
	if raw == "" || len(raw) > 2048 {
		return httpx.BadRequest("endpoint is required")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(p.cfg.Dev && u.Scheme == "http")) {
		return httpx.BadRequest("endpoint must be an https URL")
	}
	return nil
}

func (p *Platform) handlePushRegister(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	var req pushRegistration
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	var endpoint, platform, p256, auth string
	switch req.Kind {
	case "webpush":
		if err := p.checkPushEndpoint(req.Endpoint); err != nil {
			return err
		}
		if req.Keys.P256dh == "" || req.Keys.Auth == "" || len(req.Keys.P256dh) > 200 || len(req.Keys.Auth) > 100 {
			return httpx.BadRequest("keys.p256dh and keys.auth are required")
		}
		endpoint, p256, auth = req.Endpoint, req.Keys.P256dh, req.Keys.Auth
	case "relay":
		if p.cfg.RelayURL == "" {
			return httpx.E(http.StatusBadRequest, httpx.CodeNotConfigured, "Mobile push is not configured on this Hub (POSTERN_RELAY_URL)")
		}
		if req.Platform != "ios" && req.Platform != "macos" && req.Platform != "android" {
			return httpx.BadRequest("platform must be ios, macos or android")
		}
		if req.Token == "" || len(req.Token) > 4096 {
			return httpx.BadRequest("token is required")
		}
		endpoint, platform = req.Token, req.Platform
	case "unifiedpush":
		if err := p.checkPushEndpoint(req.Endpoint); err != nil {
			return err
		}
		endpoint = req.Endpoint
	default:
		return httpx.BadRequest("kind must be webpush, relay or unifiedpush")
	}
	ctx := r.Context()
	// The same registration again changes nothing and announces nothing: apps
	// re-register whenever they hear about a device change, and announcing
	// each repeat would make them loop (register → change → register …).
	var same int
	_ = p.d.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM push_registrations WHERE device_id = ? AND user_id = ? AND kind = ?
		AND endpoint = ? AND platform = ? AND p256dh = ? AND auth = ?`, pr.DeviceID, pr.UserID, req.Kind, endpoint, platform, p256, auth).Scan(&same)
	if same > 0 {
		return httpx.NoContent(w)
	}
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`INSERT INTO push_registrations(device_id, user_id, kind, endpoint, platform, p256dh, auth, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(device_id) DO UPDATE SET kind = excluded.kind, endpoint = excluded.endpoint,
				platform = excluded.platform, p256dh = excluded.p256dh, auth = excluded.auth, created_at = excluded.created_at`,
			pr.DeviceID, pr.UserID, req.Kind, endpoint, platform, p256, auth, store.Now()); err != nil {
			return err
		}
		return p.emitDevice(ctx, tx, pr.UserID, pr.DeviceID)
	})
	if err != nil {
		return internal(err)
	}
	return httpx.NoContent(w)
}

func (p *Platform) handlePushUnregister(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(`DELETE FROM push_registrations WHERE device_id = ? AND user_id = ?`, pr.DeviceID, pr.UserID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		return p.emitDevice(ctx, tx, pr.UserID, pr.DeviceID)
	})
	if err != nil {
		return internal(err)
	}
	return httpx.NoContent(w)
}

// handleDeviceKey stores this device's P-256 public key (ZERO-ACCESS.md):
// pushes to it are sealed, and it can receive the account key when paired.
func (p *Platform) handleDeviceKey(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	var req struct {
		PublicKey string `json:"publicKey"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	raw, err := base64.StdEncoding.DecodeString(req.PublicKey)
	if err != nil {
		return httpx.BadRequest("publicKey must be base64")
	}
	if _, err := zakeys.ParsePublicKey(raw); err != nil {
		return httpx.BadRequest("publicKey must be an uncompressed P-256 public key")
	}
	err = p.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE devices SET public_key = ? WHERE id = ? AND user_id = ?`, raw, pr.DeviceID, pr.UserID)
		return err
	})
	if err != nil {
		return err
	}
	return httpx.NoContent(w)
}
