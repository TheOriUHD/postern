package rulematch

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
)

func TestAgeCondition(t *testing.T) {
	// Received 2026-10-21T10:00Z.
	now := time.Date(2026, 10, 31, 10, 0, 0, 0, time.UTC) // 10 days later
	for _, tc := range []struct {
		op, unit string
		count    int
		want     Tri
	}{
		{"older", "days", 7, True},
		{"older", "days", 10, False}, // exactly 10 days: not older
		{"older", "days", 11, False},
		{"newer", "days", 11, True},
		{"newer", "days", 10, True}, // exactly at the cutoff counts as newer
		{"newer", "hours", 48, False},
		{"older", "hours", 239, True},
		{"older", "weeks", 1, True},
		{"older", "weeks", 2, False},
		{"newer", "weeks", 2, True},
		{"older", "months", 1, False},
		{"newer", "months", 1, True},
	} {
		in := mmMessage(t, nil)
		in.Now = now
		got := evalCond(t, mailapi.RuleCondition{Kind: mailapi.CondAge, Op: tc.op, Count: tc.count, Unit: tc.unit}, in)
		if got != tc.want {
			t.Errorf("%s %d %s = %v, want %v", tc.op, tc.count, tc.unit, got, tc.want)
		}
	}
	// Months are calendar months.
	in := mmMessage(t, nil)
	in.Now = time.Date(2026, 11, 21, 10, 0, 1, 0, time.UTC)
	if got := evalCond(t, mailapi.RuleCondition{Kind: mailapi.CondAge, Op: "older", Count: 1, Unit: "months"}, in); got != True {
		t.Errorf("one month and a second: %v", got)
	}
	// No receive time: never matches.
	in = NewInput(&mailapi.RuleMessage{}, nil)
	in.Now = now
	if got := evalCond(t, mailapi.RuleCondition{Kind: mailapi.CondAge, Op: "newer", Count: 1, Unit: "days"}, in); got != False {
		t.Errorf("no time: %v", got)
	}
}

func TestDateRangeCondition(t *testing.T) {
	// 2026-10-21T23:30Z is the 22nd in Berlin.
	rm := &mailapi.RuleMessage{ReceivedAt: "2026-10-21T23:30:00Z"}
	for _, tc := range []struct {
		from, to string
		loc      *time.Location
		want     Tri
	}{
		{"2026-10-21", "2026-10-21", nil, True},
		{"2026-10-22", "", nil, False},
		{"2026-10-22", "", berlin(t), True},
		{"", "2026-10-21", berlin(t), False},
		{"", "2026-10-21", nil, True},
		{"2026-01-01", "2026-12-31", berlin(t), True},
		{"2026-10-23", "2026-12-31", nil, False},
	} {
		got := evalCond(t, mailapi.RuleCondition{Kind: mailapi.CondDateRange, From: tc.from, To: tc.to}, NewInput(rm, tc.loc))
		if got != tc.want {
			t.Errorf("%q–%q in %v = %v, want %v", tc.from, tc.to, tc.loc, got, tc.want)
		}
	}
}

func TestAgeAndDateValidation(t *testing.T) {
	bad := []struct {
		c    mailapi.RuleCondition
		path string
	}{
		{mailapi.RuleCondition{Kind: mailapi.CondAge, Op: "about", Count: 1, Unit: "days"}, "c.op"},
		{mailapi.RuleCondition{Kind: mailapi.CondAge, Op: "older", Count: 0, Unit: "days"}, "c.count"},
		{mailapi.RuleCondition{Kind: mailapi.CondAge, Op: "older", Count: 1001, Unit: "days"}, "c.count"},
		{mailapi.RuleCondition{Kind: mailapi.CondAge, Op: "older", Count: 3, Unit: "years"}, "c.unit"},
		{mailapi.RuleCondition{Kind: mailapi.CondDateRange}, "c"},
		{mailapi.RuleCondition{Kind: mailapi.CondDateRange, From: "21.10.2026"}, "c.from"},
		{mailapi.RuleCondition{Kind: mailapi.CondDateRange, To: "2026-13-01"}, "c.to"},
		{mailapi.RuleCondition{Kind: mailapi.CondDateRange, From: "2026-10-02", To: "2026-10-01"}, "c.to"},
	}
	for _, tc := range bad {
		err := ValidateCondition("c", tc.c)
		ve, ok := err.(*ValidationError)
		if !ok || ve.Path != tc.path {
			t.Errorf("%+v: got %v, want path %s", tc.c, err, tc.path)
		}
	}
}

func TestOlderRefusedOnArrivalRules(t *testing.T) {
	older := mailapi.RuleCondition{Kind: mailapi.CondAge, Op: "older", Count: 30, Unit: "days"}
	for trig, ok := range map[string]bool{"": false, mailapi.TriggerNewMail: false, mailapi.TriggerSend: false,
		mailapi.TriggerPeriodic: true, mailapi.TriggerManual: true} {
		r := &mailapi.Rule{Mode: mailapi.RuleModeLive, Trigger: trig, Conditions: []mailapi.RuleCondition{older}}
		err := ValidateRule(r)
		if (err == nil) != ok {
			t.Errorf("trigger %q: err = %v", trig, err)
		}
		if err != nil && !strings.Contains(err.Error(), "periodic") {
			t.Errorf("message: %v", err)
		}
	}
	// "newer" is fine everywhere; "older" as an exception too.
	r := &mailapi.Rule{Mode: mailapi.RuleModeLive, Conditions: []mailapi.RuleCondition{{Kind: mailapi.CondAge, Op: "newer", Count: 1, Unit: "days"}},
		Exceptions: []mailapi.RuleCondition{older}}
	if err := ValidateRule(r); err != nil {
		t.Fatal(err)
	}
}

func TestAgeJSONAndSummary(t *testing.T) {
	var c mailapi.RuleCondition
	if err := json.Unmarshal([]byte(`{"kind":"age","op":"older","count":7,"unit":"days"}`), &c); err != nil {
		t.Fatal(err)
	}
	if c.Count != 7 || c.Unit != "days" || c.Op != "older" {
		t.Fatalf("%+v", c)
	}
	b, _ := json.Marshal(c)
	if string(b) != `{"kind":"age","op":"older","count":7,"unit":"days"}` {
		t.Errorf("json %s", b)
	}
	var d mailapi.RuleCondition
	_ = json.Unmarshal([]byte(`{"kind":"date_range","from":"2026-01-01"}`), &d)
	b, _ = json.Marshal(d)
	if string(b) != `{"kind":"date_range","from":"2026-01-01"}` {
		t.Errorf("json %s", b)
	}
	for c, want := range map[*mailapi.RuleCondition]string{
		&c: "Older than 7 days",
		{Kind: mailapi.CondAge, Op: "newer", Count: 1, Unit: "weeks"}: "Newer than 1 week",
		&d: "Received on or after 2026-01-01",
		{Kind: mailapi.CondDateRange, To: "2026-02-01"}:                     "Received on or before 2026-02-01",
		{Kind: mailapi.CondDateRange, From: "2026-01-01", To: "2026-02-01"}: "Received 2026-01-01 – 2026-02-01",
	} {
		if got := SummarizeCondition(*c); got != want {
			t.Errorf("summary %q, want %q", got, want)
		}
	}
}
