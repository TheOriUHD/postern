package imap

import (
	"context"
	"fmt"
	"sort"
	"strings"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"postern/hub/internal/provider"
)

// fetchMessages fetches metadata for uids (any order) in the selected
// folder and enriches it with a text preview, the raw message for small
// recent mail, and Gmail thread ids. The result is ordered newest first
// (highest UID first). Missing UIDs (expunged meanwhile) are skipped.
func (a *Adapter) fetchMessages(ctx context.Context, c *imapclient.Client, folder string, uv uint32, uids []goimap.UID, isNew bool) (msgs []provider.Message, deleted []*imapclient.FetchMessageBuffer, err error) {
	if len(uids) == 0 {
		return nil, nil, nil
	}
	set := goimap.UIDSetNum(uids...)
	bufs, err := c.Fetch(set, a.metaFetchOptions()).Collect()
	if err != nil {
		// The parser gave up on a response, which ends the connection. Ask for the
		// plain headers from the next attempt on, so one odd message can't keep the
		// whole mailbox from syncing.
		if isParseError(err) && !a.plain.Swap(true) {
			a.log.Warn("imap: the server sent a message summary that can't be read; using the message headers instead", "folder", folder, "err", err)
		}
		return nil, nil, mapError(err)
	}
	want := make(map[goimap.UID]bool, len(uids))
	for _, u := range uids {
		want[u] = true
	}
	sort.Slice(bufs, func(i, j int) bool { return bufs[i].UID > bufs[j].UID })
	msgs = make([]provider.Message, 0, len(bufs))
	byUID := map[goimap.UID]int{}
	var rawUIDs []goimap.UID
	previews := map[string][]goimap.UID{} // part path -> uids
	parts := map[goimap.UID]*previewPart{}
	now := a.now()
	for _, b := range bufs {
		if b.UID == 0 || !want[b.UID] {
			continue
		}
		if parseFlags(b.Flags).deleted {
			deleted = append(deleted, b)
			continue
		}
		m := a.toMessage(folder, uv, b)
		byUID[b.UID] = len(msgs)
		msgs = append(msgs, m)
		switch {
		case isNew && b.RFC822Size > 0 && b.RFC822Size <= rawMaxNew,
			!isNew && b.RFC822Size > 0 && b.RFC822Size <= rawMaxRecent && now.Sub(b.InternalDate) <= rawRecentWindow:
			rawUIDs = append(rawUIDs, b.UID)
		case b.BodyStructure != nil:
			if p := findPreviewPart(b.BodyStructure); p != nil {
				k := pathKey(p.path)
				previews[k] = append(previews[k], b.UID)
				parts[b.UID] = p
			}
		}
	}
	if len(rawUIDs) > 0 {
		sec := &goimap.FetchItemBodySection{Peek: true}
		rb, err := c.Fetch(goimap.UIDSetNum(rawUIDs...), &goimap.FetchOptions{UID: true, BodySection: []*goimap.FetchItemBodySection{sec}}).Collect()
		if err != nil {
			return nil, nil, mapError(err)
		}
		for _, b := range rb {
			if i, ok := byUID[b.UID]; ok {
				if raw := b.FindBodySection(sec); len(raw) > 0 {
					msgs[i].Raw = raw
				}
			}
		}
	}
	for k, us := range previews {
		path := parts[us[0]].path
		sec := &goimap.FetchItemBodySection{Part: path, Peek: true, Partial: &goimap.SectionPartial{Offset: 0, Size: previewBytes}}
		pb, err := c.Fetch(goimap.UIDSetNum(us...), &goimap.FetchOptions{UID: true, BodySection: []*goimap.FetchItemBodySection{sec}}).Collect()
		if err != nil {
			// Previews are best effort; some servers reject partial
			// fetches of certain parts.
			a.log.Debug("imap: preview fetch failed", "part", k, "err", err)
			if isConnError(err) {
				return nil, nil, err
			}
			continue
		}
		for _, b := range pb {
			i, ok := byUID[b.UID]
			if !ok {
				continue
			}
			if raw := b.FindBodySection(sec); len(raw) > 0 {
				msgs[i].Snippet = decodePreview(parts[b.UID], raw)
			}
		}
	}
	if a.gmail {
		ids, err := a.gmailThreadIDs(ctx, folder, uv, uids)
		if err != nil {
			a.log.Debug("imap: X-GM-THRID lookup failed", "err", err)
		}
		for u, tid := range ids {
			if i, ok := byUID[u]; ok {
				msgs[i].ProviderThreadID = tid
			}
		}
	}
	return msgs, deleted, nil
}

func pathKey(p []int) string {
	s := make([]string, len(p))
	for i, n := range p {
		s[i] = fmt.Sprint(n)
	}
	return strings.Join(s, ".")
}
