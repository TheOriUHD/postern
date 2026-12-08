package devmail

import (
	"fmt"
	"image/color"
	"math/rand/v2"
	"net/mail"
	"sort"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
)

// DefaultPassword is the password of every seeded account.
const DefaultPassword = "devpass"

// DefaultAccounts are the seeded accounts (all owned by "Alex Rivera").
var DefaultAccounts = []string{"you@work.test", "you@personal.test", "you@side.test"}

// accountFolders lists the folders created per account besides INBOX.
var accountFolders = map[string][]string{
	"you@work.test":     {"Projects", "Projects/Atlas", "Clients", "Clients/Acme"},
	"you@personal.test": {"Family", "Travel", "Receipts"},
	"you@side.test":     {"Newsletters", "Invoices", "Ideen & Entwürfe"},
}

// SeedOptions tunes Seed.
type SeedOptions struct {
	Now      time.Time // reference time (default time.Now)
	Password string    // default DefaultPassword
	RandSeed uint64    // deterministic corpus (default 42)
	// PerAccount is the approximate number of messages per account
	// (default 150).
	PerAccount int
	// FillDays spreads the bulk filler mail (newsletters, notifications)
	// over this many days before Now (default 60). Large corpora for
	// performance work use years, like a real mailbox.
	FillDays float64
}

// SeedStats reports what Seed created.
type SeedStats struct {
	Accounts int
	Messages map[string]int // per account
}

// CreateAccount adds an account with the standard folder set.
func CreateAccount(st *Store, email, password string, custom ...string) *User {
	u := st.AddUser(email, password)
	u.EnsureMailbox("Sent", imap.MailboxAttrSent)
	u.EnsureMailbox("Drafts", imap.MailboxAttrDrafts)
	u.EnsureMailbox("Archive", imap.MailboxAttrArchive)
	u.EnsureMailbox("Trash", imap.MailboxAttrTrash)
	u.EnsureMailbox("Junk", imap.MailboxAttrJunk)
	delim := string(st.delim())
	for _, f := range custom {
		u.EnsureMailbox(strings.ReplaceAll(f, "/", delim))
	}
	return u
}

// Seed creates the default accounts and fills them with a realistic,
// deterministic corpus spread over the 60 days before opts.Now.
func Seed(st *Store, opts SeedOptions) SeedStats {
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	if opts.Password == "" {
		opts.Password = DefaultPassword
	}
	if opts.RandSeed == 0 {
		opts.RandSeed = 42
	}
	if opts.PerAccount <= 0 {
		opts.PerAccount = 150
	}
	if opts.FillDays <= 0 {
		opts.FillDays = 60
	}
	for _, a := range DefaultAccounts {
		CreateAccount(st, a, opts.Password, accountFolders[a]...)
	}
	s := &seeder{st: st, now: opts.Now, rnd: rand.New(rand.NewPCG(opts.RandSeed, opts.RandSeed^0x9e3779b97f4a7c15))}
	s.threads()
	s.specials()
	s.fill(opts.PerAccount, opts.FillDays)
	return s.flush()
}

// --- personas ---

var (
	youWork     = mail.Address{Name: "Alex Rivera", Address: "you@work.test"}
	youPersonal = mail.Address{Name: "Alex Rivera", Address: "you@personal.test"}
	youSide     = mail.Address{Name: "Alex Rivera", Address: "you@side.test"}

	sam     = mail.Address{Name: "Sam Chen", Address: "sam.chen@work.test"}
	dana    = mail.Address{Name: "Dana Okafor", Address: "dana@work.test"}
	priya   = mail.Address{Name: "Priya Shah", Address: "priya@acme.example"}
	jordan  = mail.Address{Name: "Jordan Lee", Address: "jordan@acme.example"}
	billing = mail.Address{Name: "Acme Billing", Address: "billing@acme.example"}
	mom     = mail.Address{Name: "Maria Rivera", Address: "maria.rivera@family.example"}
	chris   = mail.Address{Name: "Chris Rivera", Address: "chris@family.example"}
	taylor  = mail.Address{Name: "Taylor Kim", Address: "taylor@friends.example"}
	landl   = mail.Address{Name: "Harbor View Apartments", Address: "leasing@harborview.example"}
	noa     = mail.Address{Name: "נועה לוי", Address: "noa@studio.example"}
	omar    = mail.Address{Name: "عمر حداد", Address: "omar@souk.example"}
	juergen = mail.Address{Name: "Jürgen Müller", Address: "juergen@beispiel.example"}
	tanaka  = mail.Address{Name: "田中 太郎", Address: "tanaka@example.jp"}
	mira    = mail.Address{Name: "Mira Patel", Address: "mira@podnet.example"}
)

func isOurs(addr string) bool {
	for _, a := range DefaultAccounts {
		if strings.EqualFold(a, addr) {
			return true
		}
	}
	return false
}

// --- seeder ---

type seedEvent struct {
	account, mailbox string
	flags            []imap.Flag
	date             time.Time
	raw              []byte
}

type seeder struct {
	st     *Store
	now    time.Time
	rnd    *rand.Rand
	seq    int
	events []seedEvent
}

func (s *seeder) ago(days float64) time.Time {
	t := s.now.Add(-time.Duration(days * float64(24*time.Hour)))
	return t.Truncate(time.Second)
}

func (s *seeder) msgID(domain string) string {
	s.seq++
	return fmt.Sprintf("%d.%08x@%s", s.seq, s.rnd.Uint32(), domain)
}

func domainOf(a mail.Address) string {
	if i := strings.LastIndex(a.Address, "@"); i >= 0 {
		return a.Address[i+1:]
	}
	return "devmail.localhost"
}

func (s *seeder) add(account, mailbox string, date time.Time, raw []byte, flags ...imap.Flag) {
	s.events = append(s.events, seedEvent{account: account, mailbox: mailbox, flags: flags, date: date, raw: raw})
}

func (s *seeder) countFor(account string) int {
	n := 0
	for _, e := range s.events {
		if e.account == account {
			n++
		}
	}
	return n
}

// incomingFlags picks realistic flags for received mail of a given age.
func (s *seeder) incomingFlags(date time.Time, extra ...imap.Flag) []imap.Flag {
	var f []imap.Flag
	age := s.now.Sub(date)
	if age > 72*time.Hour || s.rnd.Float64() < 0.4 {
		f = append(f, imap.FlagSeen)
	}
	if s.rnd.Float64() < 0.08 {
		f = append(f, imap.FlagFlagged)
	}
	return append(f, extra...)
}

func (s *seeder) flush() SeedStats {
	sort.SliceStable(s.events, func(i, j int) bool { return s.events[i].date.Before(s.events[j].date) })
	stats := SeedStats{Messages: map[string]int{}}
	delim := string(s.st.delim())
	for _, e := range s.events {
		u := s.st.User(e.account)
		if u == nil {
			continue
		}
		mb := u.EnsureMailbox(strings.ReplaceAll(e.mailbox, "/", delim))
		mb.Append(e.raw, e.flags, e.date)
		stats.Messages[e.account]++
	}
	stats.Accounts = len(stats.Messages)
	return stats
}

// tmsg is one message of a conversation.
type tmsg struct {
	from    mail.Address
	to, cc  []mail.Address
	days    float64
	text    string
	html    string
	attach  []*part
	body    *part  // overrides text/html (e.g. multipart/related)
	folder  string // destination for incoming copies (default INBOX)
	flagged bool
}

// thread delivers a conversation: copies go to the Sent folder of our
// sending account and to the inbox of every recipient account we own.
func (s *seeder) thread(subject string, msgs []tmsg) {
	var refs []string
	var lastID string
	ids := make([]string, len(msgs))
	for i := range msgs {
		ids[i] = s.msgID(domainOf(msgs[i].from))
	}
	for i, m := range msgs {
		subj := subject
		if i > 0 && !strings.HasPrefix(strings.ToLower(subject), "re:") {
			subj = "Re: " + subject
		}
		var body *part
		switch {
		case m.body != nil:
			body = m.body
		case m.html != "":
			body = multipart("multipart/alternative", textPart(m.text), htmlPart(m.html))
		default:
			body = textPart(m.text)
		}
		if len(m.attach) > 0 {
			body = multipart("multipart/mixed", append([]*part{body}, m.attach...)...)
		}
		spec := &msgSpec{
			From: m.from, To: m.to, Cc: m.cc, Subject: subj, Date: s.ago(m.days),
			MessageID: ids[i], InReplyTo: lastID, References: append([]string(nil), refs...), Body: body,
		}
		raw := spec.bytes(s.rnd)
		// Did one of our accounts answer this message later?
		answeredBy := map[string]bool{}
		for _, later := range msgs[i+1:] {
			if isOurs(later.from.Address) {
				answeredBy[strings.ToLower(later.from.Address)] = true
			}
		}
		if isOurs(m.from.Address) {
			s.add(m.from.Address, "Sent", spec.Date, raw, imap.FlagSeen)
		}
		for _, rc := range append(append([]mail.Address(nil), m.to...), m.cc...) {
			if !isOurs(rc.Address) || strings.EqualFold(rc.Address, m.from.Address) {
				continue
			}
			var extra []imap.Flag
			if answeredBy[strings.ToLower(rc.Address)] {
				extra = append(extra, imap.FlagAnswered, imap.FlagSeen)
			}
			if m.flagged {
				extra = append(extra, imap.FlagFlagged)
			}
			folder := m.folder
			if folder == "" {
				folder = "INBOX"
				if s.now.Sub(spec.Date) > 30*24*time.Hour {
					folder = "Archive"
				}
			}
			s.add(strings.ToLower(rc.Address), folder, spec.Date, raw, s.incomingFlags(spec.Date, extra...)...)
		}
		refs = append(refs, ids[i])
		lastID = ids[i]
	}
}

func addrs(a ...mail.Address) []mail.Address { return a }

func (s *seeder) threads() {
	// --- work ---
	s.thread("Q3 roadmap review", []tmsg{
		{from: sam, to: addrs(youWork), cc: addrs(dana), days: 12.3, text: "Hi Alex,\n\nI put together a first cut of the Q3 roadmap. Could you take a look before Thursday's review? The big open question is whether we ship the import wizard before or after the sync rewrite.\n\nThanks,\nSam"},
		{from: youWork, to: addrs(sam), cc: addrs(dana), days: 12.1, text: "Thanks Sam — looks good overall. I'd ship the import wizard first; it unblocks the Acme pilot. I left comments in the doc on the staffing assumptions.\n\nAlex"},
		{from: dana, to: addrs(sam, youWork), days: 11.8, text: "Agree with Alex. One concern: the sync rewrite touches the same storage layer, so let's keep a week of buffer.\n\nDana"},
		{from: sam, to: addrs(youWork, dana), days: 11.2, text: "Updated the doc with a buffer week and moved the wizard up. See you Thursday!"},
	})
	contract := attachmentPart("Atlas-SOW-v3.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		docxDocument("Statement of Work — Project Atlas", "Scope: migration of 14 regional mailboxes.", "Timeline: 6 weeks.", "Fees: fixed price, see appendix B."))
	s.thread("Atlas launch checklist", []tmsg{
		{from: jordan, to: addrs(youWork), cc: addrs(priya), days: 9.5, folder: "Projects/Atlas", text: "Hi Alex,\n\nHere's the launch checklist we discussed:\n\n1. DNS cutover window (Sat 06:00 UTC)\n2. Mailbox migration dry run\n3. Comms to staff\n4. Rollback plan sign-off\n\nCan you confirm the dry run date?\n\nJordan"},
		{from: youWork, to: addrs(jordan), cc: addrs(priya), days: 9.2, text: "Hi Jordan,\n\nDry run is booked for Wednesday 14:00. I attached the updated SOW with the rollback clause.\n\nBest,\nAlex", attach: []*part{contract}},
		{from: priya, to: addrs(youWork, jordan), days: 8.7, folder: "Projects/Atlas", flagged: true, text: "Thanks both. Legal is fine with the rollback clause. Let's lock it in."},
		{from: jordan, to: addrs(youWork), cc: addrs(priya), days: 3.1, folder: "Projects/Atlas", text: "Dry run went smoothly — 2 mailboxes had oversized attachments, we'll pre-stage those. Launch is a go for Saturday."},
		{from: youWork, to: addrs(jordan), cc: addrs(priya), days: 2.9, text: "Great news. I'll be on call Saturday morning. 🚀"},
	})
	s.thread("Code review: retry logic in the sync worker", []tmsg{
		{from: dana, to: addrs(youWork), days: 5.4, text: "Alex, could you review PR #482? It adds exponential backoff with jitter to the sync worker. The tricky part is respecting Retry-After from Graph."},
		{from: youWork, to: addrs(dana), days: 5.1, text: "Looks solid. Two nits: cap the backoff at 15 minutes and don't retry on 4xx other than 429. Approved otherwise."},
		{from: dana, to: addrs(youWork), days: 4.9, text: "Done, pushed the fixes. Merging after CI is green."},
	})
	s.thread("Offsite logistics 🏔️", []tmsg{
		{from: sam, to: addrs(youWork, dana), days: 20.2, text: "Team offsite is confirmed for the 14th–16th at the lodge. Please send dietary restrictions by Friday!"},
		{from: youWork, to: addrs(sam), days: 19.9, text: "Vegetarian for me, thanks! Happy to drive two people from the office."},
		{from: sam, to: addrs(youWork, dana), days: 19.5, text: "Perfect, you're on carpool duty with Dana and Lee."},
	})
	invoice := attachmentPart("Invoice-2026-117.pdf", "application/pdf",
		pdfDocument("Invoice 2026-117", "Bill to: Work Test Inc.", "Consulting, September: 32h x 150 EUR", "Total due: 4,800.00 EUR", "Due date: 30 days net"))
	s.thread("Invoice #2026-117", []tmsg{
		{from: billing, to: addrs(youWork), days: 16.0, folder: "Clients/Acme", text: "Dear Alex,\n\nplease find attached invoice #2026-117 for September. Payment is due within 30 days.\n\nKind regards,\nAcme Billing", attach: []*part{invoice}},
		{from: youWork, to: addrs(billing), days: 15.6, text: "Thanks, forwarded to our AP team."},
	})
	s.thread("Hiring loop for the platform role", []tmsg{
		{from: dana, to: addrs(youWork), days: 41.0, text: "Can you do the system design interview for the platform candidate next Tuesday?"},
		{from: youWork, to: addrs(dana), days: 40.7, text: "Yes, put me down for 15:00."},
	})

	// --- personal ---
	s.thread("Family dinner on Sunday", []tmsg{
		{from: mom, to: addrs(youPersonal, chris), days: 6.5, folder: "Family", text: "Hi kids,\n\nDinner on Sunday at 6? I'm making lasagna. Let me know if you're bringing anyone.\n\nLove, Mom"},
		{from: chris, to: addrs(mom, youPersonal), days: 6.3, folder: "Family", text: "I'm in! Bringing dessert."},
		{from: youPersonal, to: addrs(mom, chris), days: 6.0, text: "Count me in too. I'll bring a salad 🥗"},
		{from: mom, to: addrs(youPersonal, chris), days: 5.7, folder: "Family", text: "Wonderful, see you both Sunday ❤️"},
	})
	photo1 := attachmentPart("beach.png", "image/png", pngImage(320, 200, color.RGBA{30, 144, 255, 255}, color.RGBA{255, 215, 0, 255}))
	photo2 := attachmentPart("sunset.png", "image/png", pngImage(320, 200, color.RGBA{255, 99, 71, 255}, color.RGBA{75, 0, 130, 255}))
	s.thread("Photos from the trip", []tmsg{
		{from: chris, to: addrs(youPersonal), days: 24.0, folder: "Travel", text: "Finally got around to exporting the photos. Two of my favourites attached!", attach: []*part{photo1, photo2}},
		{from: youPersonal, to: addrs(chris), days: 23.5, text: "These are amazing! The sunset one needs to be framed."},
	})
	lease := attachmentPart("Lease-Renewal-2027.pdf", "application/pdf",
		pdfDocument("Lease Renewal Offer", "Unit 4B, Harbor View Apartments", "Term: 12 months from January 1", "Monthly rent: 1,950 USD", "Please sign and return by December 1."))
	s.thread("Your lease renewal offer", []tmsg{
		{from: landl, to: addrs(youPersonal), days: 10.0, flagged: true, text: "Dear resident,\n\nyour lease renewal offer is attached. Please review and sign by December 1.\n\nHarbor View Leasing Office", attach: []*part{lease}},
		{from: youPersonal, to: addrs(landl), days: 8.0, text: "Hello, thanks for the offer. Is a 24-month term available at the same rate?"},
		{from: landl, to: addrs(youPersonal), days: 7.2, text: "Yes, a 24-month term is available at 1,920 USD/month. We'll send an updated agreement."},
	})

	// Cross-account: Taylor writes to the personal and side addresses; the
	// reply comes from personal with side in Cc.
	s.thread("Pottery class signup", []tmsg{
		{from: taylor, to: addrs(youPersonal), cc: addrs(youSide), days: 4.2, text: "Hey Alex! The Thursday pottery class has two spots left. Want to join? I cc'd your studio address in case it's a business expense 😄"},
		{from: youPersonal, to: addrs(taylor), cc: addrs(youSide), days: 4.0, text: "Yes please! Sign me up for the 8-week course."},
		{from: taylor, to: addrs(youPersonal), cc: addrs(youSide), days: 3.8, text: "Done! First class is next Thursday at 7pm. Bring an apron."},
	})
	// Cross-account: forwarding from work to personal and replying back.
	itin := attachmentPart("Itinerary-LIS.pdf", "application/pdf", pdfDocument("Flight itinerary", "TP 1351  BER → LIS", "Depart 08:10, arrive 10:35", "Seat 14C", "Booking reference: QX7P2L"))
	s.thread("Fwd: Flight confirmation BER → LIS", []tmsg{
		{from: youWork, to: addrs(youPersonal), days: 14.0, folder: "Travel", text: "Forwarding the booking so it's in my personal inbox.\n\n---------- Forwarded message ----------\nFrom: Travel Desk <travel@work.test>\nSubject: Flight confirmation BER → LIS\n\nYour flight is confirmed. Itinerary attached.", attach: []*part{itin}},
		{from: youPersonal, to: addrs(youWork), days: 13.9, text: "Got it, thanks me."},
	})

	// --- side ---
	logo := pngImage(160, 80, color.RGBA{0, 128, 128, 255}, color.RGBA{240, 248, 255, 255})
	related := multipart("multipart/related",
		multipart("multipart/alternative",
			textPart("שלום אלכס,\n\nמצורפות שלוש הצעות ללוגו. אני הכי אוהבת את הראשונה.\n\nנועה"),
			htmlPart(`<html><body dir="rtl" style="font-family:sans-serif"><p>שלום אלכס,</p><p>מצורפות שלוש הצעות ללוגו. אני הכי אוהבת את הראשונה:</p><p><img src="cid:logo-a@studio.example" alt="Logo A" width="160" height="80"></p><p>נועה</p></body></html>`)),
		inlinePart("logo-a.png", "image/png", "logo-a@studio.example", logo))
	s.thread("הצעות ללוגו / Logo concepts", []tmsg{
		{from: noa, to: addrs(youSide), days: 7.5, body: related},
		{from: youSide, to: addrs(noa), days: 7.1, text: "תודה נועה! Love option A — can we try it in dark teal?"},
	})

	s.thread("Sponsorship for the podcast", []tmsg{
		{from: mira, to: addrs(youSide), days: 18.0, text: "Hi Alex, PodNet would like to sponsor three episodes of your podcast in November. Our standard rate card is attached in the deck I'll send separately."},
		{from: youSide, to: addrs(mira), days: 17.5, text: "Hi Mira, thanks for reaching out! Three episodes in November works. What's the read length?"},
		{from: mira, to: addrs(youSide), days: 16.9, text: "60-second host read, mid-roll. I'll send the contract tomorrow."},
	})
	s.thread("طلب عرض سعر لتصميم موقع", []tmsg{
		{from: omar, to: addrs(youSide), days: 2.2, text: "مرحبا أليكس،\n\nنود الحصول على عرض سعر لتصميم موقع متجرنا الإلكتروني. هل يمكنك إرسال التفاصيل؟\n\nمع التحية،\nعمر",
			html: `<html><body dir="rtl"><p>مرحبا أليكس،</p><p>نود الحصول على <b>عرض سعر</b> لتصميم موقع متجرنا الإلكتروني. هل يمكنك إرسال التفاصيل؟</p><p>مع التحية،<br>عمر</p></body></html>`},
	})
}

func (s *seeder) specials() {
	// Calendar invite (work).
	start := time.Date(s.now.Year(), s.now.Month(), s.now.Day(), 15, 0, 0, 0, time.UTC).Add(3 * 24 * time.Hour)
	ics := icsInvite("atlas-sync-"+fmt.Sprint(s.rnd.Uint32())+"@acme.example", "Atlas weekly sync", "Zoom", start, time.Hour, priya.Address, priya.Name, youWork.Address, jordan.Address)
	cal := rawTextPart(`text/calendar; charset=utf-8; method=REQUEST`, "7bit", []byte(ics))
	invite := &msgSpec{
		From: priya, To: addrs(youWork, jordan), Subject: "Invitation: Atlas weekly sync @ " + start.Format("Mon Jan 2 15:04 MST"),
		Date: s.ago(1.3), MessageID: s.msgID("acme.example"),
		Body: multipart("multipart/mixed",
			multipart("multipart/alternative",
				textPart("Priya Shah has invited you to Atlas weekly sync.\n\nWhen: "+start.Format(time.RFC1123)+"\nWhere: Zoom\n\nAccept / Decline in your calendar app."),
				cal),
			attachmentPart("invite.ics", "application/ics", []byte(ics))),
	}
	s.add("you@work.test", "INBOX", invite.Date, invite.bytes(s.rnd))

	// Phishing (personal).
	phish := &msgSpec{
		From: mail.Address{Name: "Paylane", Address: "security@pay1ane-support.test"}, To: addrs(youPersonal),
		Subject: "Your account has been limited – action required", Date: s.ago(0.8), MessageID: s.msgID("pay1ane-support.test"),
		Extra: [][2]string{{"Authentication-Results", "mx.personal.test; spf=fail smtp.mailfrom=pay1ane-support.test; dkim=none; dmarc=fail header.from=pay1ane-support.test"}},
		Body: multipart("multipart/alternative",
			textPart("Dear customer,\n\nWe noticed unusual activity. Your account has been limited. Verify your identity within 24 hours: https://paylane.example.account-verify.pay1ane-support.test/login\n\nPaylane Security"),
			htmlPart(`<html><body><img src="https://pay1ane-support.test/logo.png" alt="Paylane"><p>Dear customer,</p><p>We noticed unusual activity. Your account has been <b>limited</b>.</p><p><a href="https://paylane.example.account-verify.pay1ane-support.test/login">https://www.paylane.example/account/verify</a></p><p>Paylane Security</p></body></html>`)),
	}
	s.add("you@personal.test", "INBOX", phish.Date, phish.bytes(s.rnd))

	// ISO-8859-1 (side).
	latin1, err := charmap.ISO8859_1.NewEncoder().String("Hallo Alex,\n\nvielen Dank für das Gespräch. Anbei unser Angebot für die Überarbeitung der Website:\n\n- Konzept & Wireframes: 1.200 EUR\n- Gestaltung: 2.400 EUR\n- Umsetzung: 3.100 EUR\n\nMit freundlichen Grüßen\nJürgen Müller")
	must(err)
	l1 := &msgSpec{
		From: juergen, To: addrs(youSide), RawSubject: "=?ISO-8859-1?Q?Angebot_f=FCr_die_=DCberarbeitung_der_Website?=",
		Date: s.ago(9.4), MessageID: s.msgID("beispiel.example"),
		Body: rawTextPart("text/plain; charset=iso-8859-1", "quoted-printable", qp(latin1)),
	}
	s.add("you@side.test", "INBOX", l1.Date, l1.bytes(s.rnd), imap.FlagSeen)

	// ISO-2022-JP (side).
	jpBody, err := japanese.ISO2022JP.NewEncoder().String("アレックス様\r\n\r\nお世話になっております。ポッドキャストのロゴ制作のお見積もりをお願いできますでしょうか。\r\n\r\nよろしくお願いいたします。\r\n田中 太郎\r\n")
	must(err)
	jpSubj, err := japanese.ISO2022JP.NewEncoder().String("見積もりのご依頼")
	must(err)
	jp := &msgSpec{
		From: tanaka, To: addrs(youSide), RawSubject: "=?ISO-2022-JP?B?" + base64Std(jpSubj) + "?=",
		Date: s.ago(5.9), MessageID: s.msgID("example.jp"),
		Body: rawTextPart("text/plain; charset=ISO-2022-JP", "7bit", []byte(jpBody)),
	}
	s.add("you@side.test", "INBOX", jp.Date, jp.bytes(s.rnd))

	// Windows-1252 with smart quotes (work).
	cp, err := charmap.Windows1252.NewEncoder().String("Hi Alex,\n\n“Quick” question – could you confirm the delivery address for the new monitors? We’re shipping Monday.\n\nThanks!\nOffice Supplies")
	must(err)
	w1252 := &msgSpec{
		From: mail.Address{Name: "Office Supplies", Address: "orders@officesupply.example"}, To: addrs(youWork),
		Subject: "Delivery address for your order", Date: s.ago(3.6), MessageID: s.msgID("officesupply.example"),
		Body: rawTextPart("text/plain; charset=windows-1252", "quoted-printable", qp(cp)),
	}
	s.add("you@work.test", "INBOX", w1252.Date, w1252.bytes(s.rnd))

	// Large newsletter (~350 KB, personal).
	var big strings.Builder
	big.WriteString(`<html><body style="font-family:Georgia,serif"><h1>The Long Read — Annual Edition</h1><img src="https://cdn.longread.example/hero.jpg" width="600">`)
	for i := 0; big.Len() < 350_000; i++ {
		fmt.Fprintf(&big, `<h2>Chapter %d</h2><p>%s</p><img src="https://cdn.longread.example/img/%d.jpg" width="600" alt="">`, i+1, strings.Repeat(lorem, 3), i)
	}
	big.WriteString(`<img src="https://t.longread.example/o.gif?u=8812&amp;c=annual" width="1" height="1" alt=""></body></html>`)
	large := &msgSpec{
		From: mail.Address{Name: "The Long Read", Address: "editors@longread.example"}, To: addrs(youPersonal),
		Subject: "📚 The Long Read: our annual edition (40 min read)", Date: s.ago(2.5), MessageID: s.msgID("longread.example"),
		Extra: newsletterHeaders("longread.example", "annual", true),
		Body:  multipart("multipart/alternative", textPart("View this edition in your browser: https://longread.example/annual\n\n"+strings.Repeat(lorem+"\n\n", 40)), htmlPart(big.String())),
	}
	s.add("you@personal.test", "INBOX", large.Date, large.bytes(s.rnd))

	// Unicode / emoji subjects.
	for _, u := range []struct {
		acct, subj, text string
		from             mail.Address
		days             float64
	}{
		{"you@work.test", "🎉 We hit 10,000 users!", "Huge thanks to everyone. Cake in the kitchen at 4pm 🎂", sam, 1.1},
		{"you@personal.test", "Café ☕ meetup — Ça va?", "Rendez-vous au café samedi à 10h ? On peut parler du voyage.", taylor, 8.8},
		{"you@side.test", "季度报告 / Quarterly report 📈", "附件是第三季度的数据摘要。Downloads grew 23% quarter over quarter.", mira, 11.5},
	} {
		m := &msgSpec{From: u.from, To: addrs(mail.Address{Name: "Alex Rivera", Address: u.acct}), Subject: u.subj, Date: s.ago(u.days), MessageID: s.msgID(domainOf(u.from)), Body: textPart(u.text)}
		s.add(u.acct, "INBOX", m.Date, m.bytes(s.rnd), s.incomingFlags(m.Date)...)
	}

	// Spam, drafts and trash for every account.
	for ai, acct := range DefaultAccounts {
		me := mail.Address{Name: "Alex Rivera", Address: acct}
		for i, sp := range spamSubjects {
			m := &msgSpec{
				From: mail.Address{Name: sp[0], Address: sp[1]}, To: addrs(me), Subject: sp[2], Date: s.ago(float64(3 + i*9 + ai)),
				MessageID: s.msgID("spam.example"),
				Extra:     [][2]string{{"X-Spam-Flag", "YES"}, {"X-Spam-Score", "9.7"}},
				Body:      multipart("multipart/alternative", textPart(sp[3]), htmlPart(`<html><body><h1 style="color:red">`+sp[2]+`</h1><p>`+sp[3]+`</p><img src="https://track.spam.example/p.gif?id=`+fmt.Sprint(i)+`" width="1" height="1"></body></html>`)),
			}
			s.add(acct, "Junk", m.Date, m.bytes(s.rnd), junkFlag)
		}
		for i, d := range []string{"Draft: notes for the next 1:1", "Ideas for the newsletter"} {
			m := &msgSpec{From: me, To: addrs(sam), Subject: d, Date: s.ago(float64(1 + i*2)), MessageID: s.msgID(domainOf(me)), Body: textPart("- follow up on hiring\n- ask about budget\n- ")}
			s.add(acct, "Drafts", m.Date, m.bytes(s.rnd), imap.FlagSeen, imap.FlagDraft)
		}
		for i := 0; i < 3; i++ {
			m := &msgSpec{
				From: mail.Address{Name: "Deals Weekly", Address: "deals@weeklydeals.example"}, To: addrs(me),
				Subject: fmt.Sprintf("Last chance: %d%% off everything", 20+i*10), Date: s.ago(float64(20 + i*7)), MessageID: s.msgID("weeklydeals.example"),
				Extra: newsletterHeaders("weeklydeals.example", "deals", false),
				Body:  textPart("Our biggest sale of the season ends tonight."),
			}
			s.add(acct, "Trash", m.Date, m.bytes(s.rnd), imap.FlagSeen)
		}
	}
}

// must panics on seed-construction bugs (static content that cannot be
// encoded in its declared charset).
func must(err error) {
	if err != nil {
		panic("devmail: invalid seed content: " + err.Error())
	}
}

func base64Std(s string) string {
	return strings.TrimRight(strings.ReplaceAll(string(b64([]byte(s))), "\r\n", ""), "\n")
}

func newsletterHeaders(domain, list string, oneClick bool) [][2]string {
	h := [][2]string{
		{"List-Id", fmt.Sprintf("%s <%s.list.%s>", strings.ToUpper(list[:1])+list[1:], list, domain)},
		{"List-Unsubscribe", fmt.Sprintf("<https://%s/unsubscribe?list=%s&u=7f3a9>, <mailto:unsubscribe@%s?subject=unsubscribe-%s>", domain, list, domain, list)},
		{"Precedence", "bulk"},
	}
	if oneClick {
		h = append(h, [2]string{"List-Unsubscribe-Post", "List-Unsubscribe=One-Click"})
	}
	return h
}

const lorem = "Lorem ipsum dolor sit amet, consectetur adipiscing elit. Integer posuere erat a ante venenatis dapibus posuere velit aliquet. Maecenas faucibus mollis interdum. Cras mattis consectetur purus sit amet fermentum."

var spamSubjects = [][4]string{
	{"Prize Center", "winner@prizes.example", "CONGRATULATIONS!!! You have WON a $1000 gift card", "Click here to claim your prize before it expires!"},
	{"Pharmacy Online", "sales@cheap-meds.example", "Cheap meds, no prescription needed", "Best prices guaranteed. Discreet shipping worldwide."},
	{"Crypto Insider", "alpha@moonshot.example", "This coin will 100x next week 🚀🚀🚀", "Get in early. Limited spots in our private signal group."},
	{"Dr. James Okoro", "j.okoro@inheritance.example", "Urgent business proposal (confidential)", "I am contacting you regarding an unclaimed inheritance of USD 14.5 million."},
}

type newsletter struct {
	name, addr, domain, list string
	oneClick                 bool
	subjects                 []string
}

var newsletters = []newsletter{
	{"The Daily Byte", "hello@dailybyte.example", "dailybyte.example", "daily", true, []string{"☕ Your morning tech briefing", "Chips, clouds and a quiet acquisition", "The week AI agents learned to email", "Why everyone is rewriting in Rust (again)", "5 stories you missed this weekend"}},
	{"Product Digest", "digest@producthunt.example", "producthunt.example", "digest", true, []string{"Top 5 launches today", "🔥 Trending: privacy-first tools", "This week's most upvoted products", "Makers you should follow"}},
	{"Weekly Insights", "newsletter@weekly-insights.example", "weekly-insights.example", "weekly", false, []string{"Aggregation theory, revisited", "The bundling cycle", "Platforms and their discontents"}},
	{"Cook Club", "recipes@cookclub.example", "cookclub.example", "recipes", true, []string{"🍝 3 pasta dishes under 20 minutes", "Sheet-pan dinners for busy weeks", "The perfect sourdough starter", "Soups for cold evenings 🍲"}},
	{"Indie Builders", "news@indiebuilders.example", "indiebuilders.example", "news", true, []string{"How I got my first 100 customers", "Pricing pages that convert", "Bootstrapped to $10k MRR"}},
}

type notifier struct {
	acct, folder string
	from         mail.Address
	auto         bool
	subjects     []string
	body         string
}

var notifiers = []notifier{
	{"you@work.test", "INBOX", mail.Address{Name: "GitForge", Address: "notifications@gitforge.example"}, false, []string{"[postern/hub] Fix flaky sync test (PR #%d)", "[postern/hub] Build failed on main (#%d)", "[postern/web] New issue: dark mode contrast (#%d)", "Re: [postern/hub] Retry-After handling (#%d)"}, "You are receiving this because you were mentioned.\n\nView it on GitForge: https://gitforge.example/postern/hub/pull/%d"},
	{"you@work.test", "INBOX", mail.Address{Name: "Jira", Address: "jira@tracker.example"}, true, []string{"[ATLAS-%d] Migration dry run assigned to you", "[ATLAS-%d] Status changed to In Review", "[ATLAS-%d] New comment from Jordan Lee"}, "Issue ATLAS-%d was updated.\n\nhttps://tracker.example/browse/ATLAS"},
	{"you@work.test", "INBOX", mail.Address{Name: "Calendar", Address: "calendar-notification@calendar.example"}, true, []string{"Reminder: Standup @ 09:30 (#%d)", "Reminder: 1:1 with Sam (#%d)"}, "This is a reminder for an upcoming event (%d)."},
	{"you@personal.test", "Receipts", mail.Address{Name: "Shop", Address: "orders@shop.example"}, true, []string{"Your order #%d has shipped 📦", "Order #%d confirmed", "Your order #%d was delivered"}, "Thanks for shopping with us! Order %d.\n\nTrack your package: https://shop.example/track"},
	{"you@personal.test", "INBOX", mail.Address{Name: "Northbank", Address: "no-reply@bank.example"}, true, []string{"Your statement is ready (ref %d)", "Card payment of 42.90 EUR approved (ref %d)"}, "Log in to online banking to view the details. Reference %d.\n\nThis is an automated message, please do not reply."},
	{"you@personal.test", "INBOX", mail.Address{Name: "Accounts", Address: "no-reply@accounts.example"}, true, []string{"Security alert: new sign-in on Mac (#%d)", "Your verification code is %d"}, "If this was you, you can ignore this message. (%d)"},
	{"you@side.test", "Invoices", mail.Address{Name: "Stripe", Address: "notifications@stripe.example"}, true, []string{"Payout of 1,240.00 EUR is on its way (#%d)", "You received a payment (#%d)"}, "A payout (%d) has been initiated to your bank account."},
	{"you@side.test", "INBOX", mail.Address{Name: "PodHost", Address: "noreply@podhost.example"}, true, []string{"Your episode stats for the week (#%d)", "Episode %d is now live 🎙️"}, "Your podcast had 1,8%d downloads this week."},
}

// fill tops every account up to roughly perAccount messages with
// newsletters and automated notifications.
func (s *seeder) fill(perAccount int, fillDays float64) {
	for ai, acct := range DefaultAccounts {
		me := mail.Address{Name: "Alex Rivera", Address: acct}
		var mine []notifier
		for _, n := range notifiers {
			if n.acct == acct {
				mine = append(mine, n)
			}
		}
		for i := 0; s.countFor(acct) < perAccount; i++ {
			days := s.rnd.Float64() * fillDays
			date := s.ago(days)
			if i%2 == 0 {
				nl := newsletters[(i/2+ai)%len(newsletters)]
				subj := nl.subjects[s.rnd.IntN(len(nl.subjects))]
				pixel := fmt.Sprintf(`<img src="https://t.%s/open.gif?u=%08x" width="1" height="1" alt="" style="display:none">`, nl.domain, s.rnd.Uint32())
				html := fmt.Sprintf(`<html><body style="margin:0;background:#f4f4f4"><table width="600" align="center" style="background:#fff;font-family:Helvetica,Arial,sans-serif"><tr><td><img src="https://cdn.%s/header.png" width="600" alt="%s"></td></tr><tr><td style="padding:24px"><h1>%s</h1><p>%s</p><p><img src="https://cdn.%s/story-%d.jpg" width="552" alt=""></p><p>%s</p><p><a href="https://%s/read?id=%d">Read more →</a></p></td></tr><tr><td style="font-size:12px;color:#888;padding:24px">You are receiving this because you subscribed. <a href="https://%s/unsubscribe?list=%s&amp;u=7f3a9">Unsubscribe</a></td></tr></table>%s</body></html>`,
					nl.domain, nl.name, subj, lorem, nl.domain, i, lorem, nl.domain, i, nl.domain, nl.list, pixel)
				m := &msgSpec{
					From: mail.Address{Name: nl.name, Address: nl.addr}, To: addrs(me), Subject: subj, Date: date,
					MessageID: s.msgID(nl.domain), Extra: newsletterHeaders(nl.domain, nl.list, nl.oneClick),
					Body: multipart("multipart/alternative", textPart(subj+"\n\n"+lorem+"\n\nUnsubscribe: https://"+nl.domain+"/unsubscribe"), htmlPart(html)),
				}
				folder := "INBOX"
				if acct == "you@side.test" && i%3 == 0 {
					folder = "Newsletters"
				} else if days > 30 && s.rnd.Float64() < 0.5 {
					folder = "Archive"
				}
				s.add(acct, folder, date, m.bytes(s.rnd), s.incomingFlags(date)...)
				continue
			}
			if len(mine) == 0 {
				continue
			}
			n := mine[s.rnd.IntN(len(mine))]
			num := 100 + s.rnd.IntN(900)
			subj := fmt.Sprintf(n.subjects[s.rnd.IntN(len(n.subjects))], num)
			var extra [][2]string
			if n.auto {
				extra = append(extra, [2]string{"Auto-Submitted", "auto-generated"}, [2]string{"X-Auto-Response-Suppress", "All"})
			} else {
				extra = append(extra, [2]string{"Precedence", "list"}, [2]string{"List-Id", "postern/hub <hub.postern.github.example>"})
			}
			m := &msgSpec{
				From: n.from, To: addrs(me), Subject: subj, Date: date, MessageID: s.msgID(domainOf(n.from)), Extra: extra,
				Body: textPart(fmt.Sprintf(n.body, num)),
			}
			folder := n.folder
			if folder == "INBOX" && days > 30 && s.rnd.Float64() < 0.6 {
				folder = "Archive"
			}
			s.add(acct, folder, date, m.bytes(s.rnd), s.incomingFlags(date)...)
		}
	}
}

// NewMessage builds a simple RFC 5322 message (HTTP /send and --trickle).
func NewMessage(from mail.Address, to, cc []mail.Address, subject, text, html, inReplyTo string, date time.Time) ([]byte, string) {
	rnd := rand.New(rand.NewPCG(uint64(date.UnixNano()), 7))
	id := fmt.Sprintf("%d.%08x@%s", date.UnixNano(), rnd.Uint32(), domainOf(from))
	var body *part
	switch {
	case html != "" && text != "":
		body = multipart("multipart/alternative", textPart(text), htmlPart(html))
	case html != "":
		body = htmlPart(html)
	default:
		body = textPart(text)
	}
	spec := &msgSpec{From: from, To: to, Cc: cc, Subject: subject, Date: date, MessageID: id, Body: body}
	if inReplyTo = strings.Trim(strings.TrimSpace(inReplyTo), "<>"); inReplyTo != "" {
		spec.InReplyTo = inReplyTo
		spec.References = []string{inReplyTo}
	}
	return spec.bytes(rnd), id
}

// trickleSubjects feed --trickle.
var trickleSubjects = []string{
	"Quick question about tomorrow", "Lunch on Friday?", "Updated numbers attached", "Re: the plan", "📣 New comment on your post",
	"Can you review this?", "Heads-up: deploy at 5pm", "Photos 📷", "Reminder: dentist appointment", "Your weekly summary",
}

// TrickleMessage delivers one new, realistic message to a random account.
func (st *Store) TrickleMessage(rnd *rand.Rand, now time.Time) (account, subject string) {
	users := st.Users()
	if len(users) == 0 {
		return "", ""
	}
	u := users[rnd.IntN(len(users))]
	senders := []mail.Address{sam, dana, priya, jordan, mom, chris, taylor, mira}
	from := senders[rnd.IntN(len(senders))]
	subject = trickleSubjects[rnd.IntN(len(trickleSubjects))]
	raw, _ := NewMessage(from, []mail.Address{{Name: "Alex Rivera", Address: u.Email}}, nil, subject,
		"Hi Alex,\n\n"+lorem+"\n\nCheers,\n"+from.Name, "", "", now)
	st.Deliver(from.Address, []string{u.Email}, raw, now)
	return u.Email, subject
}
