package compose

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	netmail "net/mail"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// querier is implemented by *sql.DB (Store.R) and *store.Tx.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

var (
	_ querier = (*sql.DB)(nil)
	_ querier = (*store.Tx)(nil)
)

// Limits for client-supplied content.
const (
	maxRecipients  = 500
	maxSubjectLen  = 998
	maxHTMLBytes   = 4 << 20
	maxAddressLen  = 320
	maxNameLen     = 200
	maxAttachments = 100
)

func cleanHeaderText(s string) string {
	s = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ", "\x00", "").Replace(s)
	return strings.TrimSpace(s)
}

// normalizeAddresses trims, strips CR/LF and drops entries without an email.
func normalizeAddresses(in []mailapi.Address) []mailapi.Address {
	out := make([]mailapi.Address, 0, len(in))
	for _, a := range in {
		a.Email = cleanHeaderText(a.Email)
		a.Name = cleanHeaderText(a.Name)
		if len(a.Name) > maxNameLen {
			a.Name = a.Name[:maxNameLen]
		}
		if a.Email == "" {
			continue
		}
		out = append(out, a)
	}
	return out
}

// validEmail reports whether s is a plain addr-spec (local@domain).
func validEmail(s string) bool {
	if s == "" || len(s) > maxAddressLen || strings.ContainsAny(s, " \t<>,;\"()[]\\") {
		return false
	}
	at := strings.LastIndexByte(s, '@')
	if at <= 0 || at == len(s)-1 {
		return false
	}
	a, err := netmail.ParseAddress("<" + s + ">")
	return err == nil && a.Address == s
}

func lowerEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func domainOf(email string) string {
	if i := strings.LastIndexByte(email, '@'); i >= 0 {
		return strings.ToLower(email[i+1:])
	}
	return ""
}

// dedupeAddresses removes case-insensitive duplicate emails, keeping the
// first occurrence (and filling in a missing name from later ones).
func dedupeAddresses(in []mailapi.Address, seen map[string]bool) []mailapi.Address {
	out := make([]mailapi.Address, 0, len(in))
	for _, a := range in {
		k := lowerEmail(a.Email)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, a)
	}
	return out
}

func sameTime(a, b string) bool {
	if a == b {
		return true
	}
	ta, err1 := store.ParseTime(a)
	tb, err2 := store.ParseTime(b)
	return err1 == nil && err2 == nil && ta.Equal(tb)
}

// nextUpdatedAt returns now, or prev+1ms when now would not move forward
// (keeps optimistic-concurrency versions strictly increasing).
func nextUpdatedAt(now time.Time, prev string) time.Time {
	now = now.UTC().Truncate(time.Millisecond)
	if p, err := store.ParseTime(prev); err == nil && !p.IsZero() && !now.After(p) {
		return p.Add(time.Millisecond)
	}
	return now
}

func nullString(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// coreErr maps Core errors to API errors.
func coreErr(err error, what string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, mailapi.ErrNotFound) {
		return httpx.NotFound(what)
	}
	var he *httpx.Error
	if errors.As(err, &he) {
		return he
	}
	return httpx.Internal(err)
}

func tooLarge(msg string) *httpx.Error {
	return httpx.E(http.StatusRequestEntityTooLarge, httpx.CodeTooLarge, msg)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && n < len(s) && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n] + "…"
}
