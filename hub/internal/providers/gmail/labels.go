package gmail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"postern/hub/internal/provider"
	"postern/hub/internal/providers/internal/restutil"
)

type apiLabel struct {
	ID                    string `json:"id"`
	Name                  string `json:"name"`
	Type                  string `json:"type,omitempty"`
	MessageListVisibility string `json:"messageListVisibility,omitempty"`
	LabelListVisibility   string `json:"labelListVisibility,omitempty"`
	MessagesTotal         *int   `json:"messagesTotal,omitempty"`
	MessagesUnread        *int   `json:"messagesUnread,omitempty"`
}

type systemLabel struct {
	role  provider.FolderRole
	name  string
	order int
}

// systemLabels are the system labels reported as folders. Everything else
// with type "system" (UNREAD, CHAT, CATEGORY_*) is skipped.
var systemLabels = map[string]systemLabel{
	labelInbox:     {provider.RoleInbox, "Inbox", 0},
	labelStarred:   {provider.RoleStarred, "Starred", 1},
	labelImportant: {provider.RoleImportant, "Important", 2},
	labelSent:      {provider.RoleSent, "Sent", 3},
	labelDraft:     {provider.RoleDrafts, "Drafts", 4},
	labelSpam:      {provider.RoleSpam, "Spam", 5},
	labelTrash:     {provider.RoleTrash, "Trash", 6},
}

func (a *Adapter) listLabels(ctx context.Context) ([]apiLabel, error) {
	var resp struct {
		Labels []apiLabel `json:"labels"`
	}
	if err := a.call(ctx, http.MethodGet, "/labels", nil, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Labels, nil
}

// labelsTTL is how long a Sync step trusts the label list it already has.
const labelsTTL = 5 * time.Minute

// syncLabels returns the label list for a Sync step. Listing labels is a
// round trip of its own, in front of every step: 130 of them during a
// backfill, one before each new mail reaches the inbox. Labels rarely
// change, so the list is read again only when it is older than labelsTTL or
// when something showed it is out of date (a message carrying a label that
// is not in it, a label this adapter created).
func (a *Adapter) syncLabels(ctx context.Context) ([]apiLabel, error) {
	a.labelMu.Lock()
	if a.labels != nil && !a.labelsStale && a.now().Sub(a.labelsAt) < labelsTTL {
		labels := a.labels
		a.labelMu.Unlock()
		return labels, nil
	}
	a.labelMu.Unlock()
	labels, err := a.listLabels(ctx)
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(labels))
	for _, l := range labels {
		known[l.ID] = true
	}
	a.labelMu.Lock()
	a.labels, a.labelsAt, a.labelsKnown, a.labelsStale = labels, a.now(), known, false
	a.labelMu.Unlock()
	return labels, nil
}

// noteLabels marks the label list out of date when ids contains a label it
// does not know.
func (a *Adapter) noteLabels(ids []string) {
	a.labelMu.Lock()
	defer a.labelMu.Unlock()
	if a.labelsKnown == nil || a.labelsStale {
		return
	}
	for _, id := range ids {
		if !a.labelsKnown[id] {
			a.labelsStale = true
			return
		}
	}
}

// labelsChanged makes the next Sync step read the label list again.
func (a *Adapter) labelsChanged() {
	a.labelMu.Lock()
	a.labelsStale = true
	a.labelMu.Unlock()
}

func (a *Adapter) getLabel(ctx context.Context, id string) (*apiLabel, error) {
	var l apiLabel
	if err := a.call(ctx, http.MethodGet, "/labels/"+url.PathEscape(id), nil, nil, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// buildFolders converts labels to folders (system roles first, then user
// labels by path), returns the set of folder IDs and a hash of the folder
// structure (counts excluded) used to detect changes between Sync steps.
func buildFolders(labels []apiLabel) ([]provider.Folder, map[string]bool, string) {
	byName := make(map[string]string)
	for _, l := range labels {
		if _, sys := systemLabels[l.ID]; !sys && l.Type != "system" && !isSkippedSystem(l.ID) {
			byName[l.Name] = l.ID
		}
	}
	var sys, user []provider.Folder
	for _, l := range labels {
		if sl, ok := systemLabels[l.ID]; ok {
			sys = append(sys, provider.Folder{
				RemoteID:   l.ID,
				Name:       sl.name,
				Path:       sl.name,
				Role:       sl.role,
				Selectable: true,
				Total:      -1,
				Unread:     -1,
			})
			continue
		}
		if l.Type == "system" || isSkippedSystem(l.ID) {
			continue
		}
		parentID, leaf := "", l.Name
		for i := strings.LastIndex(l.Name, "/"); i > 0; i = strings.LastIndex(l.Name[:i], "/") {
			if id, ok := byName[l.Name[:i]]; ok && id != l.ID {
				if rest := l.Name[i+1:]; rest != "" {
					parentID, leaf = id, rest
				}
				break
			}
		}
		user = append(user, provider.Folder{
			RemoteID:       l.ID,
			Name:           leaf,
			Path:           l.Name,
			ParentRemoteID: parentID,
			Role:           provider.RoleCustom,
			Selectable:     true,
			Total:          -1,
			Unread:         -1,
		})
	}
	sort.Slice(sys, func(i, j int) bool { return systemLabels[sys[i].RemoteID].order < systemLabels[sys[j].RemoteID].order })
	sort.Slice(user, func(i, j int) bool {
		if user[i].Path != user[j].Path {
			return user[i].Path < user[j].Path
		}
		return user[i].RemoteID < user[j].RemoteID
	})
	folders := append(sys, user...)
	set := make(map[string]bool, len(folders))
	h := sha256.New()
	for _, f := range folders {
		set[f.RemoteID] = true
		fmt.Fprintf(h, "%s\x1f%s\x1f%s\x1f%s\x1f%s\n", f.RemoteID, f.Name, f.Path, f.ParentRemoteID, f.Role)
	}
	if folders == nil {
		folders = []provider.Folder{}
	}
	return folders, set, hex.EncodeToString(h.Sum(nil))[:16]
}

func isSkippedSystem(id string) bool {
	return id == labelUnread || id == labelChat || strings.HasPrefix(id, "CATEGORY_")
}

// fillCounts sets Total/Unread for the system-role folders via labels.get.
// A label that vanished in between keeps -1.
func (a *Adapter) fillCounts(ctx context.Context, folders []provider.Folder) error {
	for i := range folders {
		if folders[i].Role == provider.RoleCustom {
			continue
		}
		l, err := a.getLabel(ctx, folders[i].RemoteID)
		if err != nil {
			if provider.IsPermanent(err) {
				continue
			}
			return err
		}
		if l.MessagesTotal != nil {
			folders[i].Total = *l.MessagesTotal
		}
		if l.MessagesUnread != nil {
			folders[i].Unread = *l.MessagesUnread
		}
	}
	return nil
}

// CreateFolder creates a user label. With a parent, the label is named
// "<parent name>/<name>" (Gmail's nesting convention). If a label with that
// name already exists it is returned instead.
func (a *Adapter) CreateFolder(ctx context.Context, name, parentRemoteID string) (provider.Folder, error) {
	name = strings.Trim(strings.TrimSpace(name), "/")
	if name == "" {
		return provider.Folder{}, &provider.PermanentError{Err: errors.New("gmail: empty label name")}
	}
	full := name
	if parentRemoteID != "" {
		parent, err := a.getLabel(ctx, parentRemoteID)
		if err != nil {
			return provider.Folder{}, err
		}
		if _, sys := systemLabels[parent.ID]; sys || parent.Type == "system" {
			return provider.Folder{}, &provider.PermanentError{Err: errors.New("gmail: labels cannot be nested under system labels")}
		}
		full = parent.Name + "/" + name
	}
	req := apiLabel{Name: full, LabelListVisibility: "labelShow", MessageListVisibility: "show"}
	var created apiLabel
	err := a.call(ctx, http.MethodPost, "/labels", nil, req, &created)
	a.labelsChanged()
	if restutil.IsStatus(err, http.StatusConflict) {
		labels, lerr := a.listLabels(ctx)
		if lerr != nil {
			return provider.Folder{}, lerr
		}
		found := false
		for _, l := range labels {
			if strings.EqualFold(l.Name, full) {
				created, found = l, true
				break
			}
		}
		if !found {
			return provider.Folder{}, err
		}
	} else if err != nil {
		return provider.Folder{}, err
	}
	return provider.Folder{
		RemoteID:       created.ID,
		Name:           name,
		Path:           created.Name,
		ParentRemoteID: parentRemoteID,
		Role:           provider.RoleCustom,
		Selectable:     true,
		Total:          -1,
		Unread:         -1,
	}, nil
}
