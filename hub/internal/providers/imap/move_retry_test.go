package imap

import (
	"bufio"
	"context"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"postern/hub/internal/provider"
)

// cutOnStore forwards to addr and cuts the connection once, when the client
// sends the first STORE (that is: after COPY was answered).
func cutOnStore(t *testing.T, addr string) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var dropped atomic.Bool
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s, err := net.Dial("tcp", addr)
			if err != nil {
				_ = c.Close()
				return
			}
			go func() { _, _ = io.Copy(c, s); _ = c.Close() }()
			go func() {
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						_ = s.Close()
						return
					}
					if strings.Contains(line, "STORE") && dropped.CompareAndSwap(false, true) {
						_ = c.Close()
						_ = s.Close()
						return
					}
					if _, err := io.WriteString(s, line); err != nil {
						return
					}
				}
			}()
		}
	}()
	return ln.Addr().String()
}

// A server without MOVE: the answer to COPY arrived, the delete of the source
// didn't. The repeated move must not copy again.
func TestRetriedMoveWithoutMOVEDoesNotDuplicate(t *testing.T) {
	for name, caps := range map[string]goimap.CapSet{
		"UIDPLUS": capsWithout(goimap.CapMove),
		"plain":   capsWithout(goimap.CapMove, goimap.CapUIDPlus),
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, envOpts{caps: caps})
			e.add("INBOX", "one", e.clock.Now())
			e.mbox("INBOX").Append([]byte("From: a@example.org\r\nSubject: no id\r\n\r\nx\r\n"), nil, e.clock.Now())
			refs := refsIn(t, e.adapter(), "INBOX")
			e.imapAddr = cutOnStore(t, e.imapAddr)
			a := e.adapter()
			op := provider.Operation{Kind: provider.OpMove, Refs: refs, TargetFolderRemoteID: "Archive"}
			_, err := a.Apply(context.Background(), op)
			if err == nil || provider.IsPermanent(err) {
				t.Fatalf("first attempt: want a retryable error, got %v", err)
			}
			op.Retry = true // as the Hub marks a repeated operation
			res, err := a.Apply(context.Background(), op)
			if err != nil {
				t.Fatal(err)
			}
			if n, left := e.mbox("Archive").Len(), e.mbox("INBOX").Len(); n != 2 || left != 0 {
				t.Errorf("Archive holds %d of 2 messages, Inbox %d", n, left)
			}
			if name == "UIDPLUS" && len(res.Moved) != 2 {
				t.Errorf("Moved = %v", res.Moved)
			}
		})
	}
}
