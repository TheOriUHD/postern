package imap

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"

	"postern/hub/internal/provider"
)

// csProxy sits between the adapter and devmail and emulates CONDSTORE
// (RFC 7162), which go-imap's server does not implement: it advertises the
// capability, strips CONDSTORE syntax from commands, injects HIGHESTMODSEQ
// and MODSEQ data, and filters CHANGEDSINCE fetches using modseqs the test
// assigns with bump().
type csProxy struct {
	upstream string
	ln       net.Listener

	mu      sync.Mutex
	highest uint64
	changed map[uint32]uint64 // INBOX uid -> modseq of last change
	fetches int               // CHANGEDSINCE fetches seen
}

func newCSProxy(t *testing.T, upstream string) *csProxy {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &csProxy{upstream: upstream, ln: ln, highest: 100, changed: map[uint32]uint64{}}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go p.serve(c)
		}
	}()
	return p
}

func (p *csProxy) bump(uids ...uint32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.highest++
	for _, u := range uids {
		p.changed[u] = p.highest
	}
}

type pending struct {
	selectCS     bool
	changedSince uint64
	addModSeq    bool
}

var (
	reChangedSince = regexp.MustCompile(`\s*\(CHANGEDSINCE (\d+)\)\s*$`)
	reModSeqItem   = regexp.MustCompile(`(^|[ (])MODSEQ([ )])`)
	reLit          = regexp.MustCompile(`\{(\d+)\+?\}\r\n$`)
	reRespUID      = regexp.MustCompile(`\bUID (\d+)`)
)

// readUnit reads a line plus any literals it announces.
func readUnit(r *bufio.Reader) ([]string, [][]byte, error) {
	var segs []string
	var lits [][]byte
	for {
		l, err := r.ReadString('\n')
		if err != nil {
			return nil, nil, err
		}
		segs = append(segs, l)
		m := reLit.FindStringSubmatch(l)
		if m == nil {
			return segs, lits, nil
		}
		n, _ := strconv.Atoi(m[1])
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return nil, nil, err
		}
		lits = append(lits, b)
	}
}

func joinUnit(segs []string, lits [][]byte) []byte {
	var b []byte
	for i, s := range segs {
		b = append(b, s...)
		if i < len(lits) {
			b = append(b, lits[i]...)
		}
	}
	return b
}

func (p *csProxy) serve(client net.Conn) {
	defer client.Close()
	up, err := net.Dial("tcp", p.upstream)
	if err != nil {
		return
	}
	defer up.Close()
	var mu sync.Mutex
	tags := map[string]pending{}
	var current pending // fetch mode of the command in flight

	go func() { // client -> server
		r := bufio.NewReader(client)
		for {
			segs, lits, err := readUnit(r)
			if err != nil {
				_ = up.Close()
				return
			}
			line := segs[0]
			tag, rest, _ := strings.Cut(line, " ")
			upper := strings.ToUpper(rest)
			var pd pending
			switch {
			case (strings.HasPrefix(upper, "SELECT ") || strings.HasPrefix(upper, "EXAMINE ")) && strings.Contains(upper, "(CONDSTORE)"):
				line = strings.Replace(line, " (CONDSTORE)", "", 1)
				pd.selectCS = true
			case strings.HasPrefix(upper, "UID FETCH ") || strings.HasPrefix(upper, "FETCH "):
				body := strings.TrimRight(line, "\r\n")
				if m := reChangedSince.FindStringSubmatch(body); m != nil {
					pd.changedSince, _ = strconv.ParseUint(m[1], 10, 64)
					body = reChangedSince.ReplaceAllString(body, "")
				}
				if reModSeqItem.MatchString(body) {
					pd.addModSeq = true
					body = reModSeqItem.ReplaceAllString(body, "$1$2")
					body = strings.NewReplacer("( ", "(", " )", ")", "  ", " ").Replace(body)
				}
				line = body + "\r\n"
			case strings.Contains(upper, "HIGHESTMODSEQ"):
				line = strings.Replace(strings.Replace(line, " HIGHESTMODSEQ", "", -1), "HIGHESTMODSEQ ", "", -1)
			}
			segs[0] = line
			mu.Lock()
			tags[tag] = pd
			if pd.addModSeq || pd.changedSince != 0 {
				current = pd
			}
			mu.Unlock()
			if _, err := up.Write(joinUnit(segs, lits)); err != nil {
				return
			}
		}
	}()

	r := bufio.NewReader(up) // server -> client
	for {
		segs, lits, err := readUnit(r)
		if err != nil {
			return
		}
		line := segs[0]
		switch {
		case strings.HasPrefix(line, "* CAPABILITY "):
			segs[0] = strings.TrimRight(line, "\r\n") + " CONDSTORE\r\n"
		case strings.Contains(line, "[CAPABILITY "):
			i := strings.Index(line, "[CAPABILITY ")
			j := strings.Index(line[i:], "]")
			segs[0] = line[:i+j] + " CONDSTORE" + line[i+j:]
		case strings.HasPrefix(line, "* ") && strings.Contains(line, " FETCH ("):
			mu.Lock()
			pd := current
			mu.Unlock()
			uid := uint32(0)
			if m := reRespUID.FindStringSubmatch(line); m != nil {
				v, _ := strconv.ParseUint(m[1], 10, 32)
				uid = uint32(v)
			}
			p.mu.Lock()
			ms, ok := p.changed[uid]
			if !ok {
				ms = 1
			}
			p.mu.Unlock()
			if pd.changedSince != 0 && ms <= pd.changedSince {
				continue // filtered out by CHANGEDSINCE
			}
			if pd.addModSeq || pd.changedSince != 0 {
				segs[0] = strings.Replace(line, " FETCH (", fmt.Sprintf(" FETCH (MODSEQ (%d) ", ms), 1)
			}
		case !strings.HasPrefix(line, "*") && !strings.HasPrefix(line, "+"):
			tag, _, _ := strings.Cut(line, " ")
			mu.Lock()
			pd := tags[tag]
			delete(tags, tag)
			if pd.addModSeq || pd.changedSince != 0 {
				if pd.changedSince != 0 {
					p.mu.Lock()
					p.fetches++
					p.mu.Unlock()
				}
				current = pending{}
			}
			mu.Unlock()
			if pd.selectCS && strings.Contains(strings.ToUpper(line), " OK") {
				p.mu.Lock()
				h := p.highest
				p.mu.Unlock()
				if _, err := fmt.Fprintf(client, "* OK [HIGHESTMODSEQ %d] Highest\r\n", h); err != nil {
					return
				}
			}
		}
		if _, err := client.Write(joinUnit(segs, lits)); err != nil {
			return
		}
	}
}

func TestCondstoreFlagChangesAndExpunges(t *testing.T) {
	e := newEnv(t, envOpts{})
	var uids []goimap.UID
	for i := 0; i < 80; i++ {
		uids = append(uids, e.add("INBOX", "cs", e.clock.Now().Add(-time.Duration(80-i)*time.Hour)))
	}
	p := newCSProxy(t, e.imapAddr)
	a := e.adapter(func(c *provider.Config) {
		h, port := hostPort(t, p.ln.Addr().String())
		c.IMAP.Host, c.IMAP.Port = h, port
	})
	sink := &recSink{}
	state := syncAll(t, a, nil, sink, provider.SyncOptions{BatchSize: 30})
	if !a.condstore() {
		t.Fatal("CONDSTORE not detected through the proxy")
	}
	if n := len(upserts(sink.take())); n != 80 {
		t.Fatalf("initial sync upserted %d", n)
	}
	st, _ := parseState(state)
	if st.Folders["INBOX"].HighestModSeq == 0 {
		t.Fatal("HIGHESTMODSEQ not stored")
	}

	// One flag change: exactly one FlagUpdate (no bucket superset).
	e.mbox("INBOX").SetFlags(uids[10], goimap.StoreFlagsAdd, goimap.FlagFlagged)
	p.bump(uint32(uids[10]))
	state = syncAll(t, a, state, sink, provider.SyncOptions{})
	ups := flagsOf(sink.take())
	if len(ups) != 1 || uidOf(t, ups[0].Ref) != uids[10] || !ups[0].Flagged {
		t.Fatalf("condstore flag updates = %+v", ups)
	}
	if p.fetches == 0 {
		t.Fatal("no CHANGEDSINCE fetch issued")
	}

	// Nothing changed: no FETCH CHANGEDSINCE because HIGHESTMODSEQ is equal.
	before := p.fetches
	state = syncAll(t, a, state, sink, provider.SyncOptions{})
	if cs := sink.take(); len(flagsOf(cs)) != 0 || p.fetches != before {
		t.Errorf("idle condstore sync did work: %d updates, %d fetches", len(flagsOf(cs)), p.fetches-before)
	}

	// Expunge is found through the EXISTS mismatch.
	e.mbox("INBOX").ExpungeUIDs(uids[20])
	p.bump()
	syncAll(t, a, state, sink, provider.SyncOptions{})
	del := deletes(sink.take())
	if len(del) != 1 || uidOf(t, del[0]) != uids[20] {
		t.Fatalf("deletes = %v", del)
	}
}

// SY-03: expunges while a large influx is fetched over several steps can
// leave EXISTS equal to the expected count in that step (8 of 10 new
// messages fetched, 2 expunged). The UID comparison runs whenever new mail
// arrived, so the expunges are reported in the same step.
func TestCondstoreExpungeHiddenByNewMail(t *testing.T) {
	e := newEnv(t, envOpts{})
	var uids []goimap.UID
	for i := 0; i < 10; i++ {
		uids = append(uids, e.add("INBOX", "cs", e.clock.Now().Add(-time.Duration(10-i)*time.Hour)))
	}
	p := newCSProxy(t, e.imapAddr)
	a := e.adapter(func(c *provider.Config) {
		h, port := hostPort(t, p.ln.Addr().String())
		c.IMAP.Host, c.IMAP.Port = h, port
	})
	sink := &recSink{}
	state := syncAll(t, a, nil, sink, provider.SyncOptions{BatchSize: 1})
	if !a.condstore() {
		t.Fatal("CONDSTORE not detected through the proxy")
	}
	sink.take()

	e.mbox("INBOX").ExpungeUIDs(uids[3], uids[4])
	for i := 0; i < 10; i++ {
		e.add("INBOX", "new", e.clock.Now())
	}
	p.bump()
	res, err := a.Sync(context.Background(), state, sink, provider.SyncOptions{BatchSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	evs := sink.take()
	if n := len(upserts(evs)); n != 8 || !res.More {
		t.Fatalf("influx step: %d upserts, more=%v", n, res.More)
	}
	if del := deletes(evs); len(del) != 2 {
		t.Fatalf("expunges hidden by the influx not reported in the same step: deletes = %v", del)
	}
}

// SY-02: a folder listed from scratch (first sync, user resync) reports a
// Relist for that folder once its whole-history backfill ends; a
// date-bounded backfill does not.
func TestFreshFolderReportsRelist(t *testing.T) {
	e := newEnv(t, envOpts{})
	for i := 0; i < 5; i++ {
		e.add("INBOX", "r", e.clock.Now().Add(-time.Duration(i+1)*time.Hour))
	}
	a := e.adapter()
	t0 := e.clock.Now()
	var state []byte
	var got []provider.Relist
	for i := 0; i < 50; i++ {
		res, err := a.Sync(context.Background(), state, &recSink{}, provider.SyncOptions{BatchSize: 2, StartedAt: t0.Add(time.Duration(i) * time.Second)})
		if err != nil {
			t.Fatal(err)
		}
		if res.More && len(res.Relisted) > 0 {
			for _, r := range res.Relisted {
				if r.Folders[0] == "INBOX" {
					t.Fatal("INBOX relist reported before its backfill ended")
				}
			}
		}
		got = append(got, res.Relisted...)
		state = res.State
		if !res.More {
			break
		}
	}
	found := false
	for _, r := range got {
		if len(r.Folders) == 1 && r.Folders[0] == "INBOX" {
			found = true
			if !r.Since.Equal(t0) {
				t.Fatalf("INBOX relist since %v, want %v", r.Since, t0)
			}
		}
	}
	if !found {
		t.Fatalf("no INBOX relist: %+v", got)
	}

	// Bounded window: no report.
	b := e.adapter()
	res, err := b.Sync(context.Background(), nil, &recSink{}, provider.SyncOptions{StartedAt: t0, BackfillBefore: t0.Add(-48 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res.Relisted {
		if r.Folders[0] == "INBOX" { // empty folders are complete either way
			t.Fatalf("bounded backfill reported %+v", r)
		}
	}
}
