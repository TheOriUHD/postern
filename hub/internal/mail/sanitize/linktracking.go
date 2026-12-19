package sanitize

import (
	"net/url"
	"strings"
)

// trackingParams are query parameters that only identify the recipient or
// the campaign for the sender's analytics. Every app strips the same list
// (packages/core/src/util/linkTracking.ts, PosternKit LinkCleaner,
// Postern.Core LinkTracking); names compare case-insensitively.
var trackingParams = map[string]bool{
	"fbclid": true, "gclid": true, "gclsrc": true, "dclid": true, "gbraid": true, "wbraid": true,
	"msclkid": true, "mc_cid": true, "mc_eid": true, "_hsenc": true, "_hsmi": true, "__hstc": true,
	"__hssc": true, "__hsfp": true, "hsctatracking": true, "mkt_tok": true, "yclid": true, "igshid": true,
	"_ga": true, "_gl": true, "oly_anon_id": true, "oly_enc_id": true, "rb_clickid": true, "s_cid": true,
	"vero_conv": true, "vero_id": true, "wickedid": true, "ttclid": true, "twclid": true, "li_fat_id": true,
	"epik": true, "sc_cid": true, "ml_subscriber": true, "ml_subscriber_hash": true, "trk_contact": true,
	"trk_msg": true, "trk_module": true, "trk_sid": true,
}

// IsTrackingParam reports whether a query parameter name is a tracking one.
func IsTrackingParam(name string) bool {
	n := strings.ToLower(name)
	return strings.HasPrefix(n, "utm_") || trackingParams[n]
}

// StripTrackingParams removes tracking parameters from an http(s) URL. The
// other parameters keep their order and encoding, and the fragment stays.
func StripTrackingParams(raw string) (string, bool) {
	low := strings.ToLower(raw)
	if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
		return raw, false
	}
	q := strings.IndexByte(raw, '?')
	if q < 0 {
		return raw, false
	}
	rest := raw[q+1:]
	frag := ""
	if h := strings.IndexByte(rest, '#'); h >= 0 {
		rest, frag = rest[:h], rest[h:]
	}
	parts := strings.Split(rest, "&")
	kept := parts[:0:0]
	for _, p := range parts {
		name := p
		if i := strings.IndexByte(p, '='); i >= 0 {
			name = p[:i]
		}
		if dec, err := url.QueryUnescape(name); err == nil {
			name = dec
		}
		if p != "" && IsTrackingParam(name) {
			continue
		}
		kept = append(kept, p)
	}
	if len(kept) == len(parts) {
		return raw, false
	}
	out := raw[:q]
	if len(kept) > 0 {
		out += "?" + strings.Join(kept, "&")
	}
	return out + frag, true
}
