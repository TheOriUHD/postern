package imap

import (
	"context"
	"sort"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"postern/hub/internal/provider"
)

// maxSearchFolders bounds how many folders one server search selects.
const maxSearchFolders = 40

// Search implements provider.Searcher with UID SEARCH in each synced folder
// (only "All Mail" where the server has one, as Gmail does), trash and spam
// left out. The newest matches of each folder are fetched like new mail.
func (a *Adapter) Search(ctx context.Context, sq provider.SearchQuery, limit int, sink provider.Sink) ([]provider.MessageRef, error) {
	if sq.Empty() {
		return nil, provider.ErrNotSupported
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	infos, err := a.listFolders(ctx)
	if err != nil {
		return nil, err
	}
	var folders []*folderInfo
	for _, fi := range infos {
		if fi.Role == provider.RoleAll && fi.sync {
			folders = []*folderInfo{fi}
			break
		}
		if !fi.sync || !fi.Selectable || fi.Role == provider.RoleTrash || fi.Role == provider.RoleSpam {
			continue
		}
		folders = append(folders, fi)
	}
	if len(folders) > maxSearchFolders {
		folders = folders[:maxSearchFolders]
	}
	crit := &goimap.SearchCriteria{Text: sq.Text, Since: sq.After, Before: sq.Before}
	for _, v := range sq.From {
		crit.Header = append(crit.Header, goimap.SearchCriteriaHeaderField{Key: "From", Value: v})
	}
	for _, v := range sq.To {
		crit.Header = append(crit.Header, goimap.SearchCriteriaHeaderField{Key: "To", Value: v})
	}
	for _, v := range sq.Subject {
		crit.Header = append(crit.Header, goimap.SearchCriteriaHeaderField{Key: "Subject", Value: v})
	}
	var refs []provider.MessageRef
	for _, fi := range folders {
		if len(refs) >= limit {
			break
		}
		var msgs []provider.Message
		err := a.do(ctx, func(c *imapclient.Client) error {
			sel, err := a.selectFolder(c, fi.RemoteID, true)
			if err != nil {
				return err
			}
			if sel.NumMessages == 0 {
				return nil
			}
			data, err := c.UIDSearch(crit, nil).Wait()
			if err != nil {
				return err
			}
			uids := data.AllUIDs()
			sort.Slice(uids, func(i, j int) bool { return uids[i] > uids[j] })
			if n := limit - len(refs); len(uids) > n {
				uids = uids[:n]
			}
			msgs, _, err = a.fetchMessages(ctx, c, fi.RemoteID, sel.UIDValidity, uids, false)
			return err
		})
		if err != nil {
			if ctx.Err() != nil {
				return refs, ctx.Err()
			}
			a.log.Info("imap: search failed in a folder", "err", err)
			continue
		}
		if len(msgs) == 0 {
			continue
		}
		if err := sink.Upsert(ctx, msgs); err != nil {
			return refs, err
		}
		for _, m := range msgs {
			refs = append(refs, m.Ref)
		}
	}
	return refs, nil
}
