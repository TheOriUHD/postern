package mail

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/automation"
	"postern/hub/internal/provider"
	"postern/hub/internal/store"
)

// Out-of-office and the mailbox's own server filters (batch 2I).
//
//	GET /api/v1/mailboxes/{id}/out-of-office → OutOfOffice
//	PUT /api/v1/mailboxes/{id}/out-of-office OutOfOfficeInput → OutOfOffice
//	GET /api/v1/mailboxes/{id}/server-filters → ServerFilterList
//
// The responder runs at the provider where it can (provider.VacationResponder:
// Gmail, Graph, JMAP, Sieve over ManageSieve); the provider is the source of
// truth and GET reads it there. Where the adapter has none
// (provider.ErrNotSupported: plain IMAP without ManageSieve, devmail) the
// Hub answers new Inbox mail itself (via "hub", automation.AnswerOutOfOffice).
// mail_out_of_office keeps what Postern last set: the Hub's own responder,
// the range edges of Sieve servers without "date" (outOfOfficeLoop), and
// what to show while the provider asks for a permission.

// OutOfOffice is protocol OutOfOffice.
type OutOfOffice struct {
	Enabled         bool   `json:"enabled"`
	Start           string `json:"start,omitempty"`
	End             string `json:"end,omitempty"`
	Subject         string `json:"subject"`
	Message         string `json:"message"`
	ExternalMessage string `json:"externalMessage,omitempty"`
	ContactsOnly    bool   `json:"contactsOnly,omitempty"`
	Via             string `json:"via"`
	Active          bool   `json:"active"`
	NeedsPermission bool   `json:"needsPermission,omitempty"`
	Error           string `json:"error,omitempty"`
}

// OutOfOfficeInput is protocol OutOfOfficeInput.
type OutOfOfficeInput struct {
	Enabled         bool    `json:"enabled"`
	Start           *string `json:"start"`
	End             *string `json:"end"`
	Subject         string  `json:"subject"`
	Message         string  `json:"message"`
	ExternalMessage *string `json:"externalMessage"`
	ContactsOnly    *bool   `json:"contactsOnly"`
}

// ServerFilterList is protocol ServerFilterList.
type ServerFilterList struct {
	Source          string         `json:"source"`
	Filters         []ServerFilter `json:"filters"`
	ManageURL       string         `json:"manageUrl,omitempty"`
	NeedsPermission bool           `json:"needsPermission,omitempty"`
	Error           string         `json:"error,omitempty"`
}

// ServerFilter is one entry of ServerFilterList.filters.
type ServerFilter struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Enabled bool   `json:"enabled"`
}

const (
	viaHub = "hub"
	// providerSettingsTimeout bounds one provider settings call.
	providerSettingsTimeout = 30 * time.Second
	oooMaxSubject           = 300
	oooMaxMessage           = 20000
	// oooNewMailWindow: the Hub answers only mail received this recently
	// (a mailbox that comes back from a pause does not answer old mail).
	oooNewMailWindow = 48 * time.Hour
	// oooEdgeEvery: how often the range edges of Sieve responders are checked.
	oooEdgeEvery = time.Minute
)

// oooRow is a mail_out_of_office row.
type oooRow struct {
	UserID, MailboxID, Via string
	V                      provider.Vacation
	AppliedActive          bool
}

func (r *oooRow) active(now time.Time) bool { return vacationActive(&r.V, now) }

func vacationActive(v *provider.Vacation, now time.Time) bool {
	return v.Enabled && (v.Start.IsZero() || !now.Before(v.Start)) && (v.End.IsZero() || now.Before(v.End))
}

func fmtOOOTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func parseOOOTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

const oooCols = `user_id, mailbox_id, via, enabled, start_at, end_at, subject, message, external_message, contacts_only, applied_active`

func scanOOO(sc interface{ Scan(...any) error }) (*oooRow, error) {
	var r oooRow
	var start, end string
	if err := sc.Scan(&r.UserID, &r.MailboxID, &r.Via, &r.V.Enabled, &start, &end, &r.V.Subject, &r.V.Message,
		&r.V.ExternalMessage, &r.V.ContactsOnly, &r.AppliedActive); err != nil {
		return nil, err
	}
	r.V.Start, r.V.End = parseOOOTime(start), parseOOOTime(end)
	return &r, nil
}

func (s *Service) loadOOO(ctx context.Context, userID, mailboxID string) (*oooRow, error) {
	r, err := scanOOO(s.d.Store.R.QueryRowContext(ctx, `SELECT `+oooCols+` FROM mail_out_of_office WHERE user_id = ? AND mailbox_id = ?`,
		userID, mailboxID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// saveOOO stores what Postern set. A new or changed Hub responder forgets
// whom it answered, so the next absence answers everyone again.
func (s *Service) saveOOO(ctx context.Context, r *oooRow) error {
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO mail_out_of_office(`+oooCols+`, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(user_id, mailbox_id) DO UPDATE SET via = excluded.via, enabled = excluded.enabled, start_at = excluded.start_at,
			end_at = excluded.end_at, subject = excluded.subject, message = excluded.message, external_message = excluded.external_message,
			contacts_only = excluded.contacts_only, applied_active = excluded.applied_active, updated_at = excluded.updated_at`,
			r.UserID, r.MailboxID, r.Via, r.V.Enabled, fmtOOOTime(r.V.Start), fmtOOOTime(r.V.End), r.V.Subject, r.V.Message,
			r.V.ExternalMessage, r.V.ContactsOnly, r.AppliedActive, store.Now())
		if err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM mail_out_of_office_replied WHERE user_id = ? AND mailbox_id = ?`, r.UserID, r.MailboxID)
		return err
	})
}

func oooView(v *provider.Vacation, via string, now time.Time) OutOfOffice {
	o := OutOfOffice{Enabled: v.Enabled, Start: fmtOOOTime(v.Start), End: fmtOOOTime(v.End), Subject: v.Subject, Message: v.Message,
		ExternalMessage: v.ExternalMessage, ContactsOnly: v.ContactsOnly, Via: via, Active: vacationActive(v, now)}
	if via != "graph" {
		o.ExternalMessage = "" // only Outlook has a second text
	}
	return o
}

// providerAdapter builds a fresh adapter for a settings call (no sync
// connection is involved; the caller closes it).
func (s *Service) providerAdapter(ctx context.Context, m *mailboxRow) (provider.Adapter, error) {
	a, err := s.buildAdapter(ctx, m)
	if err != nil {
		return nil, err
	}
	if va, ok := a.(interface{ SetVacationAddresses([]string) }); ok {
		va.SetVacationAddresses(s.mailboxAddresses(ctx, m))
	}
	return a, nil
}

// mailboxAddresses: the mailbox's address and its identities' addresses.
func (s *Service) mailboxAddresses(ctx context.Context, m *mailboxRow) []string {
	out := []string{strings.ToLower(m.Email)}
	ids, _ := s.Identities(ctx, m.UserID)
	for _, id := range ids {
		e := strings.ToLower(strings.TrimSpace(id.Email))
		if id.MailboxID != m.ID || e == "" {
			continue
		}
		dup := false
		for _, x := range out {
			dup = dup || x == e
		}
		if !dup {
			out = append(out, e)
		}
	}
	return out
}

func providerName(via string) string {
	switch via {
	case "gmail":
		return "Gmail"
	case "graph":
		return "Outlook"
	case "jmap":
		return "your mail provider (JMAP)"
	case "sieve":
		return "your mail provider (Sieve)"
	}
	return "your mail provider"
}

// getOutOfOffice reads the responder of a mailbox.
func (s *Service) getOutOfOffice(ctx context.Context, userID, mailboxID string) (OutOfOffice, error) {
	m, err := s.loadMailbox(ctx, s.d.Store.R, userID, mailboxID)
	if err != nil {
		return OutOfOffice{}, httpx.NotFound("Mailbox")
	}
	now := s.nowUTC()
	stored, err := s.loadOOO(ctx, userID, m.ID)
	if err != nil {
		return OutOfOffice{}, err
	}
	hubView := func() OutOfOffice {
		if stored != nil && stored.Via == viaHub {
			return oooView(&stored.V, viaHub, now)
		}
		return OutOfOffice{Via: viaHub}
	}
	// The Hub answers for this mailbox until the user saves again.
	if stored != nil && stored.Via == viaHub && stored.V.Enabled {
		return hubView(), nil
	}
	a, err := s.providerAdapter(ctx, m)
	if err != nil {
		o := hubView()
		o.Error = "Could not open the mailbox: " + err.Error()
		return o, nil
	}
	defer a.Close()
	vr, ok := a.(provider.VacationResponder)
	if !ok {
		return hubView(), nil
	}
	via := vr.VacationVia()
	storedView := func() OutOfOffice {
		if stored != nil && stored.Via == via {
			return oooView(&stored.V, via, now)
		}
		return OutOfOffice{Via: via}
	}
	pctx, cancel := context.WithTimeout(ctx, providerSettingsTimeout)
	defer cancel()
	v, err := vr.GetVacation(pctx)
	switch {
	case errors.Is(err, provider.ErrNotSupported):
		return hubView(), nil
	case errors.Is(err, provider.ErrNeedsPermission):
		o := storedView()
		o.NeedsPermission = true
		return o, nil
	case err != nil:
		o := storedView()
		o.Error = "Could not read the out-of-office from " + providerName(via) + ": " + err.Error()
		return o, nil
	}
	return oooView(v, via, now), nil
}

// putOutOfOffice changes the responder: at the provider when it has one,
// else on the Hub.
func (s *Service) putOutOfOffice(ctx context.Context, userID, mailboxID string, in OutOfOfficeInput) (OutOfOffice, error) {
	v, err := vacationInput(in)
	if err != nil {
		return OutOfOffice{}, err
	}
	m, err := s.loadMailbox(ctx, s.d.Store.R, userID, mailboxID)
	if err != nil {
		return OutOfOffice{}, httpx.NotFound("Mailbox")
	}
	now := s.nowUTC()
	row := &oooRow{UserID: userID, MailboxID: m.ID, Via: viaHub, V: v, AppliedActive: vacationActive(&v, now)}
	a, err := s.providerAdapter(ctx, m)
	if err != nil {
		return OutOfOffice{}, httpx.Errorf(http.StatusBadGateway, httpx.CodeProviderError, "Could not open the mailbox: %v", err)
	}
	defer a.Close()
	if vr, ok := a.(provider.VacationResponder); ok {
		via := vr.VacationVia()
		pctx, cancel := context.WithTimeout(ctx, providerSettingsTimeout)
		err := vr.SetVacation(pctx, v)
		cancel()
		switch {
		case err == nil:
			row.Via = via
		case errors.Is(err, provider.ErrNotSupported):
			// No responder at the provider: the Hub answers.
		case errors.Is(err, provider.ErrNeedsPermission):
			// Nothing was changed: show what is there, offer the grant.
			o, gerr := s.getOutOfOffice(ctx, userID, m.ID)
			if gerr != nil {
				return OutOfOffice{}, gerr
			}
			if o.Via != via {
				o = OutOfOffice{Via: via}
			}
			o.NeedsPermission = true
			return o, nil
		default:
			return OutOfOffice{}, httpx.Errorf(http.StatusBadGateway, httpx.CodeProviderError,
				"%s did not take the out-of-office: %v", providerName(via), err)
		}
	}
	if err := s.saveOOO(ctx, row); err != nil {
		return OutOfOffice{}, err
	}
	return oooView(&row.V, row.Via, now), nil
}

// vacationInput validates OutOfOfficeInput.
func vacationInput(in OutOfOfficeInput) (provider.Vacation, error) {
	v := provider.Vacation{Enabled: in.Enabled, Subject: strings.TrimSpace(in.Subject), Message: strings.TrimRight(in.Message, " \t\r\n")}
	if in.ExternalMessage != nil {
		v.ExternalMessage = strings.TrimRight(*in.ExternalMessage, " \t\r\n")
	}
	if in.ContactsOnly != nil {
		v.ContactsOnly = *in.ContactsOnly
	}
	for _, x := range []struct {
		p   *string
		dst *time.Time
		n   string
	}{{in.Start, &v.Start, "start"}, {in.End, &v.End, "end"}} {
		if x.p == nil || strings.TrimSpace(*x.p) == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*x.p))
		if err != nil {
			return v, httpx.BadRequest("Invalid %s: use an ISO date and time", x.n)
		}
		*x.dst = t.UTC().Truncate(time.Second)
	}
	switch {
	case !v.Start.IsZero() && !v.End.IsZero() && !v.End.After(v.Start):
		return v, httpx.BadRequest("The end must be after the start")
	case len(v.Subject) > oooMaxSubject:
		return v, httpx.BadRequest("The subject is too long")
	case len(v.Message) > oooMaxMessage || len(v.ExternalMessage) > oooMaxMessage:
		return v, httpx.BadRequest("The message is too long")
	case v.Enabled && strings.TrimSpace(v.Message) == "":
		return v, httpx.BadRequest("Write the message to send")
	}
	return v, nil
}

func (s *Service) hGetOutOfOffice(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	o, err := s.getOutOfOffice(r.Context(), p.UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	return httpx.OK(w, o)
}

func (s *Service) hPutOutOfOffice(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in OutOfOfficeInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	o, err := s.putOutOfOffice(r.Context(), p.UserID, r.PathValue("id"), in)
	if err != nil {
		return err
	}
	return httpx.OK(w, o)
}

// ─── server filters ───

func (s *Service) hServerFilters(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	m, err := s.loadMailbox(ctx, s.d.Store.R, p.UserID, r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("Mailbox")
	}
	out := ServerFilterList{Source: "none", Filters: []ServerFilter{}}
	a, err := s.buildAdapter(ctx, m)
	if err != nil {
		out.Error = "Could not open the mailbox: " + err.Error()
		return httpx.OK(w, out)
	}
	defer a.Close()
	fl, ok := a.(provider.ServerFilterLister)
	if !ok {
		return httpx.OK(w, out)
	}
	pctx, cancel := context.WithTimeout(ctx, providerSettingsTimeout)
	defer cancel()
	src, filters, manage, err := fl.ServerFilters(pctx)
	out.Source, out.ManageURL = src, manage
	if out.Source == "" {
		out.Source = "none"
	}
	switch {
	case errors.Is(err, provider.ErrNotSupported):
		out.Source, out.ManageURL = "none", ""
	case errors.Is(err, provider.ErrNeedsPermission):
		out.NeedsPermission = true
	case err != nil:
		out.Error = "Could not read the filters at " + providerName(src) + ": " + err.Error()
	}
	for _, f := range filters {
		out.Filters = append(out.Filters, ServerFilter{ID: f.ID, Name: f.Name, Summary: f.Summary, Enabled: f.Enabled})
	}
	return httpx.OK(w, out)
}

// ─── the Hub's own responder and the Sieve range edges ───

// answerOutOfOffice answers new mail of a mailbox whose out-of-office runs
// on the Hub (settleNewMail calls it after the rules).
func (s *Service) answerOutOfOffice(ctx context.Context, userID, mailboxID string, msgIDs []string) {
	if s.client() || s.automation == nil || len(msgIDs) == 0 {
		return
	}
	row, err := s.loadOOO(ctx, userID, mailboxID)
	if err != nil || row == nil || row.Via != viaHub {
		return
	}
	now := s.nowUTC()
	if !row.active(now) {
		return
	}
	since := now.Add(-oooNewMailWindow)
	if row.V.Start.After(since) {
		since = row.V.Start
	}
	n, err := s.automation.AnswerOutOfOffice(ctx, userID, mailboxID, msgIDs,
		automation.OutOfOfficeReply{Subject: row.V.Subject, Text: row.V.Message, Since: since})
	if err != nil {
		s.log.Warn("out-of-office answers", "mailbox", mailboxID, "err", err)
	} else if n > 0 {
		s.log.Debug("out-of-office answers queued", "mailbox", mailboxID, "n", n)
	}
}

// outOfOfficeLoop rewrites Sieve responders at their range edges (servers
// without "date" cannot keep the range themselves) and tidies up.
func (s *Service) outOfOfficeLoop(ctx context.Context) {
	t := time.NewTicker(oooEdgeEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.outOfOfficeEdges(ctx)
	}
}

func (s *Service) outOfOfficeEdges(ctx context.Context) {
	now := s.nowUTC()
	// Rows of deleted mailboxes, and answered senders past the window.
	_ = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`DELETE FROM mail_out_of_office WHERE mailbox_id NOT IN (SELECT id FROM mail_mailboxes)`); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM mail_out_of_office_replied WHERE replied_at < ?`,
			store.FormatTime(now.Add(-automation.OutOfOfficeEvery)))
		return err
	})
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT `+oooCols+` FROM mail_out_of_office
		WHERE via = 'sieve' AND enabled = 1 AND (start_at != '' OR end_at != '')`)
	if err != nil {
		return
	}
	var due []*oooRow
	for rows.Next() {
		r, err := scanOOO(rows)
		if err == nil && r.active(now) != r.AppliedActive {
			due = append(due, r)
		}
	}
	rows.Close()
	for _, r := range due {
		if err := s.applySieveEdge(ctx, r, now); err != nil {
			s.log.Warn("out-of-office: range edge", "mailbox", r.MailboxID, "err", err)
		}
	}
}

func (s *Service) applySieveEdge(ctx context.Context, r *oooRow, now time.Time) error {
	m, err := s.loadMailbox(ctx, s.d.Store.R, r.UserID, r.MailboxID)
	if err != nil {
		return err
	}
	a, err := s.providerAdapter(ctx, m)
	if err != nil {
		return err
	}
	defer a.Close()
	vr, ok := a.(provider.VacationResponder)
	if !ok || vr.VacationVia() != r.Via {
		return nil
	}
	pctx, cancel := context.WithTimeout(ctx, providerSettingsTimeout)
	defer cancel()
	if err := vr.SetVacation(pctx, r.V); err != nil {
		return err
	}
	return s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`UPDATE mail_out_of_office SET applied_active = ? WHERE user_id = ? AND mailbox_id = ?`,
			r.active(now), r.UserID, r.MailboxID)
		return err
	})
}
