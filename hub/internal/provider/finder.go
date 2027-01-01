package provider

import "context"

// MessageFinder is implemented by adapters that can look for a message in one
// folder by its Message-ID, asking the provider (not the local index). Used
// to learn whether a copy whose answer was lost arrived. Adapters without it
// may implement SentFinder, which does the same for most providers.
type MessageFinder interface {
	FindInFolder(ctx context.Context, folderRemoteID, messageIDHeader string) ([]MessageRef, error)
}
