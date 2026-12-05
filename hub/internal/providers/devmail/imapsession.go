package devmail

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"log"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	gomessage "github.com/emersion/go-message"
	gomail "github.com/emersion/go-message/mail"
	"github.com/emersion/go-message/textproto"
	"github.com/emersion/go-sasl"
)

// IMAPOptions configures the IMAP front end.
type IMAPOptions struct {
	// Caps overrides the advertised capabilities (nil = DefaultIMAPCaps).
	// Removing MOVE/UIDPLUS/SPECIAL-USE lets tests exercise fallbacks.
	Caps imap.CapSet
	// Logger receives protocol errors (nil = discard).
	Logger *log.Logger
	// DebugWriter receives the raw protocol stream (includes credentials!).
	DebugWriter io.Writer
}

// DefaultIMAPCaps is the capability set devmail advertises (IDLE, UNSELECT,
// ENABLE, SASL-IR and LITERAL- are always added by imapserver).
func DefaultIMAPCaps() imap.CapSet {
	return imap.CapSet{
		imap.CapIMAP4rev1:        {},
		imap.CapNamespace:        {},
		imap.CapUIDPlus:          {},
		imap.CapMove:             {},
		imap.CapSpecialUse:       {},
		imap.CapCreateSpecialUse: {},
		imap.CapListExtended:     {},
		imap.CapListStatus:       {},
		imap.CapChildren:         {},
		imap.CapESearch:          {},
		imap.CapStatusSize:       {},
	}
}

// NewIMAPServer returns an imapserver.Server backed by the store. Plaintext
// authentication is allowed (local development only).
func NewIMAPServer(st *Store, opts IMAPOptions) *imapserver.Server {
	caps := opts.Caps
	if caps == nil {
		caps = DefaultIMAPCaps()
	}
	logger := opts.Logger
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	return imapserver.New(&imapserver.Options{
		NewSession: func(c *imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return &session{store: st, specialUse: caps.Has(imap.CapSpecialUse), move: caps.Has(imap.CapMove)}, nil, nil
		},
		Caps:         caps,
		Logger:       logger,
		InsecureAuth: true,
		DebugWriter:  opts.DebugWriter,
	})
}

// ServeIMAP listens on addr and serves until the listener is closed. It
// returns the listener so callers can learn the bound address.
func ServeIMAP(st *Store, addr string, opts IMAPOptions) (net.Listener, *imapserver.Server, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, nil, err
	}
	srv := NewIMAPServer(st, opts)
	go func() { _ = srv.Serve(ln) }()
	return ln, srv, nil
}

// session implements imapserver.Session, SessionIMAP4rev2-style MOVE and
// NAMESPACE, and SASL.
type session struct {
	store      *Store
	specialUse bool
	move       bool

	user *User

	// mu guards mbox: go-imap's server calls Close from the connection
	// goroutine while an IDLE goroutine may still be reading it.
	mu   sync.Mutex
	mbox *mailboxView
}

// view returns the selected mailbox (nil if none) under the lock.
func (s *session) view() *mailboxView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mbox
}

// setView replaces the selected mailbox and returns the previous one.
func (s *session) setView(v *mailboxView) *mailboxView {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.mbox
	s.mbox = v
	return old
}

var (
	_ imapserver.SessionNamespace = (*session)(nil)
	_ imapserver.SessionMove      = (*session)(nil)
	_ imapserver.SessionSASL      = (*session)(nil)
)

func (s *session) Close() error {
	if old := s.setView(nil); old != nil {
		old.close()
	}
	return nil
}

func (s *session) Login(username, password string) error {
	u := s.store.User(username)
	if u == nil || !u.checkPassword(password) {
		return imapserver.ErrAuthFailed
	}
	s.user = u
	return nil
}

func (s *session) AuthenticateMechanisms() []string {
	return []string{"PLAIN", "LOGIN", "XOAUTH2"}
}

func (s *session) Authenticate(mech string) (sasl.Server, error) {
	switch strings.ToUpper(mech) {
	case "PLAIN":
		return sasl.NewPlainServer(func(identity, username, password string) error {
			if identity != "" && !strings.EqualFold(identity, username) {
				return imapserver.ErrAuthFailed
			}
			return s.Login(username, password)
		}), nil
	case "LOGIN":
		return &loginServer{login: s.Login}, nil
	case "XOAUTH2":
		return &xoauth2Server{auth: func(user, token string) error {
			u := s.store.User(user)
			if u == nil || !u.checkToken(token) {
				return imapserver.ErrAuthFailed
			}
			s.user = u
			return nil
		}}, nil
	}
	return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Text: "Unsupported mechanism"}
}

// loginServer implements the obsolete SASL LOGIN mechanism.
type loginServer struct {
	login    func(user, pass string) error
	user     string
	gotUser  bool
	finished bool
}

func (l *loginServer) Next(resp []byte) ([]byte, bool, error) {
	switch {
	case resp == nil && !l.gotUser && l.user == "":
		return []byte("Username:"), false, nil
	case !l.gotUser:
		l.user, l.gotUser = string(resp), true
		return []byte("Password:"), false, nil
	default:
		return nil, true, l.login(l.user, string(resp))
	}
}

// xoauth2Server implements Google's XOAUTH2 mechanism:
// "user=" user "\x01auth=Bearer " token "\x01\x01".
type xoauth2Server struct {
	auth   func(user, token string) error
	failed bool
}

func (x *xoauth2Server) Next(resp []byte) ([]byte, bool, error) {
	if x.failed {
		// Client acknowledged the error challenge.
		return nil, true, imapserver.ErrAuthFailed
	}
	if resp == nil {
		return []byte{}, false, nil
	}
	var user, token string
	for _, part := range strings.Split(string(resp), "\x01") {
		switch {
		case strings.HasPrefix(part, "user="):
			user = strings.TrimPrefix(part, "user=")
		case strings.HasPrefix(strings.ToLower(part), "auth=bearer "):
			token = part[len("auth=Bearer "):]
		}
	}
	if err := x.auth(user, token); err != nil {
		// Like Gmail: send a JSON error challenge; the client answers
		// with an empty response and then gets NO.
		x.failed = true
		return []byte(`{"status":"401","schemes":"bearer"}`), false, nil
	}
	return nil, true, nil
}

func (s *session) Namespace() (*imap.NamespaceData, error) {
	return &imap.NamespaceData{Personal: []imap.NamespaceDescriptor{{Prefix: s.store.Prefix, Delim: s.store.delim()}}}, nil
}

func (s *session) Select(name string, options *imap.SelectOptions) (*imap.SelectData, error) {
	mbox, err := s.user.Mailbox(name)
	if err != nil {
		return nil, err
	}
	mbox.mu.Lock()
	defer mbox.mu.Unlock()
	if old := s.setView(&mailboxView{Mailbox: mbox, tracker: mbox.tracker.NewSession()}); old != nil {
		old.close()
	}
	return mbox.selectDataLocked(), nil
}

func (s *session) Unselect() error {
	if old := s.setView(nil); old != nil {
		old.close()
	}
	return nil
}

func (s *session) Create(name string, options *imap.CreateOptions) error {
	var attrs []imap.MailboxAttr
	if options != nil {
		attrs = options.SpecialUse
	}
	for _, a := range attrs {
		switch a {
		case imap.MailboxAttrAll, imap.MailboxAttrArchive, imap.MailboxAttrDrafts, imap.MailboxAttrFlagged,
			imap.MailboxAttrJunk, imap.MailboxAttrSent, imap.MailboxAttrTrash, imap.MailboxAttrImportant:
		default:
			return &imap.Error{Type: imap.StatusResponseTypeNo, Code: "USEATTR", Text: "Unsupported special-use attribute"}
		}
	}
	_, err := s.user.CreateMailbox(name, attrs...)
	return err
}

func (s *session) Delete(name string) error {
	if strings.EqualFold(name, "INBOX") {
		return &imap.Error{Type: imap.StatusResponseTypeNo, Text: "Cannot delete INBOX"}
	}
	return s.user.DeleteMailbox(name)
}

func (s *session) Rename(oldName, newName string, options *imap.RenameOptions) error {
	return s.user.RenameMailbox(oldName, newName)
}

func (s *session) Subscribe(name string) error {
	m, err := s.user.Mailbox(name)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.subscribed = true
	m.mu.Unlock()
	return nil
}

func (s *session) Unsubscribe(name string) error {
	m, err := s.user.Mailbox(name)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.subscribed = false
	m.mu.Unlock()
	return nil
}

func (s *session) List(w *imapserver.ListWriter, ref string, patterns []string, options *imap.ListOptions) error {
	delim := s.store.delim()
	if len(patterns) == 0 {
		return w.WriteList(&imap.ListData{Attrs: []imap.MailboxAttr{imap.MailboxAttrNoSelect}, Delim: delim})
	}
	s.user.mu.Lock()
	names := make([]string, 0, len(s.user.mailboxes))
	for n := range s.user.mailboxes {
		names = append(names, n)
	}
	boxes := make(map[string]*Mailbox, len(names))
	for n, m := range s.user.mailboxes {
		boxes[n] = m
	}
	s.user.mu.Unlock()
	sort.Strings(names)

	hasChildren := func(name string) bool {
		prefix := name + string(delim)
		for _, n := range names {
			if strings.HasPrefix(n, prefix) {
				return true
			}
		}
		return false
	}

	var l []imap.ListData
	for _, name := range names {
		match := false
		for _, p := range patterns {
			if imapserver.MatchList(name, delim, ref, p) {
				match = true
				break
			}
		}
		if !match {
			continue
		}
		if data := boxes[name].listData(delim, options, s.specialUse, hasChildren(name)); data != nil {
			l = append(l, *data)
		}
	}
	for i := range l {
		if err := w.WriteList(&l[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *session) Status(name string, options *imap.StatusOptions) (*imap.StatusData, error) {
	m, err := s.user.Mailbox(name)
	if err != nil {
		return nil, err
	}
	return m.StatusData(options), nil
}

func (s *session) Append(name string, r imap.LiteralReader, options *imap.AppendOptions) (*imap.AppendData, error) {
	m, err := s.user.Mailbox(name)
	if err != nil {
		return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeTryCreate, Text: "No such mailbox"}
	}
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(r); err != nil {
		return nil, err
	}
	return m.appendBytes(buf.Bytes(), options), nil
}

func (s *session) Poll(w *imapserver.UpdateWriter, allowExpunge bool) error {
	v := s.view()
	if v == nil {
		return nil
	}
	return v.tracker.Poll(w, allowExpunge)
}

// Idle streams mailbox updates until stop is closed.
//
// It does not use SessionTracker.Idle: imapserver sends "+ idling" before it
// starts this goroutine, and SessionTracker.Idle only hears about updates
// queued after it has registered its channel, without polling first. An
// update delivered in that window (e.g. right after the client saw the
// continuation) stayed queued and was never sent. Instead, take the change
// channel first, then poll, then wait: an update queued before changes() is
// picked up by the poll, one queued after it closes the channel.
func (s *session) Idle(w *imapserver.UpdateWriter, stop <-chan struct{}) error {
	v := s.view()
	if v == nil {
		<-stop
		return nil
	}
	for {
		changed := v.Mailbox.changes()
		if err := v.tracker.Poll(w, true); err != nil {
			return err
		}
		select {
		case <-changed:
		case <-stop:
			return nil
		}
	}
}

func (s *session) Expunge(w *imapserver.ExpungeWriter, uids *imap.UIDSet) error {
	s.mbox.expunge(uids)
	return nil
}

func (s *session) Search(kind imapserver.NumKind, criteria *imap.SearchCriteria, options *imap.SearchOptions) (*imap.SearchData, error) {
	return s.mbox.search(kind, criteria, options)
}

func (s *session) Fetch(w *imapserver.FetchWriter, numSet imap.NumSet, options *imap.FetchOptions) error {
	return s.mbox.fetch(w, numSet, options)
}

func (s *session) Store(w *imapserver.FetchWriter, numSet imap.NumSet, flags *imap.StoreFlags, options *imap.StoreOptions) error {
	v := s.mbox
	v.forEach(numSet, func(seq uint32, msg *message) {
		msg.store(flags)
		v.Mailbox.tracker.QueueMessageFlags(seq, msg.uid, msg.flagList(), v.tracker)
		v.Mailbox.signal()
	})
	if !flags.Silent {
		return v.fetch(w, numSet, &imap.FetchOptions{Flags: true})
	}
	return nil
}

func (s *session) Copy(numSet imap.NumSet, destName string) (*imap.CopyData, error) {
	dest, err := s.user.Mailbox(destName)
	if err != nil {
		return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeTryCreate, Text: "No such mailbox"}
	} else if dest == s.mbox.Mailbox {
		return nil, &imap.Error{Type: imap.StatusResponseTypeNo, Text: "Source and destination mailboxes are identical"}
	}
	var src, dst imap.UIDSet
	s.mbox.forEach(numSet, func(seq uint32, msg *message) {
		d := dest.copyMsg(msg)
		src.AddNum(msg.uid)
		dst.AddNum(d.UID)
	})
	return &imap.CopyData{UIDValidity: dest.UIDValidity(), SourceUIDs: src, DestUIDs: dst}, nil
}

func (s *session) Move(w *imapserver.MoveWriter, numSet imap.NumSet, destName string) error {
	if !s.move {
		return &imap.Error{Type: imap.StatusResponseTypeBad, Text: "MOVE not enabled"}
	}
	dest, err := s.user.Mailbox(destName)
	if err != nil {
		return &imap.Error{Type: imap.StatusResponseTypeNo, Code: imap.ResponseCodeTryCreate, Text: "No such mailbox"}
	} else if dest == s.mbox.Mailbox {
		return &imap.Error{Type: imap.StatusResponseTypeNo, Text: "Source and destination mailboxes are identical"}
	}
	v := s.mbox
	v.mu.Lock()
	var src, dst imap.UIDSet
	ex := make(map[*message]struct{})
	v.forEachLocked(numSet, func(seq uint32, msg *message) {
		d := dest.copyMsg(msg)
		src.AddNum(msg.uid)
		dst.AddNum(d.UID)
		ex[msg] = struct{}{}
	})
	seqNums := v.expungeLocked(ex)
	v.mu.Unlock()

	if err := w.WriteCopyData(&imap.CopyData{UIDValidity: dest.UIDValidity(), SourceUIDs: src, DestUIDs: dst}); err != nil {
		return err
	}
	for _, seq := range seqNums {
		if err := w.WriteExpunge(v.tracker.EncodeSeqNum(seq)); err != nil {
			return err
		}
	}
	return nil
}

// mailboxView is a session's view of a selected mailbox.
type mailboxView struct {
	*Mailbox
	tracker   *imapserver.SessionTracker
	searchRes imap.UIDSet
}

func (v *mailboxView) close() { v.tracker.Close() }

func (v *mailboxView) fetch(w *imapserver.FetchWriter, numSet imap.NumSet, options *imap.FetchOptions) error {
	markSeen := false
	for _, bs := range options.BodySection {
		if !bs.Peek {
			markSeen = true
			break
		}
	}
	var err error
	v.forEach(numSet, func(seq uint32, msg *message) {
		if err != nil {
			return
		}
		if markSeen {
			msg.flags[canonicalFlag(imap.FlagSeen)] = struct{}{}
			v.Mailbox.tracker.QueueMessageFlags(seq, msg.uid, msg.flagList(), nil)
			v.Mailbox.signal()
		}
		rw := w.CreateMessage(v.tracker.EncodeSeqNum(seq))
		err = msg.fetch(rw, options)
	})
	return err
}

func (v *mailboxView) search(kind imapserver.NumKind, criteria *imap.SearchCriteria, options *imap.SearchOptions) (*imap.SearchData, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.staticSearchCriteria(criteria)
	var (
		data   imap.SearchData
		seqSet imap.SeqSet
		uidSet imap.UIDSet
	)
	for i, msg := range v.l {
		seq := v.tracker.EncodeSeqNum(uint32(i) + 1)
		if !msg.search(seq, criteria) {
			continue
		}
		uidSet.AddNum(msg.uid)
		var num uint32
		switch kind {
		case imapserver.NumKindSeq:
			if seq == 0 {
				continue
			}
			seqSet.AddNum(seq)
			num = seq
		case imapserver.NumKindUID:
			num = uint32(msg.uid)
		}
		if data.Min == 0 || num < data.Min {
			data.Min = num
		}
		if data.Max == 0 || num > data.Max {
			data.Max = num
		}
		data.Count++
	}
	switch kind {
	case imapserver.NumKindSeq:
		data.All = seqSet
	case imapserver.NumKindUID:
		data.All = uidSet
	}
	if options.ReturnSave {
		v.searchRes = uidSet
	}
	return &data, nil
}

func (v *mailboxView) staticSearchCriteria(criteria *imap.SearchCriteria) {
	seqNums := make([]imap.SeqSet, 0, len(criteria.SeqNum))
	for _, seqSet := range criteria.SeqNum {
		switch ns := v.staticNumSet(seqSet).(type) {
		case imap.SeqSet:
			seqNums = append(seqNums, ns)
		case imap.UIDSet:
			criteria.UID = append(criteria.UID, ns)
		}
	}
	criteria.SeqNum = seqNums
	for i, uidSet := range criteria.UID {
		criteria.UID[i] = v.staticNumSet(uidSet).(imap.UIDSet)
	}
	for i := range criteria.Not {
		v.staticSearchCriteria(&criteria.Not[i])
	}
	for i := range criteria.Or {
		for j := range criteria.Or[i] {
			v.staticSearchCriteria(&criteria.Or[i][j])
		}
	}
}

func (v *mailboxView) forEach(numSet imap.NumSet, f func(seq uint32, msg *message)) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.forEachLocked(numSet, f)
}

func (v *mailboxView) forEachLocked(numSet imap.NumSet, f func(seq uint32, msg *message)) {
	numSet = v.staticNumSet(numSet)
	for i, msg := range v.l {
		seq := uint32(i) + 1
		var contains bool
		switch ns := numSet.(type) {
		case imap.SeqSet:
			enc := v.tracker.EncodeSeqNum(seq)
			contains = enc != 0 && ns.Contains(enc)
		case imap.UIDSet:
			contains = ns.Contains(msg.uid)
		}
		if contains {
			f(seq, msg)
		}
	}
}

// staticNumSet resolves "*" and "$".
func (v *mailboxView) staticNumSet(numSet imap.NumSet) imap.NumSet {
	if imap.IsSearchRes(numSet) {
		return v.searchRes
	}
	switch ns := numSet.(type) {
	case imap.SeqSet:
		max := uint32(len(v.l))
		out := make(imap.SeqSet, len(ns))
		copy(out, ns)
		for i := range out {
			staticNumRange(&out[i].Start, &out[i].Stop, max)
		}
		return out
	case imap.UIDSet:
		max := uint32(v.uidNext) - 1
		out := make(imap.UIDSet, len(ns))
		copy(out, ns)
		for i := range out {
			staticNumRange((*uint32)(&out[i].Start), (*uint32)(&out[i].Stop), max)
		}
		return out
	}
	return numSet
}

func staticNumRange(start, stop *uint32, max uint32) {
	dyn := false
	if *start == 0 {
		*start = max
		dyn = true
	}
	if *stop == 0 {
		*stop = max
		dyn = true
	}
	if dyn && *start > *stop {
		*start, *stop = *stop, *start
	}
}

// --- per-message FETCH / SEARCH ---

func (msg *message) fetch(w *imapserver.FetchResponseWriter, options *imap.FetchOptions) error {
	w.WriteUID(msg.uid)
	if options.Flags {
		w.WriteFlags(msg.flagList())
	}
	if options.InternalDate {
		w.WriteInternalDate(msg.t)
	}
	if options.RFC822Size {
		w.WriteRFC822Size(int64(len(msg.buf)))
	}
	if options.Envelope {
		w.WriteEnvelope(msg.envelope())
	}
	if options.BodyStructure != nil {
		w.WriteBodyStructure(imapserver.ExtractBodyStructure(bytes.NewReader(msg.buf)))
	}
	for _, bs := range options.BodySection {
		buf := imapserver.ExtractBodySection(bytes.NewReader(msg.buf), bs)
		wc := w.WriteBodySection(bs, int64(len(buf)))
		_, werr := wc.Write(buf)
		cerr := wc.Close()
		if werr != nil {
			return werr
		}
		if cerr != nil {
			return cerr
		}
	}
	for _, bs := range options.BinarySection {
		buf := imapserver.ExtractBinarySection(bytes.NewReader(msg.buf), bs)
		wc := w.WriteBinarySection(bs, int64(len(buf)))
		_, werr := wc.Write(buf)
		cerr := wc.Close()
		if werr != nil {
			return werr
		}
		if cerr != nil {
			return cerr
		}
	}
	for _, bss := range options.BinarySectionSize {
		w.WriteBinarySectionSize(bss, imapserver.ExtractBinarySectionSize(bytes.NewReader(msg.buf), bss))
	}
	return w.Close()
}

func (msg *message) envelope() *imap.Envelope {
	br := bufio.NewReader(bytes.NewReader(msg.buf))
	h, err := textproto.ReadHeader(br)
	if err != nil {
		return nil
	}
	return imapserver.ExtractEnvelope(h)
}

func (msg *message) entity() *gomessage.Entity {
	e, _ := gomessage.Read(bytes.NewReader(msg.buf))
	if e == nil {
		e, _ = gomessage.New(gomessage.Header{}, bytes.NewReader(nil))
	}
	return e
}

func (msg *message) search(seq uint32, c *imap.SearchCriteria) bool {
	for _, seqSet := range c.SeqNum {
		if seq == 0 || !seqSet.Contains(seq) {
			return false
		}
	}
	for _, uidSet := range c.UID {
		if !uidSet.Contains(msg.uid) {
			return false
		}
	}
	if !matchDate(msg.t, c.Since, c.Before) {
		return false
	}
	for _, f := range c.Flag {
		if _, ok := msg.flags[canonicalFlag(f)]; !ok {
			return false
		}
	}
	for _, f := range c.NotFlag {
		if _, ok := msg.flags[canonicalFlag(f)]; ok {
			return false
		}
	}
	if c.Larger != 0 && int64(len(msg.buf)) <= c.Larger {
		return false
	}
	if c.Smaller != 0 && int64(len(msg.buf)) >= c.Smaller {
		return false
	}
	if len(c.Header) > 0 || !c.SentSince.IsZero() || !c.SentBefore.IsZero() {
		h := gomail.Header{Header: msg.entity().Header}
		for _, fc := range c.Header {
			if !matchHeaderFields(h.FieldsByKey(fc.Key), fc.Value) {
				return false
			}
		}
		if !c.SentSince.IsZero() || !c.SentBefore.IsZero() {
			t, err := h.Date()
			if err != nil || !matchDate(t, c.SentSince, c.SentBefore) {
				return false
			}
		}
	}
	for _, text := range c.Text {
		if !matchEntity(msg.entity(), text, true) {
			return false
		}
	}
	for _, body := range c.Body {
		if !matchEntity(msg.entity(), body, false) {
			return false
		}
	}
	for _, not := range c.Not {
		not := not
		if msg.search(seq, &not) {
			return false
		}
	}
	for _, or := range c.Or {
		if !msg.search(seq, &or[0]) && !msg.search(seq, &or[1]) {
			return false
		}
	}
	return true
}

func matchDate(t, since, before time.Time) bool {
	t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	if !since.IsZero() && t.Before(since) {
		return false
	}
	if !before.IsZero() && !t.Before(before) {
		return false
	}
	return true
}

func matchHeaderFields(fields gomessage.HeaderFields, pattern string) bool {
	if pattern == "" {
		return fields.Len() > 0
	}
	pattern = strings.ToLower(pattern)
	for fields.Next() {
		v, _ := fields.Text()
		if strings.Contains(strings.ToLower(v), pattern) {
			return true
		}
	}
	return false
}

func matchEntity(e *gomessage.Entity, pattern string, includeHeader bool) bool {
	if pattern == "" {
		return true
	}
	if includeHeader && matchHeaderFields(e.Header.Fields(), pattern) {
		return true
	}
	if mr := e.MultipartReader(); mr != nil {
		for {
			part, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				return false
			} else if err != nil {
				return false
			}
			if matchEntity(part, pattern, includeHeader) {
				return true
			}
		}
	}
	t, _, err := e.Header.ContentType()
	if err != nil {
		t = "text/plain"
	}
	if !strings.HasPrefix(t, "text/") && !strings.HasPrefix(t, "message/") {
		return false
	}
	buf, err := io.ReadAll(e.Body)
	if err != nil {
		return false
	}
	return bytes.Contains(bytes.ToLower(buf), bytes.ToLower([]byte(pattern)))
}
