package imap

// Messages marked \Deleted but not expunged (classic Outlook, Thunderbird's
// "just mark it as deleted", Exchange over IMAP) were deleted by the person:
// they are not in the folder. The adapter remembers them (folderState.Hidden)
// so that one comes back when the mark is taken off again.

import (
	"context"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"postern/hub/internal/provider"
)

// hide records that uid is in the folder but marked \Deleted.
func (fs *folderState) hide(uid uint32, seen bool) {
	fs.Hidden.Add(uid)
	if seen {
		fs.HiddenNew.Remove(uid)
	} else {
		fs.HiddenNew.Add(uid)
	}
}

func (fs *folderState) unhide(uid uint32) {
	fs.Hidden.Remove(uid)
	fs.HiddenNew.Remove(uid)
}

// hideKnown takes messages the engine has out of the folder.
func (a *Adapter) hideKnown(ctx context.Context, name string, fs *folderState, bufs []*imapclient.FetchMessageBuffer, sink provider.Sink) error {
	var refs []provider.MessageRef
	for _, b := range bufs {
		refs = append(refs, provider.MessageRef{RemoteID: remoteID(fs.UIDValidity, b.UID), FolderRemoteID: name})
	}
	if len(refs) == 0 {
		return nil
	}
	if err := sink.Delete(ctx, refs); err != nil {
		return err
	}
	for _, b := range bufs {
		u := uint32(b.UID)
		fs.hide(u, parseFlags(b.Flags).seen)
		fs.Known.Remove(u)
		fs.Digest.markDirty(u)
	}
	return nil
}

// unhideUIDs reads messages whose \Deleted mark was taken off.
func (a *Adapter) unhideUIDs(ctx context.Context, c *imapclient.Client, name string, fs *folderState, uids []goimap.UID, sink provider.Sink) error {
	if len(uids) == 0 {
		return nil
	}
	msgs, _, err := a.fetchMessages(ctx, c, name, fs.UIDValidity, uids, false)
	if err != nil {
		return err
	}
	if len(msgs) > 0 {
		if err := sink.Upsert(ctx, msgs); err != nil {
			return err
		}
	}
	for _, m := range msgs {
		_, uid, _ := parseRemoteID(m.Ref.RemoteID)
		fs.unhide(uint32(uid))
		fs.Known.Add(uint32(uid))
		fs.Digest.add(uint32(uid), flagStringOf(m))
	}
	return nil
}

// findDeleted hides, once per folder, what was synced before \Deleted was
// looked at.
func (a *Adapter) findDeleted(ctx context.Context, c *imapclient.Client, name string, fs *folderState, sink provider.Sink) error {
	data, err := c.UIDSearch(&goimap.SearchCriteria{Flag: []goimap.Flag{goimap.FlagDeleted}}, a.searchOpts()).Wait()
	if err != nil {
		return mapError(err)
	}
	var known []goimap.UID
	for _, u := range data.AllUIDs() {
		if fs.Known.Contains(uint32(u)) {
			known = append(known, u)
		}
	}
	if len(known) > 0 {
		bufs, err := c.Fetch(goimap.UIDSetNum(known...), &goimap.FetchOptions{UID: true, Flags: true}).Collect()
		if err != nil {
			return mapError(err)
		}
		if err := a.hideKnown(ctx, name, fs, bufs, sink); err != nil {
			return err
		}
	}
	fs.HiddenChecked = true
	return nil
}
