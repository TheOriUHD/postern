package mail

import (
	"context"
	"strings"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/phish"
)

// impersonatedContact returns an address of one of the user's contacts (one
// they have written to) whose name the sender uses, when the sender's own
// address is new to the user: "Anna Berg <anna.berg.ceo@gmail.com>" while
// Anna Berg always wrote from anna@firma.de. "" when nothing matches.
// Names of one short word ("Info", "Team") are too common to compare, and a
// new address at the contact's own organisation is left alone.
func (s *Service) impersonatedContact(ctx context.Context, q querier, userID string, from mailapi.Address) (string, error) {
	name := normName(from.Name)
	if len([]rune(name)) < 5 || !strings.Contains(name, " ") || strings.Contains(name, "@") {
		return "", nil
	}
	email := lower(from.Email)
	rows, err := q.QueryContext(ctx, `SELECT e.email, c.name FROM mail_contacts c JOIN mail_contact_emails e ON e.contact_id = c.id
		WHERE c.user_id = ? AND c.known = 1 AND lower(c.name) = ? AND e.email != ? LIMIT 20`, userID, strings.ToLower(strings.TrimSpace(from.Name)), email)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	reg := phish.Registrable(email)
	for rows.Next() {
		var other, cname string
		if err := rows.Scan(&other, &cname); err != nil {
			return "", err
		}
		if normName(cname) != name {
			continue
		}
		if r := phish.Registrable(other); r == reg && !phish.Freemail(r) {
			return "", nil // the same organisation: a colleague's second address
		}
		return other, nil
	}
	return "", rows.Err()
}

// normName lowercases a display name and collapses its spaces and quotes.
func normName(n string) string {
	n = strings.Trim(strings.TrimSpace(n), `"'`)
	return strings.ToLower(strings.Join(strings.Fields(n), " "))
}
