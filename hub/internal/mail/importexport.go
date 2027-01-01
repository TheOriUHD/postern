package mail

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	netmail "net/mail"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/provider"
	"postern/hub/internal/quiet"
	"postern/hub/internal/store"
)

// Import and export (docs/reference: Import and export).
//
// Import is a job: the app creates it for a folder, uploads the file in
// chunks (mbox) or one request per message (.eml), and finishes it; the
// engine then stores each message in the folder through the provider (IMAP
// APPEND, Gmail import, Graph, JMAP) in the background, so closing the app
// does not stop it. Uploaded data is spooled under <BlobDir>/import/<user>/
// <job>/, every chunk sealed with the user's key like a stored body, and
// deleted when the job ends, is cancelled or the engine restarts. Jobs live
// in memory: a restart forgets them (the app shows the import as failed).
//
// Export streams a folder as an mboxrd file from a signed URL that works
// without a session for ten minutes.

const (
	importChunkMax   = 32 << 20 // one PUT …/data
	importEMLMax     = 50 << 20 // one POST …/files
	importMessageMax = 50 << 20 // one message inside an mbox
	importTotalMax   = 20 << 30 // one job
	importActiveMax  = 2        // jobs uploading or running per user
	importIdleTTL    = 24 * time.Hour
	importKeepDone   = 24 * time.Hour
	exportURLTTL     = 10 * time.Minute
	importMsgTimeout = 3 * time.Minute
)

// ImportJob is protocol ImportJob.
type ImportJob struct {
	ID       string `json:"id"`
	FolderID string `json:"folderId"`
	Format   string `json:"format"`
	State    string `json:"state"`
	Received int64  `json:"received"`
	Imported int    `json:"imported"`
	Failed   int    `json:"failed"`
	Total    *int   `json:"total,omitempty"`
	Error    string `json:"error,omitempty"`
}

type importJob struct {
	mu      sync.Mutex
	userID  string
	job     ImportJob
	chunks  int // spooled chunks (mbox) or files (eml)
	touched time.Time
	cancel  context.CancelFunc
}

func (j *importJob) snapshot() ImportJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := j.job
	if out.Total != nil {
		t := *out.Total
		out.Total = &t
	}
	return out
}

type importJobs struct {
	mu   sync.Mutex
	jobs map[string]*importJob
}

func (s *Service) importDir(userID, jobID string) string {
	return filepath.Join(s.d.Config.BlobDir(), "import", userID, jobID)
}

// cleanImportSpool removes spooled uploads of jobs from before a restart.
func (s *Service) cleanImportSpool() {
	if s.d.Config == nil {
		return
	}
	_ = os.RemoveAll(filepath.Join(s.d.Config.BlobDir(), "import"))
}

func (s *Service) lookupImport(userID, id string) (*importJob, error) {
	s.imports.mu.Lock()
	defer s.imports.mu.Unlock()
	s.pruneImportsLocked()
	j := s.imports.jobs[id]
	if j == nil || j.userID != userID {
		return nil, httpx.NotFound("Import")
	}
	return j, nil
}

// pruneImportsLocked forgets finished jobs after a day and abandons uploads
// nobody continued for a day.
func (s *Service) pruneImportsLocked() {
	now := s.nowUTC()
	for id, j := range s.imports.jobs {
		j.mu.Lock()
		idle := now.Sub(j.touched)
		state := j.job.State
		j.mu.Unlock()
		switch {
		case state == "uploading" && idle > importIdleTTL:
			j.mu.Lock()
			j.job.State, j.job.Error = "failed", "The upload was not finished."
			j.mu.Unlock()
			_ = os.RemoveAll(s.importDir(j.userID, id))
		case (state == "done" || state == "failed" || state == "cancelled") && idle > importKeepDone:
			delete(s.imports.jobs, id)
		}
	}
}

func (s *Service) hCreateImport(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in struct {
		FolderID string `json:"folderId"`
		Format   string `json:"format"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	switch in.Format {
	case "mbox", "eml":
	case "pst":
		return httpx.BadRequest("Outlook for Windows saves mail as a .pst file, which Postern can't read. Import it into Thunderbird first, then save the folders as .mbox.")
	default:
		return httpx.BadRequest("format must be mbox or eml")
	}
	f, err := s.loadFolder(r.Context(), s.d.Store.R, p.UserID, in.FolderID)
	if err != nil {
		return notFound(err, "Folder")
	}
	if !f.Selectable {
		return httpx.BadRequest("Messages can't be stored in this folder.")
	}
	s.imports.mu.Lock()
	defer s.imports.mu.Unlock()
	s.pruneImportsLocked()
	active := 0
	for _, j := range s.imports.jobs {
		if j.userID == p.UserID {
			if st := j.snapshot().State; st == "uploading" || st == "running" {
				active++
			}
		}
	}
	if active >= importActiveMax {
		return httpx.E(http.StatusTooManyRequests, httpx.CodeRateLimited, "Two imports are already in progress. Wait for one to finish.")
	}
	j := &importJob{userID: p.UserID, touched: s.nowUTC(),
		job: ImportJob{ID: ids.New("imp"), FolderID: f.ID, Format: in.Format, State: "uploading"}}
	if err := os.MkdirAll(s.importDir(p.UserID, j.job.ID), 0o700); err != nil {
		return httpx.Internal(err)
	}
	if s.imports.jobs == nil {
		s.imports.jobs = map[string]*importJob{}
	}
	s.imports.jobs[j.job.ID] = j
	httpx.WriteJSON(w, http.StatusCreated, localImport(r, j.snapshot()))
	return nil
}

func (s *Service) hGetImport(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	j, err := s.lookupImport(p.UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	return httpx.OK(w, localImport(r, j.snapshot()))
}

// spoolChunk seals data as chunk n of the job.
func (s *Service) spoolChunk(ctx context.Context, j *importJob, n int, data []byte) error {
	sealed, err := s.d.Vault.Seal(ctx, j.userID, data, importAAD(j.job.ID, n))
	if err != nil {
		return err
	}
	return writeFileSync(filepath.Join(s.importDir(j.userID, j.job.ID), strconv.Itoa(n)), sealed)
}

func (s *Service) readChunk(ctx context.Context, j *importJob, n int) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(s.importDir(j.userID, j.job.ID), strconv.Itoa(n)))
	if err != nil {
		return nil, err
	}
	return s.d.Vault.Open(ctx, j.userID, b, importAAD(j.job.ID, n))
}

func importAAD(jobID string, n int) string { return "import:" + jobID + ":" + strconv.Itoa(n) }

// readUpload reads a request body of at most max bytes.
func readUpload(w http.ResponseWriter, r *http.Request, max int64) ([]byte, error) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, max))
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return nil, httpx.Errorf(http.StatusRequestEntityTooLarge, httpx.CodeTooLarge, "Send at most %d MiB per request.", max>>20)
		}
		return nil, err
	}
	return data, nil
}

// hImportData: PUT /api/v1/import/{id}/data?offset=N appends the next chunk
// of an mbox upload. A chunk sent again (offset already received) is
// answered with 409 and the bytes received, so a retry is safe.
func (s *Service) hImportData(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	j, err := s.lookupImport(p.UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	if j.snapshot().Format != "mbox" {
		return httpx.BadRequest("Send .eml files with POST /api/v1/import/{id}/files.")
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		return httpx.BadRequest("offset must be the number of bytes sent so far")
	}
	data, err := readUpload(w, r, importChunkMax)
	if err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.job.State != "uploading" {
		return httpx.Conflict("This import no longer takes data.", map[string]any{"received": j.job.Received, "state": j.job.State})
	}
	if offset != j.job.Received {
		return httpx.Conflict("The offset does not match the bytes received.", map[string]any{"received": j.job.Received})
	}
	if j.job.Received+int64(len(data)) > importTotalMax {
		return httpx.Errorf(http.StatusRequestEntityTooLarge, httpx.CodeTooLarge, "Imports are limited to %d GiB.", importTotalMax>>30)
	}
	if len(data) > 0 {
		if err := s.spoolChunk(r.Context(), j, j.chunks, data); err != nil {
			return err
		}
		j.chunks++
		j.job.Received += int64(len(data))
	}
	j.touched = s.nowUTC()
	return httpx.OK(w, j.job)
}

// hImportFile: POST /api/v1/import/{id}/files adds one .eml file.
func (s *Service) hImportFile(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	j, err := s.lookupImport(p.UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	if j.snapshot().Format != "eml" {
		return httpx.BadRequest("Send mbox data with PUT /api/v1/import/{id}/data.")
	}
	data, err := readUpload(w, r, importEMLMax)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return httpx.BadRequest("The file is empty.")
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.job.State != "uploading" {
		return httpx.Conflict("This import no longer takes files.", map[string]any{"received": j.job.Received, "state": j.job.State})
	}
	if j.job.Received+int64(len(data)) > importTotalMax {
		return httpx.Errorf(http.StatusRequestEntityTooLarge, httpx.CodeTooLarge, "Imports are limited to %d GiB.", importTotalMax>>30)
	}
	if err := s.spoolChunk(r.Context(), j, j.chunks, data); err != nil {
		return err
	}
	j.chunks++
	j.job.Received += int64(len(data))
	j.touched = s.nowUTC()
	return httpx.OK(w, j.job)
}

// hFinishImport: POST /api/v1/import/{id}/finish starts storing the messages.
func (s *Service) hFinishImport(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	j, err := s.lookupImport(p.UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	j.mu.Lock()
	if j.job.State != "uploading" {
		out := j.job
		j.mu.Unlock()
		if out.State == "running" || out.State == "done" {
			return httpx.OK(w, out) // finished twice (a retried request)
		}
		return httpx.Conflict("This import has ended.", map[string]any{"state": out.State})
	}
	if j.chunks == 0 {
		j.mu.Unlock()
		return httpx.BadRequest("Nothing was uploaded.")
	}
	ctx, cancel := context.WithCancel(s.background(r.Context()))
	j.cancel = cancel
	j.job.State = "running"
	j.touched = s.nowUTC()
	out := j.job
	j.mu.Unlock()
	s.bgWG.Add(1)
	go func() {
		defer s.bgWG.Done()
		defer cancel()
		s.runImport(ctx, j)
	}()
	return httpx.OK(w, out)
}

// hDeleteImport: DELETE /api/v1/import/{id} cancels the job and deletes its
// spooled data.
func (s *Service) hDeleteImport(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	j, err := s.lookupImport(p.UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	j.mu.Lock()
	if j.job.State == "uploading" || j.job.State == "running" {
		j.job.State = "cancelled"
	}
	if j.cancel != nil {
		j.cancel()
	}
	j.touched = s.nowUTC()
	out := j.job
	j.mu.Unlock()
	_ = os.RemoveAll(s.importDir(j.userID, out.ID))
	return httpx.OK(w, localImport(r, out))
}

// importMessage is one message to store.
type importMessage struct {
	raw  []byte
	opts provider.ImportOptions
	bad  bool // too large or empty: counted as failed
}

// runImport stores the job's messages in its folder.
func (s *Service) runImport(ctx context.Context, j *importJob) {
	defer func() { _ = os.RemoveAll(s.importDir(j.userID, j.job.ID)) }()
	fail := func(msg string) {
		j.mu.Lock()
		if j.job.State == "running" {
			j.job.State, j.job.Error = "failed", msg
		}
		j.touched = s.nowUTC()
		j.mu.Unlock()
	}
	snap := j.snapshot()
	f, err := s.loadFolder(ctx, s.d.Store.R, j.userID, snap.FolderID)
	if err != nil {
		fail("The folder no longer exists.")
		return
	}
	w, err := s.workerFor(ctx, j.userID, f.MailboxID)
	if err != nil {
		fail("The mailbox is not available.")
		return
	}
	j.mu.Lock()
	chunks := j.chunks
	j.mu.Unlock()

	// Count first, so the app can show progress against a total.
	total := 0
	err = s.eachImportMessage(ctx, j, chunks, func(importMessage) error { total++; return nil })
	if err != nil {
		if ctx.Err() == nil {
			fail("The uploaded data could not be read.")
		}
		return
	}
	j.mu.Lock()
	j.job.Total = &total
	j.mu.Unlock()

	permanent := 0
	err = s.eachImportMessage(ctx, j, chunks, func(m importMessage) error {
		var err error
		if !m.bad {
			err = s.importOne(ctx, w, f.RemoteID, m)
		}
		j.mu.Lock()
		defer j.mu.Unlock()
		j.touched = s.nowUTC()
		switch {
		case m.bad:
			j.job.Failed++
		case err == nil:
			j.job.Imported++
			permanent = 0
		case errors.Is(err, provider.ErrNotSupported):
			return errImportUnsupported
		case ctx.Err() != nil:
			return ctx.Err()
		default:
			j.job.Failed++
			s.log.Warn("import message", "job", j.job.ID, "err", err)
			if provider.IsAuthError(err) {
				return errImportAuth
			}
			if permanent++; permanent >= 25 && j.job.Imported == 0 {
				return errImportFailing
			}
		}
		return nil
	})
	w.wake() // the folder's next sync picks the messages up
	switch {
	case errors.Is(err, errImportUnsupported):
		fail("This mailbox can't store imported messages.")
	case errors.Is(err, errImportAuth):
		fail("The provider rejected the mailbox credentials.")
	case errors.Is(err, errImportFailing):
		fail("The provider refused the messages.")
	case ctx.Err() != nil:
		// cancelled (state set by DELETE) or the engine stopped
		fail("The import was interrupted.")
	case err != nil:
		fail("The uploaded data could not be read.")
	default:
		j.mu.Lock()
		if j.job.State == "running" {
			j.job.State = "done"
		}
		j.touched = s.nowUTC()
		j.mu.Unlock()
	}
}

var (
	errImportUnsupported = errors.New("import not supported")
	errImportAuth        = errors.New("import auth failed")
	errImportFailing     = errors.New("import failing")
)

// importOne stores one message through the mailbox's second connection
// (lower priority than someone waiting for a body).
func (s *Service) importOne(ctx context.Context, w *worker, remote string, m importMessage) error {
	defer quiet.Begin(quiet.ProviderWrite)()
	return w.interactive(ctx, false, false, func(a provider.Adapter, _ provider.Caps) error {
		imp, ok := a.(provider.Importer)
		if !ok {
			return provider.ErrNotSupported
		}
		ictx, cancel := context.WithTimeout(ctx, importMsgTimeout)
		defer cancel()
		_, err := imp.Import(ictx, remote, m.raw, m.opts)
		return err
	})
}

// eachImportMessage calls fn for every message of the spooled upload.
func (s *Service) eachImportMessage(ctx context.Context, j *importJob, chunks int, fn func(importMessage) error) error {
	if j.job.Format == "eml" {
		for n := 0; n < chunks; n++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			data, err := s.readChunk(ctx, j, n)
			if err != nil {
				return err
			}
			m := importMessage{raw: data, opts: provider.ImportOptions{Seen: true}}
			m.opts.Received = headerDate(data)
			applyStatusHeaders(&m)
			if err := fn(m); err != nil {
				return err
			}
		}
		return nil
	}
	pr, pw := io.Pipe()
	go func() {
		for n := 0; n < chunks; n++ {
			if ctx.Err() != nil {
				pw.CloseWithError(ctx.Err())
				return
			}
			data, err := s.readChunk(ctx, j, n)
			if err != nil {
				pw.CloseWithError(err)
				return
			}
			if _, err := pw.Write(data); err != nil {
				return
			}
		}
		pw.Close()
	}()
	defer pr.Close()
	return readMbox(pr, fn)
}

// ─── mbox ───

// readMbox splits an mbox (mboxrd or mboxo) into messages: each starts with
// a "From " line at the start of the file or after an empty line; lines
// ">From ", ">>From " … lose one ">".
func readMbox(r io.Reader, fn func(importMessage) error) error {
	br := bufio.NewReaderSize(r, 1<<20)
	var cur bytes.Buffer
	var fromLine string
	started, prevBlank, tooBig := false, true, false
	flush := func() error {
		if !started {
			return nil
		}
		raw := bytes.TrimRight(cur.Bytes(), "\r\n")
		m := importMessage{raw: append(append([]byte(nil), raw...), '\r', '\n'), opts: provider.ImportOptions{Seen: true}}
		if tooBig || len(bytes.TrimSpace(raw)) == 0 {
			m = importMessage{bad: true}
		} else {
			m.raw = crlf(m.raw)
			m.opts.Received = fromLineDate(fromLine)
			if m.opts.Received.IsZero() {
				m.opts.Received = headerDate(m.raw)
			}
			applyStatusHeaders(&m)
		}
		cur.Reset()
		tooBig = false
		return fn(m)
	}
	for {
		line, err := br.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			// A very long line: keep reading it whole.
			full := append([]byte(nil), line...)
			for err == bufio.ErrBufferFull {
				line, err = br.ReadSlice('\n')
				full = append(full, line...)
			}
			line = full
		}
		if len(line) > 0 {
			trimmed := bytes.TrimRight(line, "\r\n")
			switch {
			case prevBlank && bytes.HasPrefix(line, []byte("From ")):
				if ferr := flush(); ferr != nil {
					return ferr
				}
				started = true
				fromLine = string(trimmed)
			case !started:
				if len(bytes.TrimSpace(line)) > 0 {
					// Not an mbox (no "From " line first): one message.
					started = true
					cur.Write(line)
				}
			default:
				if bytes.HasPrefix(trimmed, []byte(">")) && bytes.HasPrefix(bytes.TrimLeft(trimmed, ">"), []byte("From ")) {
					line = line[1:]
				}
				if cur.Len()+len(line) > importMessageMax {
					tooBig = true
				} else if !tooBig {
					cur.Write(line)
				}
			}
			prevBlank = len(trimmed) == 0
		}
		if err == io.EOF {
			return flush()
		}
		if err != nil {
			return err
		}
	}
}

// crlf converts bare LF line ends to CRLF (what providers expect).
func crlf(b []byte) []byte {
	if !bytes.Contains(b, []byte("\n")) || bytes.Count(b, []byte("\r\n")) == bytes.Count(b, []byte("\n")) {
		return b
	}
	var out bytes.Buffer
	out.Grow(len(b) + bytes.Count(b, []byte("\n")))
	for i, c := range b {
		if c == '\n' && (i == 0 || b[i-1] != '\r') {
			out.WriteByte('\r')
		}
		out.WriteByte(c)
	}
	return out.Bytes()
}

// fromLineDate reads the date of an mbox "From sender date" line.
func fromLineDate(line string) time.Time {
	f := strings.Fields(line)
	if len(f) < 3 {
		return time.Time{}
	}
	rest := strings.Join(f[2:], " ")
	for _, layout := range []string{time.ANSIC, "Mon Jan 2 15:04:05 2006", "Mon Jan 2 15:04:05 -0700 2006", "Mon Jan 2 15:04:05 MST 2006"} {
		if t, err := time.Parse(layout, rest); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func headerDate(raw []byte) time.Time {
	end := bytes.Index(raw, []byte("\r\n\r\n"))
	if end < 0 {
		end = bytes.Index(raw, []byte("\n\n"))
	}
	if end < 0 {
		end = len(raw)
	}
	msg, err := netmail.ReadMessage(bytes.NewReader(append(append([]byte(nil), raw[:end]...), '\r', '\n', '\r', '\n')))
	if err != nil {
		return time.Time{}
	}
	if t, err := msg.Header.Date(); err == nil {
		return t.UTC()
	}
	return time.Time{}
}

// applyStatusHeaders reads the read/flag/answered state mbox writers keep
// in Status / X-Status (mutt, Apple Mail, Thunderbird) and X-Mozilla-Status,
// and removes those headers. Without them a message counts as read.
func applyStatusHeaders(m *importMessage) {
	end := bytes.Index(m.raw, []byte("\r\n\r\n"))
	sep := 4
	if end < 0 {
		if end = bytes.Index(m.raw, []byte("\n\n")); end < 0 {
			return
		}
		sep = 2
	}
	head := m.raw[:end]
	var kept [][]byte
	lines := bytes.SplitAfter(head, []byte("\n"))
	status, xstatus, moz := "", "", ""
	seenStatus := false
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		name, val, ok := bytes.Cut(l, []byte(":"))
		key := strings.ToLower(strings.TrimSpace(string(name)))
		if ok && (key == "status" || key == "x-status" || key == "x-mozilla-status") && len(l) > 0 && l[0] != ' ' && l[0] != '\t' {
			v := strings.TrimSpace(string(val))
			switch key {
			case "status":
				status, seenStatus = v, true
			case "x-status":
				xstatus, seenStatus = v, true
			case "x-mozilla-status":
				moz = v
			}
			for i+1 < len(lines) && len(lines[i+1]) > 0 && (lines[i+1][0] == ' ' || lines[i+1][0] == '\t') {
				i++ // folded continuation
			}
			continue
		}
		kept = append(kept, l)
	}
	switch {
	case seenStatus:
		m.opts.Seen = strings.Contains(status, "R")
		m.opts.Flagged = strings.Contains(xstatus, "F")
		m.opts.Answered = strings.Contains(xstatus, "A")
	case moz != "":
		if v, err := strconv.ParseUint(moz, 16, 32); err == nil {
			m.opts.Seen = v&0x0001 != 0
			m.opts.Answered = v&0x0002 != 0
			m.opts.Flagged = v&0x0004 != 0
		}
	}
	if len(kept) == len(lines) {
		return
	}
	var out bytes.Buffer
	for _, l := range kept {
		out.Write(l)
	}
	h := bytes.TrimRight(out.Bytes(), "\r\n")
	nl := "\r\n"
	if sep == 2 {
		nl = "\n"
	}
	m.raw = append(append(append([]byte(nil), h...), []byte(nl+nl)...), m.raw[end+sep:]...)
}

// ─── export ───

func (s *Service) exportMAC(folderID, userID string, exp int64) []byte {
	m := hmac.New(sha256.New, s.urlKey)
	m.Write([]byte("export\x00" + folderID + "\x00" + userID + "\x00" + strconv.FormatInt(exp, 10)))
	return m.Sum(nil)
}

// hExportFolder: POST /api/v1/folders/{id}/export → {url}.
func (s *Service) hExportFolder(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	f, err := s.loadFolder(r.Context(), s.d.Store.R, p.UserID, r.PathValue("id"))
	if err != nil {
		return notFound(err, "Folder")
	}
	exp := s.nowUTC().Add(exportURLTTL).Unix()
	u := "/api/v1/exports/" + url.PathEscape(f.ID) + "?exp=" + strconv.FormatInt(exp, 10) +
		"&sig=" + base64.RawURLEncoding.EncodeToString(s.exportMAC(f.ID, p.UserID, exp))
	return httpx.OK(w, map[string]string{"url": u})
}

// hExportDownload: GET /api/v1/exports/{id}?exp=…&sig=… streams the folder
// as mboxrd.
func (s *Service) hExportDownload(w http.ResponseWriter, r *http.Request) error {
	folderID := r.PathValue("id")
	var owner string
	err := s.d.Store.R.QueryRowContext(r.Context(), `SELECT user_id FROM mail_folders WHERE id = ?`, folderID).Scan(&owner)
	exp, perr := strconv.ParseInt(r.URL.Query().Get("exp"), 10, 64)
	sig, serr := base64.RawURLEncoding.DecodeString(r.URL.Query().Get("sig"))
	if err != nil || perr != nil || serr != nil || s.nowUTC().Unix() > exp || !hmac.Equal(sig, s.exportMAC(folderID, owner, exp)) {
		return httpx.Forbidden("Invalid or expired link")
	}
	f, err := s.loadFolder(r.Context(), s.d.Store.R, owner, folderID)
	if err != nil {
		return notFound(err, "Folder")
	}
	rows, err := s.d.Store.R.QueryContext(r.Context(), `SELECT m.id FROM mail_message_folders mf JOIN mail_messages m ON m.id = mf.message_id
		WHERE mf.folder_id = ? AND +m.user_id = ? ORDER BY m.received_at, m.id`, f.ID, owner)
	if err != nil {
		return err
	}
	var msgIDs []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			msgIDs = append(msgIDs, id)
		}
	}
	rows.Close()
	name := safeFilename(f.Name, "mail") + ".mbox"
	h := w.Header()
	h.Set("Content-Type", "application/mbox")
	h.Set("Content-Disposition", contentDisposition("attachment", name))
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("Cache-Control", "private, no-store")
	bw := bufio.NewWriterSize(w, 256<<10)
	defer bw.Flush()
	for _, id := range msgIDs {
		if r.Context().Err() != nil {
			return nil
		}
		raw, m, err := s.exportSource(r.Context(), owner, id)
		if err != nil {
			s.log.Warn("export message", "msg", id, "err", err)
			continue // gone meanwhile, or the provider refused it: leave it out
		}
		writeMboxMessage(bw, m, raw)
	}
	return nil
}

// exportSource returns a message's whole source without storing it: the
// stored copy when it is whole, else downloaded from the provider.
func (s *Service) exportSource(ctx context.Context, userID, msgID string) ([]byte, *msgRow, error) {
	m, err := s.loadMessage(ctx, s.d.Store.R, userID, msgID)
	if err != nil {
		return nil, nil, err
	}
	if m.BodyState == "available" && !s.hasOmittedParts(ctx, m.ID) {
		if raw, err := s.readBlob(ctx, userID, m.ID, "eml"); err == nil {
			return raw, m, nil
		}
	}
	raw, err := s.getWorker(m.MailboxID, m.UserID).fetchRaw(ctx, m.ref(), false)
	return raw, m, err
}

// writeMboxMessage writes one message in mboxrd form (LF line ends, "From "
// lines quoted with ">"), with Status/X-Status for its read, flagged and
// answered state.
func writeMboxMessage(w *bufio.Writer, m *msgRow, raw []byte) {
	sender := m.FromEmail
	if sender == "" || strings.ContainsAny(sender, " \t") {
		sender = "MAILER-DAEMON"
	}
	at, err := store.ParseTime(m.ReceivedAt)
	if err != nil {
		at = time.Unix(0, 0)
	}
	fmt.Fprintf(w, "From %s %s\n", sender, at.UTC().Format(time.ANSIC))
	status := "O"
	if m.Seen {
		status = "RO"
	}
	var xs []string
	if m.Answered {
		xs = append(xs, "A")
	}
	if m.Flagged {
		xs = append(xs, "F")
	}
	fmt.Fprintf(w, "Status: %s\n", status)
	if len(xs) > 0 {
		fmt.Fprintf(w, "X-Status: %s\n", strings.Join(xs, ""))
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 64<<10), 64<<20)
	sc.Split(scanLinesKeepEmpty)
	inHeader := true
	for sc.Scan() {
		line := bytes.TrimRight(sc.Bytes(), "\r")
		if inHeader {
			if len(line) == 0 {
				inHeader = false
			} else if k, _, ok := bytes.Cut(line, []byte(":")); ok {
				if key := strings.ToLower(string(k)); key == "status" || key == "x-status" {
					continue // ours above
				}
			}
		}
		if bytes.HasPrefix(bytes.TrimLeft(line, ">"), []byte("From ")) {
			w.WriteByte('>')
		}
		w.Write(line)
		w.WriteByte('\n')
	}
	w.WriteByte('\n')
}

func scanLinesKeepEmpty(data []byte, atEOF bool) (int, []byte, error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// localImport puts a job's error text into the language of r.
func localImport(r *http.Request, j ImportJob) ImportJob {
	j.Error = httpx.Localize(r, j.Error)
	return j
}
