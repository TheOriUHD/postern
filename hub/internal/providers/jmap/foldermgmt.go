package jmap

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"postern/hub/internal/provider"
)

var _ provider.FolderManager = (*Adapter)(nil)

// ListFolders implements provider.FolderManager.
func (a *Adapter) ListFolders(ctx context.Context) ([]provider.Folder, error) {
	if _, err := a.loadMailboxes(ctx); err != nil {
		return nil, err
	}
	return a.folders(), nil
}

// FolderDeleteMail implements provider.FolderManager: the mail is moved to
// the trash before the mailbox is destroyed.
func (a *Adapter) FolderDeleteMail() string { return provider.FolderMailToTrash }

// managedMailbox reloads the mailboxes and returns id when it may change.
func (a *Adapter) managedMailbox(ctx context.Context, id string) (*mailbox, error) {
	if _, err := a.loadMailboxes(ctx); err != nil {
		return nil, err
	}
	m := a.mailboxes[id]
	if m == nil {
		return nil, &provider.PermanentError{Err: fmt.Errorf("jmap: mailbox %w", provider.ErrGone)}
	}
	if mapRole(m.Role) != provider.RoleCustom {
		return nil, &provider.PermanentError{Err: errors.New("jmap: system mailboxes can't be changed")}
	}
	return m, nil
}

// below reports whether id is anc or inside it.
func (a *Adapter) below(id, anc string) bool {
	seen := map[string]bool{}
	for id != "" && !seen[id] {
		if id == anc {
			return true
		}
		seen[id] = true
		m := a.mailboxes[id]
		if m == nil {
			return false
		}
		id = m.ParentID
	}
	return false
}

// UpdateFolder implements provider.FolderManager (Mailbox/set update).
func (a *Adapter) UpdateFolder(ctx context.Context, remoteID, name, parentRemoteID string) (provider.Folder, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return provider.Folder{}, &provider.PermanentError{Err: errors.New("jmap: empty folder name")}
	}
	m, err := a.managedMailbox(ctx, remoteID)
	if err != nil {
		return provider.Folder{}, err
	}
	if parentRemoteID != "" {
		if a.mailboxes[parentRemoteID] == nil {
			return provider.Folder{}, &provider.PermanentError{Err: errors.New("jmap: the new parent mailbox doesn't exist")}
		}
		if a.below(parentRemoteID, remoteID) {
			return provider.Folder{}, &provider.PermanentError{Err: errors.New("jmap: a mailbox can't be moved into itself")}
		}
	}
	for id, o := range a.mailboxes {
		if id != remoteID && o.ParentID == parentRemoteID && strings.EqualFold(o.Name, name) {
			return provider.Folder{}, &provider.PermanentError{Err: fmt.Errorf("jmap: %w", provider.ErrFolderExists)}
		}
	}
	patch := obj{"name": name}
	if parentRemoteID == "" {
		patch["parentId"] = nil
	} else {
		patch["parentId"] = parentRemoteID
	}
	rs, err := a.call(ctx, usingMail, invocation{"Mailbox/set", obj{"accountId": accountPlaceholder, "update": obj{remoteID: patch}}, "s"})
	if err != nil {
		return provider.Folder{}, err
	}
	var r setResponse
	if err := rs.get("s", "Mailbox/set", &r); err != nil {
		return provider.Folder{}, err
	}
	if se := r.NotUpdated[remoteID]; se != nil {
		return provider.Folder{}, mapSetError(se)
	}
	m.Name, m.ParentID = name, parentRemoteID
	return a.toFolder(m), nil
}

// DeleteFolder implements provider.FolderManager: for the mailbox and every
// mailbox below it (deepest first) the mail is moved to the trash, then the
// mailbox is destroyed.
func (a *Adapter) DeleteFolder(ctx context.Context, remoteID string) error {
	if _, err := a.managedMailbox(ctx, remoteID); err != nil {
		if errors.Is(err, provider.ErrGone) {
			return nil
		}
		return err
	}
	sess, err := a.getSession(ctx, false)
	if err != nil {
		return err
	}
	var tree []string
	depth := map[string]int{}
	for id := range a.mailboxes {
		if a.below(id, remoteID) {
			tree = append(tree, id)
			d := 0
			for p := id; p != remoteID; p = a.mailboxes[p].ParentID {
				d++
			}
			depth[id] = d
		}
	}
	// Deepest first: JMAP refuses to destroy a mailbox with children.
	for i := 1; i < len(tree); i++ {
		for j := i; j > 0 && depth[tree[j]] > depth[tree[j-1]]; j-- {
			tree[j], tree[j-1] = tree[j-1], tree[j]
		}
	}
	trash := a.roleMailbox("trash")
	if trash != "" && a.below(trash, remoteID) {
		trash = ""
	}
	for _, id := range tree {
		if trash != "" {
			if err := a.moveAllMail(ctx, sess.MaxObjectsInSet, id, trash); err != nil {
				return err
			}
		}
		rs, err := a.call(ctx, usingMail, invocation{"Mailbox/set", obj{"accountId": accountPlaceholder, "destroy": []string{id},
			"onDestroyRemoveEmails": true}, "s"})
		if err != nil {
			return err
		}
		var r setResponse
		if err := rs.get("s", "Mailbox/set", &r); err != nil {
			return err
		}
		if se := r.NotDestroyed[id]; se != nil && se.Type != "notFound" {
			return mapSetError(se)
		}
		delete(a.mailboxes, id)
	}
	return nil
}

// moveAllMail moves every email in mailbox from to mailbox to.
func (a *Adapter) moveAllMail(ctx context.Context, maxSet int, from, to string) error {
	patch := obj{"mailboxIds/" + from: nil, "mailboxIds/" + to: true}
	for round := 0; round < 1000; round++ {
		rs, err := a.call(ctx, usingMail, invocation{"Email/query", obj{"accountId": accountPlaceholder,
			"filter": obj{"inMailbox": from}, "limit": 500}, "q"})
		if err != nil {
			return err
		}
		var qr queryResponse
		if err := rs.get("q", "Email/query", &qr); err != nil {
			return err
		}
		if len(qr.IDs) == 0 {
			return nil
		}
		if err := a.setEmails(ctx, maxSet, qr.IDs, patch, false); err != nil && !errors.Is(err, provider.ErrGone) {
			return err
		}
	}
	return errors.New("jmap: the mailbox doesn't empty")
}
