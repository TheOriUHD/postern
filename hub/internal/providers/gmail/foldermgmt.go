package gmail

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

var _ provider.FolderManager = (*Adapter)(nil)

// ListFolders implements provider.FolderManager.
func (a *Adapter) ListFolders(ctx context.Context) ([]provider.Folder, error) {
	labels, err := a.listLabels(ctx)
	if err != nil {
		return nil, err
	}
	folders, _, _ := buildFolders(labels)
	if err := a.fillCounts(ctx, folders); err != nil {
		return nil, err
	}
	return folders, nil
}

// FolderDeleteMail implements provider.FolderManager: deleting a label
// leaves the conversations in All Mail with their other labels.
func (a *Adapter) FolderDeleteMail() string { return provider.FolderMailKept }

// userLabel returns the user label id from labels, or an error for system
// and unknown labels.
func userLabel(labels []apiLabel, id string) (apiLabel, error) {
	for _, l := range labels {
		if l.ID != id {
			continue
		}
		if _, sys := systemLabels[l.ID]; sys || l.Type == "system" || isSkippedSystem(l.ID) {
			return apiLabel{}, &provider.PermanentError{Err: errors.New("gmail: system labels can't be changed")}
		}
		return l, nil
	}
	return apiLabel{}, &provider.PermanentError{Err: fmt.Errorf("gmail: label %w", provider.ErrGone)}
}

// UpdateFolder implements provider.FolderManager. Gmail nests labels by
// name ("Parent/Child"), so a rename or move renames the label and every
// label below it.
func (a *Adapter) UpdateFolder(ctx context.Context, remoteID, name, parentRemoteID string) (provider.Folder, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.Contains(name, "/") {
		return provider.Folder{}, &provider.PermanentError{Err: errors.New("gmail: a label name must not be empty or contain \"/\"")}
	}
	labels, err := a.listLabels(ctx)
	if err != nil {
		return provider.Folder{}, err
	}
	cur, err := userLabel(labels, remoteID)
	if err != nil {
		return provider.Folder{}, err
	}
	full := name
	if parentRemoteID != "" {
		parent, err := userLabel(labels, parentRemoteID)
		if err != nil {
			if errors.Is(err, provider.ErrGone) {
				return provider.Folder{}, &provider.PermanentError{Err: errors.New("gmail: the new parent label doesn't exist")}
			}
			return provider.Folder{}, &provider.PermanentError{Err: errors.New("gmail: labels cannot be nested under system labels")}
		}
		if parent.Name == cur.Name || strings.HasPrefix(parent.Name, cur.Name+"/") {
			return provider.Folder{}, &provider.PermanentError{Err: errors.New("gmail: a label can't be moved into itself")}
		}
		full = parent.Name + "/" + name
	}
	defer a.labelsChanged()
	if full != cur.Name {
		for _, l := range labels {
			if l.ID != cur.ID && strings.EqualFold(l.Name, full) {
				return provider.Folder{}, &provider.PermanentError{Err: fmt.Errorf("gmail: %w", provider.ErrFolderExists)}
			}
		}
		if err := a.renameLabel(ctx, cur.ID, full); err != nil {
			return provider.Folder{}, err
		}
		// The labels below follow, parents before children.
		var kids []apiLabel
		for _, l := range labels {
			if strings.HasPrefix(l.Name, cur.Name+"/") {
				kids = append(kids, l)
			}
		}
		sort.Slice(kids, func(i, j int) bool { return len(kids[i].Name) < len(kids[j].Name) })
		for _, k := range kids {
			if err := a.renameLabel(ctx, k.ID, full+strings.TrimPrefix(k.Name, cur.Name)); err != nil {
				return provider.Folder{}, err
			}
		}
	}
	return provider.Folder{RemoteID: cur.ID, Name: name, Path: full, ParentRemoteID: parentRemoteID, Role: provider.RoleCustom,
		Selectable: true, Total: -1, Unread: -1}, nil
}

func (a *Adapter) renameLabel(ctx context.Context, id, name string) error {
	err := a.call(ctx, http.MethodPatch, "/labels/"+url.PathEscape(id), nil, map[string]any{"name": name}, nil)
	if restutil.IsStatus(err, http.StatusConflict) {
		return &provider.PermanentError{Err: fmt.Errorf("gmail: %w", provider.ErrFolderExists)}
	}
	return err
}

// DeleteFolder implements provider.FolderManager: the label and the labels
// below it, deepest first.
func (a *Adapter) DeleteFolder(ctx context.Context, remoteID string) error {
	labels, err := a.listLabels(ctx)
	if err != nil {
		return err
	}
	cur, err := userLabel(labels, remoteID)
	if err != nil {
		if errors.Is(err, provider.ErrGone) {
			return nil
		}
		return err
	}
	defer a.labelsChanged()
	victims := []apiLabel{cur}
	for _, l := range labels {
		if strings.HasPrefix(l.Name, cur.Name+"/") {
			victims = append(victims, l)
		}
	}
	sort.Slice(victims, func(i, j int) bool { return len(victims[i].Name) > len(victims[j].Name) })
	for _, l := range victims {
		err := a.call(ctx, http.MethodDelete, "/labels/"+url.PathEscape(l.ID), nil, nil, nil)
		if err != nil && !restutil.IsStatus(err, http.StatusNotFound) {
			return err
		}
	}
	return nil
}
