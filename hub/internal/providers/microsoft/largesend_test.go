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

// SY-07: a message above Graph's 4 MB sendMail limit is sent as a draft
// whose attachments are added separately (large ones via an upload session).
func TestSendLargeMessageThroughDraft(t *testing.T) {
	f := newFakeGraph(t)
	big := bytes.Repeat([]byte("PDF-DATA"), 600<<10) // 4.8 MB
	small := []byte("hello attachment")
	var mu sync.Mutex
	var uploaded bytes.Buffer
	var ranges []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("upload URL got an Authorization header")
		}
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		uploaded.Write(b)
		ranges = append(ranges, r.Header.Get("Content-Range"))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(up.Close)

	var draftMIME []byte
	var smallAtt map[string]any
	sent := false
	f.handle(http.MethodPost, "/me/messages", func(w http.ResponseWriter, r *http.Request, body []byte) {
		draftMIME, _ = base64.StdEncoding.DecodeString(string(body))
		writeJSON(w, 201, map[string]any{"id": "draft-1"})
	})
	f.handle(http.MethodPost, "/me/messages/draft-1/attachments", func(w http.ResponseWriter, r *http.Request, body []byte) {
		_ = json.Unmarshal(body, &smallAtt)
		writeJSON(w, 201, map[string]any{"id": "att-1"})
	})
	f.handle(http.MethodPost, "/me/messages/draft-1/attachments/createUploadSession", func(w http.ResponseWriter, r *http.Request, body []byte) {
		writeJSON(w, 201, map[string]any{"uploadUrl": up.URL + "/upload/1"})
	})
	f.handle(http.MethodPost, "/me/messages/draft-1/send", func(w http.ResponseWriter, r *http.Request, body []byte) {
		sent = true
		w.WriteHeader(http.StatusAccepted)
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
	raw := "From: me@outlook.com\r\nTo: bob@example.com\r\nSubject: Report\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"B1\"\r\n\r\n" +
		"--B1\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nSee attached.\r\n" +
		"--B1\r\nContent-Type: application/pdf; name=\"report.pdf\"\r\nContent-Disposition: attachment; filename=\"report.pdf\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64(big) + "\r\n" +
		"--B1\r\nContent-Type: text/plain; name=\"note.txt\"\r\nContent-Disposition: attachment; filename=\"note.txt\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64(small) + "\r\n" +
		"--B1--\r\n"
	_, err := a.Send(context.Background(), provider.OutgoingMessage{From: provider.Address{Email: "me@outlook.com"},
		Recipients: []string{"bob@example.com"}, Raw: []byte(raw)})
	if err != nil {
		t.Fatal(err)
	}
	if !sent {
		t.Fatal("draft not sent")
	}
	if !bytes.Contains(draftMIME, []byte("See attached.")) || bytes.Contains(draftMIME, []byte("report.pdf")) || len(draftMIME) > 4<<20 {
		t.Fatalf("draft MIME (%d bytes) still carries the attachment or lost the text", len(draftMIME))
	}
	if !bytes.Equal(uploaded.Bytes(), big) {
		t.Fatalf("uploaded %d bytes, want %d", uploaded.Len(), len(big))
	}
	if len(ranges) < 2 || !strings.HasPrefix(ranges[0], "bytes 0-") {
		t.Fatalf("ranges %v", ranges)
	}
	if smallAtt["name"] != "note.txt" || smallAtt["contentBytes"] != base64.StdEncoding.EncodeToString(small) {
		t.Fatalf("small attachment %+v", smallAtt)
	}
	if len(f.find(http.MethodPost, "/me/sendMail")) != 0 {
		t.Fatal("sendMail used for a large message")
	}
}
