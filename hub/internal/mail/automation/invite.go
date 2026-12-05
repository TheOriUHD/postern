package automation

import (
	"context"
	"errors"

	"strings"
	"time"

	ics "github.com/arran4/golang-ical"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/compose"
	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/provider"
)

var partstat = map[string]ics.ParticipationStatus{
	"accepted":  ics.ParticipationStatusAccepted,
	"tentative": ics.ParticipationStatusTentative,
	"declined":  ics.ParticipationStatusDeclined,
}

var replyVerb = map[string]string{
	"accepted":  "Accepted",
	"tentative": "Tentatively accepted",
	"declined":  "Declined",
}

var replyText = map[string]string{
	"accepted":  "has accepted",
	"tentative": "has tentatively accepted",
	"declined":  "has declined",
}

// copiedProps are copied from the request into the REPLY (RFC 5546 §3.2.3).
var copiedProps = map[string]bool{
	"UID": true, "SEQUENCE": true, "RECURRENCE-ID": true, "DTSTART": true, "DTEND": true, "DURATION": true,
	"SUMMARY": true, "ORGANIZER": true, "LOCATION": true,
}

// InviteReply is the result of building an iTIP reply.
type InviteReply struct {
	ICS            []byte
	OrganizerEmail string
	OrganizerName  string
	AttendeeEmail  string
	Summary        string
}

// BuildInviteReply builds an iTIP METHOD:REPLY for the first event of
// requestICS answering for attendeeEmail (matched against the ATTENDEE
// list, plus-addressing aware) with the given response.
func BuildInviteReply(requestICS string, attendeeEmail, attendeeName, response string, now time.Time) (*InviteReply, error) {
	ps, ok := partstat[response]
	if !ok {
		return nil, httpx.BadRequest("response must be accepted, tentative or declined")
	}
	cal, err := ics.ParseCalendar(strings.NewReader(requestICS))
	if err != nil {
		return nil, httpx.BadRequest("The calendar invitation could not be read")
	}
	for _, p := range cal.CalendarProperties {
		if p.IANAToken == string(ics.PropertyMethod) {
			if m := strings.ToUpper(strings.TrimSpace(p.Value)); m != "" && m != "REQUEST" {
				return nil, httpx.BadRequest("Only invitations (METHOD:REQUEST) can be answered, this is %s", m)
			}
		}
	}
	events := cal.Events()
	if len(events) == 0 {
		return nil, httpx.BadRequest("The calendar invitation has no event")
	}
	ev := events[0]
	for _, e := range events {
		if e.GetProperty(ics.ComponentPropertyRecurrenceId) == nil {
			ev = e
			break
		}
	}
	uid := ev.Id()
	if uid == "" {
		return nil, httpx.BadRequest("The calendar invitation has no UID")
	}
	org := ev.GetProperty(ics.ComponentPropertyOrganizer)
	if org == nil {
		return nil, httpx.BadRequest("The calendar invitation has no organizer")
	}
	out := &InviteReply{OrganizerEmail: mailtoAddress(org.Value)}
	if cn := org.ICalParameters[string(ics.ParameterCn)]; len(cn) > 0 {
		out.OrganizerName = cn[0]
	}
	if p := ev.GetProperty(ics.ComponentPropertySummary); p != nil {
		out.Summary = ics.FromText(p.Value)
	}
	// Use the address exactly as listed among the attendees when it is ours.
	out.AttendeeEmail = attendeeEmail
	want := compose.CanonicalAddress(attendeeEmail)
	for _, a := range ev.Attendees() {
		if compose.CanonicalAddress(a.Email()) == want {
			out.AttendeeEmail = a.Email()
			break
		}
	}

	reply := ics.NewCalendar()
	reply.SetProductId("-//Postern//Postern Hub//EN")
	reply.SetMethod(ics.MethodReply)
	usesTZ := false
	for _, p := range ev.Properties {
		if copiedProps[p.IANAToken] && len(p.ICalParameters[string(ics.ParameterTzid)]) > 0 {
			usesTZ = true
		}
	}
	if usesTZ {
		for _, tz := range cal.Timezones() {
			reply.Components = append(reply.Components, tz)
		}
	}
	re := reply.AddEvent(uid)
	re.Properties = re.Properties[:0]
	hasSeq := false
	for _, p := range ev.Properties {
		if copiedProps[p.IANAToken] {
			re.Properties = append(re.Properties, p)
			if p.IANAToken == "SEQUENCE" {
				hasSeq = true
			}
		}
	}
	if !hasSeq {
		re.SetSequence(0)
	}
	re.SetDtStampTime(now.UTC())
	params := []ics.PropertyParameter{ps}
	if attendeeName != "" {
		params = append(params, ics.WithCN(attendeeName))
	}
	re.AddAttendee("mailto:"+out.AttendeeEmail, params...)
	out.ICS = []byte(reply.Serialize(ics.WithNewLineWindows))
	return out, nil
}

func mailtoAddress(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 7 && strings.EqualFold(v[:7], "mailto:") {
		v = v[7:]
	}
	return strings.TrimSpace(v)
}

// respondInvite answers a calendar invitation: builds the iTIP reply, sends
// it to the organizer from the identity that received the invite and records
// the status.
func (s *Service) respondInvite(ctx context.Context, userID, messageID, response string) (any, error) {
	if _, ok := partstat[response]; !ok {
		return nil, httpx.BadRequest("response must be accepted, tentative or declined")
	}
	content, err := s.core.MessageContent(ctx, userID, messageID)
	if err != nil {
		if errors.Is(err, mailapi.ErrNotFound) {
			return nil, httpx.NotFound("Message")
		}
		return nil, httpx.Internal(err)
	}
	if strings.TrimSpace(content.ICS) == "" {
		return nil, httpx.BadRequest("This message has no calendar invitation")
	}
	msg := content.Message
	ident, err := compose.PickIdentity(ctx, s.d.Store, s.core, userID, compose.SmartFromInput{Original: &msg, Headers: content.Headers})
	if err != nil {
		return nil, httpx.Internal(err)
	}
	if ident == nil {
		return nil, httpx.BadRequest("Add a mailbox before answering invitations")
	}
	now := s.now()
	rep, err := BuildInviteReply(content.ICS, ident.Email, ident.Name, response, now)
	if err != nil {
		return nil, err
	}
	idents, err := s.core.Identities(ctx, userID)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	organizerIsMe := compose.IsOwnAddress(rep.OrganizerEmail, idents, content.MailboxEmail)
	if !organizerIsMe {
		if rep.OrganizerEmail == "" || !strings.Contains(rep.OrganizerEmail, "@") {
			return nil, httpx.BadRequest("The invitation's organizer has no email address")
		}
		if err := s.sendInviteReply(ctx, userID, ident, &msg, rep, response, now); err != nil {
			return nil, err
		}
	}
	if err := s.core.SetInviteStatus(ctx, userID, messageID, response); err != nil {
		return nil, httpx.Internal(err)
	}
	return map[string]any{"status": response, "sent": !organizerIsMe}, nil
}

func (s *Service) sendInviteReply(ctx context.Context, userID string, ident *mailapi.Identity, orig *mailapi.Message, rep *InviteReply, response string, now time.Time) error {
	summary := rep.Summary
	if summary == "" {
		summary = orig.Subject
	}
	name := ident.Name
	if name == "" {
		name = rep.AttendeeEmail
	}
	m := &mimebuild.Message{
		From:      mailapi.Address{Name: ident.Name, Email: ident.Email},
		To:        []mailapi.Address{{Name: rep.OrganizerName, Email: rep.OrganizerEmail}},
		Subject:   replyVerb[response] + ": " + summary,
		Date:      now,
		MessageID: s.newMessageID(domainOf(ident.Email)),
		UserAgent: s.userAgent,
		Text:      name + " " + replyText[response] + " the invitation: " + summary + "\n",
		Calendar:  &mimebuild.Calendar{Method: "REPLY", Data: rep.ICS},
	}
	if id := strings.Trim(orig.MessageIDHeader, "<> "); id != "" {
		m.InReplyTo = id
		m.References = append(append([]string{}, orig.References...), id)
	}
	raw, err := mimebuild.Build(m)
	if err != nil {
		return httpx.Internal(err)
	}
	out := provider.OutgoingMessage{
		From:       mailapi.Address{Name: ident.Name, Email: ident.Email},
		Recipients: []string{rep.OrganizerEmail},
		Raw:        raw,
	}
	sctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	err = s.core.WithAdapter(sctx, userID, ident.MailboxID, func(a provider.Adapter, _ provider.Caps) error {
		_, err := a.Send(sctx, out)
		return err
	})
	if err != nil {
		if provider.IsAuthError(err) {
			return httpx.E(422, httpx.CodeAuthFailed, "The mail provider rejected the mailbox credentials")
		}
		return httpx.E(502, httpx.CodeProviderError, "Could not send the reply: "+truncate(err.Error(), 300))
	}
	return nil
}

func domainOf(email string) string {
	if i := strings.LastIndexByte(email, '@'); i >= 0 && i < len(email)-1 {
		return strings.ToLower(email[i+1:])
	}
	return "localhost"
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n] + "…"
}
