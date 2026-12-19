// Package devmail is a self-contained local mail environment for development
// and end-to-end tests: an in-memory IMAP server (go-imap v2 imapserver with
// a backend adapted from imapmemserver), an SMTP submission server (go-smtp)
// that delivers to local accounts, a realistic seed corpus and a small HTTP
// control API. It needs no Docker and no network access.
//
// The in-memory backend is adapted from
// github.com/emersion/go-imap/v2/imapserver/imapmemserver (MIT License,
// Copyright (c) 2013 The Go-IMAP Authors, (c) 2016 Proton Technologies AG,
// (c) 2023 Simon Ser) and extended with SPECIAL-USE attributes,
// CREATE-SPECIAL-USE, \HasChildren, a configurable hierarchy delimiter,
// UIDVALIDITY resets, programmatic delivery / flag changes / expunges (all of
// which notify IDLEing sessions) and SASL PLAIN/LOGIN/XOAUTH2.
//
// devmail is for local use only: it keeps everything in memory, speaks
// plaintext and must never be exposed to a network.
package devmail

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	gomessage "github.com/emersion/go-message"
	gomail "github.com/emersion/go-message/mail"
	"github.com/emersion/go-message/textproto"
)

// ErrNoUser is returned for unknown accounts.
var ErrNoUser = errors.New("devmail: no such account")

// ErrNoMailbox is returned for unknown mailboxes.
var ErrNoMailbox = errors.New("devmail: no such mailbox")

// Store holds every account. It is safe for concurrent use and shared by the
// IMAP, SMTP and HTTP front ends.
type Store struct {
	// Delim is the hierarchy delimiter (default '/'). Set before use.
	Delim rune
	// Prefix is the personal namespace prefix reported by NAMESPACE
	// (e.g. "INBOX." to mimic Courier/Cyrus). Default "".
	Prefix string

	mu     sync.Mutex
	users  map[string]*User // lower-case email
	uvNext uint32
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{Delim: '/', users: make(map[string]*User), uvNext: uint32(time.Now().Unix() % 1_000_000_000)}
}

func (s *Store) delim() rune {
	if s.Delim == 0 {
		return '/'
	}
	return s.Delim
}

func (s *Store) nextUIDValidity() uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.uvNext++
	return s.uvNext
}

// AddUser creates an account with an INBOX. It replaces an existing account
// with the same address.
func (s *Store) AddUser(email, password string) *User {
	u := &User{
		store:     s,
		Email:     strings.ToLower(email),
		password:  password,
		mailboxes: make(map[string]*Mailbox),
	}
	s.mu.Lock()
	s.users[u.Email] = u
	s.mu.Unlock()
	_, _ = u.CreateMailbox("INBOX")
	return u
}

// User returns the account for email or nil.
func (s *Store) User(email string) *User {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.users[strings.ToLower(strings.TrimSpace(email))]
}

// Users returns all accounts sorted by address.
func (s *Store) Users() []*User {
	s.mu.Lock()
	l := make([]*User, 0, len(s.users))
	for _, u := range s.users {
		l = append(l, u)
	}
	s.mu.Unlock()
	sort.Slice(l, func(i, j int) bool { return l[i].Email < l[j].Email })
	return l
}

// Reset deletes every account.
func (s *Store) Reset() {
	s.mu.Lock()
	s.users = make(map[string]*User)
	s.mu.Unlock()
}

// User is one mail account.
type User struct {
	store    *Store
	Email    string
	password string

	mu         sync.Mutex
	mailboxes  map[string]*Mailbox
	oauthToken string
}

// SetOAuthToken enables AUTHENTICATE XOAUTH2 with the given bearer token.
func (u *User) SetOAuthToken(tok string) {
	u.mu.Lock()
	u.oauthToken = tok
	u.mu.Unlock()
}

// SetPassword changes the account password.
func (u *User) SetPassword(pw string) {
	u.mu.Lock()
	u.password = pw
	u.mu.Unlock()
}

func (u *User) checkPassword(pw string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.password != "" && pw == u.password
}

func (u *User) checkToken(tok string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.oauthToken != "" && tok == u.oauthToken
}

func normalizeName(name string) string {
	if strings.EqualFold(name, "INBOX") {
		return "INBOX"
	}
	return name
}

// CreateMailbox creates a mailbox with optional special-use attributes.
func (u *User) CreateMailbox(name string, specialUse ...imap.MailboxAttr) (*Mailbox, error) {
	name = normalizeName(strings.TrimRight(name, string(u.store.delim())))
	if name == "" {
		return nil, errors.New("devmail: empty mailbox name")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.mailboxes[name] != nil {
		return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeAlreadyExists, Text: "Mailbox already exists"}
	}
	mbox := newMailbox(name, u.store.nextUIDValidity())
	mbox.specialUse = append([]imap.MailboxAttr(nil), specialUse...)
	mbox.subscribed = true
	u.mailboxes[name] = mbox
	return mbox, nil
}

// EnsureMailbox returns the named mailbox, creating it if needed.
func (u *User) EnsureMailbox(name string, specialUse ...imap.MailboxAttr) *Mailbox {
	if m, err := u.Mailbox(name); err == nil {
		return m
	}
	m, err := u.CreateMailbox(name, specialUse...)
	if err != nil {
		m, _ = u.Mailbox(name)
	}
	return m
}

// Mailbox returns the named mailbox.
func (u *User) Mailbox(name string) (*Mailbox, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.mailboxLocked(name)
}

func (u *User) mailboxLocked(name string) (*Mailbox, error) {
	mbox := u.mailboxes[normalizeName(name)]
	if mbox == nil {
		return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeNonExistent, Text: "No such mailbox"}
	}
	return mbox, nil
}

// MailboxByRole returns the first mailbox with the special-use attribute.
func (u *User) MailboxByRole(attr imap.MailboxAttr) *Mailbox {
	u.mu.Lock()
	defer u.mu.Unlock()
	names := make([]string, 0, len(u.mailboxes))
	for n := range u.mailboxes {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		m := u.mailboxes[n]
		for _, a := range m.SpecialUse() {
			if a == attr {
				return m
			}
		}
	}
	return nil
}

// MailboxNames returns all mailbox names, sorted.
func (u *User) MailboxNames() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	l := make([]string, 0, len(u.mailboxes))
	for n := range u.mailboxes {
		l = append(l, n)
	}
	sort.Strings(l)
	return l
}

// DeleteMailbox removes a mailbox.
func (u *User) DeleteMailbox(name string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if _, err := u.mailboxLocked(name); err != nil {
		return err
	}
	delete(u.mailboxes, normalizeName(name))
	return nil
}

// RenameMailbox renames a mailbox and the mailboxes below it (RFC 3501
// 6.3.5).
func (u *User) RenameMailbox(oldName, newName string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	delim := string(u.store.delim())
	newName = normalizeName(strings.TrimRight(newName, delim))
	oldName = normalizeName(oldName)
	mbox, err := u.mailboxLocked(oldName)
	if err != nil {
		return err
	}
	if u.mailboxes[newName] != nil {
		return &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeAlreadyExists, Text: "Mailbox already exists"}
	}
	if strings.HasPrefix(newName, oldName+delim) {
		return &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeCannot, Text: "Can't move a mailbox into itself"}
	}
	moves := map[string]*Mailbox{oldName: mbox}
	for n, m := range u.mailboxes {
		if strings.HasPrefix(n, oldName+delim) {
			moves[n] = m
		}
	}
	for n, m := range moves {
		nn := newName + strings.TrimPrefix(n, oldName)
		m.mu.Lock()
		m.name = nn
		m.mu.Unlock()
		delete(u.mailboxes, n)
		u.mailboxes[nn] = m
	}
	return nil
}

// Mailbox is an in-memory IMAP mailbox.
type Mailbox struct {
	tracker *imapserver.MailboxTracker

	// sigMu guards changed, which is closed (and replaced) after every
	// update queued on tracker. IDLE waits on it instead of on
	// SessionTracker.Idle, which loses updates queued before it registers
	// (see session.Idle).
	sigMu   sync.Mutex
	changed chan struct{}

	mu          sync.Mutex
	name        string
	uidValidity uint32
	uidNext     imap.UID
	subscribed  bool
	specialUse  []imap.MailboxAttr
	l           []*message
}

type message struct {
	uid   imap.UID
	buf   []byte
	t     time.Time
	flags map[imap.Flag]struct{} // canonical (lower-case) keys
}

func newMailbox(name string, uidValidity uint32) *Mailbox {
	return &Mailbox{
		tracker:     imapserver.NewMailboxTracker(0),
		changed:     make(chan struct{}),
		name:        name,
		uidValidity: uidValidity,
		uidNext:     1,
	}
}

// changes returns a channel that is closed by the next signal call.
func (m *Mailbox) changes() <-chan struct{} {
	m.sigMu.Lock()
	defer m.sigMu.Unlock()
	return m.changed
}

// signal wakes every IDLE waiting on changes. Call it after queueing an
// update on m.tracker, so that the update is visible to a woken Poll.
func (m *Mailbox) signal() {
	m.sigMu.Lock()
	defer m.sigMu.Unlock()
	close(m.changed)
	m.changed = make(chan struct{})
}

// Name returns the mailbox name.
func (m *Mailbox) Name() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.name
}

// UIDValidity returns the current UIDVALIDITY.
func (m *Mailbox) UIDValidity() uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.uidValidity
}

// UIDNext returns the next UID to be assigned.
func (m *Mailbox) UIDNext() imap.UID {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.uidNext
}

// SpecialUse returns the special-use attributes.
func (m *Mailbox) SpecialUse() []imap.MailboxAttr {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]imap.MailboxAttr(nil), m.specialUse...)
}

// Len returns the number of messages.
func (m *Mailbox) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.l)
}

// Append stores a message and notifies IDLEing sessions. It returns the UID.
func (m *Mailbox) Append(raw []byte, flags []imap.Flag, t time.Time) imap.UID {
	return m.appendBytes(raw, &imap.AppendOptions{Flags: flags, Time: t}).UID
}

func (m *Mailbox) appendBytes(buf []byte, options *imap.AppendOptions) *imap.AppendData {
	msg := &message{flags: make(map[imap.Flag]struct{}), buf: buf, t: options.Time}
	if msg.t.IsZero() {
		msg.t = time.Now()
	}
	for _, f := range options.Flags {
		msg.flags[canonicalFlag(f)] = struct{}{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	msg.uid = m.uidNext
	m.uidNext++
	m.l = append(m.l, msg)
	m.tracker.QueueNumMessages(uint32(len(m.l)))
	m.signal()
	return &imap.AppendData{UIDValidity: m.uidValidity, UID: msg.uid}
}

func (m *Mailbox) copyMsg(msg *message) *imap.AppendData {
	return m.appendBytes(msg.buf, &imap.AppendOptions{Time: msg.t, Flags: msg.flagList()})
}

// SetFlags replaces (op=StoreFlagsSet), adds or removes flags on one message
// and notifies other sessions. It returns false if the UID does not exist.
func (m *Mailbox) SetFlags(uid imap.UID, op imap.StoreFlagsOp, flags ...imap.Flag) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, msg := range m.l {
		if msg.uid == uid {
			msg.store(&imap.StoreFlags{Op: op, Flags: flags})
			m.tracker.QueueMessageFlags(uint32(i)+1, msg.uid, msg.flagList(), nil)
			m.signal()
			return true
		}
	}
	return false
}

// ExpungeUIDs permanently removes messages and notifies other sessions.
func (m *Mailbox) ExpungeUIDs(uids ...imap.UID) int {
	set := make(map[imap.UID]bool, len(uids))
	for _, u := range uids {
		set[u] = true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ex := make(map[*message]struct{})
	for _, msg := range m.l {
		if set[msg.uid] {
			ex[msg] = struct{}{}
		}
	}
	return len(m.expungeLocked(ex))
}

// ResetUIDValidity assigns a new UIDVALIDITY and renumbers all messages from
// UID 1, as a server does after rebuilding its index. Connected sessions are
// not notified (real servers drop them); it is meant for tests.
func (m *Mailbox) ResetUIDValidity(uidValidity uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.uidValidity = uidValidity
	m.uidNext = 1
	for _, msg := range m.l {
		msg.uid = m.uidNext
		m.uidNext++
	}
}

// MessageInfo is a summary of a stored message (for the HTTP API and tests).
type MessageInfo struct {
	UID       uint32    `json:"uid"`
	Flags     []string  `json:"flags"`
	Subject   string    `json:"subject"`
	From      string    `json:"from"`
	MessageID string    `json:"messageId"`
	Date      time.Time `json:"date"`
	Size      int       `json:"size"`
}

// Messages lists the messages in UID order.
func (m *Mailbox) Messages() []MessageInfo {
	m.mu.Lock()
	msgs := append([]*message(nil), m.l...)
	infos := make([]MessageInfo, 0, len(msgs))
	for _, msg := range msgs {
		flags := make([]string, 0, len(msg.flags))
		for _, f := range msg.displayFlags() {
			flags = append(flags, string(f))
		}
		infos = append(infos, MessageInfo{UID: uint32(msg.uid), Flags: flags, Date: msg.t, Size: len(msg.buf)})
	}
	m.mu.Unlock()
	for i, msg := range msgs {
		h := msg.header()
		infos[i].Subject, _ = h.Subject()
		if from, err := h.AddressList("From"); err == nil && len(from) > 0 {
			infos[i].From = from[0].Address
		}
		infos[i].MessageID, _ = h.MessageID()
	}
	return infos
}

// Raw returns a copy of a message's bytes.
func (m *Mailbox) Raw(uid imap.UID) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, msg := range m.l {
		if msg.uid == uid {
			return append([]byte(nil), msg.buf...), true
		}
	}
	return nil, false
}

func (m *Mailbox) listData(delim rune, options *imap.ListOptions, specialUse bool, hasChildren bool) *imap.ListData {
	m.mu.Lock()
	defer m.mu.Unlock()
	if options.SelectSubscribed && !m.subscribed {
		return nil
	}
	if options.SelectSpecialUse && len(m.specialUse) == 0 {
		return nil
	}
	data := imap.ListData{Mailbox: m.name, Delim: delim}
	if hasChildren {
		data.Attrs = append(data.Attrs, imap.MailboxAttrHasChildren)
	} else {
		data.Attrs = append(data.Attrs, imap.MailboxAttrHasNoChildren)
	}
	if m.subscribed && (options.ReturnSubscribed || options.SelectSubscribed) {
		data.Attrs = append(data.Attrs, imap.MailboxAttrSubscribed)
	}
	// Like Dovecot, return special-use attributes even without
	// RETURN (SPECIAL-USE) when the extension is enabled.
	if specialUse && len(m.specialUse) > 0 {
		data.Attrs = append(data.Attrs, m.specialUse...)
	}
	if options.ReturnStatus != nil {
		data.Status = m.statusDataLocked(options.ReturnStatus)
	}
	return &data
}

// StatusData answers STATUS.
func (m *Mailbox) StatusData(options *imap.StatusOptions) *imap.StatusData {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statusDataLocked(options)
}

func (m *Mailbox) statusDataLocked(options *imap.StatusOptions) *imap.StatusData {
	data := imap.StatusData{Mailbox: m.name}
	if options.NumMessages {
		n := uint32(len(m.l))
		data.NumMessages = &n
	}
	if options.UIDNext {
		data.UIDNext = m.uidNext
	}
	if options.UIDValidity {
		data.UIDValidity = m.uidValidity
	}
	if options.NumUnseen {
		n := uint32(len(m.l)) - m.countByFlagLocked(imap.FlagSeen)
		data.NumUnseen = &n
	}
	if options.NumDeleted {
		n := m.countByFlagLocked(imap.FlagDeleted)
		data.NumDeleted = &n
	}
	if options.Size {
		var size int64
		for _, msg := range m.l {
			size += int64(len(msg.buf))
		}
		data.Size = &size
	}
	if options.NumRecent {
		n := uint32(0)
		data.NumRecent = &n
	}
	return &data
}

func (m *Mailbox) countByFlagLocked(flag imap.Flag) uint32 {
	var n uint32
	for _, msg := range m.l {
		if _, ok := msg.flags[canonicalFlag(flag)]; ok {
			n++
		}
	}
	return n
}

func (m *Mailbox) selectDataLocked() *imap.SelectData {
	flags := m.flagsLocked()
	permanent := append(append([]imap.Flag(nil), flags...), imap.FlagWildcard)
	return &imap.SelectData{
		Flags:             flags,
		PermanentFlags:    permanent,
		NumMessages:       uint32(len(m.l)),
		FirstUnseenSeqNum: m.firstUnseenLocked(),
		UIDNext:           m.uidNext,
		UIDValidity:       m.uidValidity,
	}
}

func (m *Mailbox) firstUnseenLocked() uint32 {
	for i, msg := range m.l {
		if _, ok := msg.flags[canonicalFlag(imap.FlagSeen)]; !ok {
			return uint32(i) + 1
		}
	}
	return 0
}

func (m *Mailbox) flagsLocked() []imap.Flag {
	set := map[imap.Flag]struct{}{
		imap.FlagSeen: {}, imap.FlagAnswered: {}, imap.FlagFlagged: {}, imap.FlagDeleted: {}, imap.FlagDraft: {},
	}
	for _, msg := range m.l {
		for _, f := range msg.displayFlags() {
			set[f] = struct{}{}
		}
	}
	l := make([]imap.Flag, 0, len(set))
	for f := range set {
		l = append(l, f)
	}
	sort.Slice(l, func(i, j int) bool { return l[i] < l[j] })
	return l
}

// expunge removes \Deleted messages (restricted to uids when non-nil).
func (m *Mailbox) expunge(uids *imap.UIDSet) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ex := make(map[*message]struct{})
	for _, msg := range m.l {
		if uids != nil && !uids.Contains(msg.uid) {
			continue
		}
		if _, ok := msg.flags[canonicalFlag(imap.FlagDeleted)]; ok {
			ex[msg] = struct{}{}
		}
	}
	if len(ex) > 0 {
		m.expungeLocked(ex)
	}
}

func (m *Mailbox) expungeLocked(expunged map[*message]struct{}) (seqNums []uint32) {
	// Iterate in reverse order to keep sequence numbers consistent.
	var kept []*message
	for i := len(m.l) - 1; i >= 0; i-- {
		msg := m.l[i]
		if _, ok := expunged[msg]; ok {
			seq := uint32(i) + 1
			seqNums = append(seqNums, seq)
			m.tracker.QueueExpunge(seq)
			m.signal()
		} else {
			kept = append(kept, msg)
		}
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	m.l = kept
	return seqNums
}

// --- message helpers ---

var systemFlagNames = map[imap.Flag]imap.Flag{
	"\\seen": imap.FlagSeen, "\\answered": imap.FlagAnswered, "\\flagged": imap.FlagFlagged,
	"\\deleted": imap.FlagDeleted, "\\draft": imap.FlagDraft, "\\recent": "\\Recent",
}

// displayFlags returns flags with conventional capitalisation for system flags.
func (msg *message) displayFlags() []imap.Flag {
	l := make([]imap.Flag, 0, len(msg.flags))
	for f := range msg.flags {
		if d, ok := systemFlagNames[f]; ok {
			l = append(l, d)
		} else {
			l = append(l, f)
		}
	}
	sort.Slice(l, func(i, j int) bool { return l[i] < l[j] })
	return l
}

func (msg *message) flagList() []imap.Flag { return msg.displayFlags() }

func (msg *message) store(store *imap.StoreFlags) {
	switch store.Op {
	case imap.StoreFlagsSet:
		msg.flags = make(map[imap.Flag]struct{})
		fallthrough
	case imap.StoreFlagsAdd:
		for _, f := range store.Flags {
			msg.flags[canonicalFlag(f)] = struct{}{}
		}
	case imap.StoreFlagsDel:
		for _, f := range store.Flags {
			delete(msg.flags, canonicalFlag(f))
		}
	default:
		panic(fmt.Errorf("unknown STORE flag operation: %v", store.Op))
	}
}

func (msg *message) header() gomail.Header {
	br := bufio.NewReader(bytes.NewReader(msg.buf))
	h, err := textproto.ReadHeader(br)
	if err != nil {
		return gomail.Header{}
	}
	return gomail.Header{Header: gomessage.Header{Header: h}}
}

func canonicalFlag(flag imap.Flag) imap.Flag {
	return imap.Flag(strings.ToLower(string(flag)))
}
