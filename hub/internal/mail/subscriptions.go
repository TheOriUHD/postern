package mail

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// Subscriptions (the "Manage subscriptions" view) group the mailing lists
// and newsletters in the index: every message with a List-Id or a
// List-Unsubscribe header, received in the last year, not sent by the user
// and not in Trash or Spam. A list is keyed by its List-Id, a sender without
// one by its address. Actions reuse the ordinary commands: thread.unsubscribe
// on ThreadID, thread.archive on InboxThreadIDs, sender.block on Email.

// Subscription is protocol Subscription.
type Subscription struct {
	ID         string   `json:"id"` // "list:<List-Id>" | "from:<address>"
	Name       string   `json:"name"`
	Email      string   `json:"email"`
	ListID     string   `json:"listId,omitempty"`
	MailboxIDs []string `json:"mailboxIds"`
	// RecentCount counts messages of the last Days days.
	RecentCount int    `json:"recentCount"`
	LastDate    string `json:"lastDate"`
	// ThreadID is the newest conversation carrying unsubscribe information
	// ("" when the list offers none).
	ThreadID string `json:"threadId,omitempty"`
	// Unsubscribe is what the newest unsubscribe information offers, in the
	// order the engine uses it: oneclick | url | mailto, "" when there is none.
	Unsubscribe    string   `json:"unsubscribe,omitempty"`
	InboxThreadIDs []string `json:"inboxThreadIds"`
	Blocked        bool     `json:"blocked"`
	// UnsubscribedAt is when this engine last unsubscribed (one-click or email).
	UnsubscribedAt string `json:"unsubscribedAt,omitempty"`
}

const (
	subscriptionWindow    = 365 * 24 * time.Hour
	maxSubscriptions      = 1000
	maxInboxThreadsPerSub = 500
)

func subscriptionKey(listID, fromEmail string) string {
	if listID != "" {
		return "list:" + listID
	}
	return "from:" + fromEmail
}

func unsubscribeMethod(lu *mailapi.ListUnsubscribe) string {
	switch {
	case lu == nil:
		return ""
	case lu.OneClick && lu.URL != "":
		return "oneclick"
	case lu.URL != "":
		return "url"
	case lu.Mailto != "":
		return "mailto"
	}
	return ""
}

// subscriptions aggregates the user's lists; recent is the window of
// RecentCount.
func (s *Service) subscriptions(ctx context.Context, userID string, recent time.Duration) ([]Subscription, error) {
	now := s.now()
	since := store.FormatTime(now.Add(-subscriptionWindow))
	recentSince := store.FormatTime(now.Add(-recent))
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT list_id, from_email, from_name, thread_id, mailbox_id, received_at,
			COALESCE(list_unsub, ''), in_inbox
		FROM mail_messages
		WHERE user_id = ? AND received_at >= ? AND (list_id <> '' OR list_unsub IS NOT NULL)
			AND outgoing = 0 AND draft = 0 AND deleting = 0 AND in_trash = 0 AND in_spam = 0 AND from_email <> ''
		ORDER BY received_at DESC`, userID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byKey := map[string]*Subscription{}
	var order []*Subscription
	seenMbx := map[string]map[string]bool{}
	seenThread := map[string]map[string]bool{}
	for rows.Next() {
		var listID, email, name, threadID, mailboxID, received, unsub string
		var inInbox bool
		if err := rows.Scan(&listID, &email, &name, &threadID, &mailboxID, &received, &unsub, &inInbox); err != nil {
			return nil, err
		}
		key := subscriptionKey(listID, email)
		sub := byKey[key]
		if sub == nil {
			// Newest message first: it names the list.
			sub = &Subscription{ID: key, Name: name, Email: email, ListID: listID, LastDate: received,
				MailboxIDs: []string{}, InboxThreadIDs: []string{}}
			byKey[key] = sub
			order = append(order, sub)
			seenMbx[key] = map[string]bool{}
			seenThread[key] = map[string]bool{}
		}
		if sub.Name == "" && name != "" {
			sub.Name = name
		}
		if received >= recentSince {
			sub.RecentCount++
		}
		if !seenMbx[key][mailboxID] {
			seenMbx[key][mailboxID] = true
			sub.MailboxIDs = append(sub.MailboxIDs, mailboxID)
		}
		if sub.ThreadID == "" && unsub != "" {
			if m := unsubscribeMethod(parseJSON[*mailapi.ListUnsubscribe](unsub)); m != "" {
				sub.ThreadID, sub.Unsubscribe = threadID, m
			}
		}
		if inInbox && !seenThread[key][threadID] && len(sub.InboxThreadIDs) < maxInboxThreadsPerSub {
			seenThread[key][threadID] = true
			sub.InboxThreadIDs = append(sub.InboxThreadIDs, threadID)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	emails := make([]string, 0, len(order))
	for _, sub := range order {
		emails = append(emails, sub.Email)
	}
	senders, err := s.loadSenders(ctx, s.d.Store.R, userID, emails)
	if err != nil {
		return nil, err
	}
	unsubs, err := s.unsubscribedKeys(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, sub := range order {
		if r := senders[sub.Email]; r != nil && r.Blocked {
			sub.Blocked = true
		}
		sub.UnsubscribedAt = unsubs[sub.ID]
	}
	out := make([]Subscription, 0, len(order))
	for _, sub := range order {
		out = append(out, *sub)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].RecentCount != out[j].RecentCount {
			return out[i].RecentCount > out[j].RecentCount
		}
		return out[i].LastDate > out[j].LastDate
	})
	if len(out) > maxSubscriptions {
		out = out[:maxSubscriptions]
	}
	return out, nil
}

func (s *Service) unsubscribedKeys(ctx context.Context, userID string) (map[string]string, error) {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT sub_key, created_at FROM mail_unsubscribes WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, at string
		if err := rows.Scan(&k, &at); err != nil {
			return nil, err
		}
		out[k] = at
	}
	return out, rows.Err()
}

// noteUnsubscribed records a successful thread.unsubscribe the engine
// carried out itself (not "url": the user still has to finish on the page).
func (s *Service) noteUnsubscribed(ctx context.Context, userID, threadID string, data any) {
	b, err := json.Marshal(data)
	if err != nil {
		return
	}
	var res struct {
		Method string `json:"method"`
	}
	if json.Unmarshal(b, &res) != nil || (res.Method != "oneclick" && res.Method != "mailto_sent") {
		return
	}
	var listID, email string
	err = s.d.Store.R.QueryRowContext(ctx, `SELECT list_id, from_email FROM mail_messages
		WHERE user_id = ? AND thread_id = ? AND list_unsub IS NOT NULL AND outgoing = 0 ORDER BY date DESC LIMIT 1`,
		userID, threadID).Scan(&listID, &email)
	if err != nil {
		return
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO mail_unsubscribes(user_id, sub_key, method, created_at) VALUES (?, ?, ?, ?)
			ON CONFLICT(user_id, sub_key) DO UPDATE SET method = excluded.method, created_at = excluded.created_at`,
			userID, subscriptionKey(listID, email), res.Method, store.FormatTime(s.now()))
		return err
	})
	if err != nil {
		s.log.Warn("record unsubscribe", "err", err)
	}
}

// hSubscriptions is GET /api/v1/subscriptions?days=30.
func (s *Service) hSubscriptions(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 365 {
			return httpx.BadRequest("days must be between 1 and 365")
		}
		days = n
	}
	subs, err := s.subscriptions(r.Context(), p.UserID, time.Duration(days)*24*time.Hour)
	if err != nil {
		return err
	}
	return httpx.OK(w, map[string]any{"subscriptions": subs, "days": days})
}
