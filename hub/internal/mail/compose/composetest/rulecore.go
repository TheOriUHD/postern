package composetest

import (
	"context"
	"sort"
	"strings"
	"sync"

	"postern/hub/internal/mail/mailapi"
)

// The fake's mailapi.RuleCore (rule triggers, Quick Steps, rule import).
// Folders are registered with AddRuleFolder; a message is in the folders of
// its Message.FolderIDs. Sent copies are announced with AddSent.

var _ mailapi.RuleCore = (*Core)(nil)

type ruleState struct {
	mu      sync.Mutex
	folders []mailapi.RuleFolder
	created []string
	sent    []sentEntry
	n       int64
	// NoFolderCreate makes CreateFolderPath fail.
	noCreate bool
}

type sentEntry struct {
	userID, id string
	n          int64
}

var ruleStates sync.Map // *Core → *ruleState

func (c *Core) rs() *ruleState {
	v, _ := ruleStates.LoadOrStore(c, &ruleState{})
	return v.(*ruleState)
}

// AddRuleFolder registers a folder.
func (c *Core) AddRuleFolder(f mailapi.RuleFolder) {
	st := c.rs()
	st.mu.Lock()
	defer st.mu.Unlock()
	if f.Role == "" {
		f.Role = "custom"
	}
	if f.Path == "" {
		f.Path = f.Name
	}
	st.folders = append(st.folders, f)
}

// CreatedFolders are the paths CreateFolderPath created.
func (c *Core) CreatedFolders() []string {
	st := c.rs()
	st.mu.Lock()
	defer st.mu.Unlock()
	return append([]string(nil), st.created...)
}

// AddSent announces a sent copy (SentMessagesAfter).
func (c *Core) AddSent(userID, messageID string) {
	st := c.rs()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.n++
	st.sent = append(st.sent, sentEntry{userID: userID, id: messageID, n: st.n})
}

// MailboxFolders implements mailapi.RuleCore.
func (c *Core) MailboxFolders(_ context.Context, _ string, mailboxID string) ([]mailapi.RuleFolder, error) {
	st := c.rs()
	st.mu.Lock()
	defer st.mu.Unlock()
	out := []mailapi.RuleFolder{}
	for _, f := range st.folders {
		if mailboxID == "" || f.MailboxID == mailboxID {
			out = append(out, f)
		}
	}
	return out, nil
}

// FolderMessageIDs implements mailapi.RuleCore (newest Date first).
func (c *Core) FolderMessageIDs(_ context.Context, userID string, folderIDs []string, limit int) ([]string, error) {
	want := map[string]bool{}
	for _, id := range folderIDs {
		want[id] = true
	}
	c.mu.Lock()
	var msgs []mailapi.Message
	for _, m := range c.messages {
		if m.userID != userID || m.content.Message.IsDraft {
			continue
		}
		for _, f := range m.content.Message.FolderIDs {
			if want[f] {
				msgs = append(msgs, m.content.Message)
				break
			}
		}
	}
	c.mu.Unlock()
	sort.Slice(msgs, func(i, j int) bool {
		if msgs[i].Date != msgs[j].Date {
			return msgs[i].Date > msgs[j].Date
		}
		return msgs[i].ID > msgs[j].ID
	})
	out := []string{}
	for _, m := range msgs {
		if len(out) == limit {
			break
		}
		out = append(out, m.ID)
	}
	return out, nil
}

// CreateFolderPath implements mailapi.RuleCore.
func (c *Core) CreateFolderPath(_ context.Context, _, mailboxID, path string) (mailapi.RuleFolder, error) {
	st := c.rs()
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, f := range st.folders {
		if f.MailboxID == mailboxID && strings.EqualFold(f.Path, path) {
			return f, nil
		}
	}
	if st.noCreate {
		return mailapi.RuleFolder{}, mailapi.ErrNotFound
	}
	parts := strings.Split(path, "/")
	f := mailapi.RuleFolder{ID: "fld_new_" + strings.ToLower(strings.ReplaceAll(path, "/", "_")), MailboxID: mailboxID,
		Name: parts[len(parts)-1], Path: path, Role: "custom"}
	st.folders = append(st.folders, f)
	st.created = append(st.created, path)
	return f, nil
}

// SentMessagesAfter implements mailapi.RuleCore.
func (c *Core) SentMessagesAfter(_ context.Context, userID string, cursor int64, limit int) ([]string, int64, error) {
	st := c.rs()
	st.mu.Lock()
	defer st.mu.Unlock()
	if cursor < 0 {
		return []string{}, st.n, nil
	}
	out := []string{}
	next := cursor
	for _, e := range st.sent {
		if e.n <= cursor || e.userID != userID {
			continue
		}
		if len(out) == limit {
			return out, next, nil
		}
		out = append(out, e.id)
		next = e.n
	}
	if st.n > next {
		next = st.n
	}
	return out, next, nil
}

// SetSignatureIfEmpty implements mailapi.RuleCore.
func (c *Core) SetSignatureIfEmpty(_ context.Context, userID, identityID, html string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, id := range c.identities[userID] {
		if id.ID == identityID && strings.TrimSpace(id.SignatureHTML) == "" && html != "" {
			c.identities[userID][i].SignatureHTML = html
			return true, nil
		}
	}
	return false, nil
}
