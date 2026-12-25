package discover

import (
	"testing"

	"postern/hub/internal/i18n"
	"postern/hub/internal/provider"
)

// The setup help of every built-in provider has a German text.
func TestHelpGerman(t *testing.T) {
	all := []provider.DiscoverResult{devResult(), zohoResult("com", false), zohoResult("eu", true)}
	for _, r := range builtinExact {
		all = append(all, r)
	}
	for _, p := range builtinPrefix {
		if r, ok := p.res(p.prefix + ".de"); ok {
			all = append(all, r)
		}
	}
	for _, mx := range []string{"x.google.com", "x.protection.outlook.com", "x.mail.icloud.com", "x.messagingengine.com", "x.zoho.eu", "x.mailbox.org"} {
		r, ok := mxProvider([]string{mx})
		if !ok {
			t.Fatalf("no result for %s", mx)
		}
		all = append(all, r)
	}
	for _, r := range all {
		if r.Help != "" && i18n.Translate(i18n.DE, r.Help) == r.Help {
			t.Errorf("%s: no German help for %q", r.Label, r.Help)
		}
	}
}
