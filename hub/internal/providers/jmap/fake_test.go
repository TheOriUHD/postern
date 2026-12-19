package jmap

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeJMAP is an in-memory JMAP server (Fastmail-like session) for tests.
// It implements the subset of RFC 8620/8621 the adapter uses, including
// result references, patch objects, change logs and EventSource.
type fakeJMAP struct {
	t   *testing.T
	srv *httptest.Server

	mu        sync.Mutex
	token     string
	accountID string
	maxGet    int

	mailboxes    map[string]*fMailbox
	mailboxState int
	mailboxLog   []fChange

	emails     map[string]*fEmail
	emailState int
	emailLog   []fChange
	blobs      map[string][]byte
	nextID     int

	identities  []obj
	submissions []obj

	// Session behaviour.
	apiSessionState string // sessionState reported by API responses
	sessionFetches  int
	basicUser       string // when set, Basic auth with basicUser/basicPass is accepted
	basicPass       string

	// Failure injection.
	failStatus       int    // HTTP status for the next API request
	failRetryAfter   string // Retry-After header for failStatus
	cannotCalcEmail  bool
	cannotCalcMbox   bool
	rejectRoleCreate bool

	// Recorded traffic.
	calls      []recordedCall
	uploads    []recordedUpload
	authHeader []string

	subs []chan string
}

type recordedCall struct {
	Name string
	Args map[string]json.RawMessage
}

type recordedUpload struct {
	Account     string
	ContentType string
	Body        []byte
}

type fMailbox struct {
	ID, Name, ParentID, Role string
	SortOrder                int
}

type fEmail struct {
	ID, BlobID, ThreadID string
	MailboxIDs           map[string]bool
	Keywords             map[string]bool
	ReceivedAt           time.Time
	Subject              string
	FromName, FromEmail  string
	To                   string
	MessageID            string
	InReplyTo            string
	Preview              string
	ListUnsubscribe      string
	HasAttachment        bool
	Size                 int
}

type fChange struct {
	State int
	ID    string
	Kind  string // created | updated | destroyed
}

func newFakeJMAP(t *testing.T) *fakeJMAP {
	f := &fakeJMAP{
		t:         t,
		token:     "fmu1-test-token",
		accountID: "u1a2b3c4",
		maxGet:    500,
		mailboxes: map[string]*fMailbox{},
		emails:    map[string]*fEmail{},
		blobs:     map[string][]byte{},
		identities: []obj{
			{"id": "I-other", "name": "Other", "email": "other@fastmail.test"},
			{"id": "I-you", "name": "You", "email": "you@fastmail.test"},
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /jmap/session", f.handleSession)
	mux.HandleFunc("POST /jmap/api/", f.handleAPI)
	mux.HandleFunc("POST /jmap/upload/{account}/", f.handleUpload)
	mux.HandleFunc("GET /jmap/download/{account}/{blob}/{name}", f.handleDownload)
	mux.HandleFunc("GET /jmap/event/", f.handleEvents)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.close)

	// Fastmail-like default mailboxes.
	f.addMailbox("P-inbox", "Inbox", "", "inbox")
	f.addMailbox("P-archive", "Archive", "", "archive")
	f.addMailbox("P-drafts", "Drafts", "", "drafts")
	f.addMailbox("P-sent", "Sent", "", "sent")
	f.addMailbox("P-spam", "Spam", "", "junk")
	f.addMailbox("P-trash", "Trash", "", "trash")
	f.addMailbox("P-clients", "Clients", "", "")
	f.addMailbox("P-acme", "Acme", "P-clients", "")
	f.mailboxLog = nil
	return f
}

func (f *fakeJMAP) close() {
	f.mu.Lock()
	for _, c := range f.subs {
		close(c)
	}
	f.subs = nil
	f.mu.Unlock()
	f.srv.Close()
}

func (f *fakeJMAP) sessionURL() string { return f.srv.URL + "/jmap/session" }

func (f *fakeJMAP) authorized(w http.ResponseWriter, r *http.Request) bool {
	f.mu.Lock()
	f.authHeader = append(f.authHeader, r.Header.Get("Authorization"))
	ok := r.Header.Get("Authorization") == "Bearer "+f.token
	if u, p, isBasic := r.BasicAuth(); isBasic && f.basicUser != "" {
		ok = u == f.basicUser && p == f.basicPass
	}
	f.mu.Unlock()
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="jmap"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}
	return ok
}

func (f *fakeJMAP) handleSession(w http.ResponseWriter, r *http.Request) {
	if !f.authorized(w, r) {
		return
	}
	f.mu.Lock()
	maxGet := f.maxGet
	f.sessionFetches++
	f.mu.Unlock()
	base := f.srv.URL
	writeJSON(w, obj{
		"capabilities": obj{
			"urn:ietf:params:jmap:core": obj{
				"maxSizeUpload": 50000000, "maxConcurrentUpload": 4, "maxSizeRequest": 10000000,
				"maxConcurrentRequests": 4, "maxCallsInRequest": 16, "maxObjectsInGet": maxGet,
				"maxObjectsInSet": 500, "collationAlgorithms": []string{"i;ascii-numeric", "i;ascii-casemap", "i;octet"},
			},
			"urn:ietf:params:jmap:mail":             obj{},
			"urn:ietf:params:jmap:submission":       obj{},
			"urn:ietf:params:jmap:vacationresponse": obj{},
		},
		"accounts": obj{
			f.accountID: obj{
				"name": "you@fastmail.test", "isPersonal": true, "isReadOnly": false,
				"accountCapabilities": obj{
					"urn:ietf:params:jmap:mail": obj{
						"maxMailboxesPerEmail": nil, "maxMailboxDepth": nil, "maxSizeMailboxName": 490,
						"maxSizeAttachmentsPerEmail": 50000000, "mayCreateTopLevelMailbox": true,
						"emailQuerySortOptions": []string{"receivedAt", "from", "to", "subject", "size"},
					},
					"urn:ietf:params:jmap:submission": obj{"maxDelayedSend": 44236800, "submissionExtensions": obj{}},
				},
			},
		},
		"primaryAccounts": obj{
			"urn:ietf:params:jmap:mail":       f.accountID,
			"urn:ietf:params:jmap:submission": f.accountID,
		},
		"username":       "you@fastmail.test",
		"apiUrl":         base + "/jmap/api/",
		"downloadUrl":    base + "/jmap/download/{accountId}/{blobId}/{name}?type={type}",
		"uploadUrl":      base + "/jmap/upload/{accountId}/",
		"eventSourceUrl": base + "/jmap/event/?types={types}&closeafter={closeafter}&ping={ping}",
		"state":          "cyrus-0;p-5;vfs-0",
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// --- data helpers (call with f.mu unlocked) ------------------------------------

func (f *fakeJMAP) addMailbox(id, name, parent, role string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mailboxes[id] = &fMailbox{ID: id, Name: name, ParentID: parent, Role: role}
	f.logMailbox(id, "created")
}

func (f *fakeJMAP) logMailbox(id, kind string) {
	f.mailboxState++
	f.mailboxLog = append(f.mailboxLog, fChange{f.mailboxState, id, kind})
}

func (f *fakeJMAP) logEmail(id, kind string) {
	f.emailState++
	f.emailLog = append(f.emailLog, fChange{f.emailState, id, kind})
	// Counts change: Fastmail reports the mailboxes as updated too.
	if e, ok := f.emails[id]; ok {
		for mb := range e.MailboxIDs {
			f.logMailbox(mb, "updated")
		}
	}
}

func (f *fakeJMAP) addEmail(e *fEmail) *fEmail {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	if e.ID == "" {
		e.ID = fmt.Sprintf("M%04d", f.nextID)
	}
	if e.BlobID == "" {
		e.BlobID = "B" + e.ID
	}
	if e.ThreadID == "" {
		e.ThreadID = "T" + e.ID
	}
	if e.Keywords == nil {
		e.Keywords = map[string]bool{}
	}
	if e.MessageID == "" {
		e.MessageID = strings.ToLower(e.ID) + "@mail.example.test"
	}
	raw := fmt.Sprintf("From: %s <%s>\r\nTo: %s\r\nSubject: %s\r\nMessage-ID: <%s>\r\nDate: %s\r\n\r\n%s\r\n",
		e.FromName, e.FromEmail, e.To, e.Subject, e.MessageID, e.ReceivedAt.Format(time.RFC1123Z), e.Preview)
	f.blobs[e.BlobID] = []byte(raw)
	if e.Size == 0 {
		e.Size = len(raw)
	}
	f.emails[e.ID] = e
	f.logEmail(e.ID, "created")
	return e
}

func (f *fakeJMAP) updateEmail(id string, fn func(e *fEmail)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f.emails[id])
	f.logEmail(id, "updated")
}

func (f *fakeJMAP) destroyEmail(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logEmail(id, "destroyed")
	delete(f.emails, id)
}

func (f *fakeJMAP) callsNamed(name string) []recordedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []recordedCall
	for _, c := range f.calls {
		if c.Name == name {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeJMAP) resetCalls() {
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
}

// --- API -------------------------------------------------------------------------

type fakeRequest struct {
	Using       []string            `json:"using"`
	MethodCalls [][]json.RawMessage `json:"methodCalls"`
}

type fakeResp struct {
	name string
	args map[string]any
	id   string
}

func (f *fakeJMAP) handleAPI(w http.ResponseWriter, r *http.Request) {
	if !f.authorized(w, r) {
		return
	}
	f.mu.Lock()
	if f.failStatus != 0 {
		st, ra := f.failStatus, f.failRetryAfter
		f.failStatus, f.failRetryAfter = 0, ""
		f.mu.Unlock()
		if ra != "" {
			w.Header().Set("Retry-After", ra)
		}
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(st)
		_, _ = io.WriteString(w, `{"type":"about:blank","status":`+fmt.Sprint(st)+`,"detail":"slow down"}`)
		return
	}
	f.mu.Unlock()

	var req fakeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"type":"urn:ietf:params:jmap:error:notJSON","status":400}`)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeResp
	for _, mc := range req.MethodCalls {
		var name, id string
		var args map[string]json.RawMessage
		_ = json.Unmarshal(mc[0], &name)
		_ = json.Unmarshal(mc[1], &args)
		_ = json.Unmarshal(mc[2], &id)
		f.calls = append(f.calls, recordedCall{Name: name, Args: args})
		if acc := str(args["accountId"]); acc != f.accountID {
			out = append(out, fakeResp{"error", obj{"type": "accountNotFound"}, id})
			continue
		}
		if err := f.resolveRefs(args, out); err != "" {
			out = append(out, fakeResp{"error", obj{"type": err}, id})
			continue
		}
		out = append(out, f.dispatch(name, args, id, req.Using)...)
	}
	resps := make([]any, 0, len(out))
	for _, o := range out {
		resps = append(resps, []any{o.name, o.args, o.id})
	}
	ss := f.apiSessionState
	if ss == "" {
		ss = "cyrus-0;p-5;vfs-0"
	}
	writeJSON(w, obj{"methodResponses": resps, "sessionState": ss})
}

// resolveRefs replaces "#prop" result references with values from earlier
// responses of the same request.
func (f *fakeJMAP) resolveRefs(args map[string]json.RawMessage, prev []fakeResp) string {
	for k, v := range args {
		if !strings.HasPrefix(k, "#") {
			continue
		}
		var rr struct{ ResultOf, Name, Path string }
		if json.Unmarshal(v, &rr) != nil {
			return "invalidResultReference"
		}
		found := false
		for _, p := range prev {
			if p.id == rr.ResultOf && p.name == rr.Name {
				val := p.args[strings.TrimPrefix(rr.Path, "/")]
				b, _ := json.Marshal(val)
				args[k[1:]] = b
				found = true
			}
		}
		if !found {
			return "invalidResultReference"
		}
		delete(args, k)
	}
	return ""
}

func str(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

func (f *fakeJMAP) dispatch(name string, args map[string]json.RawMessage, id string, using []string) []fakeResp {
	acc := f.accountID
	errResp := func(t string) []fakeResp { return []fakeResp{{"error", obj{"type": t}, id}} }
	switch name {
	case "Mailbox/get":
		var ids *[]string
		_ = json.Unmarshal(args["ids"], &ids)
		list := []any{}
		for _, m := range f.sortedMailboxes() {
			if ids != nil && !contains(*ids, m.ID) {
				continue
			}
			list = append(list, f.mailboxJSON(m))
		}
		return []fakeResp{{name, obj{"accountId": acc, "state": fmt.Sprint(f.mailboxState), "list": list, "notFound": []string{}}, id}}
	case "Mailbox/changes":
		if f.cannotCalcMbox {
			return errResp("cannotCalculateChanges")
		}
		since := atoi(str(args["sinceState"]))
		c, u, d, ns, more := changesSince(f.mailboxLog, since, 1000)
		return []fakeResp{{name, obj{"accountId": acc, "oldState": fmt.Sprint(since), "newState": fmt.Sprint(ns),
			"hasMoreChanges": more, "created": c, "updated": u, "destroyed": d, "updatedProperties": nil}, id}}
	case "Mailbox/set":
		var create map[string]map[string]any
		_ = json.Unmarshal(args["create"], &create)
		created, notCreated := obj{}, obj{}
		for cid, props := range create {
			role, _ := props["role"].(string)
			if role != "" && f.rejectRoleCreate {
				notCreated[cid] = obj{"type": "invalidProperties", "properties": []string{"role"}}
				continue
			}
			f.nextID++
			mid := fmt.Sprintf("P-new%d", f.nextID)
			parent, _ := props["parentId"].(string)
			nm, _ := props["name"].(string)
			f.mailboxes[mid] = &fMailbox{ID: mid, Name: nm, ParentID: parent, Role: role}
			f.logMailbox(mid, "created")
			created[cid] = obj{"id": mid, "totalEmails": 0, "unreadEmails": 0, "totalThreads": 0, "unreadThreads": 0,
				"myRights": obj{"mayReadItems": true}, "isSubscribed": true}
		}
		var update map[string]map[string]any
		_ = json.Unmarshal(args["update"], &update)
		updated, notUpdated := obj{}, obj{}
		for mid, props := range update {
			m := f.mailboxes[mid]
			if m == nil {
				notUpdated[mid] = obj{"type": "notFound"}
				continue
			}
			if v, ok := props["name"].(string); ok {
				m.Name = v
			}
			if v, ok := props["parentId"]; ok {
				m.ParentID, _ = v.(string)
			}
			f.logMailbox(mid, "updated")
			updated[mid] = nil
		}
		var destroy []string
		_ = json.Unmarshal(args["destroy"], &destroy)
		destroyed, notDestroyed := []string{}, obj{}
		for _, mid := range destroy {
			if f.mailboxes[mid] == nil {
				notDestroyed[mid] = obj{"type": "notFound"}
				continue
			}
			child := false
			for _, o := range f.mailboxes {
				if o.ParentID == mid {
					child = true
				}
			}
			if child {
				notDestroyed[mid] = obj{"type": "mailboxHasChild"}
				continue
			}
			for eid, e := range f.emails {
				if e.MailboxIDs[mid] {
					delete(e.MailboxIDs, mid)
					if len(e.MailboxIDs) == 0 {
						delete(f.emails, eid)
					}
				}
			}
			delete(f.mailboxes, mid)
			f.logMailbox(mid, "destroyed")
			destroyed = append(destroyed, mid)
		}
		return []fakeResp{{name, obj{"accountId": acc, "newState": fmt.Sprint(f.mailboxState), "created": created, "notCreated": notCreated,
			"updated": updated, "notUpdated": notUpdated, "destroyed": destroyed, "notDestroyed": notDestroyed}, id}}
	case "Email/query":
		return []fakeResp{f.emailQuery(args, id)}
	case "Email/get":
		var ids []string
		_ = json.Unmarshal(args["ids"], &ids)
		var props []string
		_ = json.Unmarshal(args["properties"], &props)
		if contains(props, "header:List-Unsubscribe:asText") {
			return errResp("invalidArguments")
		}
		list, notFound := []any{}, []string{}
		for _, eid := range ids {
			e, ok := f.emails[eid]
			if !ok {
				notFound = append(notFound, eid)
				continue
			}
			list = append(list, f.emailJSON(e, props))
		}
		// Return in reverse order: clients must not rely on ordering.
		for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
			list[i], list[j] = list[j], list[i]
		}
		return []fakeResp{{name, obj{"accountId": acc, "state": fmt.Sprint(f.emailState), "list": list, "notFound": notFound}, id}}
	case "Email/changes":
		if f.cannotCalcEmail {
			return errResp("cannotCalculateChanges")
		}
		since := atoi(str(args["sinceState"]))
		max := 1000
		if v := atoi(string(args["maxChanges"])); v > 0 {
			max = v
		}
		c, u, d, ns, more := changesSince(f.emailLog, since, max)
		return []fakeResp{{name, obj{"accountId": acc, "oldState": fmt.Sprint(since), "newState": fmt.Sprint(ns),
			"hasMoreChanges": more, "created": c, "updated": u, "destroyed": d}, id}}
	case "Email/set":
		return []fakeResp{f.emailSet(args, id)}
	case "Email/import":
		var emails map[string]struct {
			BlobID     string          `json:"blobId"`
			MailboxIDs map[string]bool `json:"mailboxIds"`
			Keywords   map[string]bool `json:"keywords"`
		}
		_ = json.Unmarshal(args["emails"], &emails)
		created, notCreated := obj{}, obj{}
		for cid, imp := range emails {
			raw, ok := f.blobs[imp.BlobID]
			if !ok {
				notCreated[cid] = obj{"type": "blobNotFound"}
				continue
			}
			f.nextID++
			e := &fEmail{ID: fmt.Sprintf("M%04d", f.nextID), BlobID: imp.BlobID, MailboxIDs: imp.MailboxIDs,
				Keywords: imp.Keywords, ReceivedAt: time.Now().UTC(), Subject: headerValue(raw, "Subject"), Size: len(raw)}
			e.ThreadID = "T" + e.ID
			f.emails[e.ID] = e
			f.logEmail(e.ID, "created")
			created[cid] = obj{"id": e.ID, "blobId": e.BlobID, "threadId": e.ThreadID, "size": e.Size}
		}
		return []fakeResp{{name, obj{"accountId": acc, "oldState": nil, "newState": fmt.Sprint(f.emailState), "created": created, "notCreated": notCreated}, id}}
	case "Identity/get":
		if !contains(using, capSubmission) {
			return errResp("unknownMethod")
		}
		return []fakeResp{{name, obj{"accountId": acc, "state": "1", "list": f.identities, "notFound": []string{}}, id}}
	case "EmailSubmission/set":
		if !contains(using, capSubmission) {
			return errResp("unknownMethod")
		}
		var create map[string]obj
		_ = json.Unmarshal(args["create"], &create)
		var onSuccess map[string]map[string]json.RawMessage
		_ = json.Unmarshal(args["onSuccessUpdateEmail"], &onSuccess)
		created, notCreated := obj{}, obj{}
		emailFor := map[string]string{}
		for cid, sub := range create {
			eid, _ := sub["emailId"].(string)
			if _, ok := f.emails[eid]; !ok {
				notCreated[cid] = obj{"type": "invalidProperties", "properties": []string{"emailId"}}
				continue
			}
			f.submissions = append(f.submissions, sub)
			f.nextID++
			created[cid] = obj{"id": fmt.Sprintf("S%d", f.nextID), "sendAt": time.Now().UTC().Format(time.RFC3339), "undoStatus": "final"}
			emailFor[cid] = eid
		}
		resps := []fakeResp{{name, obj{"accountId": acc, "newState": "2", "created": created, "notCreated": notCreated}, id}}
		if len(onSuccess) > 0 {
			updated, notUpdated := obj{}, obj{}
			for key, patch := range onSuccess {
				eid := emailFor[strings.TrimPrefix(key, "#")]
				if eid == "" {
					continue
				}
				if f.applyPatch(eid, patch) {
					updated[eid] = nil
				} else {
					notUpdated[eid] = obj{"type": "notFound"}
				}
			}
			resps = append(resps, fakeResp{"Email/set", obj{"accountId": acc, "newState": fmt.Sprint(f.emailState), "updated": updated, "notUpdated": notUpdated}, id})
		}
		return resps
	}
	return errResp("unknownMethod")
}

func (f *fakeJMAP) emailQuery(args map[string]json.RawMessage, id string) fakeResp {
	var filter struct {
		After     string `json:"after"`
		InMailbox string `json:"inMailbox"`
	}
	_ = json.Unmarshal(args["filter"], &filter)
	var after time.Time
	if filter.After != "" {
		after, _ = time.Parse(time.RFC3339, filter.After)
	}
	all := make([]*fEmail, 0, len(f.emails))
	for _, e := range f.emails {
		if !after.IsZero() && e.ReceivedAt.Before(after) {
			continue
		}
		if filter.InMailbox != "" && !e.MailboxIDs[filter.InMailbox] {
			continue
		}
		all = append(all, e)
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].ReceivedAt.Equal(all[j].ReceivedAt) {
			return all[i].ReceivedAt.After(all[j].ReceivedAt)
		}
		return all[i].ID < all[j].ID
	})
	limit := 1000
	if v := atoi(string(args["limit"])); v > 0 {
		limit = v
	}
	pos := atoi(string(args["position"]))
	if anchor := str(args["anchor"]); anchor != "" {
		idx := -1
		for i, e := range all {
			if e.ID == anchor {
				idx = i
			}
		}
		if idx < 0 {
			return fakeResp{"error", obj{"type": "anchorNotFound"}, id}
		}
		pos = idx + atoi(string(args["anchorOffset"]))
	}
	if pos > len(all) {
		pos = len(all)
	}
	end := pos + limit
	if end > len(all) {
		end = len(all)
	}
	ids := []string{}
	for _, e := range all[pos:end] {
		ids = append(ids, e.ID)
	}
	return fakeResp{"Email/query", obj{"accountId": f.accountID, "queryState": fmt.Sprint(f.emailState),
		"canCalculateChanges": false, "position": pos, "ids": ids, "total": len(all)}, id}
}

func (f *fakeJMAP) emailSet(args map[string]json.RawMessage, id string) fakeResp {
	var update map[string]map[string]json.RawMessage
	_ = json.Unmarshal(args["update"], &update)
	var destroy []string
	_ = json.Unmarshal(args["destroy"], &destroy)
	updated, notUpdated, notDestroyed := obj{}, obj{}, obj{}
	destroyed := []string{}
	for eid, patch := range update {
		if f.applyPatch(eid, patch) {
			updated[eid] = nil
		} else {
			notUpdated[eid] = obj{"type": "notFound"}
		}
	}
	for _, eid := range destroy {
		if _, ok := f.emails[eid]; !ok {
			notDestroyed[eid] = obj{"type": "notFound"}
			continue
		}
		f.logEmail(eid, "destroyed")
		delete(f.emails, eid)
		destroyed = append(destroyed, eid)
	}
	return fakeResp{"Email/set", obj{"accountId": f.accountID, "newState": fmt.Sprint(f.emailState),
		"updated": updated, "notUpdated": notUpdated, "destroyed": destroyed, "notDestroyed": notDestroyed}, id}
}

// applyPatch applies a PatchObject to an email (f.mu held).
func (f *fakeJMAP) applyPatch(eid string, patch map[string]json.RawMessage) bool {
	e, ok := f.emails[eid]
	if !ok {
		return false
	}
	for path, v := range patch {
		parts := strings.SplitN(path, "/", 2)
		var target *map[string]bool
		switch parts[0] {
		case "keywords":
			target = &e.Keywords
		case "mailboxIds":
			target = &e.MailboxIDs
		default:
			continue
		}
		if len(parts) == 1 {
			m := map[string]bool{}
			_ = json.Unmarshal(v, &m)
			*target = m
			continue
		}
		key := strings.ReplaceAll(strings.ReplaceAll(parts[1], "~1", "/"), "~0", "~")
		if *target == nil {
			*target = map[string]bool{}
		}
		if string(v) == "null" {
			delete(*target, key)
		} else {
			(*target)[key] = true
		}
	}
	f.logEmail(eid, "updated")
	return true
}

func (f *fakeJMAP) sortedMailboxes() []*fMailbox {
	l := make([]*fMailbox, 0, len(f.mailboxes))
	for _, m := range f.mailboxes {
		l = append(l, m)
	}
	sort.Slice(l, func(i, j int) bool { return l[i].ID < l[j].ID })
	return l
}

func (f *fakeJMAP) mailboxJSON(m *fMailbox) obj {
	total, unread := 0, 0
	for _, e := range f.emails {
		if e.MailboxIDs[m.ID] {
			total++
			if !e.Keywords["$seen"] {
				unread++
			}
		}
	}
	var parent, role any
	if m.ParentID != "" {
		parent = m.ParentID
	}
	if m.Role != "" {
		role = m.Role
	}
	return obj{
		"id": m.ID, "name": m.Name, "parentId": parent, "role": role, "sortOrder": m.SortOrder,
		"totalEmails": total, "unreadEmails": unread, "totalThreads": total, "unreadThreads": unread,
		"myRights": obj{"mayReadItems": true, "mayAddItems": true, "mayRemoveItems": true, "maySetSeen": true,
			"maySetKeywords": true, "mayCreateChild": true, "mayRename": true, "mayDelete": m.Role == "", "maySubmit": true},
		"isSubscribed": true,
	}
}

func (f *fakeJMAP) emailJSON(e *fEmail, props []string) obj {
	var inReplyTo, references any
	if e.InReplyTo != "" {
		inReplyTo = []string{e.InReplyTo}
		references = []string{e.InReplyTo}
	}
	var lu any
	if e.ListUnsubscribe != "" {
		lu = " " + e.ListUnsubscribe
	}
	full := obj{
		"id": e.ID, "blobId": e.BlobID, "threadId": e.ThreadID, "mailboxIds": e.MailboxIDs,
		"keywords": e.Keywords, "size": e.Size, "receivedAt": e.ReceivedAt.UTC().Format(time.RFC3339),
		"messageId": []string{e.MessageID}, "inReplyTo": inReplyTo, "references": references,
		"sender": nil, "from": []obj{{"name": e.FromName, "email": e.FromEmail}},
		"to": []obj{{"name": nil, "email": e.To}}, "cc": nil, "bcc": nil, "replyTo": nil,
		"subject": e.Subject, "sentAt": e.ReceivedAt.In(time.FixedZone("CET", 3600)).Format(time.RFC3339),
		"hasAttachment": e.HasAttachment, "preview": e.Preview,
		"header:List-Unsubscribe:asRaw":          rawHeader(lu),
		"header:List-Unsubscribe-Post:asText":    nil,
		"header:List-Id:asText":                  nil,
		"header:Authentication-Results:asText":   " mx.fastmail.test; dkim=pass header.d=example.test",
		"header:Auto-Submitted:asText":           nil,
		"header:Precedence:asText":               nil,
		"header:X-Auto-Response-Suppress:asText": nil,
	}
	if len(props) == 0 {
		return full
	}
	out := obj{"id": e.ID}
	for _, p := range props {
		if v, ok := full[p]; ok {
			out[p] = v
		}
	}
	return out
}

// changesSince computes a /changes response from a change log.
func changesSince(log []fChange, since, max int) (created, updated, destroyed []string, newState int, more bool) {
	kind := map[string]string{}
	var order []string
	newState = since
	for _, c := range log {
		if c.State <= since {
			continue
		}
		if _, seen := kind[c.ID]; !seen && len(order) >= max {
			more = true
			break
		}
		prev, seen := kind[c.ID]
		if !seen {
			order = append(order, c.ID)
		}
		switch {
		case !seen:
			kind[c.ID] = c.Kind
		case prev == "created" && c.Kind == "destroyed":
			kind[c.ID] = "gone"
		case prev == "created":
		case c.Kind == "destroyed":
			kind[c.ID] = "destroyed"
		}
		newState = c.State
	}
	created, updated, destroyed = []string{}, []string{}, []string{}
	for _, id := range order {
		switch kind[id] {
		case "created":
			created = append(created, id)
		case "updated":
			updated = append(updated, id)
		case "destroyed":
			destroyed = append(destroyed, id)
		}
	}
	return
}

func (f *fakeJMAP) handleUpload(w http.ResponseWriter, r *http.Request) {
	if !f.authorized(w, r) {
		return
	}
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.nextID++
	blob := fmt.Sprintf("Gup%d", f.nextID)
	f.blobs[blob] = body
	f.uploads = append(f.uploads, recordedUpload{Account: r.PathValue("account"), ContentType: r.Header.Get("Content-Type"), Body: body})
	f.mu.Unlock()
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, obj{"accountId": r.PathValue("account"), "blobId": blob, "type": r.Header.Get("Content-Type"), "size": len(body)})
}

func (f *fakeJMAP) handleDownload(w http.ResponseWriter, r *http.Request) {
	if !f.authorized(w, r) {
		return
	}
	f.mu.Lock()
	b, ok := f.blobs[r.PathValue("blob")]
	f.mu.Unlock()
	if !ok || r.PathValue("account") != f.accountID {
		http.NotFound(w, r)
		return
	}
	if r.URL.Query().Get("type") != "message/rfc822" {
		http.Error(w, "bad type", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "message/rfc822")
	_, _ = w.Write(b)
}

func (f *fakeJMAP) handleEvents(w http.ResponseWriter, r *http.Request) {
	if !f.authorized(w, r) {
		return
	}
	q := r.URL.Query()
	if q.Get("types") != "*" || q.Get("closeafter") != "no" || q.Get("ping") != "60" {
		http.Error(w, "bad query", http.StatusBadRequest)
		return
	}
	ch := make(chan string, 16)
	f.mu.Lock()
	f.subs = append(f.subs, ch)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fl := w.(http.Flusher)
	_, _ = io.WriteString(w, ": hello\n\n")
	fl.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			_, _ = io.WriteString(w, ev)
			fl.Flush()
		}
	}
}

func (f *fakeJMAP) subscribers() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.subs)
}

func (f *fakeJMAP) push(ev string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.subs {
		c <- ev
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func atoi(s string) int {
	var n int
	_, _ = fmt.Sscan(strings.Trim(s, `"`), &n)
	return n
}

func headerValue(raw []byte, name string) string {
	for _, line := range strings.Split(string(raw), "\r\n") {
		if line == "" {
			break
		}
		if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(k, name) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// rawHeader is a header value as a server returns it asRaw: folded after
// each comma.
func rawHeader(v any) any {
	s, ok := v.(string)
	if !ok || s == "" {
		return v
	}
	return strings.ReplaceAll(s, ", ", ",\r\n ")
}
