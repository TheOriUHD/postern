package clientmode

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"postern/hub/internal/changelog"
	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
	"postern/hub/internal/version"
)

// Change-feed entities mirrored by the engine itself (client_mirror) and
// re-emitted into the local change log unchanged.
const (
	entUser           = "user"
	entDevice         = "device"
	entSettings       = "settings"       // id "account"; data AccountSettings
	entDeviceSettings = "deviceSettings" // id = device id; data DeviceSettings
	entRule           = "rule"
	entTemplate       = "template"
	entSignature      = "signature" // owned by mail-core
	entDraft          = "draft"
	entOutbox         = "outbox"

	// entHubMailbox keeps the last Hub Mailbox payload (internal, never
	// emitted) so a mailbox can be re-applied to mail-core after its vault
	// entry changed.
	entHubMailbox = "hubMailbox"
)

// ownEntities are mirrored in client_mirror.
var ownEntities = map[string]bool{
	entUser: true, entDevice: true, entSettings: true, entDeviceSettings: true,
	entRule: true, entTemplate: true, entDraft: true, entOutbox: true,
}

// mailEntities are owned by mail-core and applied through mailapi.Mirror.
var mailEntities = map[string]bool{
	"mailbox": true, "identity": true, "signature": true, "space": true, "tag": true, "split": true,
	"folderPref": true, "mark": true, "sender": true,
	// folder: not stored; a structural change wakes the mailbox's sync
	// (mail-core folderHint) so renames and deletes show up at once.
	"folder": true,
}

// ownListKeys maps bootstrap array keys to client_mirror entities.
var ownListKeys = map[string]string{
	"rules": entRule, "templates": entTemplate, "drafts": entDraft, "outbox": entOutbox,
}

// mailBootstrapKeys are handed to mailapi.Mirror.ReplaceControl.
var mailBootstrapKeys = []string{"mailboxes", "signatures", "identities", "spaces", "tags", "splits", "folderPrefs", "marks", "senders"}

// localArrayKeys are always present (as []) in the local bootstrap.
var localArrayKeys = []string{
	"mailboxes", "folders", "identities", "signatures", "spaces", "tags", "rules", "splits", "templates", "drafts", "outbox",
	"marks", "senders", "folderPrefs",
}

// ─── client_mirror storage ───

// mirrorUpsert stores data and, if it changed, appends a local change.
func (e *Engine) mirrorUpsert(tx *store.Tx, userID, entity, id string, data json.RawMessage) error {
	_, err := e.mirrorPut(tx, userID, entity, id, data, -1, true)
	return err
}

// mirrorPut upserts a row (pos < 0 keeps the existing position or appends).
// emit controls whether a change is appended to the local log. It reports
// whether the stored data changed.
func (e *Engine) mirrorPut(tx *store.Tx, userID, entity, id string, data json.RawMessage, pos int, emit bool) (bool, error) {
	if id == "" {
		return false, fmt.Errorf("mirror %s: empty id", entity)
	}
	data = compactJSON(data)
	var old string
	var oldPos int
	err := tx.QueryRow(`SELECT data, pos FROM client_mirror WHERE entity = ? AND id = ?`, entity, id).Scan(&old, &oldPos)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if pos < 0 {
		if exists {
			pos = oldPos
		} else if err := tx.QueryRow(`SELECT COALESCE(MAX(pos), -1) + 1 FROM client_mirror WHERE entity = ?`, entity).Scan(&pos); err != nil {
			return false, err
		}
	}
	if exists && old == string(data) {
		if pos != oldPos {
			_, err := tx.Exec(`UPDATE client_mirror SET pos = ? WHERE entity = ? AND id = ?`, pos, entity, id)
			return false, err
		}
		return false, nil
	}
	if _, err := tx.Exec(`INSERT INTO client_mirror(entity, id, data, pos, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(entity, id) DO UPDATE SET data = excluded.data, pos = excluded.pos, updated_at = excluded.updated_at`,
		entity, id, string(data), pos, store.Now()); err != nil {
		return false, err
	}
	if emit {
		if err := e.changes.Upsert(tx, userID, entity, id, data); err != nil {
			return false, err
		}
	}
	return true, nil
}

// mirrorDelete removes a row and appends a local delete if it existed.
func (e *Engine) mirrorDelete(tx *store.Tx, userID, entity, id string, emit bool) error {
	res, err := tx.Exec(`DELETE FROM client_mirror WHERE entity = ? AND id = ?`, entity, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 && emit {
		return e.changes.Delete(tx, userID, entity, id)
	}
	return nil
}

func (e *Engine) mirrorGet(ctx context.Context, entity, id string) (json.RawMessage, bool) {
	var data string
	err := e.st.R.QueryRowContext(ctx, `SELECT data FROM client_mirror WHERE entity = ? AND id = ?`, entity, id).Scan(&data)
	if err != nil {
		return nil, false
	}
	return json.RawMessage(data), true
}

func (e *Engine) mirrorList(ctx context.Context, entity string) ([]json.RawMessage, error) {
	rows, err := e.st.R.QueryContext(ctx, `SELECT data FROM client_mirror WHERE entity = ? ORDER BY pos, id`, entity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]json.RawMessage, 0)
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		out = append(out, json.RawMessage(d))
	}
	return out, rows.Err()
}

func mirrorIDs(tx *store.Tx, entity string) (map[string]bool, error) {
	rows, err := tx.Query(`SELECT id FROM client_mirror WHERE entity = ?`, entity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func compactJSON(b json.RawMessage) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage("null")
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, b); err != nil {
		return b
	}
	return buf.Bytes()
}

func objectID(raw json.RawMessage) string {
	var v struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &v)
	return v.ID
}

// ─── Hub sync ───

func (e *Engine) hubCursor(ctx context.Context) (int64, bool) {
	v, ok := e.getState(ctx, stHubCursor)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil
}

// syncHub brings the mirror up to date: incremental changes from the saved
// cursor, or a full bootstrap (first start, expired cursor).
func (e *Engine) syncHub(ctx context.Context) error {
	e.syncMu.Lock()
	defer e.syncMu.Unlock()
	err := e.syncHubLocked(ctx)
	if err == nil {
		e.noteSynced()
		e.syncedOnce.Do(func() { close(e.synced) })
	}
	return err
}

func (e *Engine) syncHubLocked(ctx context.Context) error {
	cursor, ok := e.hubCursor(ctx)
	// Once after an update: what the old engine read past comes with a snapshot.
	if _, known := e.getState(ctx, stSignatureLibrary); !ok || !known {
		return e.bootstrapHub(ctx)
	}
	for page := 0; page < 1000; page++ {
		p, err := e.hub.changes(ctx, cursor)
		if err != nil {
			if isGone(err) {
				e.log.Info("Hub cursor expired; re-bootstrapping")
				return e.bootstrapHub(ctx)
			}
			e.noteHubErr(err)
			return err
		}
		e.setHubOnline(true)
		if err := e.applyHubChanges(ctx, p.Changes); err != nil {
			return err
		}
		if p.Cursor > cursor || len(p.Changes) > 0 {
			cursor = p.Cursor
			if err := e.st.Tx(ctx, func(tx *store.Tx) error {
				return setState(tx, stHubCursor, strconv.FormatInt(cursor, 10))
			}); err != nil {
				return err
			}
		}
		if !p.HasMore {
			return nil
		}
	}
	return nil
}

func isGone(err error) bool {
	var he *httpx.Error
	return errors.As(err, &he) && he.Status == http.StatusGone
}

func (e *Engine) noteHubErr(err error) {
	if isUnreachable(err) {
		e.setHubOnline(false)
	}
}

// bootstrapHub replaces the mirror with a Hub snapshot.
func (e *Engine) bootstrapHub(ctx context.Context) error {
	snap, err := e.hub.bootstrap(ctx)
	if err != nil {
		e.noteHubErr(err)
		return err
	}
	e.setHubOnline(true)
	var cursor int64
	if err := json.Unmarshal(snap["cursor"], &cursor); err != nil {
		return fmt.Errorf("hub bootstrap: missing cursor")
	}
	// Credentials first, so mail-core can connect the mailboxes it is given.
	if _, err := e.refreshVault(ctx); err != nil {
		e.log.Warn("fetch mailbox credentials from the Hub vault", "err", err)
	}
	p := e.principal.Load()
	err = e.st.Tx(ctx, func(tx *store.Tx) error {
		if raw, ok := snap["hub"]; ok && len(raw) > 0 && string(raw) != "null" {
			e.hubInfoGen.Add(1)
			if err := setState(tx, stHubInfo, string(compactJSON(raw))); err != nil {
				return err
			}
		}
		if raw := snap["user"]; len(raw) > 0 && objectID(raw) != "" {
			if err := e.mirrorUpsert(tx, p.UserID, entUser, objectID(raw), raw); err != nil {
				return err
			}
		}
		if raw := snap["device"]; len(raw) > 0 && objectID(raw) != "" {
			if err := e.mirrorUpsert(tx, p.UserID, entDevice, objectID(raw), raw); err != nil {
				return err
			}
		}
		if raw := snap["settings"]; len(raw) > 0 {
			var s struct {
				Account json.RawMessage `json:"account"`
				Device  json.RawMessage `json:"device"`
			}
			if err := json.Unmarshal(raw, &s); err == nil {
				if len(s.Account) > 0 && string(s.Account) != "null" {
					if err := e.mirrorUpsert(tx, p.UserID, entSettings, "account", s.Account); err != nil {
						return err
					}
				}
				if len(s.Device) > 0 && string(s.Device) != "null" {
					if err := e.mirrorUpsert(tx, p.UserID, entDeviceSettings, p.DeviceID, s.Device); err != nil {
						return err
					}
				}
			}
		}
		for key, entity := range ownListKeys {
			raw, ok := snap[key]
			if !ok {
				continue
			}
			var items []json.RawMessage
			if err := json.Unmarshal(raw, &items); err != nil {
				return fmt.Errorf("hub bootstrap %s: %w", key, err)
			}
			if entity == entDraft {
				// Drafts in the local outbox stay out of the drafts list.
				kept := items[:0]
				for _, it := range items {
					if !e.mail.Compose().LocalDraftActive(ctx, p.UserID, objectID(it)) {
						kept = append(kept, it)
					}
				}
				items = kept
			}
			if err := e.replaceEntity(tx, p.UserID, entity, items); err != nil {
				return err
			}
		}
		// Remember the Hub's mailbox payloads (vault re-apply).
		if raw, ok := snap["mailboxes"]; ok {
			var items []json.RawMessage
			if err := json.Unmarshal(raw, &items); err == nil {
				existing, err := mirrorIDs(tx, entHubMailbox)
				if err != nil {
					return err
				}
				for i, it := range items {
					id := objectID(it)
					if id == "" {
						continue
					}
					delete(existing, id)
					if _, err := e.mirrorPut(tx, p.UserID, entHubMailbox, id, it, i, false); err != nil {
						return err
					}
				}
				for id := range existing {
					if err := e.mirrorDelete(tx, p.UserID, entHubMailbox, id, false); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	mailSnap := map[string]json.RawMessage{}
	for _, k := range mailBootstrapKeys {
		if raw, ok := snap[k]; ok {
			mailSnap[k] = raw
		}
	}
	if err := e.mirror.ReplaceControl(ctx, p.UserID, mailSnap); err != nil {
		e.mirrorErr("replace", err)
	}
	return e.st.Tx(ctx, func(tx *store.Tx) error {
		if err := setState(tx, stSignatureLibrary, "1"); err != nil {
			return err
		}
		return setState(tx, stHubCursor, strconv.FormatInt(cursor, 10))
	})
}

// replaceEntity makes the mirror of entity equal to items (emitting local
// upserts for new/changed rows and deletes for removed ones).
func (e *Engine) replaceEntity(tx *store.Tx, userID, entity string, items []json.RawMessage) error {
	existing, err := mirrorIDs(tx, entity)
	if err != nil {
		return err
	}
	for i, it := range items {
		id := objectID(it)
		if id == "" {
			continue
		}
		delete(existing, id)
		if _, err := e.mirrorPut(tx, userID, entity, id, it, i, true); err != nil {
			return err
		}
	}
	for id := range existing {
		if err := e.mirrorDelete(tx, userID, entity, id, true); err != nil {
			return err
		}
	}
	return nil
}

// applyHubChanges applies one page of Hub changes: engine-owned entities in
// one transaction, mail-owned ones through mail-core's Mirror.
func (e *Engine) applyHubChanges(ctx context.Context, changes []hubChange) error {
	if len(changes) == 0 {
		return nil
	}
	p := e.principal.Load()
	var mailChanges []hubChange
	credsChanged := false
	needVault := false
	for _, c := range changes {
		if c.Entity == "mailbox" && c.Op == changelog.OpUpsert {
			if !e.vaultCached(ctx, c.ID) {
				needVault = true
			} else if old, ok := e.mirrorGet(ctx, entHubMailbox, c.ID); !ok || mailboxCredsMayHaveChanged(old, c.Data) {
				credsChanged = true
			}
		}
	}
	// New mailboxes need credentials before mail-core sees them.
	if needVault {
		if _, err := e.refreshVault(ctx); err != nil {
			e.log.Warn("fetch mailbox credentials from the Hub vault", "err", err)
		}
	}
	err := e.st.Tx(ctx, func(tx *store.Tx) error {
		for _, c := range changes {
			switch {
			case ownEntities[c.Entity]:
				if e.skipMirroredDraft(ctx, c) {
					continue
				}
				if c.Op == changelog.OpDelete {
					if err := e.mirrorDelete(tx, p.UserID, c.Entity, c.ID, true); err != nil {
						return err
					}
					continue
				}
				if err := e.mirrorUpsert(tx, p.UserID, c.Entity, c.ID, c.Data); err != nil {
					return err
				}
			case c.Entity == "hub":
				// HubInfo pushed through the feed (if a Hub ever does): keep it as
				// the mirrored info and re-emit the ENGINE variant only.
				if c.Op != changelog.OpUpsert || len(c.Data) == 0 || c.Data[0] != '{' {
					continue
				}
				e.hubInfoGen.Add(1)
				if err := setState(tx, stHubInfo, string(compactJSON(c.Data))); err != nil {
					return err
				}
				if err := e.changes.Upsert(tx, p.UserID, "hub", c.ID, engineInfo(c.Data, e.hubURL, e.maxUploadBytes())); err != nil {
					return err
				}
			case mailEntities[c.Entity]:
				mailChanges = append(mailChanges, c)
				if c.Entity == "mailbox" {
					if c.Op == changelog.OpDelete {
						if err := e.mirrorDelete(tx, p.UserID, entHubMailbox, c.ID, false); err != nil {
							return err
						}
						if _, err := tx.Exec(`DELETE FROM client_vault WHERE mailbox_id = ?`, c.ID); err != nil {
							return err
						}
					} else if _, err := e.mirrorPut(tx, p.UserID, entHubMailbox, c.ID, c.Data, -1, false); err != nil {
						return err
					}
				}
			default:
				// Mail plane (folder, thread, message, contact, invalidate) is
				// synced by this engine from the providers; ignore the Hub's.
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, c := range mailChanges {
		if c.Entity == "mailbox" && c.Op == changelog.OpDelete {
			e.dropCreds(c.ID)
		}
		if err := e.mirror.ApplyControl(ctx, p.UserID, c.Entity, c.Op, c.ID, c.Data); err != nil {
			e.mirrorErr(c.Entity, err)
		}
	}
	if credsChanged && !needVault {
		// "A mailbox change in the feed means re-fetch the vault entry";
		// throttled, and skipped for pure sync-status/progress updates (every
		// vault fetch is a security event on the Hub).
		e.scheduleVaultRefresh()
	}
	return nil
}

// mailboxCredsMayHaveChanged compares two Hub Mailbox payloads: a different
// connection config, a transition to "connecting" (the Hub sets it after a
// credentials update or reconnect) or leaving "auth_error" means the vault
// entry may be new. Backfill progress, lastSyncAt and live/degraded flips do not.
func mailboxCredsMayHaveChanged(oldRaw, newRaw json.RawMessage) bool {
	type mb struct {
		Provider string          `json:"provider"`
		Email    string          `json:"email"`
		Username string          `json:"username"`
		IMAP     json.RawMessage `json:"imap"`
		SMTP     json.RawMessage `json:"smtp"`
		Status   string          `json:"status"`
		// A new calendar / mailbox-settings grant comes with new token scopes.
		Calendar     string `json:"calendar"`
		MailSettings string `json:"mailSettings"`
	}
	var o, n mb
	if json.Unmarshal(oldRaw, &o) != nil || json.Unmarshal(newRaw, &n) != nil {
		return true
	}
	if o.Provider != n.Provider || o.Email != n.Email || o.Username != n.Username ||
		string(compactJSON(o.IMAP)) != string(compactJSON(n.IMAP)) || string(compactJSON(o.SMTP)) != string(compactJSON(n.SMTP)) ||
		o.Calendar != n.Calendar || o.MailSettings != n.MailSettings {
		return true
	}
	return (n.Status == "connecting" && o.Status != "connecting") || (o.Status == "auth_error" && n.Status != "auth_error")
}

func (e *Engine) mirrorErr(what string, err error) {
	if errors.Is(err, provider.ErrNotSupported) {
		e.notSupportedOnce.Do(func() {
			e.log.Warn("mail-core does not implement the client-mode mirror yet; mail-owned control-plane changes are not applied")
		})
		return
	}
	e.log.Warn("apply Hub change to mail-core", "entity", what, "err", err)
}

// ─── local views of the mirror ───

// engineInfo turns a Hub HubInfo into the engine variant (mode "engine",
// hubUrl, engineVersion), whatever the Hub reported as its own mode.
func engineInfo(hubInfo json.RawMessage, hubURL string, maxUpload int64) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	_ = json.Unmarshal(hubInfo, &out)
	if len(out) == 0 {
		_ = json.Unmarshal([]byte(defaultHubInfo), &out)
	}
	// The engine's send ignores `draft`, whatever the Hub supports.
	var caps []string
	if json.Unmarshal(out["capabilities"], &caps) == nil {
		// Lists come from the engine itself, so it takes mailbox sets whatever the Hub does.
		saved := hasCap(caps, "savedSearches")
		kept := caps[:0]
		for _, c := range caps {
			switch c {
			case "sendWithDraft", "mailboxSets", "searchTop", "searchServer", "savedSearches", "attachmentList":
			default:
				kept = append(kept, c)
			}
		}
		// Mail-plane features the engine serves itself, whatever the Hub's version.
		kept = append(kept, "mailboxSets", "searchTop", "searchServer", "attachmentList")
		if saved {
			// Saved searches are stored on the Hub: only a Hub that keeps
			// their placement can have them.
			kept = append(kept, "savedSearches")
		}
		out["capabilities"], _ = json.Marshal(kept)
	}
	out["mode"] = json.RawMessage(`"engine"`)
	out["hubUrl"], _ = json.Marshal(hubURL)
	// Files go to the engine, which sends them itself: its limit is the one that counts.
	if maxUpload > 0 {
		out["maxUploadBytes"], _ = json.Marshal(maxUpload)
	}
	out["engineVersion"], _ = json.Marshal(version.Version)
	return out
}

// maxUploadBytes is the engine's own POSTERN_MAX_UPLOAD_MB in bytes.
func (e *Engine) maxUploadBytes() int64 {
	if e.cfg == nil || e.cfg.MaxUploadMB <= 0 {
		return 25 << 20
	}
	return int64(e.cfg.MaxUploadMB) << 20
}

// localInfo is the mirrored HubInfo (works offline) in its engine variant;
// served by /api/v1/info and as the local bootstrap "hub" key.
func (e *Engine) localInfo(ctx context.Context) map[string]json.RawMessage {
	raw, _ := e.getState(ctx, stHubInfo)
	return engineInfo(json.RawMessage(raw), e.hubURL, e.maxUploadBytes())
}

const defaultHubInfo = `{"name":"Postern","version":"","apiVersion":1,"capabilities":[],"setupRequired":false,` +
	`"publicUrl":null,"auth":{"password":true,"passkeys":false,"oidc":null,"registration":"invite"},"webPushPublicKey":null}`

// localSettings is the protocol Settings for the engine's device.
func (e *Engine) localSettings(ctx context.Context, deviceID string) map[string]json.RawMessage {
	acct, ok := e.mirrorGet(ctx, entSettings, "account")
	if !ok {
		acct = json.RawMessage(defaultAccountSettings)
	}
	dev, ok := e.mirrorGet(ctx, entDeviceSettings, deviceID)
	if !ok {
		dev = json.RawMessage(defaultDeviceSettings)
	}
	return map[string]json.RawMessage{"account": acct, "device": dev}
}

// rememberSettings stores the Settings the Hub answered a PATCH /settings
// with, as the feed would later (emitting the local change once).
func (e *Engine) rememberSettings(raw []byte) {
	p := e.principal.Load()
	var s struct {
		Account json.RawMessage `json:"account"`
		Device  json.RawMessage `json:"device"`
	}
	if p == nil || json.Unmarshal(raw, &s) != nil {
		return
	}
	err := e.st.Tx(e.ctx, func(tx *store.Tx) error {
		if len(s.Account) > 0 && s.Account[0] == '{' {
			if err := e.mirrorUpsert(tx, p.UserID, entSettings, "account", s.Account); err != nil {
				return err
			}
		}
		if len(s.Device) > 0 && s.Device[0] == '{' {
			return e.mirrorUpsert(tx, p.UserID, entDeviceSettings, p.DeviceID, s.Device)
		}
		return nil
	})
	if err != nil {
		e.log.Warn("store the saved settings", "err", err)
	}
}

// Defaults from packages/protocol (DEFAULT_ACCOUNT_SETTINGS / DEFAULT_DEVICE_SETTINGS);
// used only before the first Hub bootstrap and for keys an older Hub omits.
const defaultAccountSettings = `{"theme":"system","accent":"#3b6cf6","density":"comfortable","readingPane":"right",` +
	`"conversationView":true,"markReadOnOpen":"immediately","undoSendSeconds":10,"remoteImages":"known","splitInbox":false,` +
	`"screener":false,"swipeLeft":"archive","swipeRight":"read","swipeLeftLong":"same","swipeRightLong":"same","shortcuts":"default","customShortcuts":{},"notifyMode":"all",` +
	`"quietHours":{"enabled":false,"start":"22:00","end":"07:00"},"notifyPreviewOnMobile":false,"defaultReply":"reply",` +
	`"sendShortcut":"mod+enter","afterArchive":"next","language":"system","timeFormat":"system","aiEnabled":false,"aiScreening":"off","hubMailCopy":"auto","timeZone":"",` +
	`"stripLinkTracking":true,"warnExternalRecipients":false,"confirmBeforeSend":false,"phishingReportAddress":"",` +
	`"sendAndArchive":false,"readReceipts":"ask","requestReadReceipts":false,"nudges":true,` +
	`"sortBy":"date","sortOrder":"desc","listLayout":"rows","listColumns":["flag","attachment","from","subject","tags","date","mailbox"],"dateGroups":true,"previewLines":2,"showAvatars":true,` +
	`"snoozeTimes":{"morning":"08:00","evening":"18:00","weekend":"sat","weekendTime":"09:00"}}`

const defaultDeviceSettings = `{"notifications":true,"sound":true,"cacheDays":90,"appLock":false,"imagesThroughHub":false}`

// mirrorSettings implements core.SettingsReader from the mirrored settings.
type mirrorSettings struct{ e *Engine }

var _ core.SettingsReader = (*mirrorSettings)(nil)

func (m *mirrorSettings) AccountSetting(ctx context.Context, userID, key string, dst any) (bool, error) {
	if p := m.e.principal.Load(); p == nil || p.UserID != userID {
		return false, nil
	}
	var vals map[string]json.RawMessage
	if raw, ok := m.e.mirrorGet(ctx, entSettings, "account"); ok {
		_ = json.Unmarshal(raw, &vals)
	}
	v, ok := vals[key]
	if !ok {
		var defs map[string]json.RawMessage
		_ = json.Unmarshal([]byte(defaultAccountSettings), &defs)
		if v, ok = defs[key]; !ok {
			return false, nil
		}
	}
	if dst == nil {
		return true, nil
	}
	return true, json.Unmarshal(v, dst)
}

func hasCap(caps []string, c string) bool {
	for _, x := range caps {
		if x == c {
			return true
		}
	}
	return false
}
