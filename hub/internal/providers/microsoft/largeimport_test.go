package microsoft

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"postern/hub/internal/provider"
)

// REVIEW-B #10: a kept copy above Graph's 4 MB MIME limit is restored: the
// message is created without its attachments, which are added afterwards
// (the large one through an upload session), then its state is set.
func TestImportLargeMessage(t *testing.T) {
	f := newFakeGraph(t)
	big := bytes.Repeat([]byte("PDF-DATA"), 600<<10) // 4.8 MB
	small := []byte("hello attachment")
	var mu sync.Mutex
	var uploaded bytes.Buffer
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		uploaded.Write(b)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(up.Close)

	var created []byte
	var smallAtt, patch map[string]any
	f.handle(http.MethodPost, "/me/mailFolders/inbox/messages", func(w http.ResponseWriter, r *http.Request, body []byte) {
		created, _ = base64.StdEncoding.DecodeString(string(body))
		writeJSON(w, 201, map[string]any{"id": "imp-1"})
	})
	f.handle(http.MethodPost, "/me/messages/imp-1/attachments", func(w http.ResponseWriter, r *http.Request, body []byte) {
		_ = json.Unmarshal(body, &smallAtt)
		writeJSON(w, 201, map[string]any{"id": "att-1"})
	})
	f.handle(http.MethodPost, "/me/messages/imp-1/attachments/createUploadSession", func(w http.ResponseWriter, r *http.Request, body []byte) {
		writeJSON(w, 201, map[string]any{"uploadUrl": up.URL + "/upload/1"})
	})
	f.handle(http.MethodPatch, "/me/messages/imp-1", func(w http.ResponseWriter, r *http.Request, body []byte) {
		_ = json.Unmarshal(body, &patch)
		writeJSON(w, 200, map[string]any{"id": "imp-1"})
	})
	a := newTestAdapter(t, f, "test-token")

	b64 := func(b []byte) string {
		s := base64.StdEncoding.EncodeToString(b)
		var out strings.Builder
		for len(s) > 76 {
			out.WriteString(s[:76] + "\r\n")
			s = s[76:]
		}
		out.WriteString(s)
		return out.String()
	}
	raw := "From: ann@shop.test\r\nTo: me@outlook.com\r\nSubject: Report\r\nMessage-ID: <big-1@shop.test>\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"B1\"\r\n\r\n" +
		"--B1\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nSee attached.\r\n" +
		"--B1\r\nContent-Type: application/pdf; name=\"report.pdf\"\r\nContent-Disposition: attachment; filename=\"report.pdf\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64(big) + "\r\n" +
		"--B1\r\nContent-Type: text/plain; name=\"note.txt\"\r\nContent-Disposition: attachment; filename=\"note.txt\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64(small) + "\r\n" +
		"--B1--\r\n"
	ref, err := a.Import(context.Background(), "inbox", []byte(raw), provider.ImportOptions{Seen: true, Flagged: true})
	if err != nil {
		t.Fatal(err)
	}
	if ref == nil || ref.RemoteID != "imp-1" {
		t.Fatalf("ref %+v", ref)
	}
	if !bytes.Contains(created, []byte("See attached.")) || bytes.Contains(created, []byte("report.pdf")) || len(created) > 4<<20 {
		t.Fatalf("created MIME (%d bytes) still carries the attachment or lost the text", len(created))
	}
	if !bytes.Equal(uploaded.Bytes(), big) {
		t.Fatalf("uploaded %d bytes, want %d", uploaded.Len(), len(big))
	}
	if smallAtt["name"] != "note.txt" || smallAtt["contentBytes"] != base64.StdEncoding.EncodeToString(small) {
		t.Fatalf("small attachment %+v", smallAtt)
	}
	if patch["isRead"] != true || patch["flag"] == nil {
		t.Fatalf("state %+v", patch)
	}
}

// A failed attachment deletes the half-made message (the import is
// repeated as a whole).
func TestImportLargeMessageCleansUp(t *testing.T) {
	f := newFakeGraph(t)
	big := bytes.Repeat([]byte("X"), 5<<20)
	f.handle(http.MethodPost, "/me/mailFolders/inbox/messages", func(w http.ResponseWriter, r *http.Request, body []byte) {
		writeJSON(w, 201, map[string]any{"id": "imp-2"})
	})
	f.handle(http.MethodPost, "/me/messages/imp-2/attachments/createUploadSession", func(w http.ResponseWriter, r *http.Request, body []byte) {
		writeJSON(w, 400, map[string]any{"error": map[string]any{"code": "ErrorInvalidRequest", "message": "no"}})
	})
	deleted := false
	f.handle(http.MethodDelete, "/me/messages/imp-2", func(w http.ResponseWriter, r *http.Request, body []byte) {
		deleted = true
		w.WriteHeader(http.StatusNoContent)
	})
	a := newTestAdapter(t, f, "test-token")
	raw := "From: ann@shop.test\r\nSubject: Big\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"B1\"\r\n\r\n" +
		"--B1\r\nContent-Type: text/plain\r\n\r\nHi\r\n--B1\r\nContent-Type: application/octet-stream; name=\"x.bin\"\r\n" +
		"Content-Disposition: attachment; filename=\"x.bin\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" +
		base64.StdEncoding.EncodeToString(big) + "\r\n--B1--\r\n"
	if _, err := a.Import(context.Background(), "inbox", []byte(raw), provider.ImportOptions{}); err == nil {
		t.Fatal("import succeeded")
	}
	if !deleted {
		t.Error("the half-made message was not deleted")
	}
}
