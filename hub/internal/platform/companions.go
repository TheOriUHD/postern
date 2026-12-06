package platform

import (
	"context"
	"net/http"
	"strings"

	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
)

// Companion devices: an Apple Watch signed in through the iPhone app it pairs
// with (POST /api/v1/devices/current/companions).
//
// Unlike pairing, the phone asks for the watch's session directly with its own
// session: nothing is announced to the account's other devices and nobody has
// to approve it. In return the companion gets less than any other device:
//
//   - it is never trusted for the credentials vault (sessions.trusted = 0, and its
//     client kind is not a vault client), and carries no credential proof
//     (auth_at NULL), so sensitive account changes ask it for the password;
//   - it lives only as long as its phone does: revoking or signing out the
//     phone, or the phone's session expiring, ends the companion's session too.
//
// No recent sign-in (step-up) is asked of the phone: the phone's bearer session
// may already approve a pairing claim without one (decideClaim asks only browser
// sessions to confirm), and the companion it creates can do strictly less than
// that phone. A browser session cannot create companions at all, so a stolen
// web cookie cannot mint a bearer token.

// companionParents are the client kinds a companion of kind k may be connected
// through.
var companionParents = map[string][]string{
	core.ClientWatchOS: {core.ClientIOS},
}

func (p *Platform) handleCompanionCreate(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	if pr.ViaCookie || (pr.Client != core.ClientIOS && pr.Client != core.ClientAndroid) {
		return httpx.Forbidden("Companion devices are connected from the phone app.")
	}
	key := "companion:" + pr.UserID
	if !p.limits.companion.allow(key) {
		return rateLimited(w, p.limits.companion.retryAfter(key))
	}
	var req struct {
		Client     string `json:"client"`
		DeviceName string `json:"deviceName"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	parents, ok := companionParents[req.Client]
	if !ok {
		return httpx.BadRequest("client must be watchos")
	}
	allowed := false
	for _, c := range parents {
		allowed = allowed || c == pr.Client
	}
	if !allowed {
		return httpx.BadRequest("An Apple Watch is connected through the iPhone it is paired with.")
	}
	ctx := r.Context()
	parentName := p.eventDeviceName(ctx, pr)
	name := cleanDeviceName(req.DeviceName, req.Client, "")
	si := signInReq{
		Client:     req.Client,
		DeviceName: name,
		Event:      "device_paired",
		Method:     companionEventDetail(name, parentName),
		IP:         p.clientIP(r),
		// No UserAgent: the request comes from the phone, not from the watch.
		Trusted:        false,
		ParentDeviceID: pr.DeviceID,
	}
	is, err := p.signIn(ctx, si, func(tx *store.Tx) (string, error) {
		// The phone may have been signed out a moment ago.
		if _, err := getDevice(ctx, tx, pr.UserID, pr.DeviceID); err != nil {
			return "", notFoundIfMissing(err, "Device")
		}
		return pr.UserID, nil
	})
	if err != nil {
		return err
	}
	return p.writeAuth(w, r, req.Client, is, http.StatusCreated)
}

// companionEventDetail is the security-log line: "Apple Watch connected by Pat's iPhone".
func companionEventDetail(name, parent string) string {
	if strings.TrimSpace(parent) == "" {
		return name + " connected"
	}
	return name + " connected by " + parent
}

// revokeCompanionsTx signs out the companions of device d inside tx and
// returns their device ids and session ids (to disconnect after commit).
func (p *Platform) revokeCompanionsTx(ctx context.Context, tx *store.Tx, userID string, d *deviceRow, ip string) (devices, sessions []string, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, name FROM devices WHERE parent_device_id = ? AND user_id = ?`, d.ID, userID)
	if err != nil {
		return nil, nil, err
	}
	type companion struct{ id, name string }
	var list []companion
	for rows.Next() {
		var c companion
		if err := rows.Scan(&c.id, &c.name); err != nil {
			rows.Close()
			return nil, nil, err
		}
		list = append(list, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for _, c := range list {
		kicked, err := revokeSessionsTx(ctx, tx, `device_id = ?`, c.id)
		if err != nil {
			return nil, nil, err
		}
		sessions = append(sessions, kicked...)
		if _, err := tx.Exec(`DELETE FROM devices WHERE id = ?`, c.id); err != nil {
			return nil, nil, err
		}
		if err := p.recordEvent(tx, userID, "device_revoked", d.Name, ip, c.name+" (signed out with "+d.Name+")"); err != nil {
			return nil, nil, err
		}
		if err := p.d.Changes.Delete(tx, userID, "device", c.id); err != nil {
			return nil, nil, err
		}
		if err := p.d.Changes.Delete(tx, userID, "deviceSettings", c.id); err != nil {
			return nil, nil, err
		}
		devices = append(devices, c.id)
	}
	return devices, sessions, nil
}

// orphanedCompanionSessionsTx ends the sessions of companions whose parent no
// longer has a session (it expired or was deleted): the periodic cleanup then
// removes the companion devices like any other device without a session.
func orphanedCompanionSessionsTx(ctx context.Context, tx *store.Tx) ([]string, error) {
	return revokeSessionsTx(ctx, tx, `device_id IN (SELECT c.id FROM devices c WHERE c.parent_device_id IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM sessions ps WHERE ps.device_id = c.parent_device_id))`)
}
