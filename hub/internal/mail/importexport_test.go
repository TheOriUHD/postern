package mail

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/fakeprovider"
)

func (e *testEnv) rawDo(method, path, userID string, body []byte) (int, []byte) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.http.URL+path, bytes.NewReader(body))
	if userID != "" {
		req.Header.Set("X-Test-User", userID)
	}
	req.Header.Set("X-MC-Client", "web")
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func (e *testEnv) folderID(userID, remote string) string {
	e.t.Helper()
	var id string
	if err := e.d.Store.R.QueryRow(`SELECT id FROM mail_folders WHERE user_id = ? AND remote_id = ?`, userID, remote).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

const testMbox = "From ann@x.com Tue Mar  3 10:00:00 2026\n" +
	"From: Ann <ann@x.com>\nTo: me@example.com\nSubject: First\nMessage-ID: <i1@x>\nDate: Tue, 3 Mar 2026 10:00:00 +0000\nStatus: RO\nX-Status: F\n\n" +
	"Hello\n>From the start of a line\n\n" +
	"From bob@y.com Wed Mar  4 11:00:00 2026\n" +
	"From: Bob <bob@y.com>\nTo: me@example.com\nSubject: Second\nMessage-ID: <i2@y>\nDate: Wed, 4 Mar 2026 11:00:00 +0000\nStatus: O\n\n" +
	"Unread one\n\n" +
	"From carol@z.com Thu Mar  5 12:00:00 2026\n" +
	"From: Carol <carol@z.com>\nSubject: Third\nMessage-ID: <i3@z>\n\nNo status: read\n"

func TestImportMboxAndExportRoundTrip(t *testing.T) {
	acct := imapAccount("me@example.com")
	acct.AddFolder("Old", "Old", "")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	old := e.folderID(userA, "Old")

	// pst is refused with a reason; unknown formats too.
	if resp, b := e.do(http.MethodPost, "/api/v1/import", userA, map[string]any{"folderId": old, "format": "pst"}); resp.StatusCode != 400 || !strings.Contains(string(b), "mbox") {
		t.Errorf("pst: %d %s", resp.StatusCode, b)
	}
	var job ImportJob
	resp, b := e.do(http.MethodPost, "/api/v1/import", userA, map[string]any{"folderId": old, "format": "mbox"})
	if resp.StatusCode != http.StatusCreated || json.Unmarshal(b, &job) != nil || job.State != "uploading" {
		t.Fatalf("create: %d %s", resp.StatusCode, b)
	}
	// Another user can't see or feed it.
	if code := e.getJSON("/api/v1/import/"+job.ID, userB, nil); code != 404 {
		t.Errorf("other user: %d", code)
	}
	data := []byte(testMbox)
	half := len(data) / 2
	if code, b := e.rawDo(http.MethodPut, "/api/v1/import/"+job.ID+"/data?offset=0", userA, data[:half]); code != 200 {
		t.Fatalf("chunk 1: %d %s", code, b)
	}
	// A retried chunk is refused with what arrived.
	code, b := e.rawDo(http.MethodPut, "/api/v1/import/"+job.ID+"/data?offset=0", userA, data[:half])
	if code != 409 || !strings.Contains(string(b), fmt.Sprintf(`"received":%d`, half)) {
		t.Errorf("offset mismatch: %d %s", code, b)
	}
	if code, b := e.rawDo(http.MethodPut, fmt.Sprintf("/api/v1/import/%s/data?offset=%d", job.ID, half), userA, data[half:]); code != 200 {
		t.Fatalf("chunk 2: %d %s", code, b)
	}
	// The spool holds sealed data only.
	spooled, _ := filepathGlob(e.s.importDir(userA, job.ID))
	for _, f := range spooled {
		if c, _ := readFile(f); bytes.Contains(c, []byte("Hello")) {
			t.Errorf("spool chunk %s is not sealed", f)
		}
	}
	if resp, b := e.do(http.MethodPost, "/api/v1/import/"+job.ID+"/finish", userA, nil); resp.StatusCode != 200 {
		t.Fatalf("finish: %d %s", resp.StatusCode, b)
	}
	waitFor(t, func() bool {
		e.getJSON("/api/v1/import/"+job.ID, userA, &job)
		return job.State != "running"
	})
	if job.State != "done" || job.Imported != 3 || job.Failed != 0 || job.Total == nil || *job.Total != 3 {
		t.Fatalf("job: %+v", job)
	}
	if spooled, _ := filepathGlob(e.s.importDir(userA, job.ID)); len(spooled) != 0 {
		t.Errorf("spool left behind: %v", spooled)
	}
	got := map[string]fakeprovider.Imported{}
	for _, im := range acct.Imports {
		if im.Folder != "Old" {
			t.Errorf("imported into %s", im.Folder)
		}
		got[strings.SplitN(string(im.Raw[bytes.Index(im.Raw, []byte("Subject: "))+9:]), "\r", 2)[0]] = im
	}
	if f := got["First"]; !f.Opt.Seen || !f.Opt.Flagged || f.Opt.Received.Day() != 3 ||
		!bytes.Contains(f.Raw, []byte("\r\nFrom the start of a line\r\n")) || bytes.Contains(f.Raw, []byte("Status:")) {
		t.Errorf("first: %+v %q", f.Opt, f.Raw)
	}
	if s := got["Second"]; s.Opt.Seen || s.Opt.Flagged {
		t.Errorf("second should be unread: %+v", s.Opt)
	}
	if c := got["Third"]; !c.Opt.Seen {
		t.Errorf("third without status counts as read: %+v", c.Opt)
	}

	// Export the folder after the sync picked the messages up.
	e.sync(mbx.ID)
	var ex struct {
		URL string `json:"url"`
	}
	resp, b = e.do(http.MethodPost, "/api/v1/folders/"+old+"/export", userA, nil)
	if resp.StatusCode != 200 || json.Unmarshal(b, &ex) != nil || !strings.HasPrefix(ex.URL, "/api/v1/exports/") {
		t.Fatalf("export: %d %s", resp.StatusCode, b)
	}
	resp, out := e.do(http.MethodGet, ex.URL, "", nil)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/mbox" ||
		!strings.HasPrefix(resp.Header.Get("Content-Disposition"), `attachment; filename="Old.mbox"`) {
		t.Fatalf("download: %d %v", resp.StatusCode, resp.Header)
	}
	if n := bytes.Count(out, []byte("\nFrom ")) + 1; !bytes.HasPrefix(out, []byte("From ")) || n != 3 {
		t.Errorf("exported %d messages:\n%s", n, out)
	}
	if !bytes.Contains(out, []byte("\n>From the start of a line\n")) || !bytes.Contains(out, []byte("Status: RO\nX-Status: F\n")) {
		t.Errorf("mboxrd quoting / status:\n%s", out)
	}
	// Re-import of the export gives the same messages and state.
	var msgs []importMessage
	if err := readMbox(bytes.NewReader(out), func(m importMessage) error { msgs = append(msgs, m); return nil }); err != nil || len(msgs) != 3 {
		t.Fatalf("re-read: %v %d", err, len(msgs))
	}
	for _, m := range msgs {
		if bytes.Contains(m.raw, []byte("Subject: First")) && (!m.opts.Seen || !m.opts.Flagged || !bytes.Contains(m.raw, []byte("\r\nFrom the start"))) {
			t.Errorf("round trip: %+v %q", m.opts, m.raw)
		}
	}
	// A forged or expired link is refused.
	if resp, _ := e.do(http.MethodGet, strings.Replace(ex.URL, "sig=", "sig=x", 1), "", nil); resp.StatusCode != 403 {
		t.Errorf("forged: %d", resp.StatusCode)
	}
	e.clock.advance(exportURLTTL + time.Second)
	if resp, _ := e.do(http.MethodGet, ex.URL, "", nil); resp.StatusCode != 403 {
		t.Errorf("expired: %d", resp.StatusCode)
	}
}

func TestImportEMLAndCancel(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	inbox := e.folderID(userA, "INBOX")

	var job ImportJob
	_, b := e.do(http.MethodPost, "/api/v1/import", userA, map[string]any{"folderId": inbox, "format": "eml"})
	_ = json.Unmarshal(b, &job)
	if code, b := e.rawDo(http.MethodPut, "/api/v1/import/"+job.ID+"/data?offset=0", userA, []byte("x")); code != 400 {
		t.Errorf("eml job takes no mbox data: %d %s", code, b)
	}
	eml := "From: Ann <ann@x.com>\nSubject: Single\nMessage-ID: <e1@x>\nX-Mozilla-Status: 0005\n\nBody\n"
	if code, b := e.rawDo(http.MethodPost, "/api/v1/import/"+job.ID+"/files", userA, []byte(eml)); code != 200 {
		t.Fatalf("file: %d %s", code, b)
	}
	if code, _ := e.rawDo(http.MethodPost, "/api/v1/import/"+job.ID+"/files", userA, nil); code != 400 {
		t.Errorf("empty file: %d", code)
	}
	e.do(http.MethodPost, "/api/v1/import/"+job.ID+"/finish", userA, nil)
	waitFor(t, func() bool {
		e.getJSON("/api/v1/import/"+job.ID, userA, &job)
		return job.State != "running"
	})
	if job.State != "done" || job.Imported != 1 || len(acct.Imports) != 1 || !acct.Imports[0].Opt.Seen || !acct.Imports[0].Opt.Flagged {
		t.Fatalf("eml job: %+v %+v", job, acct.Imports)
	}

	// Cancel during upload deletes the spool; the job stays cancelled.
	_, b = e.do(http.MethodPost, "/api/v1/import", userA, map[string]any{"folderId": inbox, "format": "mbox"})
	_ = json.Unmarshal(b, &job)
	e.rawDo(http.MethodPut, "/api/v1/import/"+job.ID+"/data?offset=0", userA, []byte(testMbox))
	if resp, _ := e.do(http.MethodDelete, "/api/v1/import/"+job.ID, userA, nil); resp.StatusCode != 200 {
		t.Fatalf("cancel: %d", resp.StatusCode)
	}
	if spooled, _ := filepathGlob(e.s.importDir(userA, job.ID)); len(spooled) != 0 {
		t.Errorf("spool after cancel: %v", spooled)
	}
	e.getJSON("/api/v1/import/"+job.ID, userA, &job)
	if job.State != "cancelled" {
		t.Errorf("state %s", job.State)
	}
	if resp, _ := e.do(http.MethodPost, "/api/v1/import/"+job.ID+"/finish", userA, nil); resp.StatusCode != 409 {
		t.Errorf("finish after cancel: %d", resp.StatusCode)
	}
}

func TestReadMboxEdges(t *testing.T) {
	var got []importMessage
	collect := func(m importMessage) error { got = append(got, m); return nil }
	// A single message without a From_ line, CRLF already.
	if err := readMbox(strings.NewReader("Subject: x\r\n\r\nbody\r\n"), collect); err != nil || len(got) != 1 || string(got[0].raw) != "Subject: x\r\n\r\nbody\r\n" {
		t.Fatalf("plain: %v %+v", err, got)
	}
	// "From " inside a paragraph (no empty line before) is body text.
	got = nil
	_ = readMbox(strings.NewReader("From a Mon Jan  1 00:00:00 2024\nSubject: y\n\nline\nFrom here on\n"), collect)
	if len(got) != 1 || !bytes.Contains(got[0].raw, []byte("From here on")) {
		t.Errorf("inline From: %+v", got)
	}
	// An oversized message counts as failed without stopping the others.
	got = nil
	big := strings.Repeat("x", 1024) + "\n"
	var sb strings.Builder
	sb.WriteString("From a Mon Jan  1 00:00:00 2024\nSubject: big\n\n")
	for sb.Len() < importMessageMax+2048 {
		sb.WriteString(big)
	}
	sb.WriteString("\nFrom b Mon Jan  1 00:00:00 2024\nSubject: small\n\nok\n")
	_ = readMbox(strings.NewReader(sb.String()), collect)
	if len(got) != 2 || !got[0].bad || got[1].bad {
		t.Errorf("oversized: %d %v", len(got), got[0].bad)
	}
}

func filepathGlob(dir string) ([]string, error) { return filepath.Glob(filepath.Join(dir, "*")) }
func readFile(p string) ([]byte, error)         { return os.ReadFile(p) }
