package platform

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/store"
)

// SecurityEvent is the protocol SecurityEvent.
type SecurityEvent struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	At         string `json:"at"`
	DeviceName string `json:"deviceName,omitempty"`
	IP         string `json:"ip,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

// securityEventKinds are the protocol SecurityEvent kinds.
var securityEventKinds = map[string]bool{
	"login": true, "login_failed": true, "logout": true, "device_paired": true, "device_revoked": true,
	"password_changed": true, "totp_enabled": true, "totp_disabled": true, "passkey_added": true,
	"passkey_removed": true, "mailbox_added": true, "mailbox_removed": true, "export": true,
	"vault_access": true, // a device fetched mailbox credentials (direct mode)
	// Zero-access encryption (ZERO-ACCESS.md).
	"encryption_enabled": true, "encryption_disabled": true, "password_recovered": true, "recovery_failed": true,
}

// recordEvent appends a security event inside tx.
func (p *Platform) recordEvent(tx *store.Tx, userID, kind, deviceName, ip, detail string) error {
	_, err := tx.Exec(`INSERT INTO security_events(id, user_id, kind, at, device_name, ip, detail) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ids.New(ids.Event), userID, kind, store.Now(), truncate(deviceName, 100), truncate(ip, 64), truncate(detail, 300))
	return err
}

// recordEventNow records an event in its own transaction (failures are logged).
func (p *Platform) recordEventNow(ctx context.Context, userID, kind, deviceName, ip, detail string) {
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		return p.recordEvent(tx, userID, kind, deviceName, ip, detail)
	})
	if err != nil {
		p.log.Warn("record security event", "kind", kind, "err", err)
	}
}

// RecordSecurityEvent lets other subsystems add entries to a user's security
// log (e.g. mail: "mailbox_added" / "mailbox_removed"). r may be nil; when set,
// the device name and IP are taken from the request's principal.
func (p *Platform) RecordSecurityEvent(ctx context.Context, r *http.Request, userID, kind, detail string) {
	if !securityEventKinds[kind] || userID == "" {
		return
	}
	var dev, ip string
	if r != nil {
		dev = p.eventDeviceName(ctx, httpx.PrincipalFrom(r.Context()))
		ip = p.clientIP(r)
	}
	p.recordEventNow(ctx, userID, kind, dev, ip, detail)
}

func listEvents(ctx context.Context, q queryer, userID string, limit int) ([]SecurityEvent, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, kind, at, device_name, ip, detail FROM security_events
		WHERE user_id = ? ORDER BY at DESC, id DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SecurityEvent, 0)
	for rows.Next() {
		var e SecurityEvent
		if err := rows.Scan(&e.ID, &e.Kind, &e.At, &e.DeviceName, &e.IP, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (p *Platform) handleSecurityEvents(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return httpx.BadRequest("limit must be a positive integer")
		}
		limit = min(n, 500)
	}
	events, err := listEvents(r.Context(), p.d.Store.R, pr.UserID, limit)
	if err != nil {
		return internal(err)
	}
	return httpx.OK(w, map[string]any{"events": events})
}

// pruneEvents keeps a year of security history.
func (p *Platform) pruneEvents(ctx context.Context) error {
	cut := store.FormatTime(time.Now().Add(-365 * 24 * time.Hour))
	return p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`DELETE FROM security_events WHERE at < ?`, cut)
		return err
	})
}
