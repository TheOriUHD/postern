package mailmime

import (
	"encoding/json"
	"net/mail"
	"net/textproto"
	"strings"
	"unicode/utf8"
)

// ReactionContentType is the media type of an email reaction part (Gmail's
// email-reaction format).
const ReactionContentType = "text/vnd.google.email-reaction+json"

// Reaction is a valid email reaction part.
type Reaction struct {
	Emoji string
}

// parseReaction reads the JSON of a reaction part: {"version":1,"emoji":"…"}
// with exactly one emoji. Anything else is not a reaction.
func parseReaction(body string) *Reaction {
	var v struct {
		Version json.RawMessage `json:"version"`
		Emoji   *string         `json:"emoji"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &v); err != nil {
		return nil
	}
	// version must be the number 1 (a string "1" is invalid).
	if strings.TrimSpace(string(v.Version)) != "1" || v.Emoji == nil || !SingleEmoji(*v.Emoji) {
		return nil
	}
	return &Reaction{Emoji: *v.Emoji}
}

// ReadReceiptTo returns the address a read receipt goes to
// (Disposition-Notification-To, RFC 8098), "" when none was asked for.
func ReadReceiptTo(h textproto.MIMEHeader) string {
	v := strings.TrimSpace(h.Get("Disposition-Notification-To"))
	if v == "" {
		return ""
	}
	if list, err := mail.ParseAddressList(v); err == nil && len(list) > 0 {
		return strings.TrimSpace(list[0].Address)
	}
	if a, err := mail.ParseAddress(strings.Trim(v, "<>")); err == nil {
		return a.Address
	}
	return ""
}

// SingleEmoji reports whether s is exactly one emoji (one RFC/UTS #51 emoji
// sequence): a pictographic character with an optional presentation
// selector and skin tone, joined with ZWJ into a sequence; a flag (two
// regional indicators); a keycap; or a subdivision flag (tag sequence).
func SingleEmoji(s string) bool {
	if s == "" || len(s) > 64 || !utf8.ValidString(s) {
		return false
	}
	rs := []rune(s)
	i := 0
	n := len(rs)
	// Flag: exactly two regional indicators.
	if isRegional(rs[0]) {
		return n == 2 && isRegional(rs[1])
	}
	// Keycap: [0-9#*] FE0F? 20E3.
	if rs[0] == '#' || rs[0] == '*' || (rs[0] >= '0' && rs[0] <= '9') {
		j := 1
		if j < n && rs[j] == 0xFE0F {
			j++
		}
		return j == n-1 && rs[j] == 0x20E3
	}
	// Subdivision flag: 1F3F4 tag+ E007F.
	if rs[0] == 0x1F3F4 && n > 2 && rs[1] >= 0xE0020 && rs[1] <= 0xE007E {
		j := 1
		for j < n && rs[j] >= 0xE0020 && rs[j] <= 0xE007E {
			j++
		}
		return j == n-1 && rs[j] == 0xE007F
	}
	// ZWJ sequence of elements: pictographic (FE0F)? (skin tone)?
	for {
		if i >= n || !isPictographic(rs[i]) {
			return false
		}
		i++
		if i < n && rs[i] == 0xFE0F {
			i++
		}
		if i < n && isSkinTone(rs[i]) {
			i++
		}
		if i == n {
			return true
		}
		if rs[i] != 0x200D {
			return false
		}
		i++
	}
}

func isRegional(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }

func isSkinTone(r rune) bool { return r >= 0x1F3FB && r <= 0x1F3FF }

// isPictographic approximates Unicode's Extended_Pictographic / Emoji
// property for the characters emoji sequences are built from.
func isPictographic(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF && !isRegional(r) && !isSkinTone(r):
		return true
	case r >= 0x2600 && r <= 0x27BF, r >= 0x2300 && r <= 0x23FF, r >= 0x2B00 && r <= 0x2BFF,
		r >= 0x2190 && r <= 0x21FF, r >= 0x25A0 && r <= 0x25FF, r >= 0x2934 && r <= 0x2935:
		return true
	}
	switch r {
	case 0x00A9, 0x00AE, 0x203C, 0x2049, 0x2122, 0x2139, 0x24C2, 0x3030, 0x303D, 0x3297, 0x3299:
		return true
	}
	return false
}
