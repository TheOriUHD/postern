package imap

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"postern/hub/internal/provider"
)

// Apply implements provider.Adapter.
func (a *Adapter) Apply(ctx context.Context, op provider.Operation) (provider.OperationResult, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	res := provider.OperationResult{Moved: map[string]provider.MessageRef{}}
	a.retrying = op.Retry
	switch op.Kind {
	case provider.OpAddLabel, provider.OpRemoveLabel:
		return res, provider.ErrNotSupported
	}
	if len(op.Refs) == 0 {
		return res, nil
	}
	if a.folders == nil {
		if _, err := a.listFolders(ctx); err != nil {
			return res, err
		}
	}
	// Group by folder, keeping the caller's order.
	var order []string
	groups := map[string][]provider.MessageRef{}
	for _, r := range op.Refs {
		if r.FolderRemoteID == "" {
			return res, &provider.PermanentError{Err: fmt.Errorf("imap: ref %q has no folder", r.RemoteID)}
		}
		if _, ok := groups[r.FolderRemoteID]; !ok {
			order = append(order, r.FolderRemoteID)
		}
		groups[r.FolderRemoteID] = append(groups[r.FolderRemoteID], r)
	}
	var firstErr error
	applied := 0
	for _, folder := range order {
		err := a.applyFolder(ctx, op, folder, groups[folder], &res)
		if err == nil {
			applied++
			continue
		}
		if !provider.IsPermanent(err) {
			return res, err
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	if applied == 0 && firstErr != nil {
		return res, firstErr
	}
	return res, nil
}

// errGone marks messages that no longer exist.
var errGone = fmt.Errorf("imap: %w", provider.ErrGone)

// errFolderReset: the folder's UIDVALIDITY changed since the refs were
// taken; the engine retries once the sync has re-mapped them.
var errFolderReset = fmt.Errorf("imap: folder was reset: %w", provider.ErrNotYet)

func (a *Adapter) applyFolder(ctx context.Context, op provider.Operation, folder string, refs []provider.MessageRef, res *provider.OperationResult) error {
	return a.do(ctx, func(c *imapclient.Client) error {
		sel, err := a.selectFolder(c, folder, false)
		if err != nil {
			return err
		}
		var uids []goimap.UID
		refByUID := map[goimap.UID]provider.MessageRef{}
		reset := false
		for _, r := range refs {
			uv, uid, err := parseRemoteID(r.RemoteID)
			if err == nil && uv != sel.UIDValidity {
				reset = true
			}
			if err != nil || uv != sel.UIDValidity {
				continue // stale identity (UIDVALIDITY changed)
			}
			uids = append(uids, uid)
			refByUID[uid] = r
		}
		if len(uids) == 0 {
			if reset {
				return errFolderReset // not gone: they have new UIDs
			}
			return &provider.PermanentError{Err: errGone}
		}
		// Keep only UIDs that still exist.
		data, err := c.UIDSearch(&goimap.SearchCriteria{UID: []goimap.UIDSet{goimap.UIDSetNum(uids...)}}, nil).Wait()
		if err != nil {
			return mapError(err)
		}
		present := data.AllUIDs()
		if len(present) == 0 {
			return &provider.PermanentError{Err: errGone}
		}
		set := goimap.UIDSetNum(present...)
		src := a.folders[folder]

		switch op.Kind {
		case provider.OpSetSeen:
			return a.storeFlags(c, set, op.Value, goimap.FlagSeen)
		case provider.OpSetFlagged:
			return a.storeFlags(c, set, op.Value, goimap.FlagFlagged)
		case provider.OpSetAnswered:
			return a.storeFlags(c, set, op.Value, goimap.FlagAnswered)
		case provider.OpAddKeyword, provider.OpRemoveKeyword:
			if !validKeyword(op.Keyword) {
				return &provider.PermanentError{Err: fmt.Errorf("imap: invalid keyword %q", op.Keyword)}
			}
			return a.storeFlags(c, set, op.Kind == provider.OpAddKeyword, goimap.Flag(op.Keyword))

		case provider.OpArchive:
			if a.gmail {
				return a.gmailArchive(c, folder, present, refByUID, res)
			}
			if src != nil && src.Role == provider.RoleArchive {
				return nil
			}
			target, err := a.roleFolder(c, provider.RoleArchive, "Archive", goimap.MailboxAttrArchive)
			if err != nil {
				return err
			}
			return a.moveTo(c, folder, present, target, refByUID, res)
		case provider.OpTrash:
			if src != nil && src.Role == provider.RoleTrash {
				return nil
			}
			target, err := a.roleFolder(c, provider.RoleTrash, "Trash", goimap.MailboxAttrTrash)
			if err != nil {
				return err
			}
			return a.moveTo(c, folder, present, target, refByUID, res)
		case provider.OpSpam:
			if src != nil && src.Role == provider.RoleSpam {
				return nil
			}
			a.bestEffortKeywords(c, set, "$Junk", "$NotJunk")
			target, err := a.roleFolder(c, provider.RoleSpam, "Junk", goimap.MailboxAttrJunk)
			if err != nil {
				return err
			}
			return a.moveTo(c, folder, present, target, refByUID, res)
		case provider.OpNotSpam, provider.OpMoveToInbox:
			if op.Kind == provider.OpNotSpam {
				a.bestEffortKeywords(c, set, "$NotJunk", "$Junk")
			}
			if folder == "INBOX" {
				return nil
			}
			return a.moveTo(c, folder, present, "INBOX", refByUID, res)
		case provider.OpMove:
			target := op.TargetFolderRemoteID
			if target == "" {
				return &provider.PermanentError{Err: errors.New("imap: move without target folder")}
			}
			if target == folder {
				return nil
			}
			return a.moveTo(c, folder, present, target, refByUID, res)
		case provider.OpDelete:
			if a.gmail && (src == nil || src.Role != provider.RoleTrash) {
				// Gmail: deleting in a label folder only removes the label;
				// move to Trash first, then expunge there.
				trash := a.folderByRole(provider.RoleTrash)
				if trash == nil {
					return &provider.PermanentError{Err: errors.New("imap: Gmail trash folder not found")}
				}
				moved := &provider.OperationResult{Moved: map[string]provider.MessageRef{}}
				if err := a.moveTo(c, folder, present, trash.RemoteID, refByUID, moved); err != nil {
					return err
				}
				var newUIDs []goimap.UID
				for _, nr := range moved.Moved {
					if _, u, err := parseRemoteID(nr.RemoteID); err == nil {
						newUIDs = append(newUIDs, u)
					}
				}
				if len(newUIDs) == 0 {
					return nil // no COPYUID: Gmail's trash auto-purges after 30 days
				}
				if _, err := a.selectFolder(c, trash.RemoteID, false); err != nil {
					return err
				}
				return a.deleteUIDs(c, goimap.UIDSetNum(newUIDs...))
			}
			return a.deleteUIDs(c, set)
		}
		return provider.ErrNotSupported
	})
}

func validKeyword(k string) bool {
	if k == "" || len(k) > 200 || strings.HasPrefix(k, `\`) {
		return false
	}
	for _, r := range k {
		if r <= ' ' || r >= 0x7f || strings.ContainsRune(`(){%*"\]`, r) {
			return false
		}
	}
	return true
}

func (a *Adapter) storeFlags(c *imapclient.Client, set goimap.UIDSet, add bool, flags ...goimap.Flag) error {
	op := goimap.StoreFlagsDel
	if add {
		op = goimap.StoreFlagsAdd
	}
	return mapError(c.Store(set, &goimap.StoreFlags{Op: op, Silent: true, Flags: flags}, nil).Close())
}

// bestEffortKeywords sets add and clears remove, ignoring failures (servers
// without \* in PERMANENTFLAGS reject unknown keywords).
func (a *Adapter) bestEffortKeywords(c *imapclient.Client, set goimap.UIDSet, add, remove string) {
	if err := a.storeFlags(c, set, true, goimap.Flag(add)); err != nil && isConnError(err) {
		return
	}
	_ = a.storeFlags(c, set, false, goimap.Flag(remove))
}

// roleFolder returns the folder for role, creating "<prefix><name>" (with
// the special-use attribute when CREATE-SPECIAL-USE is available) if the
// account has none.
func (a *Adapter) roleFolder(c *imapclient.Client, role provider.FolderRole, name string, attr goimap.MailboxAttr) (string, error) {
	if fi := a.folderByRole(role); fi != nil {
		return fi.RemoteID, nil
	}
	full := name
	if a.nsPrefix != "" && !a.gmail {
		full = a.nsPrefix + name
	}
	var opts *goimap.CreateOptions
	if a.caps.Has(goimap.CapCreateSpecialUse) {
		opts = &goimap.CreateOptions{SpecialUse: []goimap.MailboxAttr{attr}}
	}
	err := c.Create(full, opts).Wait()
	if err != nil && opts != nil && !isConnError(err) && !isAlreadyExists(err) {
		err = c.Create(full, nil).Wait()
	}
	if err != nil && !isAlreadyExists(err) {
		return "", mapError(err)
	}
	_ = c.Subscribe(full).Wait()
	fi := &folderInfo{sync: true}
	fi.RemoteID, fi.Name, fi.Path, fi.Role, fi.Selectable, fi.Total, fi.Unread = full, name, name, role, true, -1, -1
	a.folders[full] = fi
	return full, nil
}

func isAlreadyExists(err error) bool {
	var ie *goimap.Error
	return errors.As(err, &ie) && ie.Code == goimap.ResponseCodeAlreadyExists
}

// moveTo moves uids from the selected folder to target and records new
// identities from COPYUID (UIDPLUS / MOVE responses) in res.Moved.
func (a *Adapter) moveTo(c *imapclient.Client, from string, uids []goimap.UID, target string, refByUID map[goimap.UID]provider.MessageRef, res *provider.OperationResult) error {
	set := goimap.UIDSetNum(uids...)
	var destUV uint32
	var srcUIDs, dstUIDs []goimap.UID
	if a.caps.Has(goimap.CapMove) || a.caps.Has(goimap.CapIMAP4rev2) {
		md, err := c.Move(set, target).Wait()
		if err != nil {
			return mapError(err)
		}
		destUV = md.UIDValidity
		if s, ok := md.SourceUIDs.(goimap.UIDSet); ok {
			srcUIDs, _ = s.Nums()
		}
		if d, ok := md.DestUIDs.(goimap.UIDSet); ok {
			dstUIDs, _ = d.Nums()
		}
	} else {
		// COPY, then delete: a connection lost in between leaves both. A
		// repeated attempt looks in the target first and copies only what
		// isn't there yet.
		var done map[goimap.UID]goimap.UID
		if a.retrying {
			var err error
			if done, destUV, err = a.alreadyCopied(c, from, uids, target); err != nil {
				return err
			}
		}
		var todo []goimap.UID
		for _, u := range uids {
			if _, ok := done[u]; !ok {
				todo = append(todo, u)
			}
		}
		if len(todo) > 0 {
			cd, err := c.Copy(goimap.UIDSetNum(todo...), target).Wait()
			if err != nil {
				return mapError(err)
			}
			destUV = cd.UIDValidity
			srcUIDs, _ = cd.SourceUIDs.Nums()
			dstUIDs, _ = cd.DestUIDs.Nums()
		}
		if len(srcUIDs) == len(dstUIDs) {
			for su, du := range done {
				srcUIDs, dstUIDs = append(srcUIDs, su), append(dstUIDs, du)
			}
		}
		if err := a.deleteUIDs(c, set); err != nil {
			return err
		}
	}
	if destUV != 0 && len(srcUIDs) == len(dstUIDs) {
		for i, su := range srcUIDs {
			if old, ok := refByUID[su]; ok {
				res.Moved[old.Key()] = provider.MessageRef{RemoteID: remoteID(destUV, dstUIDs[i]), FolderRemoteID: target}
			}
		}
	}
	return nil
}

// deleteUIDs marks uids \Deleted and expunges exactly those. Without UIDPLUS
// other messages already marked \Deleted (by another client) are unmarked
// around the EXPUNGE and re-marked afterwards so they are not destroyed.
func (a *Adapter) deleteUIDs(c *imapclient.Client, set goimap.UIDSet) error {
	if err := a.storeFlags(c, set, true, goimap.FlagDeleted); err != nil {
		return err
	}
	if a.caps.Has(goimap.CapUIDPlus) || a.caps.Has(goimap.CapIMAP4rev2) {
		return mapError(c.UIDExpunge(set).Close())
	}
	data, err := c.UIDSearch(&goimap.SearchCriteria{Flag: []goimap.Flag{goimap.FlagDeleted}}, nil).Wait()
	if err != nil {
		return mapError(err)
	}
	var others []goimap.UID
	for _, u := range data.AllUIDs() {
		if !set.Contains(u) {
			others = append(others, u)
		}
	}
	if len(others) > 0 {
		if err := a.storeFlags(c, goimap.UIDSetNum(others...), false, goimap.FlagDeleted); err != nil {
			return err
		}
	}
	err = mapError(c.Expunge().Close())
	if len(others) > 0 {
		if rerr := a.storeFlags(c, goimap.UIDSetNum(others...), true, goimap.FlagDeleted); rerr != nil && err == nil {
			err = rerr
		}
	}
	return err
}

// gmailArchive removes the INBOX label: messages in INBOX are moved to All
// Mail; for messages selected in another label folder the INBOX copy is
// located by Message-ID.
func (a *Adapter) gmailArchive(c *imapclient.Client, folder string, uids []goimap.UID, refByUID map[goimap.UID]provider.MessageRef, res *provider.OperationResult) error {
	all := a.folderByRole(provider.RoleAll)
	if all == nil {
		return &provider.PermanentError{Err: errors.New("imap: Gmail All Mail folder not found")}
	}
	if folder == "INBOX" {
		return a.moveTo(c, folder, uids, all.RemoteID, refByUID, res)
	}
	bufs, err := c.Fetch(goimap.UIDSetNum(uids...), &goimap.FetchOptions{UID: true, Envelope: true}).Collect()
	if err != nil {
		return mapError(err)
	}
	var ids []string
	for _, b := range bufs {
		if b.Envelope != nil && b.Envelope.MessageID != "" {
			ids = append(ids, b.Envelope.MessageID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	if _, err := a.selectFolder(c, "INBOX", false); err != nil {
		return err
	}
	var inInbox []goimap.UID
	for _, id := range ids {
		d, err := c.UIDSearch(&goimap.SearchCriteria{Header: []goimap.SearchCriteriaHeaderField{{Key: "Message-ID", Value: "<" + id + ">"}}}, nil).Wait()
		if err != nil {
			return mapError(err)
		}
		inInbox = append(inInbox, d.AllUIDs()...)
	}
	if len(inInbox) == 0 {
		return nil
	}
	return a.moveTo(c, "INBOX", inInbox, all.RemoteID, map[goimap.UID]provider.MessageRef{}, res)
}

// copyMark is what a copy of a message keeps from its original.
type copyMark struct {
	messageID string
	size      int64
	date      int64 // INTERNALDATE, unix seconds
}

func markOf(b *imapclient.FetchMessageBuffer) copyMark {
	m := copyMark{size: b.RFC822Size, date: b.InternalDate.Unix()}
	if b.Envelope != nil {
		m.messageID = b.Envelope.MessageID
	}
	return m
}

// alreadyCopied finds which of uids (in the selected folder from) have a copy
// in target: same Message-ID, size and internal date. It returns the pairs and
// target's UIDVALIDITY, with from selected again.
func (a *Adapter) alreadyCopied(c *imapclient.Client, from string, uids []goimap.UID, target string) (map[goimap.UID]goimap.UID, uint32, error) {
	opts := &goimap.FetchOptions{UID: true, Envelope: true, RFC822Size: true, InternalDate: true}
	src, err := c.Fetch(goimap.UIDSetNum(uids...), opts).Collect()
	if err != nil {
		return nil, 0, mapError(err)
	}
	sel, err := a.selectFolder(c, target, true)
	if err != nil {
		return nil, 0, err
	}
	found := map[goimap.UID]goimap.UID{}
	used := map[goimap.UID]bool{}
	for _, b := range src {
		want := markOf(b)
		crit := &goimap.SearchCriteria{}
		if want.messageID != "" {
			crit.Header = []goimap.SearchCriteriaHeaderField{{Key: "Message-ID", Value: want.messageID}}
		} else {
			day := b.InternalDate.UTC().Truncate(24 * time.Hour)
			crit.Since, crit.Before = day.AddDate(0, 0, -1), day.AddDate(0, 0, 2)
		}
		data, err := c.UIDSearch(crit, a.searchOpts()).Wait()
		if err != nil {
			return nil, 0, mapError(err)
		}
		hits := data.AllUIDs()
		if len(hits) == 0 {
			continue
		}
		got, err := c.Fetch(goimap.UIDSetNum(hits...), opts).Collect()
		if err != nil {
			return nil, 0, mapError(err)
		}
		for _, h := range got {
			if !used[h.UID] && markOf(h) == want {
				found[b.UID], used[h.UID] = h.UID, true
				break
			}
		}
	}
	if _, err := a.selectFolder(c, from, false); err != nil {
		return nil, 0, err
	}
	return found, sel.UIDValidity, nil
}
