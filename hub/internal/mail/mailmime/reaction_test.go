package mailmime

import (
	"net/textproto"
	"testing"
)

func TestSingleEmoji(t *testing.T) {
	good := []string{"👍", "❤️", "❤", "😂", "😮", "😢", "🎉", "👍🏽", "👩‍👩‍👧‍👦", "🧑🏾‍💻", "🇩🇪", "#️⃣", "1⃣", "🏴󠁧󠁢󠁳󠁣󠁴󠁿", "©️", "🫠"}
	bad := []string{"", "a", "1", "👍👍", "👍 ", " 👍", "🇩", "🇩🇪🇫🇷", "👍\u200d", "\u200d👍", "ab", "😀x", "🏽"}
	for _, s := range good {
		if !SingleEmoji(s) {
			t.Errorf("%q should be one emoji", s)
		}
	}
	for _, s := range bad {
		if SingleEmoji(s) {
			t.Errorf("%q should not be one emoji", s)
		}
	}
}

func TestReactionPart(t *testing.T) {
	raw := crlf(`From: Bob <bob@x.test>
To: me@example.com
Subject: Re: Plan
In-Reply-To: <a@x.test>
Content-Type: multipart/alternative; boundary="b"

--b
Content-Type: text/plain; charset=utf-8

Bob reacted with 👍
--b
Content-Type: text/vnd.google.email-reaction+json; charset=UTF-8

{"version":1,"emoji":"👍"}
--b
Content-Type: text/html; charset=utf-8

<p>Bob reacted with 👍</p>
--b--
`)
	p := mustParse(t, raw)
	if p.Reaction == nil || p.Reaction.Emoji != "👍" {
		t.Fatalf("reaction: %+v", p.Reaction)
	}
	if len(p.Attachments) != 0 || p.HTML == "" {
		t.Errorf("parts: %+v", p)
	}
	for _, body := range []string{`{"version":"1","emoji":"👍"}`, `{"version":2,"emoji":"👍"}`, `{"emoji":"👍"}`, `{"version":1,"emoji":"👍👍"}`, `not json`} {
		if parseReaction(body) != nil {
			t.Errorf("%s is no reaction", body)
		}
	}
	// As an attachment it is not a reaction.
	att := crlf(`From: Bob <bob@x.test>
Content-Type: multipart/mixed; boundary="b"

--b
Content-Type: text/plain

hi
--b
Content-Type: text/vnd.google.email-reaction+json
Content-Disposition: attachment; filename="r.json"

{"version":1,"emoji":"👍"}
--b--
`)
	if p := mustParse(t, att); p.Reaction != nil {
		t.Errorf("attachment taken as reaction")
	}
}

func TestReadReceiptTo(t *testing.T) {
	for v, want := range map[string]string{
		"":                            "",
		"Bob <bob@x.test>":            "bob@x.test",
		"<bob@x.test>":                "bob@x.test",
		"bob@x.test":                  "bob@x.test",
		"\"B, Ob\" <bob@x.test>, c@d": "bob@x.test",
		"garbage":                     "",
	} {
		h := textproto.MIMEHeader{}
		if v != "" {
			h.Set("Disposition-Notification-To", v)
		}
		if got := ReadReceiptTo(h); got != want {
			t.Errorf("%q: %q, want %q", v, got, want)
		}
	}
}
