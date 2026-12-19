package sieve

import (
	"strings"
	"testing"
	"time"
)

const userScript = "# My filters\r\nrequire [\"fileinto\", \"envelope\"]; # needed\r\nrequire \"imap4flags\";\r\n\r\nif header :contains \"list-id\" \"golang\" {\r\n  fileinto \"Lists/Go\";\r\n  stop;\r\n}\r\nif address :is \"from\" \"boss@x.de\" { fileinto :copy \"Work\"; }\r\n"

func TestInsertKeepsTheUserScript(t *testing.T) {
	s := Settings{Enabled: true, Start: time.Date(2027, 1, 2, 8, 0, 0, 0, time.UTC), Subject: "Away \"now\"", Message: "Back on Monday.\nAsk Anna."}
	block := Block(s, BlockOptions{Addresses: []string{"me@x.de", "alias@x.de"}, Dates: true, EOL: EOL(userScript)})
	out := Insert(userScript, block)
	wantHead := "# My filters\r\nrequire [\"fileinto\", \"envelope\"]; # needed\r\nrequire \"imap4flags\";\r\n" + BeginMarker
	if !strings.HasPrefix(out, wantHead) {
		t.Fatalf("block not after the requires:\n%s", out)
	}
	if !strings.Contains(out, `require ["vacation", "date", "relational"];`) ||
		!strings.Contains(out, `currentdate :zone "+0000" :value "ge" "iso8601" "2027-01-02T08:00:00"`) ||
		strings.Contains(out, `"le"`) ||
		!strings.Contains(out, `vacation :days 4 :subject "Away \"now\"" :addresses ["me@x.de", "alias@x.de"] "Back on Monday.`+"\r\n"+`Ask Anna.";`) {
		t.Fatalf("block:\n%s", out)
	}
	if Remove(out) != userScript {
		t.Fatalf("remove does not give back the user's script:\n%q", Remove(out))
	}
	got, ok := Read(out)
	if !ok || !got.Enabled || !got.Start.Equal(s.Start) || got.Message != s.Message || got.Subject != s.Subject {
		t.Fatalf("read: %+v %v", got, ok)
	}
	// Writing again replaces the block, it does not add a second one.
	s.Enabled = false
	out2 := Insert(out, Block(s, BlockOptions{Dates: true, EOL: "\r\n"}))
	if strings.Count(out2, BeginMarker) != 1 || strings.Contains(out2, "vacation :days") {
		t.Fatalf("second insert:\n%s", out2)
	}
	if got, _ := Read(out2); got.Enabled || got.Message != s.Message {
		t.Fatalf("read off: %+v", got)
	}
	if HasOtherVacation(out) {
		t.Fatal("own block counted as the user's vacation")
	}
	if !HasOtherVacation(userScript + "vacation \"x\";\r\n") {
		t.Fatal("user's vacation not seen")
	}
}

func TestBlockWithoutDates(t *testing.T) {
	s := Settings{Enabled: true, End: time.Date(2027, 1, 9, 0, 0, 0, 0, time.UTC), Message: "x"}
	on := Block(s, BlockOptions{Active: true, EOL: "\n"})
	if !strings.Contains(on, "require [\"vacation\"];\nvacation :days 4 \"x\";\n") || strings.Contains(on, "currentdate") {
		t.Fatalf("on:\n%s", on)
	}
	off := Block(s, BlockOptions{Active: false, EOL: "\n"})
	if strings.Contains(off, "vacation :days") || strings.Contains(off, "require") {
		t.Fatalf("off:\n%s", off)
	}
	// A new script: the block alone.
	if got := Insert("", on); got != on {
		t.Fatalf("new script: %q", got)
	}
	// A script without requires: the block goes first.
	if got := Insert("keep;\n", on); got != on+"keep;\n" {
		t.Fatalf("no requires: %q", got)
	}
	// A require and a command on one line.
	if got := Insert(`require "fileinto"; fileinto "X";`, on); !strings.HasPrefix(got, `require "fileinto"; `+"\r\n"+BeginMarker) && !strings.HasPrefix(got, `require "fileinto"; `+"\n"+BeginMarker) {
		t.Fatalf("same line: %q", got)
	}
}

func TestSummary(t *testing.T) {
	if got := Summary(userScript); got != "2 rules; files into Lists/Go, Work" {
		t.Fatalf("summary %q", got)
	}
	withOOO := Insert(userScript, Block(Settings{Enabled: true, Message: "x"}, BlockOptions{Active: true}))
	if got := Summary(withOOO); got != "2 rules; files into Lists/Go, Work; Postern's out-of-office" {
		t.Fatalf("summary with block %q", got)
	}
	if got := Summary("require \"reject\";\r\nif size :over 10M { reject text:\r\nToo big.\r\n.\r\n; }\r\nredirect \"a@b.c\";"); got != "1 rule; also reject, redirect" {
		t.Fatalf("summary %q", got)
	}
	if got := Summary("keep;"); got != "keep;" {
		t.Fatalf("summary %q", got)
	}
	if got := Summary(""); got != "Sieve script" {
		t.Fatalf("summary %q", got)
	}
}
