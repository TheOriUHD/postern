package rulematch

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
)

// The message of MailManager's engine.test.ts "conditions" suite.
func mmMessage(t *testing.T, loc *time.Location) *Input {
	t.Helper()
	rm := &mailapi.RuleMessage{
		Message: mailapi.Message{
			From:    mailapi.Address{Name: "Max Muster", Email: "max@sales.firma.de"},
			To:      []mailapi.Address{{Email: "me@outlook.com"}},
			Cc:      []mailapi.Address{{Email: "boss@firma.de"}},
			ReplyTo: []mailapi.Address{{Email: "reply@firma.de"}},
			Subject: "RE: Rechnung 2026-117",
			Size:    20 * 1024,
		},
		ReceivedAt:     "2026-10-21T10:00:00Z", // Wed; 12:00 in Berlin (CEST)
		Headers:        map[string][]string{"List-Unsubscribe": {"<mailto:unsub@firma.de>"}},
		HasAttachments: true,
	}
	return NewInput(rm, loc)
}

func withBody(in *Input) *Input {
	in.SetBody(&mailapi.Content{
		Text:    "Bitte zahlen Sie bis Freitag.",
		Headers: map[string][]string{"Content-Type": {"multipart/mixed"}, "List-Unsubscribe": {"<mailto:unsub@firma.de>"}},
		Message: mailapi.Message{Attachments: []mailapi.Attachment{
			{Filename: "Rechnung.PDF"}, {Filename: "logo.png", Inline: true},
		}},
	})
	return in
}

func berlin(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func evalCond(t *testing.T, c mailapi.RuleCondition, in *Input) Tri {
	t.Helper()
	NormalizeCondition(&c)
	if err := ValidateCondition("c", c); err != nil {
		t.Fatalf("validate %+v: %v", c, err)
	}
	r := &mailapi.Rule{Match: mailapi.RuleMatchAll, Conditions: []mailapi.RuleCondition{c}}
	cr, err := Compile(r)
	if err != nil {
		t.Fatal(err)
	}
	return cr.Eval(in)
}

func addr(part, op, v string) mailapi.RuleCondition {
	return mailapi.RuleCondition{Kind: mailapi.CondAddress, Part: part, Op: op, Value: v}
}
func text(part, op, v string) mailapi.RuleCondition {
	return mailapi.RuleCondition{Kind: mailapi.CondText, Part: part, Op: op, Value: v}
}
func header(name, op, v string) mailapi.RuleCondition {
	return mailapi.RuleCondition{Kind: mailapi.CondHeader, Name: name, Op: op, Value: v}
}
func flag(kind string, v bool) mailapi.RuleCondition {
	return mailapi.RuleCondition{Kind: kind, Flag: v}
}

func TestConditionTable(t *testing.T) {
	loc := berlin(t)
	tests := []struct {
		name string
		c    mailapi.RuleCondition
		want Tri // with the body loaded
		pre  Tri // before the body is loaded (0 = same as want)
	}{
		// address (MailManager "address operators")
		{"domain subdomain", addr("from", "domain", "firma.de"), True, 0},
		{"domain with @", addr("from", "domain", "@firma.de"), True, 0},
		{"domain suffix only", addr("from", "domain", "irma.de"), False, 0},
		{"contains display name", addr("from", "contains", "MUSTER"), True, 0},
		{"contains address", addr("from", "contains", "sales."), True, 0},
		{"equals", addr("from", "equals", "MAX@sales.firma.de"), True, 0},
		{"equals other", addr("from", "equals", "max@firma.de"), False, 0},
		{"to not_contains", addr("to", "not_contains", "gmail"), True, 0},
		{"to not_contains hit", addr("to", "not_contains", "outlook"), False, 0},
		{"any_recipient cc", addr("any_recipient", "equals", "boss@firma.de"), True, 0},
		{"any_recipient not reply-to", addr("any_recipient", "equals", "reply@firma.de"), False, 0},
		{"reply_to regex", addr("reply_to", "regex", "^reply@"), True, 0},
		{"cc regex no", addr("cc", "regex", "^Max"), False, 0},
		{"from regex formatted", addr("from", "regex", `^Max Muster <max@`), True, 0},
		{"regex case-insensitive", addr("from", "regex", "MAX@SALES"), True, 0},
		// text (MailManager "text operators")
		{"subject contains", text("subject", "contains", "rechnung"), True, 0},
		{"subject not_contains", text("subject", "not_contains", "angebot"), True, 0},
		{"subject starts_with", text("subject", "starts_with", "re:"), True, 0},
		{"subject ends_with", text("subject", "ends_with", "117"), True, 0},
		{"subject regex", text("subject", "regex", `rechnung \d{4}-\d+`), True, 0},
		{"subject equals", text("subject", "equals", "re: rechnung 2026-117"), True, 0},
		{"subject equals partial", text("subject", "equals", "rechnung"), False, 0},
		{"body contains", text("body", "contains", "freitag"), True, Unknown},
		{"body not_contains", text("body", "not_contains", "freitag"), False, Unknown},
		{"attachment ends_with", text("attachment_name", "ends_with", ".pdf"), True, Unknown},
		{"attachment inline ignored", text("attachment_name", "contains", "logo"), False, Unknown},
		// header
		{"header exists", header("List-Unsubscribe", "exists", ""), True, 0},
		{"header not_exists", header("List-Id", "not_exists", ""), True, 0},
		{"header lower-case name", header("list-unsubscribe", "contains", "UNSUB@"), True, 0},
		{"header equals", header("List-Unsubscribe", "equals", " <MAILTO:unsub@firma.de> "), True, 0},
		{"header regex", header("List-Unsubscribe", "regex", `^<mailto:[a-z]+@`), True, 0},
		{"synthesized Subject header", header("Subject", "contains", "rechnung"), True, 0},
		{"synthesized From header", header("From", "contains", "max muster"), True, 0},
		{"unstored header needs body", header("X-Spam-Flag", "exists", ""), False, Unknown},
		// flags, size
		{"has attachments", flag(mailapi.CondHasAttachments, true), True, 0},
		{"has no attachments", flag(mailapi.CondHasAttachments, false), False, 0},
		{"size lt", mailapi.RuleCondition{Kind: mailapi.CondSize, Op: "lt", KB: 100}, True, 0},
		{"size gt", mailapi.RuleCondition{Kind: mailapi.CondSize, Op: "gt", KB: 100}, False, 0},
		{"size gt small", mailapi.RuleCondition{Kind: mailapi.CondSize, Op: "gt", KB: 19}, True, 0},
		{"is reply (RE:)", flag(mailapi.CondIsReply, true), True, 0},
		{"is automated (List-Unsubscribe)", flag(mailapi.CondIsAutomated, true), True, 0},
		{"not automated", flag(mailapi.CondIsAutomated, false), False, 0},
		// received_time (Berlin: Wed 12:00)
		{"weekday window", mailapi.RuleCondition{Kind: mailapi.CondReceivedTime, Days: []int{1, 2, 3, 4, 5}, From: "08:00", To: "18:00"}, True, 0},
		{"weekend", mailapi.RuleCondition{Kind: mailapi.CondReceivedTime, Days: []int{0, 6}, From: "00:00", To: "23:59"}, False, 0},
		{"overnight window", mailapi.RuleCondition{Kind: mailapi.CondReceivedTime, Days: []int{3}, From: "22:00", To: "13:00"}, True, 0},
		{"overnight window outside", mailapi.RuleCondition{Kind: mailapi.CondReceivedTime, Days: []int{3}, From: "22:00", To: "06:00"}, False, 0},
		{"window edges inclusive", mailapi.RuleCondition{Kind: mailapi.CondReceivedTime, Days: []int{3}, From: "12:00", To: "12:00"}, True, 0},
		{"UTC hour would miss", mailapi.RuleCondition{Kind: mailapi.CondReceivedTime, Days: []int{3}, From: "11:00", To: "11:59"}, False, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pre := tc.pre
			if pre == 0 {
				pre = tc.want
			}
			if tc.pre == Unknown {
				pre = Unknown
			}
			if got := evalCond(t, tc.c, mmMessage(t, loc)); got != pre {
				t.Errorf("without body: got %v want %v", got, pre)
			}
			if got := evalCond(t, tc.c, withBody(mmMessage(t, loc))); got != tc.want {
				t.Errorf("with body: got %v want %v", got, tc.want)
			}
		})
	}
}

func TestUnstoredHeaderWithFullHeaders(t *testing.T) {
	in := mmMessage(t, time.UTC)
	in.SetBody(&mailapi.Content{Headers: map[string][]string{"X-Spam-Flag": {"YES"}}})
	if got := evalCond(t, header("x-spam-flag", "equals", "yes"), in); got != True {
		t.Errorf("full headers: %v", got)
	}
	if got := evalCond(t, header("X-Other", "exists", ""), in); got != False {
		t.Errorf("absent with full headers: %v", got)
	}
}

func TestAttachmentNameWithoutAttachmentsNeedsNoBody(t *testing.T) {
	in := mmMessage(t, time.UTC)
	in.HasAttachments = false
	if got := evalCond(t, text("attachment_name", "contains", "pdf"), in); got != False {
		t.Errorf("contains: %v", got)
	}
	if got := evalCond(t, text("attachment_name", "not_contains", "pdf"), in); got != True {
		t.Errorf("not_contains: %v", got)
	}
}

func TestReceivedTimeZonesAndMidnight(t *testing.T) {
	la, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	// 2026-10-21T03:30Z: Tue 20:30 in Los Angeles (PDT), Wed 12:30 in Tokyo, Wed 05:30 in Berlin.
	at := func(loc *time.Location) *Input {
		return NewInput(&mailapi.RuleMessage{ReceivedAt: "2026-10-21T03:30:00Z"}, loc)
	}
	day, hm := LocalDayAndTime(time.Date(2026, 10, 21, 3, 30, 0, 0, time.UTC), la)
	if day != 2 || hm != "20:30" {
		t.Errorf("LA: %d %s", day, hm)
	}
	cases := []struct {
		name string
		loc  *time.Location
		c    mailapi.RuleCondition
		want Tri
	}{
		{"LA evening Tue", la, mailapi.RuleCondition{Kind: mailapi.CondReceivedTime, Days: []int{2}, From: "18:00", To: "23:00"}, True},
		{"LA not Wed", la, mailapi.RuleCondition{Kind: mailapi.CondReceivedTime, Days: []int{3}, From: "00:00", To: "23:59"}, False},
		{"Tokyo Wed noon", tokyo, mailapi.RuleCondition{Kind: mailapi.CondReceivedTime, Days: []int{3}, From: "12:00", To: "13:00"}, True},
		{"Berlin overnight after midnight", berlin(t), mailapi.RuleCondition{Kind: mailapi.CondReceivedTime, Days: []int{3}, From: "22:00", To: "06:00"}, True},
		// The weekday is the message's local day, not the day the window opened.
		{"Berlin overnight day is local", berlin(t), mailapi.RuleCondition{Kind: mailapi.CondReceivedTime, Days: []int{2}, From: "22:00", To: "06:00"}, False},
		{"UTC early", time.UTC, mailapi.RuleCondition{Kind: mailapi.CondReceivedTime, Days: []int{3}, From: "23:00", To: "04:00"}, True},
		{"nil zone is UTC", nil, mailapi.RuleCondition{Kind: mailapi.CondReceivedTime, Days: []int{3}, From: "03:30", To: "03:30"}, True},
	}
	for _, tc := range cases {
		if got := evalCond(t, tc.c, at(tc.loc)); got != tc.want {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
	// No receive time at all: never matches.
	if got := evalCond(t, cases[0].c, NewInput(&mailapi.RuleMessage{}, la)); got != False {
		t.Errorf("no time: %v", got)
	}
	// Falls back to the Date header.
	in := NewInput(&mailapi.RuleMessage{Message: mailapi.Message{Date: "2026-10-21T03:30:00.000Z"}}, la)
	if got := evalCond(t, cases[0].c, in); got != True {
		t.Errorf("date fallback: %v", got)
	}
}

func TestIsReplyAndAutomated(t *testing.T) {
	cases := []struct {
		subject   string
		inReplyTo string
		headers   map[string][]string
		reply     bool
		auto      bool
	}{
		{"Re: hi", "", nil, true, false},
		{"  AW: Hallo", "", nil, true, false},
		{"Antw: x", "", nil, true, false},
		{"SV:x", "", nil, true, false},
		{"Fwd: hi", "", nil, false, false},
		{"Rechnung", "abc@x", nil, true, false},
		{"Rechnung", "", map[string][]string{"In-Reply-To": {"<a@b>"}}, true, false},
		{"Out of office", "", map[string][]string{"Auto-Submitted": {"auto-replied"}}, false, true},
		{"Normal", "", map[string][]string{"Auto-Submitted": {"no"}}, false, false},
		{"News", "", map[string][]string{"List-Id": {"<news.example.org>"}}, false, true},
		{"Bulk", "", map[string][]string{"Precedence": {"Bulk"}}, false, true},
		{"First class", "", map[string][]string{"Precedence": {"first-class"}}, false, false},
	}
	for _, c := range cases {
		in := NewInput(&mailapi.RuleMessage{Message: mailapi.Message{Subject: c.subject, InReplyTo: c.inReplyTo}, Headers: c.headers}, nil)
		if IsReply(in) != c.reply || IsAutomated(in) != c.auto {
			t.Errorf("%q: reply=%v auto=%v", c.subject, IsReply(in), IsAutomated(in))
		}
	}
}

func compile(t *testing.T, r *mailapi.Rule) *Compiled {
	t.Helper()
	r.Mode = mailapi.RuleModeLive
	if err := ValidateRule(r); err != nil {
		t.Fatal(err)
	}
	c, err := Compile(r)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMatchAllAnyAndExceptions(t *testing.T) {
	in := mmMessage(t, time.UTC)
	a := text("subject", "contains", "rechnung")
	b := text("subject", "contains", "angebot")
	if got := compile(t, &mailapi.Rule{Conditions: []mailapi.RuleCondition{a, b}}).Eval(in); got != False {
		t.Errorf("all: %v", got)
	}
	if got := compile(t, &mailapi.Rule{Match: "any", Conditions: []mailapi.RuleCondition{a, b}}).Eval(in); got != True {
		t.Errorf("any: %v", got)
	}
	if got := compile(t, &mailapi.Rule{Conditions: []mailapi.RuleCondition{a}, Exceptions: []mailapi.RuleCondition{flag(mailapi.CondIsReply, true)}}).Eval(in); got != False {
		t.Errorf("exception: %v", got)
	}
	if got := compile(t, &mailapi.Rule{Conditions: []mailapi.RuleCondition{a}, Exceptions: []mailapi.RuleCondition{b}}).Eval(in); got != True {
		t.Errorf("exception not matching: %v", got)
	}
	if got := compile(t, &mailapi.Rule{}).Eval(in); got != True {
		t.Errorf("no conditions: %v", got)
	}
	if got := compile(t, &mailapi.Rule{Exceptions: []mailapi.RuleCondition{a}}).Eval(in); got != False {
		t.Errorf("exceptions only: %v", got)
	}
}

func TestThreeValuedShortCircuit(t *testing.T) {
	in := mmMessage(t, time.UTC) // no body
	body := text("body", "contains", "freitag")
	yes := text("subject", "contains", "rechnung")
	no := text("subject", "contains", "angebot")
	cases := []struct {
		name string
		r    mailapi.Rule
		want Tri
		_    bool
	}{
		{"all: a false condition decides without the body", mailapi.Rule{Conditions: []mailapi.RuleCondition{body, no}}, False, false},
		{"all: true + body is unknown", mailapi.Rule{Conditions: []mailapi.RuleCondition{yes, body}}, Unknown, true},
		{"any: a true condition decides without the body", mailapi.Rule{Match: "any", Conditions: []mailapi.RuleCondition{body, yes}}, True, true},
		{"any: false + body is unknown", mailapi.Rule{Match: "any", Conditions: []mailapi.RuleCondition{no, body}}, Unknown, true},
		{"a matching exception decides", mailapi.Rule{Conditions: []mailapi.RuleCondition{body}, Exceptions: []mailapi.RuleCondition{yes}}, False, true},
		{"an undecided exception is unknown", mailapi.Rule{Conditions: []mailapi.RuleCondition{yes}, Exceptions: []mailapi.RuleCondition{body}}, Unknown, true},
		{"no body condition", mailapi.Rule{Conditions: []mailapi.RuleCondition{yes}}, True, false},
	}
	for _, c := range cases {
		cr := compile(t, &c.r)
		if got := cr.Eval(in); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
		if cr.NeedsBody != (c.name != "no body condition") {
			t.Errorf("%s: NeedsBody %v", c.name, cr.NeedsBody)
		}
	}
}

func valErr(t *testing.T, r mailapi.Rule) *ValidationError {
	t.Helper()
	if r.Mode == "" {
		r.Mode = mailapi.RuleModeLive
	}
	err := ValidateRule(&r)
	if err == nil {
		return nil
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("not a ValidationError: %v", err)
	}
	return ve
}

func TestValidation(t *testing.T) {
	redirect := mailapi.RuleStep{Type: mailapi.StepRedirect, To: []string{"work@example.org"}}
	cases := []struct {
		name string
		r    mailapi.Rule
		path string // "" = valid
	}{
		{"minimal redirect", mailapi.Rule{Conditions: []mailapi.RuleCondition{addr("from", "domain", "firma.de")}, Steps: []mailapi.RuleStep{redirect}}, ""},
		{"invalid regex", mailapi.Rule{Conditions: []mailapi.RuleCondition{text("subject", "regex", "([a-z")}}, "conditions.0.value"},
		{"invalid regex in exception", mailapi.Rule{Exceptions: []mailapi.RuleCondition{addr("from", "regex", "a(")}}, "exceptions.0.value"},
		{"backreference is not RE2", mailapi.Rule{Conditions: []mailapi.RuleCondition{text("subject", "regex", `(a)\1`)}}, "conditions.0.value"},
		{"header exists without value", mailapi.Rule{Conditions: []mailapi.RuleCondition{header("List-Id", "exists", "")}}, ""},
		{"header contains needs value", mailapi.Rule{Conditions: []mailapi.RuleCondition{header("List-Id", "contains", "")}}, "conditions.0.value"},
		{"header name", mailapi.Rule{Conditions: []mailapi.RuleCondition{header("Bad:Name", "exists", "")}}, "conditions.0.name"},
		{"empty value", mailapi.Rule{Conditions: []mailapi.RuleCondition{addr("from", "contains", "  ")}}, "conditions.0.value"},
		{"long value", mailapi.Rule{Conditions: []mailapi.RuleCondition{addr("from", "contains", strings.Repeat("x", 501))}}, "conditions.0.value"},
		{"unknown part", mailapi.Rule{Conditions: []mailapi.RuleCondition{addr("bcc", "contains", "x")}}, "conditions.0.part"},
		{"unknown op", mailapi.Rule{Conditions: []mailapi.RuleCondition{text("subject", "domain", "x")}}, "conditions.0.op"},
		{"unknown kind", mailapi.Rule{Conditions: []mailapi.RuleCondition{{Kind: "spf"}}}, "conditions.0.kind"},
		{"size", mailapi.Rule{Conditions: []mailapi.RuleCondition{{Kind: mailapi.CondSize, Op: "gt", KB: 0}}}, "conditions.0.kb"},
		{"time ok", mailapi.Rule{Conditions: []mailapi.RuleCondition{{Kind: mailapi.CondReceivedTime, Days: []int{1, 2, 3, 4, 5}, From: "08:00", To: "18:00"}}}, ""},
		{"time HH:MM", mailapi.Rule{Conditions: []mailapi.RuleCondition{{Kind: mailapi.CondReceivedTime, Days: []int{1}, From: "8:00", To: "18:00"}}}, "conditions.0.from"},
		{"time 24:00", mailapi.Rule{Conditions: []mailapi.RuleCondition{{Kind: mailapi.CondReceivedTime, Days: []int{1}, From: "08:00", To: "24:00"}}}, "conditions.0.to"},
		{"time no days", mailapi.Rule{Conditions: []mailapi.RuleCondition{{Kind: mailapi.CondReceivedTime, Days: []int{}, From: "08:00", To: "18:00"}}}, "conditions.0.days"},
		{"time bad day", mailapi.Rule{Conditions: []mailapi.RuleCondition{{Kind: mailapi.CondReceivedTime, Days: []int{7}, From: "08:00", To: "18:00"}}}, "conditions.0.days"},
		{"match", mailapi.Rule{Match: "some"}, "match"},
		{"mode", mailapi.Rule{Mode: "dry_run"}, "mode"},
		{"two terminal steps", mailapi.Rule{Steps: []mailapi.RuleStep{redirect, {Type: mailapi.StepDelete}}}, "steps"},
		{"capture and legacy move", mailapi.Rule{Actions: mailapi.RuleActions{MoveToFolderID: "fld_x"}, Steps: []mailapi.RuleStep{{Type: mailapi.StepCapture}}}, "steps"},
		{"legacy archive and delete", mailapi.Rule{Actions: mailapi.RuleActions{Archive: true}, Steps: []mailapi.RuleStep{{Type: mailapi.StepDelete}}}, "steps"},
		{"legacy archive+trash is one", mailapi.Rule{Actions: mailapi.RuleActions{Archive: true, Trash: true}}, ""},
		{"forward with capture", mailapi.Rule{Steps: []mailapi.RuleStep{{Type: mailapi.StepForward, To: []string{"a@example.org"}}, {Type: mailapi.StepCapture}}}, ""},
		{"read and unread", mailapi.Rule{Actions: mailapi.RuleActions{MarkRead: true}, Steps: []mailapi.RuleStep{{Type: mailapi.StepMarkUnread}}}, "steps.0"},
		{"flag and unflag", mailapi.Rule{Actions: mailapi.RuleActions{Flag: true}, Steps: []mailapi.RuleStep{{Type: mailapi.StepUnflag}}}, "steps.0"},
		{"bad email", mailapi.Rule{Steps: []mailapi.RuleStep{{Type: mailapi.StepRedirect, To: []string{"not-an-email"}}}}, "steps.0.to"},
		{"no recipients", mailapi.Rule{Steps: []mailapi.RuleStep{{Type: mailapi.StepForward}}}, "steps.0.to"},
		{"six recipients", mailapi.Rule{Steps: []mailapi.RuleStep{{Type: mailapi.StepRedirect, To: []string{"a@x.de", "b@x.de", "c@x.de", "d@x.de", "e@x.de", "f@x.de"}}}}, "steps.0.to"},
		{"reply text", mailapi.Rule{Steps: []mailapi.RuleStep{{Type: mailapi.StepReply, Text: " "}}}, "steps.0.text"},
		{"copy folder", mailapi.Rule{Steps: []mailapi.RuleStep{{Type: mailapi.StepCopy}}}, "steps.0.folderId"},
		{"webhook ftp", mailapi.Rule{Steps: []mailapi.RuleStep{{Type: mailapi.StepWebhook, URL: "ftp://example.org/x"}}}, "steps.0.url"},
		{"webhook https", mailapi.Rule{Steps: []mailapi.RuleStep{{Type: mailapi.StepWebhook, URL: "https://example.org/hook"}}}, ""},
		{"unknown step", mailapi.Rule{Steps: []mailapi.RuleStep{{Type: "run_script"}}}, "steps.0.type"},
		{"too many conditions", mailapi.Rule{Conditions: make([]mailapi.RuleCondition, 21)}, "conditions"},
	}
	for _, c := range cases {
		ve := valErr(t, c.r)
		switch {
		case c.path == "" && ve != nil:
			t.Errorf("%s: unexpected error %v", c.name, ve)
		case c.path != "" && ve == nil:
			t.Errorf("%s: expected an error at %s", c.name, c.path)
		case c.path != "" && ve.Path != c.path:
			t.Errorf("%s: error at %s (%s), want %s", c.name, ve.Path, ve.Message, c.path)
		}
	}
}

func TestNormalizeStepDefaults(t *testing.T) {
	r := mailapi.Rule{Mode: mailapi.RuleModeLive, Steps: []mailapi.RuleStep{{Type: mailapi.StepRedirect, To: []string{" Work@Example.org ", "work@example.org"}}}}
	if err := ValidateRule(&r); err != nil {
		t.Fatal(err)
	}
	st := r.Steps[0]
	if st.SubjectPrefix == nil || *st.SubjectPrefix != "[REDIR]" || len(st.To) != 1 || st.To[0] != "work@example.org" {
		t.Errorf("normalized: %+v", st)
	}
	if r.Match != "all" {
		t.Errorf("match default: %q", r.Match)
	}
}

func TestStepClassification(t *testing.T) {
	cases := []struct {
		s                          mailapi.RuleStep
		hubOnly, terminal, sending bool
		key                        string
	}{
		{mailapi.RuleStep{Type: mailapi.StepRedirect}, true, true, true, "redirect"},
		{mailapi.RuleStep{Type: mailapi.StepForward}, true, false, true, "forward"},
		{mailapi.RuleStep{Type: mailapi.StepReply}, true, false, true, "reply"},
		{mailapi.RuleStep{Type: mailapi.StepCapture}, true, true, false, "capture"},
		{mailapi.RuleStep{Type: mailapi.StepCopy}, true, false, false, "copy"},
		{mailapi.RuleStep{Type: mailapi.StepDelete}, false, true, false, "delete"},
		{mailapi.RuleStep{Type: mailapi.StepDelete, Permanent: true}, true, true, false, KeyDeletePermanent},
		{mailapi.RuleStep{Type: mailapi.StepMarkUnread}, false, false, false, "markUnread"},
		{mailapi.RuleStep{Type: mailapi.StepUnflag}, false, false, false, "unflag"},
		{mailapi.RuleStep{Type: mailapi.StepWebhook}, true, false, false, "webhook"},
		{mailapi.RuleStep{Type: mailapi.StepNotifyMessage}, true, false, false, "notifyMessage"},
	}
	for _, c := range cases {
		if IsHubOnly(c.s) != c.hubOnly || IsTerminal(c.s) != c.terminal || IsSending(c.s) != c.sending || StepKey(c.s) != c.key {
			t.Errorf("%+v: hubOnly=%v terminal=%v sending=%v key=%s", c.s, IsHubOnly(c.s), IsTerminal(c.s), IsSending(c.s), StepKey(c.s))
		}
	}
}

func TestConditionJSON(t *testing.T) {
	in := `[{"kind":"address","part":"from","op":"domain","value":"firma.de"},{"kind":"has_attachments","value":true},` +
		`{"kind":"is_reply","value":false},{"kind":"size","op":"gt","kb":100},` +
		`{"kind":"received_time","days":[1,5],"from":"08:00","to":"18:00"},{"kind":"header","op":"exists","name":"List-Id"}]`
	var cs []mailapi.RuleCondition
	if err := json.Unmarshal([]byte(in), &cs); err != nil {
		t.Fatal(err)
	}
	if cs[0].Value != "firma.de" || !cs[1].Flag || cs[2].Flag || cs[3].KB != 100 || len(cs[4].Days) != 2 || cs[5].Name != "List-Id" {
		t.Fatalf("decoded: %+v", cs)
	}
	out, _ := json.Marshal(cs)
	if string(out) != in {
		t.Errorf("round trip:\n%s\n%s", out, in)
	}
	var bad mailapi.RuleCondition
	if err := json.Unmarshal([]byte(`{"kind":"is_reply","value":"yes"}`), &bad); err == nil {
		t.Error("string value for a flag condition accepted")
	}
}

func TestSummaries(t *testing.T) {
	if s := SummarizeCondition(addr("from", "domain", "firma.de")); s != `From domain is "firma.de"` {
		t.Error(s)
	}
	if s := SummarizeCondition(mailapi.RuleCondition{Kind: mailapi.CondReceivedTime, Days: []int{5, 1}, From: "08:00", To: "18:00"}); s != "Received Mon, Fri 08:00–18:00" {
		t.Error(s)
	}
	if s := SummarizeStep(mailapi.RuleStep{Type: mailapi.StepRedirect, To: []string{"a@b.de"}}); s != "Redirect to a@b.de" {
		t.Error(s)
	}
	if s := SummarizeStep(mailapi.RuleStep{Type: mailapi.StepDelete, Permanent: true}); s != "Delete permanently" {
		t.Error(s)
	}
	if s := SummarizeStep(mailapi.RuleStep{Type: mailapi.StepWebhook, URL: "https://hooks.example.org/x?y"}); s != "Call webhook hooks.example.org" {
		t.Error(s)
	}
}

func TestRedirectFrom(t *testing.T) {
	ok := mailapi.RuleStep{Type: mailapi.StepRedirect, To: []string{"a@example.org"}, From: mailapi.RedirectFromOriginal}
	if err := ValidateStep("then[0]", ok); err != nil {
		t.Fatal(err)
	}
	bad := ok
	bad.From = "someone"
	if err := ValidateStep("then[0]", bad); err == nil {
		t.Fatal("an unknown sender was accepted")
	}
	if got := SummarizeStep(ok); got != "Redirect to a@example.org from the original sender" {
		t.Fatal(got)
	}
}
