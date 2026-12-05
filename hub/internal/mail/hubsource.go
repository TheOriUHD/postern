package mail

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"postern/hub/internal/httpx"
)

// Message sources between a device and its Hub.
//
// A device engine downloads mail from the providers itself, which is slow
// while it still fetches the mailbox for the first time, and every device
// repeats it. The Hub has usually stored the message already, so the device
// asks the Hub first (GET /api/v1/message-source) and falls back to the
// provider when the Hub has no copy, is unreachable or answers slowly.

// maxHubSource: larger sources are left to the provider fetch (the answer is
// held in memory on both sides).
const maxHubSource = 20 << 20

// MessageSource is the answer of GET /api/v1/message-source.
type MessageSource struct {
	Source []byte `json:"source"` // RFC 5322, base64 in JSON
}

// hMessageSource returns the stored source of the user's message with this
// Message-ID in this mailbox. Only what is already on disk: it never makes
// the Hub fetch from the provider (404 instead).
func (s *Service) hMessageSource(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	q := r.URL.Query()
	mailbox, msgID := q.Get("mailbox"), strings.Trim(strings.TrimSpace(q.Get("messageId")), "<>")
	if mailbox == "" || msgID == "" {
		return httpx.BadRequest("mailbox and messageId are required")
	}
	ctx := r.Context()
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT id, message_id_header FROM mail_messages
		WHERE user_id = ? AND mailbox_id = ? AND message_id_header <> '' AND body_state = 'available' AND stale = 0 AND deleting = 0
		AND (message_id_header = ? OR message_id_header = ?) LIMIT 4`, p.UserID, mailbox, msgID, "<"+msgID+">")
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id, hdr string
		if rows.Scan(&id, &hdr) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		if s.hasOmittedParts(ctx, id) {
			continue // the stored source lacks its large parts
		}
		raw, err := s.readBodyBlob(ctx, p.UserID, id, "eml")
		if err != nil || len(raw) == 0 || len(raw) > maxHubSource {
			continue
		}
		return httpx.OK(w, MessageSource{Source: raw})
	}
	return httpx.NotFound("Message source")
}

// sourceFromHub asks the Hub for m's source (device engines only). nil: not
// there, not reachable, or not in time; the caller fetches from the provider.
func (s *Service) sourceFromHub(ctx context.Context, m *msgRow, waiting bool) []byte {
	if !s.client() || s.opts.Control == nil || m.MessageIDHeader == "" || s.hubDownFor() > 0 {
		return nil
	}
	// Someone waiting must not wait long for a Hub on a bad link; background
	// fetches can afford more.
	timeout := 4 * time.Second
	if !waiting {
		timeout = 15 * time.Second
	}
	hctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var out MessageSource
	path := "/api/v1/message-source?mailbox=" + url.QueryEscape(m.MailboxID) + "&messageId=" + url.QueryEscape(strings.Trim(strings.TrimSpace(m.MessageIDHeader), "<>"))
	if err := s.opts.Control.HubJSON(hctx, http.MethodGet, path, nil, &out); err != nil || len(out.Source) == 0 {
		return nil
	}
	return out.Source
}
