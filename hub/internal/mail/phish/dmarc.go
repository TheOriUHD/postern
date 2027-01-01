package phish

import (
	"net/textproto"
	"strings"
)

// DMARCPassed reports whether the receiving provider's topmost
// Authentication-Results (whether it is the provider's own is the caller's check) says DMARC passed for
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

// AuthservID is the name of the server that wrote the topmost
// Authentication-Results, "" when there is none or it gives no name
// (Exchange starts with the results).
func AuthservID(h textproto.MIMEHeader) string {
	vals := h.Values("Authentication-Results")
	if len(vals) == 0 {
		return ""
	}
	id := authservID(vals[0])
	if strings.Contains(id, "=") {
		return ""
	}
	return id
}

// DMARCFailed reports whether the receiving server says DMARC failed.
func DMARCFailed(h textproto.MIMEHeader) bool {
	return receiverAuthResults(h)["dmarc"]["fail"]
}

// SenderFailed reports whether the receiving server found that the message is
// not from its From domain: DMARC failed, or SPF did and no DKIM signature held.
func SenderFailed(h textproto.MIMEHeader) bool {
	r := receiverAuthResults(h)
	return r["dmarc"]["fail"] || r["spf"]["fail"] && !r["dkim"]["pass"]
}
