package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"postern/hub/internal/config"
	"postern/hub/internal/quiet"
	"postern/hub/internal/store"
	"postern/hub/internal/version"
)

const (
	backupPrefix     = "backup-"
	backupTimeLayout = "20060102-150405"
	manifestName     = "manifest.json"
	backupDBName     = "hub.db"
	backupBlobsName  = "blobs"
)

// BackupManifest describes a backup directory.
type BackupManifest struct {
	Format     int      `json:"format"`
	Product    string   `json:"product"`
	Version    string   `json:"version"`
	CreatedAt  string   `json:"createdAt"`
	Migrations []string `json:"migrations"`
	BlobFiles  int      `json:"blobFiles"`
	BlobBytes  int64    `json:"blobBytes"`
	Note       string   `json:"note"`
}

// writeBackup creates <dir>/backup-YYYYMMDD-HHMMSS/ with hub.db, blobs/ and
// manifest.json. The master key file is deliberately NOT included.
func writeBackup(ctx context.Context, st *store.Store, cfg *config.Config, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create backup dir: %w", err)
	}
	now := time.Now().UTC()
	name := backupPrefix + now.Format(backupTimeLayout)
	final := filepath.Join(dir, name)
	for i := 2; ; i++ {
		if _, err := os.Stat(final); errors.Is(err, os.ErrNotExist) {
			break
		}
		final = filepath.Join(dir, fmt.Sprintf("%s-%d", name, i))
	}
	tmp := filepath.Join(dir, "."+filepath.Base(final)+".partial")
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return "", err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(tmp)
		}
	}()

	migrations, err := appliedMigrations(ctx, st.R)
	if err != nil {
		return "", err
	}
	if err := st.BackupTo(ctx, filepath.Join(tmp, backupDBName)); err != nil {
		return "", err
	}
	if !st.MailOpen() && st.MailExists() {
		// Locked (POSTERN_INDEX_LOCK): nothing writes it, copy the encrypted files.
		for _, suffix := range []string{"", "-wal"} {
			src := st.MailPath() + suffix
			if _, err := os.Stat(src); err != nil {
				continue
			}
			if err := copyFile(src, filepath.Join(tmp, store.MailFile+suffix), 0o600); err != nil {
				return "", fmt.Errorf("copy mail.db: %w", err)
			}
		}
	}
	files, bytes, err := copyTree(cfg.BlobDir(), filepath.Join(tmp, backupBlobsName), true)
	if err != nil {
		return "", fmt.Errorf("copy blobs: %w", err)
	}
	man := BackupManifest{
		Format:     1,
		Product:    version.ProductName,
		Version:    version.Version,
		CreatedAt:  store.FormatTime(now),
		Migrations: migrations,
		BlobFiles:  files,
		BlobBytes:  bytes,
		Note:       "The master key file (hub.key) is not part of this backup. Keep a copy of it in a separate safe place: without it this backup cannot be decrypted.",
	}
	b, _ := json.MarshalIndent(man, "", "  ")
	if err := os.WriteFile(filepath.Join(tmp, manifestName), append(b, '\n'), 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, final); err != nil {
		return "", err
	}
	ok = true
	return final, nil
}

func appliedMigrations(ctx context.Context, q queryer) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT name FROM schema_migrations ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// copyTree copies src into dst (hard-linking files when link is true and the
// file system allows it). A missing src yields an empty dst.
func copyTree(src, dst string, link bool) (files int, total int64, err error) {
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return 0, 0, err
	}
	if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
		return 0, 0, nil
	}
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil // deleted while we walk
			}
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o700)
		case !d.Type().IsRegular():
			return nil
		}
		info, err := d.Info()
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if link {
			if err := os.Link(path, target); err == nil {
				files++
				total += info.Size()
				return nil
			}
		}
		if err := copyFile(path, target, 0o600); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		files++
		total += info.Size()
		return nil
	})
	return files, total, err
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// listBackups returns backup directory names in dir, oldest first.
func listBackups(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), backupPrefix) {
			if _, err := os.Stat(filepath.Join(dir, e.Name(), manifestName)); err == nil {
				out = append(out, e.Name())
			}
		}
	}
	sort.Strings(out)
	return out
}

// pruneBackups keeps the newest keep backups in dir.
func pruneBackups(dir string, keep int) error {
	if keep < 1 {
		keep = 1
	}
	all := listBackups(dir)
	var errs []error
	for len(all) > keep {
		if err := os.RemoveAll(filepath.Join(dir, all[0])); err != nil {
			errs = append(errs, err)
		}
		all = all[1:]
	}
	return errors.Join(errs...)
}

// lastBackupTime returns the creation time of the newest backup in dir.
func lastBackupTime(dir string) (time.Time, bool) {
	all := listBackups(dir)
	if len(all) == 0 {
		return time.Time{}, false
	}
	b, err := os.ReadFile(filepath.Join(dir, all[len(all)-1], manifestName))
	if err != nil {
		return time.Time{}, false
	}
	var m BackupManifest
	if json.Unmarshal(b, &m) != nil {
		return time.Time{}, false
	}
	t, err := store.ParseTime(m.CreatedAt)
	return t, err == nil && !t.IsZero()
}

// runScheduledBackup writes a backup into cfg.Backup.Dir and prunes old ones.
func (p *Platform) runScheduledBackup(ctx context.Context) {
	if !p.backupBusy.TryLock() {
		return
	}
	defer p.backupBusy.Unlock()
	if !p.d.Store.MailOpen() {
		return // the next one runs once mail.db is unlocked
	}
	defer quiet.Begin(quiet.Backup)()
	start := time.Now()
	path, err := writeBackup(ctx, p.d.Store, p.cfg, p.cfg.Backup.Dir)
	if err != nil {
		p.log.Error("scheduled backup failed", "err", err)
		return
	}
	if err := pruneBackups(p.cfg.Backup.Dir, p.cfg.Backup.Keep); err != nil {
		p.log.Warn("prune backups", "err", err)
	}
	p.log.Info("backup written", "path", path, "dur", time.Since(start).Round(time.Millisecond))
}

// restoreBackup replaces the data directory's database and blobs with a
// backup. The Hub must be stopped; the current files are kept as a safety copy.
func restoreBackup(ctx context.Context, cfg *config.Config, from string, out io.Writer) error {
	if dataDirLocked(cfg.DataDir) {
		return fmt.Errorf("%w: stop the Hub before restoring", ErrLocked)
	}
	from = filepath.Clean(from)
	dbSrc := filepath.Join(from, backupDBName)
	if fi, err := os.Stat(from); err == nil && !fi.IsDir() && strings.HasSuffix(from, ".db") {
		dbSrc = from // a bare database file (e.g. pre-migrate-*.db)
	}
	if _, err := os.Stat(dbSrc); err != nil {
		return fmt.Errorf("%s does not look like a backup (no %s): %w", from, backupDBName, err)
	}
	if err := checkIntegrity(ctx, dbSrc); err != nil {
		return fmt.Errorf("backup database is damaged: %w", err)
	}
	lock, err := lockDataDir(cfg.DataDir) // hold the lock while we swap files
	if err != nil {
		return err
	}
	defer func() {
		if lock != nil {
			unlockDataDir(lock)
		}
	}()

	stamp := time.Now().UTC().Format(backupTimeLayout)
	safety := filepath.Join(cfg.DataDir, "pre-restore-"+stamp)
	if err := os.MkdirAll(safety, 0o700); err != nil {
		return err
	}
	db := cfg.DBPath()
	mailDB := store.MailPathFor(db)
	for _, f := range []string{db, mailDB} {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			if _, err := os.Stat(f + suffix); err == nil {
				if err := os.Rename(f+suffix, filepath.Join(safety, filepath.Base(f)+suffix)); err != nil {
					return fmt.Errorf("keep safety copy: %w", err)
				}
			}
		}
	}
	if err := copyFile(dbSrc, db, 0o600); err != nil {
		return fmt.Errorf("restore database: %w", err)
	}
	// mail.db (phase 3). A backup from before has none: the Hub moves the
	// mail tables out of hub.db again at the next start.
	mailSrc := store.MailPathFor(dbSrc)
	if filepath.Base(dbSrc) == backupDBName {
		mailSrc = filepath.Join(filepath.Dir(dbSrc), store.MailFile)
	}
	for _, suffix := range []string{"", "-wal"} {
		if _, err := os.Stat(mailSrc + suffix); err == nil {
			if err := copyFile(mailSrc+suffix, mailDB+suffix, 0o600); err != nil {
				return fmt.Errorf("restore mail.db: %w", err)
			}
		}
	}
	blobSrc := filepath.Join(from, backupBlobsName)
	if fi, err := os.Stat(blobSrc); err == nil && fi.IsDir() {
		if _, err := os.Stat(cfg.BlobDir()); err == nil {
			if err := os.Rename(cfg.BlobDir(), filepath.Join(safety, backupBlobsName)); err != nil {
				return fmt.Errorf("keep safety copy of blobs: %w", err)
			}
		}
		if _, _, err := copyTree(blobSrc, cfg.BlobDir(), false); err != nil {
			return fmt.Errorf("restore blobs: %w", err)
		}
	}
	fmt.Fprintf(out, "✓ Restored %s\n", from)
	fmt.Fprintf(out, "  The previous database and blobs were kept in %s\n", safety)
	fmt.Fprintf(out, "  Make sure %s is the key file that belongs to this backup.\n", cfg.KeyFile)
	return nil
}

// checkIntegrity runs PRAGMA integrity_check on a database file (read-only).
func checkIntegrity(ctx context.Context, path string) error {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer db.Close()
	var res string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&res); err != nil {
		return err
	}
	if res != "ok" {
		return errors.New(res)
	}
	return nil
}
