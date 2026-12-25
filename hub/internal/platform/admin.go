package platform

import (
	"context"
	"database/sql"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/fsperm"
	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
	"postern/hub/internal/version"
)

// AdminStatus is the protocol AdminStatus.
type AdminStatus struct {
	Version       string      `json:"version"`
	UptimeSeconds int64       `json:"uptimeSeconds"`
	DataDir       string      `json:"dataDir"`
	DBSizeBytes   int64       `json:"dbSizeBytes"`
	BlobSizeBytes int64       `json:"blobSizeBytes"`
	FreeDiskBytes int64       `json:"freeDiskBytes"`
	Users         int         `json:"users"`
	PublicURL     *string     `json:"publicUrl"`
	TLS           bool        `json:"tls"`
	Relay         relayStatus `json:"relay"`
	LastBackupAt  string      `json:"lastBackupAt,omitempty"`
	Warnings      []string    `json:"warnings"`
}

type relayStatus struct {
	Configured bool `json:"configured"`
	OK         bool `json:"ok"`
}

// AdminUser is the protocol AdminUser.
type AdminUser struct {
	User
	Disabled     bool   `json:"disabled"`
	MailboxCount int    `json:"mailboxCount"`
	LastSeenAt   string `json:"lastSeenAt,omitempty"`
}

type cachedSize struct {
	bytes int64
	at    time.Time
}

func fileSize(path string) int64 {
	if fi, err := os.Stat(path); err == nil {
		return fi.Size()
	}
	return 0
}

func dirSize(dir string) int64 {
	// WalkDir doesn't enter a linked folder, and a hosted Hub's data folder is
	// one (systemd puts it under /var/lib/private).
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				total += fi.Size()
			}
		}
		return nil
	})
	return total
}

// blobSize walks the blob directory, cached for 5 minutes.
func (p *Platform) blobSize() int64 {
	p.statusMu.Lock()
	defer p.statusMu.Unlock()
	if !p.blobCache.at.IsZero() && time.Since(p.blobCache.at) < 5*time.Minute {
		return p.blobCache.bytes
	}
	p.blobCache = cachedSize{bytes: dirSize(p.cfg.BlobDir()), at: time.Now()}
	return p.blobCache.bytes
}

func (p *Platform) tlsInUse() bool {
	return p.cfg.TLSEnabled() || strings.HasPrefix(p.cfg.PublicURL, "https://")
}

func (p *Platform) adminStatus(ctx context.Context) (AdminStatus, error) {
	n, err := countUsers(ctx, p.d.Store.R)
	if err != nil {
		return AdminStatus{}, err
	}
	dbPath := p.cfg.DBPath()
	st := AdminStatus{
		Version:       version.Version,
		UptimeSeconds: int64(time.Since(p.d.StartedAt).Seconds()),
		DataDir:       p.cfg.DataDir,
		DBSizeBytes:   fileSize(dbPath) + fileSize(dbPath+"-wal"),
		BlobSizeBytes: p.blobSize(),
		FreeDiskBytes: freeDiskBytes(p.cfg.DataDir),
		Users:         n,
		TLS:           p.tlsInUse(),
		Relay:         relayStatus{Configured: p.cfg.RelayURL != ""},
		Warnings:      make([]string, 0),
	}
	if p.cfg.PublicURL != "" {
		v := p.cfg.PublicURL
		st.PublicURL = &v
	}
	if st.Relay.Configured {
		st.Relay.OK = p.relayHealthy(ctx, 5*time.Minute)
	}
	last, ok := lastBackupTime(p.cfg.Backup.Dir)
	if ok {
		st.LastBackupAt = store.FormatTime(last)
	}
	st.Warnings = p.statusWarnings(st, last, ok)
	return st, nil
}

func (p *Platform) statusWarnings(st AdminStatus, lastBackup time.Time, haveBackup bool) []string {
	w := make([]string, 0)
	pu, _ := url.Parse(p.cfg.PublicURL)
	switch {
	case p.cfg.PublicURL == "":
		w = append(w, "No public URL configured (POSTERN_PUBLIC_URL): links in invites and pairing codes use the address you opened the Hub with, and passkeys work only on localhost.")
	case pu != nil && pu.Scheme != "https" && !isLocalHost(pu.Hostname()):
		w = append(w, "No HTTPS public URL: passkeys and Google sign-in unavailable.")
	}
	if st.FreeDiskBytes > 0 && st.FreeDiskBytes < 1<<30 {
		w = append(w, "Less than 1 GB of free disk space left in the data directory.")
	}
	if p.cfg.Backup.Interval <= 0 {
		w = append(w, "Scheduled backups are disabled (POSTERN_BACKUP_INTERVAL=0).")
	} else if haveBackup && time.Since(lastBackup) > 2*p.cfg.Backup.Interval+time.Hour {
		w = append(w, "The last backup is older than expected. Check the Hub logs and the backup directory.")
	}
	if st.Relay.Configured && !st.Relay.OK {
		w = append(w, "The push relay is unreachable: mobile notifications are delayed.")
	}
	if private, _, err := fsperm.Check(p.cfg.KeyFile); err == nil && !private {
		fix := fsperm.Fix(p.cfg.KeyFile, false)
		w = append(w, "The master key file is readable by other users. To fix it, "+fix)
	}
	if p.cfg.Dev {
		w = append(w, "Development mode is on (POSTERN_DEV): security checks are relaxed.")
	}
	return w
}

func (p *Platform) handleAdminStatus(w http.ResponseWriter, r *http.Request) error {
	st, err := p.adminStatus(r.Context())
	if err != nil {
		return internal(err)
	}
	for i := range st.Warnings {
		st.Warnings[i] = httpx.Localize(r, st.Warnings[i])
	}
	return httpx.OK(w, st)
}

func (p *Platform) handleAdminSettings(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		HubName      *string `json:"hubName"`
		Registration *string `json:"registration"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	var name string
	if req.HubName != nil {
		var err error
		if name, err = checkHubName(*req.HubName); err != nil {
			return err
		}
	}
	if req.Registration != nil && *req.Registration != "invite" && *req.Registration != "closed" {
		return httpx.BadRequest("registration must be invite or closed")
	}
	err := p.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		if req.HubName != nil {
			if err := store.SetKV(tx, kvHubName, name); err != nil {
				return err
			}
		}
		if req.Registration != nil {
			if err := store.SetKV(tx, kvRegistration, *req.Registration); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return internal(err)
	}
	info, err := p.hubInfo(r.Context(), r)
	if err != nil {
		return internal(err)
	}
	return httpx.OK(w, info)
}

func adminUserJSON(ctx context.Context, q queryer, u *userRow) (AdminUser, error) {
	uj, err := userJSON(ctx, q, u)
	if err != nil {
		return AdminUser{}, err
	}
	var last sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT MAX(last_seen_at) FROM devices WHERE user_id = ?`, u.ID).Scan(&last); err != nil {
		return AdminUser{}, err
	}
	// mailboxCount is a read-only peek at the mail subsystem's table (the
	// mirror of mail-core reading users.email for sync-health). A missing table
	// (e.g. platform tests without mail migrations) just yields 0.
	var mailboxes int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM mail_mailboxes WHERE user_id = ?`, u.ID).Scan(&mailboxes); err != nil {
		mailboxes = 0
	}
	return AdminUser{User: uj, Disabled: u.Disabled, LastSeenAt: last.String, MailboxCount: mailboxes}, nil
}

func (p *Platform) handleAdminUsers(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	rows, err := p.d.Store.R.QueryContext(ctx, `SELECT `+userCols+` FROM users WHERE delete_requested = 0 ORDER BY created_at`)
	if err != nil {
		return internal(err)
	}
	var users []*userRow
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			rows.Close()
			return internal(err)
		}
		users = append(users, u)
	}
	rows.Close()
	out := make([]AdminUser, 0, len(users))
	for _, u := range users {
		au, err := adminUserJSON(ctx, p.d.Store.R, u)
		if err != nil {
			return internal(err)
		}
		out = append(out, au)
	}
	return httpx.OK(w, map[string]any{"users": out})
}

func (p *Platform) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	id := r.PathValue("id")
	var req struct {
		Role     *string `json:"role"`
		Disabled *bool   `json:"disabled"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		return err
	}
	if req.Role != nil {
		if err := checkRole(*req.Role); err != nil {
			return err
		}
	}
	if id == pr.UserID && req.Disabled != nil && *req.Disabled {
		return httpx.BadRequest("You cannot disable your own account")
	}
	var out AdminUser
	var kicked []string
	err := p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		u, err := getUser(ctx, tx, id)
		if err != nil {
			return notFoundIfMissing(err, "User")
		}
		demote := req.Role != nil && *req.Role != core.RoleAdmin && u.Role == core.RoleAdmin
		disable := req.Disabled != nil && *req.Disabled && !u.Disabled
		if (demote || disable) && u.Role == core.RoleAdmin && !u.Disabled {
			if n, err := countAdmins(ctx, tx); err != nil {
				return err
			} else if n <= 1 {
				return errLastAdmin
			}
		}
		if req.Role != nil && *req.Role != u.Role {
			if _, err := tx.Exec(`UPDATE users SET role = ?, updated_at = ? WHERE id = ?`, *req.Role, store.Now(), id); err != nil {
				return err
			}
		}
		if req.Disabled != nil && *req.Disabled != u.Disabled {
			v := 0
			if *req.Disabled {
				v = 1
			}
			if _, err := tx.Exec(`UPDATE users SET disabled = ?, updated_at = ? WHERE id = ?`, v, store.Now(), id); err != nil {
				return err
			}
			if *req.Disabled {
				if kicked, err = revokeSessionsTx(ctx, tx, `user_id = ?`, id); err != nil {
					return err
				}
			}
		}
		if err := p.emitUser(ctx, tx, id); err != nil {
			return err
		}
		u, err = getUser(ctx, tx, id)
		if err != nil {
			return err
		}
		out, err = adminUserJSON(ctx, tx, u)
		return err
	})
	if err != nil {
		return err
	}
	p.kickSessions(kicked)
	return httpx.OK(w, out)
}

func (p *Platform) handleAdminDeleteUser(w http.ResponseWriter, r *http.Request) error {
	if err := p.deleteUser(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	return httpx.NoContent(w)
}

func (p *Platform) handleAdminResetPassword(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	id := r.PathValue("id")
	if _, err := getUser(ctx, p.d.Store.R, id); err != nil {
		return notFoundIfMissing(err, "User")
	}
	var req struct {
		StartOver bool `json:"startOver"`
	}
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(r, &req); err != nil {
			return err
		}
	}
	tmp := generatePassword()
	sessions, err := p.resetPassword(ctx, id, tmp, p.eventDeviceName(ctx, pr), p.clientIP(r), "reset by an administrator", req.StartOver)
	if err != nil {
		return err
	}
	p.kickSessions(sessions)
	return httpx.OK(w, map[string]string{"temporaryPassword": tmp})
}

// errStartOverNeeded: an admin reset of a zero-access account needs startOver.
var errStartOverNeeded = httpx.E(http.StatusConflict, "start_over_needed",
	"This user has an encryption password, which an administrator can't reset. They can set a new one with their recovery key on the sign-in page. If they lost it too, start over: their mailbox sign-ins and saved mail can't be read any more and are set up again.")

// resetPassword sets a new password and signs the user out everywhere.
// startOver (zero-access accounts whose password and recovery key are both
// lost): the user gets a new data key and the encryption password is turned
// off; everything sealed with the old key can no longer be read (mailbox
// sign-ins are cleared and asked for again; saved bodies are fetched again).
func (p *Platform) resetPassword(ctx context.Context, userID, password, devName, ip, detail string, startOver ...bool) ([]string, error) {
	hash, err := hashPassword(password)
	if err != nil {
		return nil, err
	}
	za, err := zeroAccessUser(ctx, p.d.Store.R, userID)
	if err != nil {
		return nil, err
	}
	fresh := za && len(startOver) > 0 && startOver[0]
	if za && !fresh {
		// The password unlocks the user's data: a reset can't. They use their
		// recovery key (docs/dev/ZERO-ACCESS.md), or start over.
		return nil, errStartOverNeeded
	}
	var sessions []string
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if fresh {
			if err := p.d.Vault.ReplaceUserKey(tx, userID); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM user_encryption WHERE user_id = ?`, userID); err != nil {
				return err
			}
			// Sealed with the old key: unreadable now. Mailboxes ask to sign in again
			// (while mail.db is locked, the sync does that when it can't open them).
			if p.d.Store.MailOpen() {
				if _, err := tx.Exec(`UPDATE mail_mailboxes SET credentials = NULL WHERE user_id = ?`, userID); err != nil {
					return err
				}
			}
			if err := p.recordEvent(tx, userID, "encryption_disabled", devName, ip,
				"started over: data locked with the old encryption password can't be read"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, store.Now(), userID); err != nil {
			return err
		}
		if sessions, err = revokeSessionsTx(ctx, tx, `user_id = ?`, userID); err != nil {
			return err
		}
		return p.recordEvent(tx, userID, "password_changed", devName, ip, detail)
	})
	return sessions, err
}
