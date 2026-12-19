package mailapi

import "context"

// RuleFolder is a folder as rule triggers and rule import see it.
type RuleFolder struct {
	ID        string
	MailboxID string
	Name      string
	Path      string // full path with the provider's separator normalised to "/"
	ParentID  string
	Role      string // inbox | sent | archive | trash | spam | drafts | custom | …
}

// RuleCore is what periodic, send and Quick Step rules and rule import need
// from mail-core beyond Core. It is optional: automation checks for it with a
// type assertion, so test doubles and older cores without it keep working
// (the features that need it then answer "not available").
type RuleCore interface {
	// MailboxFolders lists a mailbox's folders (every mailbox when mailboxID
	// is "").
	MailboxFolders(ctx context.Context, userID, mailboxID string) ([]RuleFolder, error)
	// FolderMessageIDs returns the newest messages (not drafts, not being
	// deleted) in any of the folders, newest first.
	FolderMessageIDs(ctx context.Context, userID string, folderIDs []string, limit int) ([]string, error)
	// CreateFolderPath creates a folder at the provider ("Parent/Child"
	// creates missing parents too) and returns it; an existing folder with
	// that path is returned as is.
	CreateFolderPath(ctx context.Context, userID, mailboxID, path string) (RuleFolder, error)
	// SentMessagesAfter returns the user's own sent mail (outgoing, in Sent)
	// stored after cursor, oldest first, and the cursor to pass next time.
	// A negative cursor returns no messages and the current cursor (start from
	// now).
	SentMessagesAfter(ctx context.Context, userID string, cursor int64, limit int) (ids []string, next int64, err error)
	// SetSignatureIfEmpty sets an identity's signature when it has none and
	// reports whether it did.
	SetSignatureIfEmpty(ctx context.Context, userID, identityID, html string) (bool, error)
}
