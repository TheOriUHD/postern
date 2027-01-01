package jmap

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"postern/hub/internal/provider"
)

// setError is a per-object error of a /set or /import method.
type setError struct {
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Properties  []string `json:"properties,omitempty"`
}

func (e *setError) Error() string {
	s := "jmap: " + e.Type
	if len(e.Properties) > 0 {
		s += " (" + strings.Join(e.Properties, ", ") + ")"
	}
	if e.Description != "" {
		s += ": " + truncate(e.Description, 200)
	}
	return s
}

// mapSetError maps a SetError to the provider taxonomy.
func mapSetError(e *setError) error {
	switch e.Type {
	case "rateLimit":
		return &provider.RateLimitError{RetryAfter: time.Minute, Err: e}
	case "serverFail":
		return &provider.RefusedError{Err: fmt.Errorf("jmap: temporary failure: %w", e)}
	case "serverUnavailable":
		return fmt.Errorf("jmap: temporary failure: %w", e)
	default: // notFound, forbidden, invalidProperties, overQuota, tooLarge, ...
		return &provider.PermanentError{Err: e}
	}
}

type setResponse struct {
	NewState     string               `json:"newState"`
	Created      map[string]obj       `json:"created"`
	Updated      map[string]any       `json:"updated"`
	Destroyed    []string             `json:"destroyed"`
	NotCreated   map[string]*setError `json:"notCreated"`
	NotUpdated   map[string]*setError `json:"notUpdated"`
	NotDestroyed map[string]*setError `json:"notDestroyed"`
}

// Apply implements provider.Adapter.
func (a *Adapter) Apply(ctx context.Context, op provider.Operation) (provider.OperationResult, error) {
	ids := uniqueIDs(op.Refs)
	if len(ids) == 0 {
		return provider.OperationResult{}, nil
	}
	sess, err := a.getSession(ctx, false)
	if err != nil {
		return provider.OperationResult{}, err
	}
	if op.Kind == provider.OpDelete {
		return provider.OperationResult{}, a.setEmails(ctx, sess.MaxObjectsInSet, ids, nil, true)
	}
	patch, err := a.patchFor(ctx, op)
	if err != nil {
		return provider.OperationResult{}, err
	}
	if len(patch) == 0 {
		return provider.OperationResult{}, nil
	}
	return provider.OperationResult{}, a.setEmails(ctx, sess.MaxObjectsInSet, ids, patch, false)
}

func uniqueIDs(refs []provider.MessageRef) []string {
	seen := make(map[string]bool, len(refs))
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		if r.RemoteID == "" || seen[r.RemoteID] {
			continue
		}
		seen[r.RemoteID] = true
		out = append(out, r.RemoteID)
	}
	return out
}

func boolPatch(v bool) any {
	if v {
		return true
	}
	return nil // JSON null removes the key
}

// patchFor builds the Email/set PatchObject for op.
func (a *Adapter) patchFor(ctx context.Context, op provider.Operation) (obj, error) {
	switch op.Kind {
	case provider.OpSetSeen:
		return obj{"keywords/$seen": boolPatch(op.Value)}, nil
	case provider.OpSetFlagged:
		return obj{"keywords/$flagged": boolPatch(op.Value)}, nil
	case provider.OpSetAnswered:
		return obj{"keywords/$answered": boolPatch(op.Value)}, nil
	case provider.OpAddKeyword, provider.OpRemoveKeyword:
		kw := strings.TrimSpace(op.Keyword)
		if kw == "" {
			return nil, &provider.PermanentError{Err: errors.New("jmap: empty keyword")}
		}
		return obj{patchKey("keywords", kw): boolPatch(op.Kind == provider.OpAddKeyword)}, nil
	}

	if err := a.ensureMailboxes(ctx); err != nil {
		return nil, err
	}
	switch op.Kind {
	case provider.OpArchive:
		archive, err := a.ensureRoleMailbox(ctx, "archive", "Archive")
		if err != nil {
			return nil, err
		}
		p := obj{patchKey("mailboxIds", archive): true}
		if inbox := a.roleMailbox("inbox"); inbox != "" && inbox != archive {
			p[patchKey("mailboxIds", inbox)] = nil
		}
		if src := op.SourceFolderRemoteID; src != "" && src != archive {
			p[patchKey("mailboxIds", src)] = nil
		}
		return p, nil
	case provider.OpTrash:
		trash, err := a.ensureRoleMailbox(ctx, "trash", "Trash", "Deleted Items", "Deleted Messages")
		if err != nil {
			return nil, err
		}
		return obj{"mailboxIds": obj{trash: true}}, nil
	case provider.OpSpam:
		junk, err := a.ensureRoleMailbox(ctx, "junk", "Junk", "Spam")
		if err != nil {
			return nil, err
		}
		return obj{"mailboxIds": obj{junk: true}, "keywords/$junk": true, "keywords/$notjunk": nil}, nil
	case provider.OpNotSpam, provider.OpMoveToInbox:
		inbox := a.roleMailbox("inbox")
		if inbox == "" {
			return nil, &provider.PermanentError{Err: errors.New("jmap: account has no inbox mailbox")}
		}
		p := obj{patchKey("mailboxIds", inbox): true}
		for _, role := range []string{"archive", "trash", "junk"} {
			if id := a.roleMailbox(role); id != "" && id != inbox {
				p[patchKey("mailboxIds", id)] = nil
			}
		}
		if op.Kind == provider.OpNotSpam {
			p["keywords/$junk"] = nil
			p["keywords/$notjunk"] = true
		}
		return p, nil
	case provider.OpMove:
		target := op.TargetFolderRemoteID
		if target == "" {
			return nil, &provider.PermanentError{Err: errors.New("jmap: move without target")}
		}
		src := op.SourceFolderRemoteID
		if src == target {
			return nil, nil
		}
		if src == "" {
			return obj{"mailboxIds": obj{target: true}}, nil
		}
		return obj{patchKey("mailboxIds", src): nil, patchKey("mailboxIds", target): true}, nil
	case provider.OpAddLabel, provider.OpRemoveLabel:
		if op.TargetFolderRemoteID == "" {
			return nil, &provider.PermanentError{Err: errors.New("jmap: label operation without target")}
		}
		return obj{patchKey("mailboxIds", op.TargetFolderRemoteID): boolPatch(op.Kind == provider.OpAddLabel)}, nil
	}
	return nil, fmt.Errorf("jmap: operation %q: %w", op.Kind, provider.ErrNotSupported)
}

// setEmails applies patch to (or destroys) ids in chunks of maxSet.
func (a *Adapter) setEmails(ctx context.Context, maxSet int, ids []string, patch obj, destroy bool) error {
	if maxSet <= 0 {
		maxSet = defaultMaxObjectsInSet
	}
	var (
		succeeded, notFound int
		firstErr            error
	)
	for start := 0; start < len(ids); start += maxSet {
		end := start + maxSet
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		args := obj{"accountId": accountPlaceholder}
		if destroy {
			args["destroy"] = chunk
		} else {
			upd := make(obj, len(chunk))
			for _, id := range chunk {
				upd[id] = patch
			}
			args["update"] = upd
		}
		rs, err := a.call(ctx, usingMail, invocation{"Email/set", args, "s"})
		if err != nil {
			return err
		}
		var r setResponse
		if err := rs.get("s", "Email/set", &r); err != nil {
			return err
		}
		failed := r.NotUpdated
		if destroy {
			failed = r.NotDestroyed
		}
		succeeded += len(chunk) - len(failed)
		for _, se := range failed {
			if se == nil {
				continue
			}
			if se.Type == "notFound" {
				notFound++
				continue
			}
			if firstErr == nil {
				firstErr = mapSetError(se)
			}
		}
	}
	if firstErr != nil {
		return firstErr
	}
	if notFound > 0 && succeeded == 0 {
		return &provider.PermanentError{Err: fmt.Errorf("jmap: %w", provider.ErrGone)}
	}
	return nil
}

// ensureRoleMailbox returns the mailbox with role, creating it when missing.
func (a *Adapter) ensureRoleMailbox(ctx context.Context, role, name string, aliases ...string) (string, error) {
	if id := a.roleMailbox(role); id != "" {
		return id, nil
	}
	// A top-level mailbox with a conventional name but no role is reused.
	for _, n := range append([]string{name}, aliases...) {
		for id, m := range a.mailboxes {
			if m.ParentID == "" && strings.EqualFold(m.Name, n) {
				return id, nil
			}
		}
	}
	m, err := a.createMailbox(ctx, name, "", role)
	if err != nil {
		var pe *provider.PermanentError
		if !errors.As(err, &pe) {
			return "", err
		}
		// Some servers refuse to assign roles: retry without one.
		if m, err = a.createMailbox(ctx, name, "", ""); err != nil {
			return "", err
		}
	}
	return m.ID, nil
}

// createMailbox creates a mailbox and adds it to the cache.
func (a *Adapter) createMailbox(ctx context.Context, name, parentID, role string) (*mailbox, error) {
	create := obj{"name": name, "isSubscribed": true}
	if parentID != "" {
		create["parentId"] = parentID
	} else {
		create["parentId"] = nil
	}
	if role != "" {
		create["role"] = role
	}
	rs, err := a.call(ctx, usingMail, invocation{"Mailbox/set", obj{"accountId": accountPlaceholder, "create": obj{"k0": create}}, "s"})
	if err != nil {
		return nil, err
	}
	var r setResponse
	if err := rs.get("s", "Mailbox/set", &r); err != nil {
		return nil, err
	}
	if se := r.NotCreated["k0"]; se != nil {
		return nil, mapSetError(se)
	}
	created := r.Created["k0"]
	id, _ := created["id"].(string)
	if id == "" {
		return nil, errors.New("jmap: Mailbox/set returned no id")
	}
	m := &mailbox{ID: id, Name: name, ParentID: parentID, Role: role}
	if v, ok := created["name"].(string); ok && v != "" {
		m.Name = v
	}
	if a.mailboxes == nil {
		a.mailboxes = map[string]*mailbox{}
	}
	a.mailboxes[id] = m
	return m, nil
}

// CreateFolder implements provider.Adapter (Mailbox/set create).
func (a *Adapter) CreateFolder(ctx context.Context, name, parentRemoteID string) (provider.Folder, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return provider.Folder{}, &provider.PermanentError{Err: errors.New("jmap: empty folder name")}
	}
	if err := a.ensureMailboxes(ctx); err != nil {
		return provider.Folder{}, err
	}
	m, err := a.createMailbox(ctx, name, parentRemoteID, "")
	if err != nil {
		return provider.Folder{}, err
	}
	f := a.toFolder(m)
	f.ParentRemoteID = parentRemoteID
	return f, nil
}
