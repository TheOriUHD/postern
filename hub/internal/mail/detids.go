package mail

import (
	"crypto/sha256"
	"encoding/base32"
	"strings"

	"postern/hub/internal/ids"
	"postern/hub/internal/provider"
)

// Deterministic identities (docs/dev/DIRECT-MODE.md §4): every engine (the
// Hub and each device) computes the same folder and message IDs for the same
// remote objects, so rules, folder prefs and moves agree across engines.
// Thread IDs stay random (local to each engine).

var detEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// detID returns prefix + "_" + the first 26 chars of the lowercase base32
// (RFC 4648 alphabet, no padding) of sha256(parts joined by "\x00").
func detID(prefix string, parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return prefix + "_" + strings.ToLower(detEncoding.EncodeToString(h[:]))[:26]
}

// FolderID is the deterministic folder ID: sha256(mailboxId + "\x00" + folderRemoteId).
func FolderID(mailboxID, folderRemoteID string) string {
	return detID(ids.Folder, mailboxID, folderRemoteID)
}

// MessageID is the deterministic message ID: sha256(mailboxId + "\x00" + MessageRef.Key()).
func MessageID(mailboxID string, ref provider.MessageRef) string {
	return detID(ids.Message, mailboxID, ref.Key())
}

// MarkID is the ID of the mark for a normalized Message-ID header.
func MarkID(messageIDHeader string) string { return detID("mrk", messageIDHeader) }

// SenderID is the ID of the sender decisions for an email address.
func SenderID(email string) string { return detID("snd", lower(email)) }

// NormalizeMessageID normalizes a Message-ID header for marks: lowercase,
// without surrounding whitespace and angle brackets.
func NormalizeMessageID(h string) string { return normMsgID(h) }

// markKey is the key of a message's mark: its normalized Message-ID header,
// or "id:<message id>" for messages without one.
func markKey(m *msgRow) string {
	if k := normMsgID(m.MessageIDHeader); k != "" {
		return k
	}
	return "id:" + m.ID
}
