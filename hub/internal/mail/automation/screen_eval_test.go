package automation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"postern/hub/internal/core"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/phish"
	"postern/hub/internal/mail/sanitize"
)

type evalMail struct {
	ID, Name, Email, ReplyTo, Subject, Text string
	Scam                                    int
	First                                   bool
	Links                                   [][2]string
}

// countingTransport adds up the tokens the provider bills.
type countingTransport struct {
	mu      sync.Mutex
	in, out int
	fails   []string
}

func (c *countingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	res.Body = io.NopCloser(bytes.NewReader(b))
	var u struct {
		Usage struct {
			In  int `json:"input_tokens"`
			Out int `json:"output_tokens"`
		} `json:"usage"`
		Error struct{ Type, Message string } `json:"error"`
	}
	_ = json.Unmarshal(b, &u)
	c.mu.Lock()
	c.in, c.out = c.in+u.Usage.In, c.out+u.Usage.Out
	if res.StatusCode != 200 {
		c.fails = append(c.fails, fmt.Sprintf("%d %s: %s", res.StatusCode, u.Error.Type, u.Error.Message))
	}
	c.mu.Unlock()
	return res, nil
}

// evalCorpus returns the invented mails and what the Hub's own checks say about each.
func evalCorpus(t *testing.T, h *harness, file string) ([]evalMail, map[string]string) {
	b, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var list []evalMail
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	own := map[string]string{}
	for _, m := range list {
		from := mailapi.Address{Name: m.Name, Email: m.Email}
		in := phish.Input{From: from, FirstTime: m.First}
		var reply []core.Address
		if m.ReplyTo != "" {
			reply = []core.Address{{Email: m.ReplyTo}}
			in.ReplyTo = reply
		}
		body := "<p>" + strings.ReplaceAll(html.EscapeString(m.Text), "\n", "<br>") + "</p>"
		for _, l := range m.Links {
			in.Links = append(in.Links, phish.Link{Text: l[0], Href: l[1]})
			body += `<p><a href="` + html.EscapeString(l[1]) + `">` + html.EscapeString(l[0]) + `</a></p>`
		}
		ws := phish.Check(in)
		own[m.ID] = phish.Risk(ws)
		h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: m.ID, ThreadID: "thr_" + m.ID, MailboxID: "mbx_work", From: from,
			ReplyTo: reply, Subject: m.Subject, Warnings: ws, Date: "2026-12-25T10:00:00.000Z"}, Text: m.Text, HTML: body})
	}
	return list, own
}

// The Hub's own checks on the same mails: no genuine one may get a mark.
func TestScreenCorpusOwnChecks(t *testing.T) {
	list, own := evalCorpus(t, newHarness(t, false), "screening.json")
	hard, ownHard := evalCorpus(t, newHarness(t, false), "screening_hard.json")
	for _, m := range hard {
		if m.Scam == 0 && ownHard[m.ID] != "" {
			t.Errorf("%s: genuine mail marked %s", m.ID, ownHard[m.ID])
		}
	}
	found := 0
	for _, m := range list {
		if m.Scam == 0 && own[m.ID] != "" {
			t.Errorf("%s: genuine mail marked %s", m.ID, own[m.ID])
		}
		if m.Scam == 1 && own[m.ID] != "" {
			found++
		} else if m.Scam == 1 {
			t.Logf("not found without AI: %s", m.ID)
		}
	}
	t.Logf("found %d scams", found)
	if found < 11 {
		t.Errorf("found only %d scams", found)
	}
}

// TestScreenEval measures models on the invented mails in testdata. It costs
// money, so it only runs when asked:
//
// POSTERN_EVAL_SET=screening_hard.json picks the harder mails.
//
//	POSTERN_EVAL_KEY_FILE=~/key POSTERN_EVAL_MODELS=claude-sonnet-5-6,claude-opus-5-6 go test -run TestScreenEval -v
func TestScreenEval(t *testing.T) {
	file := os.Getenv("POSTERN_EVAL_KEY_FILE")
	if file == "" {
		t.Skip("POSTERN_EVAL_KEY_FILE is not set")
	}
	key, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, false)
	if os.Getenv("POSTERN_EVAL_LANG") == "de" {
		h.env.Deps.Settings = germanSettings{}
	}
	corpus := os.Getenv("POSTERN_EVAL_SET")
	if corpus == "" {
		corpus = "screening.json"
	}
	list, own := evalCorpus(t, h, corpus)
	for _, model := range strings.Split(os.Getenv("POSTERN_EVAL_MODELS"), ",") {
		ct := &countingTransport{}
		h.svc.aiClient = &http.Client{Timeout: 90 * time.Second, Transport: ct}
		if c := h.do(user1, "PUT", "/api/v1/ai/config", map[string]any{"provider": "anthropic", "model": model, "apiKey": strings.TrimSpace(string(key))}, nil); c != 200 {
			t.Fatal("config", c)
		}
		type result struct {
			m    evalMail
			c    *mailapi.AICheck
			err  error
			took time.Duration
		}
		out := make([]result, len(list))
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for i, m := range list {
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				text, _, err := h.svc.screenText(context.Background(), user1, m.ID)
				at := time.Now()
				var c *mailapi.AICheck
				if err == nil {
					c, err = h.svc.askScreen(context.Background(), user1, text)
				}
				out[i] = result{m, c, err, time.Since(at)}
			}()
		}
		wg.Wait()
		var caught, scams, falseMarks, genuine, spam, wrongSpam, errs int
		var times []time.Duration
		for _, r := range out {
			if r.err != nil {
				errs++
				t.Logf("%s ERROR %s: %v", model, r.m.ID, r.err)
				continue
			}
			times = append(times, r.took)
			marked := r.c.Verdict != "legit"
			toSpam := r.c.Score >= screenSpamScore
			if r.m.Scam == 1 {
				scams++
				caught += b2i(marked)
				spam += b2i(toSpam)
			} else {
				genuine++
				falseMarks += b2i(marked)
				wrongSpam += b2i(toSpam)
			}
			flag := "  "
			if marked != (r.m.Scam == 1) {
				flag = "✗ "
			}
			t.Logf("%s%-18s %-16s scam=%d score=%3d own=%-10q %s", flag, model, r.m.ID, r.m.Scam, r.c.Score, own[r.m.ID], r.c.Reason)
		}
		sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
		med, slow := time.Duration(0), time.Duration(0)
		if n := len(times); n > 0 {
			med, slow = times[n/2], times[n-1]
		}
		t.Logf("SUMMARY %s: scams found %d/%d (to Spam %d), genuine marked %d/%d (to Spam %d), errors %d, median %.1fs, slowest %.1fs, tokens in %d out %d, http errors %v",
			model, caught, scams, spam, falseMarks, genuine, wrongSpam, errs, med.Seconds(), slow.Seconds(), ct.in, ct.out, ct.fails)
	}
}

// TestScreenMailbox rates mail exported to POSTERN_EVAL_MAILBOX (a private
// file outside the repository) with one model and writes the answers next to it.
func TestScreenMailbox(t *testing.T) {
	file, model := os.Getenv("POSTERN_EVAL_MAILBOX"), os.Getenv("POSTERN_EVAL_MODELS")
	if file == "" {
		t.Skip("POSTERN_EVAL_MAILBOX is not set")
	}
	key, err := os.ReadFile(os.Getenv("POSTERN_EVAL_KEY_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var mails []struct {
		ID, Subject, Text, HTML string
		From                    mailapi.Address `json:"from_"`
		ReplyTo                 []mailapi.Address
		Warnings                []mailapi.SecurityWarning
		Attachments             []mailapi.Attachment
	}
	if err := json.Unmarshal(b, &mails); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, false)
	h.env.Deps.Settings = germanSettings{}
	ct := &countingTransport{}
	h.svc.aiClient = &http.Client{Timeout: 90 * time.Second, Transport: ct}
	if c := h.do(user1, "PUT", "/api/v1/ai/config", map[string]any{"provider": "anthropic", "model": model, "apiKey": strings.TrimSpace(string(key))}, nil); c != 200 {
		t.Fatal("config", c)
	}
	type answer struct {
		ID, Own, Err string
		Kinds        []string
		Check        *mailapi.AICheck
		Seconds      float64
	}
	out := make([]answer, len(mails))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, m := range mails {
		first := false
		ws := append([]mailapi.SecurityWarning{}, m.Warnings...)
		for _, w := range ws {
			first = first || w.Kind == phish.KindFirstTimeSender
		}
		for _, w := range phish.Check(phish.Input{From: m.From, ReplyTo: m.ReplyTo, FirstTime: first}) {
			if w.Kind == phish.KindBrand || w.Kind == phish.KindSuspiciousDomain {
				ws = append(ws, w)
			}
		}
		var links []phish.Link
		for _, l := range sanitize.HTML(m.HTML, sanitize.Options{}).Links {
			links = append(links, phish.Link{Text: l.Text, Href: l.Href})
		}
		for _, w := range phish.CheckLinks(links) {
			if w.Kind == phish.KindSuspiciousLink {
				ws = append(ws, w)
			}
		}
		a := answer{ID: m.ID, Own: phish.Risk(ws)}
		for _, w := range ws {
			a.Kinds = append(a.Kinds, w.Kind)
		}
		h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{ID: m.ID, ThreadID: "thr_" + m.ID, MailboxID: "mbx_work", From: m.From,
			ReplyTo: m.ReplyTo, Subject: m.Subject, Warnings: ws, Attachments: m.Attachments}, Text: m.Text, HTML: m.HTML})
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			text, _, err := h.svc.screenText(context.Background(), user1, m.ID)
			at := time.Now()
			for try := 0; err == nil && try < 5; try++ {
				if a.Check, err = h.svc.askScreen(context.Background(), user1, text); err == nil {
					break
				}
				a.Err, err = err.Error(), nil
				time.Sleep(time.Duration(try+1) * 4 * time.Second)
			}
			if a.Check != nil {
				a.Err = ""
			}
			a.Seconds = time.Since(at).Seconds()
			out[i] = a
		}()
	}
	wg.Wait()
	res, _ := json.Marshal(map[string]any{"model": model, "answers": out, "in": ct.in, "out": ct.out, "http": ct.fails})
	if err := os.WriteFile(file+"."+model+".result", res, 0o600); err != nil {
		t.Fatal(err)
	}
}

type germanSettings struct{}

func (germanSettings) AccountSetting(_ context.Context, _, key string, dst any) (bool, error) {
	if s, ok := dst.(*string); ok && key == "language" {
		*s = "de"
		return true, nil
	}
	return false, nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestMaskPath(t *testing.T) {
	for in, want := range map[string]string{
		"/de/privatkunden/pakete-empfangen/verfolgen.html": "/de/privatkunden/pakete-empfangen/verfolgen.html",
		"/reset/9f86d081884c7d659a2feaa0c55ad015":          "/reset/…",
		"/login": "/login",
	} {
		if got := maskPath(in); got != want {
			t.Errorf("%s → %s", in, got)
		}
	}
}
