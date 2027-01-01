package mailmime

import (
	"html"
	"net/url"
	"regexp"
	"strings"
)

var cidRef = regexp.MustCompile(`(?i)cid:([^"'\s()<>]+)`)

// cidRefs are the Content-IDs an HTML body refers to (lowercase), as written
// and as they read once entities and percent escapes are undone.
func cidRefs(body string) map[string]bool {
	out := map[string]bool{}
	for _, m := range cidRef.FindAllStringSubmatch(body, -1) {
		v := html.UnescapeString(m[1])
		out[strings.ToLower(v)] = true
		if u, err := url.PathUnescape(v); err == nil {
			out[strings.ToLower(u)] = true
		}
	}
	return out
}

// isReportPart reports the machine-readable parts of a multipart/report.
func isReportPart(n *node) bool {
	switch n.mediaType {
	case "message/delivery-status", "message/disposition-notification", "text/rfc822-headers",
		"message/global-delivery-status", "message/global-disposition-notification", "message/global-headers":
		return true
	}
	return false
}

// encryptedKind tells whether a message that isn't multipart/encrypted still
// can't be read: S/MIME enveloped data, or an inline PGP message.
func encryptedKind(root *node, p *Parsed) string {
	if t := root.mediaType; (t == "application/pkcs7-mime" || t == "application/x-pkcs7-mime") && !root.multipart {
		switch strings.ToLower(root.params["smime-type"]) {
		case "enveloped-data", "authenveloped-data":
			return "smime"
		case "":
			if n := strings.ToLower(rawFilename(root)); strings.HasSuffix(n, ".p7m") || n == "" {
				return "smime"
			}
		}
	}
	if strings.HasPrefix(strings.TrimSpace(p.Text), "-----BEGIN PGP MESSAGE-----") {
		return "pgp"
	}
	return ""
}
