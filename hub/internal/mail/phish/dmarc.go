package phish

import (
	"net/textproto"
	"strings"
)

// DMARCPassed reports whether the receiving provider's topmost
// Authentication-Results (which a sender can't forge) says DMARC passed for
// the From domain reg. Brand logos need this; DKIM alone is not enough.
func DMARCPassed(h textproto.MIMEHeader, reg string) bool {
	if h == nil || reg == "" {
		return false
	}
	vals := h.Values("Authentication-Results")
	if len(vals) == 0 {
		return false
	}
	for _, part := range strings.Split(strings.ToLower(vals[0]), ";") {
		part = strings.TrimSpace(part)
		if !strings.HasPrefix(part, "dmarc=pass") {
			continue
		}
		if d := authProp(part, "header.from"); d != "" && registrable(d) == reg {
			return true
		}
	}
	return false
}
