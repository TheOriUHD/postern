package phish

import (
	"fmt"
	"strings"

	"postern/hub/internal/mail/mailapi"
)

// impersonation warns when a new address uses the name of a contact
// (Outlook's and Gmail's "first contact" impersonation tip).
func impersonation(name, fromEmail, contactEmail string) (mailapi.SecurityWarning, bool) {
	contactEmail = strings.ToLower(strings.TrimSpace(contactEmail))
	name = strings.TrimSpace(name)
	if contactEmail == "" || name == "" || fromEmail == "" || contactEmail == fromEmail {
		return mailapi.SecurityWarning{}, false
	}
	return mailapi.SecurityWarning{
		Kind:    KindImpersonation,
		Message: fmt.Sprintf("%s usually writes from %s. This message comes from %s, a new address.", name, contactEmail, fromEmail),
	}, true
}
