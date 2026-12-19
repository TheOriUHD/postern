package platform

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"postern/hub/internal/changelog"
	"postern/hub/internal/config"
	"postern/hub/internal/core"
	"postern/hub/internal/deps"
	"postern/hub/internal/store"
	"postern/hub/internal/vault"
)

// CLI output streams (variables so tests can capture them).
var (
	cliOut io.Writer = os.Stdout
	cliErr io.Writer = os.Stderr
	cliIn  io.Reader = os.Stdin
)

const cliUsage = `Commands:
  hub admin create-user --email E --name N [--password P] [--admin]
  hub admin list-users
  hub admin reset-password --email E [--password P] [--start-over]
  hub admin disable-2fa --email E
  hub admin delete-user --email E [--yes]
  hub admin invite [--email E] [--role member|admin]
  hub backup [--out DIR]
  hub restore --from PATH [--yes]
  hub doctor
  hub setup-code
  hub keygen [--sealed] [--force]
  hub rotate-key [--sealed]`

// CLI runs a non-serve subcommand (admin, backup, restore, doctor, keygen,
// rotate-key).
func CLI(ctx context.Context, cfg *config.Config, cmd string, args []string) error {
	switch cmd {
	case "admin":
		return cliAdmin(ctx, cfg, args)
	case "backup":
		return cliBackup(ctx, cfg, args)
	case "restore":
		return cliRestore(ctx, cfg, args)
	case "doctor":
		return cliDoctor(ctx, cfg, args)
	case "setup-code":
		return cliSetupCode(ctx, cfg, args)
	case "keygen":
		return cliKeygen(cfg, args)
	case "rotate-key":
		return cliRotateKey(ctx, cfg, args)
	}
	return fmt.Errorf("unknown command %q (run 'hub help')\n%s", cmd, cliUsage)
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(cliErr)
	return fs
}

func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("%s: unexpected arguments: %v", fs.Name(), fs.Args())
	}
	return nil
}

// ─── passphrases ───

func isSealedKeyFile(path string) bool {
	b, err := os.ReadFile(path)
	return err == nil && strings.HasPrefix(strings.TrimSpace(string(b)), "mailclient-hub-sealed-key-v1:")
}

func stdinIsTerminal() bool {
	f, ok := cliIn.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

func promptSecret(prompt string) (string, error) {
	if !stdinIsTerminal() {
		return "", errors.New("a passphrase is needed: set POSTERN_KEY_PASSPHRASE or run in a terminal")
	}
	fmt.Fprint(cliErr, prompt)
	b, err := term.ReadPassword(int(cliIn.(*os.File).Fd()))
	fmt.Fprintln(cliErr)
	return string(b), err
}

// currentPassphrase returns the passphrase for the existing key file
// (POSTERN_KEY_PASSPHRASE, or a prompt when the file is sealed).
func currentPassphrase(cfg *config.Config) (string, error) {
	if cfg.KeyPassphrase != "" || !isSealedKeyFile(cfg.KeyFile) {
		return cfg.KeyPassphrase, nil
	}
	return promptSecret("Passphrase for " + cfg.KeyFile + ": ")
}

// newPassphrase returns the passphrase for a new sealed key file.
func newPassphrase(cfg *config.Config) (string, error) {
	if cfg.KeyPassphrase != "" {
		if len(cfg.KeyPassphrase) < 12 {
			return "", errors.New("POSTERN_KEY_PASSPHRASE must be at least 12 characters")
		}
		return cfg.KeyPassphrase, nil
	}
	p1, err := promptSecret("New passphrase (min. 12 characters): ")
	if err != nil {
		return "", err
	}
	if len(p1) < 12 {
		return "", errors.New("the passphrase must be at least 12 characters")
	}
	p2, err := promptSecret("Repeat the passphrase: ")
	if err != nil {
		return "", err
	}
	if p1 != p2 {
		return "", errors.New("the passphrases do not match")
	}
	return p1, nil
}

func confirm(question string) bool {
	if !stdinIsTerminal() {
		return false
	}
	fmt.Fprintf(cliErr, "%s [y/N] ", question)
	line, _ := bufio.NewReader(cliIn).ReadString('\n')
	line = strings.ToLower(strings.TrimSpace(line))
	return line == "y" || line == "yes"
}

// ─── opening the data directory ───

// openCLI opens the store and vault for an offline command and returns a
// platform without the data-dir lock (the CLI may run next to a live Hub).
func openCLI(ctx context.Context, cfg *config.Config) (*Platform, func(), error) {
	pass, err := currentPassphrase(cfg)
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, nil, err
	}
	st, err := store.Open(ctx, cfg.DBPath(), cfg.Backup.Dir)
	if err != nil {
		return nil, nil, err
	}
	v, err := vault.Open(cfg.KeyFile, pass, st)
	if err != nil {
		st.Close()
		return nil, nil, err
	}
	if err := v.OpenIndex(ctx, cfg.IndexLock); err != nil {
		st.Close()
		return nil, nil, fmt.Errorf("open the mail index: %w", err)
	}
	d := &deps.Deps{
		Config: cfg, Log: newCLILogger(), Store: st, Vault: v, Changes: changelog.New(st),
		Hooks: &core.Hooks{}, StartedAt: time.Now(),
	}
	p, err := newPlatform(d, options{})
	if err != nil {
		st.Close()
		return nil, nil, err
	}
	return p, func() { p.Close(); st.Close() }, nil
}

// ─── admin ───

func cliAdmin(ctx context.Context, cfg *config.Config, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: hub admin <create-user|list-users|reset-password|disable-2fa|delete-user|invite> [flags]")
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "create-user":
		return cliCreateUser(ctx, cfg, rest)
	case "list-users":
		return cliListUsers(ctx, cfg, rest)
	case "reset-password":
		return cliResetPassword(ctx, cfg, rest)
	case "disable-2fa":
		return cliDisable2FA(ctx, cfg, rest)
	case "delete-user":
		return cliDeleteUser(ctx, cfg, rest)
	case "invite":
		return cliInvite(ctx, cfg, rest)
	}
	return fmt.Errorf("unknown admin command %q\n%s", sub, cliUsage)
}

func cliCreateUser(ctx context.Context, cfg *config.Config, args []string) error {
	fs := newFlagSet("admin create-user")
	email := fs.String("email", "", "email address (required)")
	name := fs.String("name", "", "display name (required)")
	password := fs.String("password", "", "password (default: generate a strong one)")
	admin := fs.Bool("admin", false, "make the user an administrator")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	em, err := checkEmail(*email)
	if err != nil {
		return errors.New("--email: enter a valid email address")
	}
	nm, err := checkName(*name)
	if err != nil {
		return errors.New("--name is required")
	}
	pw, generated := *password, false
	if pw == "" {
		pw, generated = generatePassword(), true
	}
	if err := checkPassword(pw); err != nil {
		return fmt.Errorf("--password must be at least %d characters", minPasswordLen)
	}
	p, done, err := openCLI(ctx, cfg)
	if err != nil {
		return err
	}
	defer done()
	hash, err := hashPassword(pw)
	if err != nil {
		return err
	}
	role := core.RoleMember
	if *admin {
		role = core.RoleAdmin
	}
	var u *userRow
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		n, err := countUsers(ctx, tx)
		if err != nil {
			return err
		}
		if n == 0 {
			role = core.RoleAdmin // the first user always administers the Hub
		}
		u, err = p.createUser(ctx, tx, newUser{Email: em, Name: nm, Role: role, PasswordHash: hash})
		return err
	})
	if err != nil {
		return cliError(err)
	}
	fmt.Fprintf(cliOut, "✓ Created %s %s (%s)\n", u.Role, u.Email, u.ID)
	if generated {
		fmt.Fprintf(cliOut, "  Password: %s\n  Ask the user to change it after signing in.\n", pw)
	}
	return nil
}

func cliListUsers(ctx context.Context, cfg *config.Config, args []string) error {
	if err := parseFlags(newFlagSet("admin list-users"), args); err != nil {
		return err
	}
	p, done, err := openCLI(ctx, cfg)
	if err != nil {
		return err
	}
	defer done()
	rows, err := p.d.Store.R.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY created_at`)
	if err != nil {
		return err
	}
	defer rows.Close()
	tw := tabwriter.NewWriter(cliOut, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "EMAIL\tNAME\tROLE\t2FA\tSTATUS\tCREATED\tID")
	n := 0
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return err
		}
		status := "active"
		switch {
		case u.DeleteReq:
			status = "deleting"
		case u.Disabled:
			status = "disabled"
		}
		twofa := "-"
		if u.totpEnabled() {
			twofa = "totp"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", u.Email, u.Name, u.Role, twofa, status, u.CreatedAt[:10], u.ID)
		n++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	tw.Flush()
	if n == 0 {
		fmt.Fprintln(cliOut, "No users yet. Open the web app to run the setup, or: hub admin create-user --admin ...")
	}
	return nil
}

func cliFindUser(ctx context.Context, p *Platform, email string) (*userRow, error) {
	em := normalizeEmail(email)
	if em == "" {
		return nil, errors.New("--email is required")
	}
	u, err := getUserByEmail(ctx, p.d.Store.R, em)
	if errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("no user with email %s", em)
	}
	return u, err
}

func cliResetPassword(ctx context.Context, cfg *config.Config, args []string) error {
	fs := newFlagSet("admin reset-password")
	email := fs.String("email", "", "email address (required)")
	password := fs.String("password", "", "new password (default: generate a temporary one)")
	startOver := fs.Bool("start-over", false, "for an account with an encryption password whose password and recovery key are lost: new keys; mailbox sign-ins and saved mail locked with the old password are lost")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	p, done, err := openCLI(ctx, cfg)
	if err != nil {
		return err
	}
	defer done()
	u, err := cliFindUser(ctx, p, *email)
	if err != nil {
		return err
	}
	pw, generated := *password, false
	if pw == "" {
		pw, generated = generatePassword(), true
	}
	if err := checkPassword(pw); err != nil {
		return fmt.Errorf("--password must be at least %d characters", minPasswordLen)
	}
	if _, err := p.resetPassword(ctx, u.ID, pw, "hub CLI", "", "reset with hub admin reset-password", *startOver); err != nil {
		if errors.Is(err, errStartOverNeeded) {
			return errors.New("this account has an encryption password: the owner can set a new one with their recovery key. If that is lost too, run again with --start-over (their mailbox sign-ins and saved mail are lost)")
		}
		return err
	}
	if *startOver && !p.d.Store.MailOpen() {
		var holders int
		if err := p.d.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM index_keys`).Scan(&holders); err == nil && holders == 0 {
			fmt.Fprintln(cliErr, "! The mail index was locked with their encryption password: it starts empty at the Hub's next start, and mail is synced again from the providers.")
		}
	}
	fmt.Fprintf(cliOut, "✓ Password reset for %s; all of their devices were signed out.\n", u.Email)
	if generated {
		fmt.Fprintf(cliOut, "  Temporary password: %s\n", pw)
	}
	return nil
}

func cliDisable2FA(ctx context.Context, cfg *config.Config, args []string) error {
	fs := newFlagSet("admin disable-2fa")
	email := fs.String("email", "", "email address (required)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	p, done, err := openCLI(ctx, cfg)
	if err != nil {
		return err
	}
	defer done()
	u, err := cliFindUser(ctx, p, *email)
	if err != nil {
		return err
	}
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE users SET totp_secret = NULL, totp_pending = NULL, updated_at = ? WHERE id = ?`, store.Now(), u.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM recovery_codes WHERE user_id = ?`, u.ID); err != nil {
			return err
		}
		if err := p.recordEvent(tx, u.ID, "totp_disabled", "hub CLI", "", "disabled with hub admin disable-2fa"); err != nil {
			return err
		}
		return p.emitUser(ctx, tx, u.ID)
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(cliOut, "✓ Two-factor authentication disabled for %s\n", u.Email)
	return nil
}

func cliDeleteUser(ctx context.Context, cfg *config.Config, args []string) error {
	fs := newFlagSet("admin delete-user")
	email := fs.String("email", "", "email address (required)")
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	p, done, err := openCLI(ctx, cfg)
	if err != nil {
		return err
	}
	defer done()
	u, err := cliFindUser(ctx, p, *email)
	if err != nil {
		return err
	}
	if !*yes && !confirm(fmt.Sprintf("Delete %s and ALL of their mailboxes, mail and settings? This cannot be undone.", u.Email)) {
		return errors.New("aborted (pass --yes to confirm non-interactively)")
	}
	if err := checkNotLastAdmin(ctx, p.d.Store.R, u); err != nil {
		return cliError(err)
	}
	// Mail data is owned by other subsystems whose clean-up hooks run inside
	// the Hub process, so the CLI disables the account and lets the Hub
	// finish the deletion (within a minute, or on its next start).
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`UPDATE users SET delete_requested = 1, updated_at = ? WHERE id = ?`, store.Now(), u.ID); err != nil {
			return err
		}
		_, err := revokeSessionsTx(ctx, tx, `user_id = ?`, u.ID)
		return err
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(cliOut, "✓ %s is signed out everywhere and scheduled for deletion.\n", u.Email)
	if dataDirLocked(cfg.DataDir) {
		fmt.Fprintln(cliOut, "  The running Hub deletes the account and its data within a minute.")
	} else {
		fmt.Fprintln(cliOut, "  The Hub deletes the account and its data when it next starts.")
	}
	return nil
}

func cliInvite(ctx context.Context, cfg *config.Config, args []string) error {
	fs := newFlagSet("admin invite")
	email := fs.String("email", "", "restrict the invite to this email address")
	role := fs.String("role", core.RoleMember, "member or admin")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if err := checkRole(*role); err != nil {
		return errors.New("--role must be member or admin")
	}
	em := ""
	if *email != "" {
		var err error
		if em, err = checkEmail(*email); err != nil {
			return errors.New("--email: enter a valid email address")
		}
	}
	p, done, err := openCLI(ctx, cfg)
	if err != nil {
		return err
	}
	defer done()
	var iv Invite
	err = p.d.Store.Tx(ctx, func(tx *store.Tx) error {
		var err error
		iv, err = createInvite(tx, cfg.PublicURL, em, *role, "")
		return err
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(cliOut, "✓ Invite created (%s, valid until %s)\n", iv.Role, iv.ExpiresAt[:16]+"Z")
	if cfg.PublicURL != "" {
		fmt.Fprintf(cliOut, "  %s\n", iv.URL)
	} else {
		fmt.Fprintf(cliOut, "  Open <your Hub address>/invite/%s\n  (set POSTERN_PUBLIC_URL to get a full link)\n", iv.Code)
	}
	return nil
}

// ─── backup & restore ───

func cliBackup(ctx context.Context, cfg *config.Config, args []string) error {
	fs := newFlagSet("backup")
	out := fs.String("out", "", "directory to write the backup into (default: POSTERN_BACKUP_DIR)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	dir := *out
	if dir == "" {
		dir = cfg.Backup.Dir
	}
	if _, err := os.Stat(cfg.DBPath()); err != nil {
		return fmt.Errorf("no Hub database at %s: %w", cfg.DBPath(), err)
	}
	st, err := store.Open(ctx, cfg.DBPath(), cfg.Backup.Dir)
	if err != nil {
		return err
	}
	defer st.Close()
	// mail.db: opened with the index key for a consistent copy. Locked
	// (POSTERN_INDEX_LOCK) its encrypted files are copied, which needs the Hub stopped.
	pass, err := currentPassphrase(cfg)
	if err != nil {
		return err
	}
	v, err := vault.Open(cfg.KeyFile, pass, st)
	if err != nil {
		return err
	}
	if err := v.OpenIndex(ctx, cfg.IndexLock); err != nil {
		return fmt.Errorf("open the mail index: %w", err)
	}
	if !st.MailOpen() && dataDirLocked(cfg.DataDir) {
		return errors.New("the mail index is locked until someone with an encryption password signs in, and the Hub is running: stop the Hub to back it up from here, or wait until it is unlocked (the Hub's own backups run then)")
	}
	path, err := writeBackup(ctx, st, cfg, dir)
	if err != nil {
		return err
	}
	if *out == "" {
		if err := pruneBackups(dir, cfg.Backup.Keep); err != nil {
			fmt.Fprintf(cliErr, "! Could not remove old backups: %v\n", err)
		}
	}
	fmt.Fprintf(cliOut, "✓ Backup written to %s (%s)\n", path, humanBytes(dirSize(path)))
	fmt.Fprintf(cliOut, "! The master key file %s is NOT included. Back it up separately: without it the backup cannot be decrypted.\n", cfg.KeyFile)
	return nil
}

func cliRestore(ctx context.Context, cfg *config.Config, args []string) error {
	fs := newFlagSet("restore")
	from := fs.String("from", "", "backup directory (backup-YYYYMMDD-HHMMSS) to restore")
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if *from == "" {
		return errors.New("--from is required")
	}
	if dataDirLocked(cfg.DataDir) {
		return fmt.Errorf("%w: stop the Hub before restoring", ErrLocked)
	}
	if !*yes && !confirm(fmt.Sprintf("Replace the Hub data in %s with %s?", cfg.DataDir, *from)) {
		return errors.New("aborted (pass --yes to confirm non-interactively)")
	}
	return restoreBackup(ctx, cfg, *from, cliOut)
}

// ─── keys ───

func cliKeygen(cfg *config.Config, args []string) error {
	fs := newFlagSet("keygen")
	sealed := fs.Bool("sealed", false, "protect the key file with a passphrase (POSTERN_KEY_PASSPHRASE or prompt)")
	force := fs.Bool("force", false, "overwrite an existing key file (data encrypted with it becomes unreadable!)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	_, statErr := os.Stat(cfg.KeyFile)
	exists := statErr == nil
	if exists && !*force {
		return fmt.Errorf("a key file already exists at %s; refusing to overwrite it (use 'hub rotate-key' to change keys)", cfg.KeyFile)
	}
	if exists && dataDirLocked(cfg.DataDir) {
		return fmt.Errorf("%w: stop the Hub first", ErrLocked)
	}
	pass := ""
	if *sealed {
		var err error
		if pass, err = newPassphrase(cfg); err != nil {
			return err
		}
	}
	if exists {
		bak := cfg.KeyFile + ".bak-" + time.Now().UTC().Format(backupTimeLayout)
		if err := copyFile(cfg.KeyFile, bak, 0o600); err != nil {
			return fmt.Errorf("keep a copy of the old key: %w", err)
		}
		fmt.Fprintf(cliOut, "! The previous key was saved to %s. Data encrypted with it is unreadable with the new key.\n", bak)
	}
	if err := vault.WriteKeyFile(cfg.KeyFile, vault.NewKey(), pass); err != nil {
		return err
	}
	kind := "plain"
	if *sealed {
		kind = "sealed (set POSTERN_KEY_PASSPHRASE when starting the Hub)"
	}
	fmt.Fprintf(cliOut, "✓ New %s key file written to %s\n", kind, cfg.KeyFile)
	fmt.Fprintln(cliOut, "! Back up this file separately from the data directory and its backups.")
	return nil
}

func cliRotateKey(ctx context.Context, cfg *config.Config, args []string) error {
	fs := newFlagSet("rotate-key")
	sealed := fs.Bool("sealed", false, "seal the new key file with a passphrase (POSTERN_KEY_PASSPHRASE or prompt)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if _, err := os.Stat(cfg.KeyFile); err != nil {
		return fmt.Errorf("no key file at %s: %w", cfg.KeyFile, err)
	}
	if dataDirLocked(cfg.DataDir) {
		return fmt.Errorf("%w: stop the Hub before rotating the key", ErrLocked)
	}
	oldPass, err := currentPassphrase(cfg)
	if err != nil {
		return err
	}
	newPass := ""
	if *sealed {
		if newPass, err = newPassphrase(cfg); err != nil {
			return err
		}
	}
	lock, err := lockDataDir(cfg.DataDir)
	if err != nil {
		return err
	}
	defer unlockDataDir(lock)
	st, err := store.Open(ctx, cfg.DBPath(), cfg.Backup.Dir)
	if err != nil {
		return err
	}
	defer st.Close()
	v, err := vault.Open(cfg.KeyFile, oldPass, st)
	if err != nil {
		return err
	}
	newKey := vault.NewKey()

	// Re-seal every hub secret in memory first, so nothing can fail halfway
	// for a reason other than the database itself.
	type resealed struct{ key, value string }
	var secrets []resealed
	rows, err := st.R.QueryContext(ctx, `SELECT key, value FROM kv WHERE key LIKE 'secret:%' ORDER BY key`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k, val string
		if err := rows.Scan(&k, &val); err != nil {
			rows.Close()
			return err
		}
		blob, err := decodeB64(val)
		if err != nil {
			rows.Close()
			return fmt.Errorf("secret %s is malformed: %w", k, err)
		}
		nb, err := v.RewrapHubSecret(blob, strings.TrimPrefix(k, kvSecretPrefix), newKey)
		if err != nil {
			rows.Close()
			return fmt.Errorf("secret %s cannot be decrypted with the current key: %w", k, err)
		}
		secrets = append(secrets, resealed{k, encodeB64(nb)})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Keep the new key on disk before touching the database (recovery).
	newFile := cfg.KeyFile + ".new"
	if err := vault.WriteKeyFile(newFile, newKey, newPass); err != nil {
		return err
	}
	if err := v.Rewrap(ctx, newKey); err != nil {
		os.Remove(newFile)
		return fmt.Errorf("re-encrypt user keys: %w", err)
	}
	err = st.Tx(ctx, func(tx *store.Tx) error {
		for _, s := range secrets {
			if err := store.SetKV(tx, s.key, s.value); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("re-seal hub secrets: %w (user keys already use the new key in %s; hub secrets still use %s — keep both files and report this)", err, newFile, cfg.KeyFile)
	}
	bak := cfg.KeyFile + ".bak"
	if err := os.Rename(cfg.KeyFile, bak); err != nil {
		return fmt.Errorf("the database now uses the key in %s; move it to %s manually: %w", newFile, cfg.KeyFile, err)
	}
	if err := os.Rename(newFile, cfg.KeyFile); err != nil {
		return fmt.Errorf("the database now uses the key in %s; move it to %s manually: %w", newFile, cfg.KeyFile, err)
	}
	fmt.Fprintf(cliOut, "✓ Rotated the master key: %d secret(s) re-sealed, user keys re-wrapped.\n", len(secrets))
	fmt.Fprintf(cliOut, "  New key: %s (old key kept as %s)\n", cfg.KeyFile, bak)
	fmt.Fprintln(cliOut, "! Back up the new key file now. Older backups still need the OLD key: keep it with them.")
	return nil
}

// cliError turns *httpx.Error values into plain messages.
func cliError(err error) error {
	if he := asHTTPError(err); he != nil {
		return errors.New(he.Message)
	}
	return err
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
