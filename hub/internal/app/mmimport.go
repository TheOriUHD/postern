package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"postern/hub/internal/config"
	"postern/hub/internal/mail/automation"
	"postern/hub/internal/platform"
)

// ImportMailManagerUsage is the help text of the import-mailmanager command.
const ImportMailManagerUsage = `usage: postern-hub import-mailmanager <mailmanager.db> [--user <email>] [--dry-run]

Imports MailManager's rules into Postern, in Test mode. Each MailManager
mailbox is matched to the user's Postern mailbox with the same address.
Running it again adds only what is new. Stop the Hub first.
  --user EMAIL   the Postern user to import for (needed when the Hub has several)
  --dry-run      only report what would be imported`

// ImportMailManager runs `postern-hub import-mailmanager` (RULES-PLAN §3.9):
// MailManager's rules become the user's Postern rules in Test mode.
func ImportMailManager(ctx context.Context, cfg *config.Config, args []string, out io.Writer) error {
	var path, user string
	dry := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		switch {
		case !strings.HasPrefix(a, "-"):
			if path != "" {
				return fmt.Errorf("unexpected argument %q\n%s", a, ImportMailManagerUsage)
			}
			path = a
		case name == "dry-run":
			dry = !hasVal || val == "true" || val == "1"
		case name == "user":
			if !hasVal {
				if i+1 >= len(args) {
					return errors.New("--user needs an email address")
				}
				i++
				val = args[i]
			}
			user = strings.ToLower(strings.TrimSpace(val))
		default:
			return fmt.Errorf("unknown flag %s\n%s", a, ImportMailManagerUsage)
		}
	}
	if path == "" {
		return errors.New(ImportMailManagerUsage)
	}
	mm, err := automation.OpenMailManagerDB(ctx, path)
	if err != nil {
		return err
	}
	defer mm.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h, err := Build(ctx, cfg, log)
	if errors.Is(err, platform.ErrLocked) {
		return fmt.Errorf("%w: stop the Hub, run the import, then start the Hub again", err)
	}
	if err != nil {
		return err
	}
	defer h.Close()

	userID, email, err := importUser(ctx, h, user)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Importing MailManager rules from %s for %s\n", path, email)
	res, err := h.Mail.Automation().ImportMailManager(ctx, mm, userID, dry)
	if err != nil {
		return err
	}
	res.Print(out)
	return nil
}

// importUser resolves --user, or the only user of the Hub.
func importUser(ctx context.Context, h *Hub, email string) (id, addr string, err error) {
	if email != "" {
		err = h.Deps.Store.R.QueryRowContext(ctx, `SELECT id, email FROM users WHERE email = ?`, email).Scan(&id, &addr)
		if err != nil {
			return "", "", fmt.Errorf("no Postern user %s", email)
		}
		return id, addr, nil
	}
	rows, err := h.Deps.Store.R.QueryContext(ctx, `SELECT id, email FROM users ORDER BY created_at`)
	if err != nil {
		return "", "", err
	}
	defer rows.Close()
	var emails []string
	for rows.Next() {
		var i, e string
		if err := rows.Scan(&i, &e); err != nil {
			return "", "", err
		}
		id, addr = i, e
		emails = append(emails, e)
	}
	switch len(emails) {
	case 0:
		return "", "", errors.New("this Hub has no users yet")
	case 1:
		return id, addr, nil
	}
	return "", "", fmt.Errorf("this Hub has several users (%s): choose one with --user", strings.Join(emails, ", "))
}
