package gmail

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"postern/hub/internal/provider"
)

const testToken = "ya29.test-token"

// fakeMsg is a message in the fake mailbox.
type fakeMsg struct {
	ID, ThreadID string
	Labels       []string
	Internal     time.Time
	Headers      [][2]string
	Snippet      string
	MimeType     string
	Raw          []byte
}

type fakeHist struct {
	ID       uint64
	Type     string // messageAdded, messageDeleted, labelAdded, labelRemoved
	Msg      historyMessage
	LabelIDs []string
}

type failSpec struct {
	status int
	header http.Header
	body   string
	count  int // remaining failures; -1 = forever
}

type recReq struct {
	Method, Path string
	Query        map[string][]string
	Body         []byte
}

// fakeGmail is a minimal in-memory Gmail API speaking realistic JSON.
type fakeGmail struct {
	t  *testing.T
	mu sync.Mutex

	email     string
	labels    []apiLabel
	msgs      map[string]*fakeMsg
	nextID    int
	historyID uint64
	history   []fakeHist

	historyGone   bool
	fail          map[string]*failSpec // "METHOD /path" (path without query)
	partFail      map[string]int       // message id → remaining 429s inside batch parts
	reqs          []recReq
	batchRequests int
	innerGets     int
	sent          []map[string]any
	uploads       []struct{ meta, raw []byte }
	quota         *fakeQuota // Google's per-user limits (fakequota_test.go); nil = unlimited
	clock         *vclock    // the adapters' budget clock (and the fake quota's)
	budget        *userQuota // shared by the adapters of this fake, like quotaFor
}

func newFakeGmail(t *testing.T) *fakeGmail {
	f := &fakeGmail{
		t:         t,
		email:     "you@gmail.com",
		msgs:      make(map[string]*fakeMsg),
		nextID:    0x18c1f2a3b4c00000,
		historyID: 4_000_000,
		fail:      make(map[string]*failSpec),
		partFail:  make(map[string]int),
		clock:     newVClock(),
	}
	f.budget = newUserQuota(0.6, f.clock.now, f.clock.sleep)
	f.labels = []apiLabel{
		{ID: "CHAT", Name: "CHAT", Type: "system", MessageListVisibility: "hide", LabelListVisibility: "labelHide"},
		{ID: "SENT", Name: "SENT", Type: "system"},
		{ID: "INBOX", Name: "INBOX", Type: "system"},
		{ID: "IMPORTANT", Name: "IMPORTANT", Type: "system"},
		{ID: "TRASH", Name: "TRASH", Type: "system"},
		{ID: "DRAFT", Name: "DRAFT", Type: "system"},
		{ID: "SPAM", Name: "SPAM", Type: "system"},
		{ID: "CATEGORY_FORUMS", Name: "CATEGORY_FORUMS", Type: "system"},
		{ID: "CATEGORY_UPDATES", Name: "CATEGORY_UPDATES", Type: "system"},
		{ID: "CATEGORY_PERSONAL", Name: "CATEGORY_PERSONAL", Type: "system"},
		{ID: "CATEGORY_PROMOTIONS", Name: "CATEGORY_PROMOTIONS", Type: "system"},
		{ID: "CATEGORY_SOCIAL", Name: "CATEGORY_SOCIAL", Type: "system"},
		{ID: "STARRED", Name: "STARRED", Type: "system"},
		{ID: "UNREAD", Name: "UNREAD", Type: "system"},
		{ID: "Label_1", Name: "Clients", Type: "user", MessageListVisibility: "show", LabelListVisibility: "labelShow"},
		{ID: "Label_2", Name: "Clients/Acme", Type: "user", MessageListVisibility: "show", LabelListVisibility: "labelShow"},
		{ID: "Label_3", Name: "Receipts/2024", Type: "user", MessageListVisibility: "show", LabelListVisibility: "labelShow"},
		{ID: "Label_4", Name: "Travel", Type: "user", MessageListVisibility: "show", LabelListVisibility: "labelShow"},
	}
	return f
}

func (f *fakeGmail) server() *httptest.Server {
	srv := httptest.NewServer(f)
	f.t.Cleanup(srv.Close)
	return srv
}

func (f *fakeGmail) adapter(srv *httptest.Server) *Adapter {
	a := newAdapter(provider.Config{
		Kind:  provider.KindGmail,
		Email: f.email,
		Creds: provider.Credentials{OAuth: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: testToken})},
	}, srv.URL)
	a.sleep = func(context.Context, time.Duration) error { return nil }
	a.quota = f.budget
	return a
}

// --- mailbox mutation helpers (each produces a history record) ---

func (f *fakeGmail) newID() string {
	f.nextID += 0x1f3
	return strconv.FormatInt(int64(f.nextID), 16)
}

func (f *fakeGmail) add(m *fakeMsg) *fakeMsg {
	f.mu.Lock()
	defer f.mu.Unlock()
	if m.ID == "" {
		m.ID = f.newID()
	}
	if m.ThreadID == "" {
		m.ThreadID = m.ID
	}
	f.msgs[m.ID] = m
	f.historyID += 17
	f.history = append(f.history, fakeHist{ID: f.historyID, Type: "messageAdded", Msg: f.histMsg(m)})
	return m
}

func (f *fakeGmail) histMsg(m *fakeMsg) historyMessage {
	return historyMessage{ID: m.ID, ThreadID: m.ThreadID, LabelIDs: append([]string(nil), m.Labels...)}
}

func (f *fakeGmail) modify(id string, add, remove []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modifyLocked(id, add, remove)
}

func (f *fakeGmail) modifyLocked(id string, add, remove []string) {
	m := f.msgs[id]
	var added, removed []string
	for _, l := range add {
		if !hasLabel(m.Labels, l) {
			m.Labels = append(m.Labels, l)
			added = append(added, l)
		}
	}
	for _, l := range remove {
		if hasLabel(m.Labels, l) {
			var keep []string
			for _, x := range m.Labels {
				if x != l {
					keep = append(keep, x)
				}
			}
			m.Labels = keep
			removed = append(removed, l)
		}
	}
	if len(added) > 0 {
		f.historyID += 3
		f.history = append(f.history, fakeHist{ID: f.historyID, Type: "labelAdded", Msg: f.histMsg(m), LabelIDs: added})
	}
	if len(removed) > 0 {
		f.historyID += 3
		f.history = append(f.history, fakeHist{ID: f.historyID, Type: "labelRemoved", Msg: f.histMsg(m), LabelIDs: removed})
	}
}

func (f *fakeGmail) remove(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.msgs[id]
	delete(f.msgs, id)
	f.historyID += 5
	f.history = append(f.history, fakeHist{ID: f.historyID, Type: "messageDeleted", Msg: historyMessage{ID: m.ID, ThreadID: m.ThreadID}})
}

func (f *fakeGmail) failNext(key string, status int, body string, header http.Header, count int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail[key] = &failSpec{status: status, body: body, header: header, count: count}
}

func (f *fakeGmail) requests(method, path string) []recReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []recReq
	for _, r := range f.reqs {
		if r.Method == method && r.Path == path {
			out = append(out, r)
		}
	}
	return out
}

// --- HTTP ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func googleErr(code int, status, reason, msg string) string {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{
		"code":    code,
		"message": msg,
		"errors":  []map[string]any{{"message": msg, "domain": "global", "reason": reason}},
		"status":  status,
	}})
	return string(b)
}

func (f *fakeGmail) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+testToken {
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"code":401,"message":"Request had invalid authentication credentials. Expected OAuth 2 access token, login cookie or other valid authentication credential.","errors":[{"message":"Invalid Credentials","domain":"global","reason":"authError","location":"Authorization","locationType":"header"}],"status":"UNAUTHENTICATED"}}`)
		return
	}
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	inner := r.Header.Get("X-Fake-Inner") != ""
	q := f.quota
	f.mu.Unlock()
	if q != nil {
		if !inner {
			if !q.enter() {
				w.Header().Set("Content-Type", "application/json; charset=UTF-8")
				w.WriteHeader(http.StatusTooManyRequests)
				io.WriteString(w, googleConcurrentBody)
				return
			}
			defer q.leave()
			q.clock.advance(q.latency)
		}
		// A batch costs what its inner calls cost; they are charged one by one.
		if r.URL.Path != batchPath && !q.charge(fakeCost(r.Method, r.URL.Path)) {
			w.Header().Set("Content-Type", "application/json; charset=UTF-8")
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, googleQuotaBody)
			return
		}
		if inner {
			q.clock.advance(q.perPart)
		}
	}
	f.mu.Lock()
	if !inner {
		f.reqs = append(f.reqs, recReq{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Body: body})
	}
	if fs := f.fail[r.Method+" "+r.URL.Path]; fs != nil && fs.count != 0 && !inner {
		if fs.count > 0 {
			fs.count--
		}
		for k, v := range fs.header {
			w.Header()[k] = v
		}
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		w.WriteHeader(fs.status)
		io.WriteString(w, fs.body)
		f.mu.Unlock()
		return
	}
	f.mu.Unlock()

	p := r.URL.Path
	switch {
	case p == batchPath && r.Method == http.MethodPost:
		f.serveBatch(w, r, body)
	case p == uploadSendPath && r.Method == http.MethodPost:
		f.serveUpload(w, r, body)
	case strings.HasPrefix(p, apiPrefix+"/"):
		f.serveAPI(w, r, strings.TrimPrefix(p, apiPrefix), body)
	default:
		writeJSON(w, 404, json.RawMessage(googleErr(404, "NOT_FOUND", "notFound", "Not Found")))
	}
}

func (f *fakeGmail) serveAPI(w http.ResponseWriter, r *http.Request, p string, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := r.URL.Query()
	notFound := func() {
		writeJSON(w, 404, json.RawMessage(googleErr(404, "NOT_FOUND", "notFound", "Requested entity was not found.")))
	}
	switch {
	case p == "/profile":
		writeJSON(w, 200, map[string]any{
			"emailAddress":  f.email,
			"messagesTotal": len(f.msgs),
			"threadsTotal":  len(f.msgs),
			"historyId":     strconv.FormatUint(f.historyID, 10),
		})
	case p == "/labels" && r.Method == http.MethodGet:
		writeJSON(w, 200, map[string]any{"labels": f.labels})
	case p == "/labels" && r.Method == http.MethodPost:
		var req apiLabel
		_ = json.Unmarshal(body, &req)
		for _, l := range f.labels {
			if strings.EqualFold(l.Name, req.Name) {
				writeJSON(w, 409, json.RawMessage(googleErr(409, "ALREADY_EXISTS", "duplicate", "Label name exists or conflicts")))
				return
			}
		}
		l := apiLabel{ID: fmt.Sprintf("Label_%d", len(f.labels)+100), Name: req.Name, Type: "user",
			MessageListVisibility: req.MessageListVisibility, LabelListVisibility: req.LabelListVisibility}
		f.labels = append(f.labels, l)
		writeJSON(w, 200, l)
	case strings.HasPrefix(p, "/labels/") && r.Method == http.MethodPatch:
		id := strings.TrimPrefix(p, "/labels/")
		var req apiLabel
		_ = json.Unmarshal(body, &req)
		for i := range f.labels {
			if f.labels[i].ID == id {
				f.labels[i].Name = req.Name
				writeJSON(w, 200, f.labels[i])
				return
			}
		}
		writeJSON(w, 404, json.RawMessage(googleErr(404, "NOT_FOUND", "notFound", "Not Found")))
	case strings.HasPrefix(p, "/labels/") && r.Method == http.MethodDelete:
		id := strings.TrimPrefix(p, "/labels/")
		for i := range f.labels {
			if f.labels[i].ID == id {
				f.labels = append(f.labels[:i], f.labels[i+1:]...)
				w.WriteHeader(204)
				return
			}
		}
		writeJSON(w, 404, json.RawMessage(googleErr(404, "NOT_FOUND", "notFound", "Not Found")))
	case strings.HasPrefix(p, "/labels/"):
		id := strings.TrimPrefix(p, "/labels/")
		for _, l := range f.labels {
			if l.ID == id {
				total, unread := 0, 0
				for _, m := range f.msgs {
					if hasLabel(m.Labels, id) {
						total++
						if hasLabel(m.Labels, labelUnread) {
							unread++
						}
					}
				}
				l.MessagesTotal, l.MessagesUnread = &total, &unread
				out := map[string]any{"id": l.ID, "name": l.Name, "type": l.Type,
					"messagesTotal": total, "messagesUnread": unread, "threadsTotal": total, "threadsUnread": unread}
				writeJSON(w, 200, out)
				return
			}
		}
		notFound()
	case p == "/messages" && r.Method == http.MethodGet:
		f.serveList(w, q)
	case p == "/messages/batchModify":
		var req modifyRequest
		_ = json.Unmarshal(body, &req)
		for _, id := range req.IDs {
			if f.msgs[id] == nil {
				writeJSON(w, 404, json.RawMessage(googleErr(404, "NOT_FOUND", "notFound", "Requested entity was not found.")))
				return
			}
		}
		for _, id := range req.IDs {
			f.modifyLocked(id, req.AddLabelIDs, req.RemoveLabelIDs)
		}
		w.WriteHeader(http.StatusNoContent)
	case p == "/messages/batchDelete":
		var req struct{ IDs []string }
		_ = json.Unmarshal(body, &req)
		for _, id := range req.IDs {
			delete(f.msgs, id)
		}
		w.WriteHeader(http.StatusNoContent)
	case p == "/messages/send":
		var req map[string]any
		_ = json.Unmarshal(body, &req)
		f.sent = append(f.sent, req)
		id := f.newID()
		tid, _ := req["threadId"].(string)
		if tid == "" {
			tid = id
		}
		writeJSON(w, 200, map[string]any{"id": id, "threadId": tid, "labelIds": []string{"SENT"}})
	case p == "/history":
		f.serveHistory(w, q)
	case strings.HasPrefix(p, "/messages/"):
		id := strings.TrimPrefix(p, "/messages/")
		m := f.msgs[id]
		if m == nil {
			notFound()
			return
		}
		if n := f.partFail[id]; n > 0 && r.Header.Get("X-Fake-Inner") != "" {
			f.partFail[id] = n - 1
			writeJSON(w, 429, json.RawMessage(googleErr(429, "RESOURCE_EXHAUSTED", "rateLimitExceeded", "Too many concurrent requests for user.")))
			return
		}
		if r.Header.Get("X-Fake-Inner") != "" {
			f.innerGets++
		}
		writeJSON(w, 200, f.render(m, q))
	default:
		notFound()
	}
}

func (f *fakeGmail) sortedIDs() []string {
	ids := make([]string, 0, len(f.msgs))
	for id := range f.msgs {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := f.msgs[ids[i]], f.msgs[ids[j]]
		if !a.Internal.Equal(b.Internal) {
			return a.Internal.After(b.Internal) // newest first
		}
		return ids[i] > ids[j]
	})
	return ids
}

func (f *fakeGmail) serveList(w http.ResponseWriter, q map[string][]string) {
	get := func(k string) string {
		if v := q[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	query := get("q")
	var ids []string
	for _, id := range f.sortedIDs() {
		m := f.msgs[id]
		if get("includeSpamTrash") != "true" && (hasLabel(m.Labels, labelSpam) || hasLabel(m.Labels, labelTrash)) {
			continue
		}
		if strings.Contains(query, "-in:chats") && hasLabel(m.Labels, labelChat) {
			continue
		}
		if i := strings.Index(query, "rfc822msgid:"); i >= 0 {
			want := strings.Fields(query[i+len("rfc822msgid:"):])[0]
			mid := ""
			for _, h := range m.Headers {
				if strings.EqualFold(h[0], "Message-ID") {
					mid = strings.Trim(h[1], "<> ")
				}
			}
			if mid != strings.Trim(want, "<>") {
				continue
			}
		}
		ids = append(ids, id)
	}
	size := 100
	if n, err := strconv.Atoi(get("maxResults")); err == nil && n > 0 {
		size = n
	}
	off := 0
	if tok := get("pageToken"); tok != "" {
		n, err := strconv.Atoi(strings.TrimPrefix(tok, "tok"))
		if err != nil {
			writeJSON(w, 400, json.RawMessage(googleErr(400, "INVALID_ARGUMENT", "invalidArgument", "Invalid pageToken")))
			return
		}
		off = n
	}
	resp := map[string]any{"resultSizeEstimate": len(ids)}
	end := min(off+size, len(ids))
	if off < end {
		var list []map[string]string
		for _, id := range ids[off:end] {
			list = append(list, map[string]string{"id": id, "threadId": f.msgs[id].ThreadID})
		}
		resp["messages"] = list
	}
	if end < len(ids) {
		resp["nextPageToken"] = "tok" + strconv.Itoa(end)
	}
	writeJSON(w, 200, resp)
}

func (f *fakeGmail) serveHistory(w http.ResponseWriter, q map[string][]string) {
	if f.historyGone {
		writeJSON(w, 404, json.RawMessage(googleErr(404, "NOT_FOUND", "notFound", "Requested entity was not found.")))
		return
	}
	start, _ := strconv.ParseUint(q["startHistoryId"][0], 10, 64)
	size := 100
	if v := q["maxResults"]; len(v) > 0 {
		size, _ = strconv.Atoi(v[0])
	}
	var recs []fakeHist
	for _, h := range f.history {
		if h.ID > start {
			recs = append(recs, h)
		}
	}
	off := 0
	if v := q["pageToken"]; len(v) > 0 {
		off, _ = strconv.Atoi(v[0])
	}
	end := min(off+size, len(recs))
	var out []map[string]any
	for _, h := range recs[off:end] {
		rec := map[string]any{
			"id":       strconv.FormatUint(h.ID, 10),
			"messages": []map[string]string{{"id": h.Msg.ID, "threadId": h.Msg.ThreadID}},
		}
		switch h.Type {
		case "messageAdded":
			rec["messagesAdded"] = []map[string]any{{"message": h.Msg}}
		case "messageDeleted":
			rec["messagesDeleted"] = []map[string]any{{"message": h.Msg}}
		case "labelAdded":
			rec["labelsAdded"] = []map[string]any{{"message": h.Msg, "labelIds": h.LabelIDs}}
		case "labelRemoved":
			rec["labelsRemoved"] = []map[string]any{{"message": h.Msg, "labelIds": h.LabelIDs}}
		}
		out = append(out, rec)
	}
	resp := map[string]any{"historyId": strconv.FormatUint(f.historyID, 10)}
	if len(out) > 0 {
		resp["history"] = out
	}
	if end < len(recs) {
		resp["nextPageToken"] = strconv.Itoa(end)
	}
	writeJSON(w, 200, resp)
}

// render produces a messages.get response for format=metadata or raw.
func (f *fakeGmail) render(m *fakeMsg, q map[string][]string) map[string]any {
	out := map[string]any{
		"id":           m.ID,
		"threadId":     m.ThreadID,
		"labelIds":     m.Labels,
		"snippet":      m.Snippet,
		"sizeEstimate": 1024 + len(m.Raw),
		"historyId":    strconv.FormatUint(f.historyID, 10),
		"internalDate": strconv.FormatInt(m.Internal.UnixMilli(), 10),
	}
	format := "full"
	if v := q["format"]; len(v) > 0 {
		format = v[0]
	}
	switch format {
	case "raw":
		out["raw"] = base64.URLEncoding.EncodeToString(m.Raw)
	case "metadata":
		want := map[string]bool{}
		for _, h := range q["metadataHeaders"] {
			want[strings.ToLower(h)] = true
		}
		var hdrs []apiHeader
		for _, h := range m.Headers {
			if len(want) == 0 || want[strings.ToLower(h[0])] {
				hdrs = append(hdrs, apiHeader{Name: h[0], Value: h[1]})
			}
		}
		mt := m.MimeType
		if mt == "" {
			mt = "multipart/alternative"
		}
		out["payload"] = map[string]any{"partId": "", "mimeType": mt, "filename": "", "headers": hdrs, "body": map[string]any{"size": 0}}
	}
	return out
}

// serveBatch implements the multipart/mixed batch endpoint by dispatching
// every inner request to ServeHTTP.
func (f *fakeGmail) serveBatch(w http.ResponseWriter, r *http.Request, body []byte) {
	f.mu.Lock()
	f.batchRequests++
	f.mu.Unlock()
	mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/mixed" {
		writeJSON(w, 400, json.RawMessage(googleErr(400, "INVALID_ARGUMENT", "badRequest", "bad batch content type")))
		return
	}
	mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	var out bytes.Buffer
	mw := multipart.NewWriter(&out)
	n := 0
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			f.t.Errorf("batch: %v", err)
			return
		}
		n++
		if part.Header.Get("Content-Type") != "application/http" {
			f.t.Errorf("batch part content type %q", part.Header.Get("Content-Type"))
		}
		cid := strings.Trim(part.Header.Get("Content-ID"), "<>")
		innerReq, err := http.ReadRequest(bufio.NewReader(part))
		if err != nil {
			f.t.Errorf("batch inner request: %v", err)
			return
		}
		req := httptest.NewRequest(innerReq.Method, innerReq.URL.String(), nil)
		req.Header.Set("Authorization", r.Header.Get("Authorization"))
		req.Header.Set("X-Fake-Inner", "1")
		rec := httptest.NewRecorder()
		f.ServeHTTP(rec, req)
		h := make(textproto.MIMEHeader)
		h.Set("Content-Type", "application/http")
		h.Set("Content-ID", "<response-"+cid+">")
		pw, _ := mw.CreatePart(h)
		fmt.Fprintf(pw, "HTTP/1.1 %d %s\r\n", rec.Code, http.StatusText(rec.Code))
		fmt.Fprintf(pw, "Content-Type: application/json; charset=UTF-8\r\nVary: Origin\r\nVary: X-Origin\r\n\r\n")
		pw.Write(rec.Body.Bytes())
	}
	if n > batchGetChunk {
		f.t.Errorf("batch with %d parts exceeds %d", n, batchGetChunk)
	}
	mw.Close()
	w.Header().Set("Content-Type", "multipart/mixed; boundary="+mw.Boundary())
	w.WriteHeader(200)
	w.Write(out.Bytes())
}

func (f *fakeGmail) serveUpload(w http.ResponseWriter, r *http.Request, body []byte) {
	if r.URL.Query().Get("uploadType") != "multipart" {
		writeJSON(w, 400, json.RawMessage(googleErr(400, "INVALID_ARGUMENT", "badRequest", "uploadType")))
		return
	}
	mt, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "multipart/related" {
		writeJSON(w, 400, json.RawMessage(googleErr(400, "INVALID_ARGUMENT", "badRequest", "content type")))
		return
	}
	mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	var parts [][]byte
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		b, _ := io.ReadAll(p)
		parts = append(parts, b)
	}
	if len(parts) != 2 {
		writeJSON(w, 400, json.RawMessage(googleErr(400, "INVALID_ARGUMENT", "badRequest", "parts")))
		return
	}
	f.mu.Lock()
	f.uploads = append(f.uploads, struct{ meta, raw []byte }{parts[0], parts[1]})
	id := f.newID()
	f.mu.Unlock()
	writeJSON(w, 200, map[string]any{"id": id, "threadId": id, "labelIds": []string{"SENT"}})
}

// --- sink recorder ---

type recSink struct {
	calls   []string
	folders [][]provider.Folder
	upserts []provider.Message
	flags   []provider.FlagUpdate
	deletes []provider.MessageRef
	resets  []string
	failOn  string
}

func (s *recSink) call(name string) error {
	s.calls = append(s.calls, name)
	if s.failOn == name {
		return fmt.Errorf("sink failure in %s", name)
	}
	return nil
}

func (s *recSink) Folders(_ context.Context, f []provider.Folder, complete bool) error {
	if !complete {
		return fmt.Errorf("expected complete folder list")
	}
	s.folders = append(s.folders, f)
	return s.call("folders")
}
func (s *recSink) Upsert(_ context.Context, m []provider.Message) error {
	s.upserts = append(s.upserts, m...)
	return s.call("upsert")
}
func (s *recSink) Flags(_ context.Context, u []provider.FlagUpdate) error {
	s.flags = append(s.flags, u...)
	return s.call("flags")
}
func (s *recSink) Delete(_ context.Context, r []provider.MessageRef) error {
	s.deletes = append(s.deletes, r...)
	return s.call("delete")
}
func (s *recSink) ResetFolder(_ context.Context, id string) error {
	s.resets = append(s.resets, id)
	return s.call("reset")
}

func (s *recSink) reset() { *s = recSink{failOn: s.failOn} }
