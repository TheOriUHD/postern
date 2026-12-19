package compose

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
)

func (h *harness) signatureUpload(user, filename string, data []byte, kind string) (int, mailapi.Upload, []byte) {
	h.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	pw, _ := mw.CreateFormFile("file", filename)
	pw.Write(data)
	mw.WriteField("signature", kind)
	mw.Close()
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/uploads", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-MC-Client", "web")
	req.Header.Set("X-Test-User", user)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var up mailapi.Upload
	if res.StatusCode == 200 {
		if err := json.Unmarshal(raw, &up); err != nil {
			h.t.Fatal(err)
		}
	}
	return res.StatusCode, up, raw
}

func strokePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 600, 200))
	for x := 100; x < 500; x++ {
		for y := 98; y < 104; y++ {
			img.Set(x, y, color.NRGBA{10, 10, 40, 255})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func TestSignaturePictureUploadAndSend(t *testing.T) {
	h := newHarness(t)
	code, up, raw := h.signatureUpload(user1, "My signature.png", strokePNG(t), "handwriting")
	if code != 200 {
		t.Fatalf("upload: %d %s", code, raw)
	}
	if up.ContentType != "image/png" || up.ContentID == "" || up.Width == 0 || up.Height == 0 || up.Width > 300 {
		t.Errorf("upload: %+v", up)
	}
	if up.Filename != "My signature.png" {
		t.Errorf("filename %q", up.Filename)
	}
	// Wrong kind and not a picture.
	if c, _, _ := h.signatureUpload(user1, "x.png", strokePNG(t), "logo"); c != 400 {
		t.Errorf("bad kind: %d", c)
	}
	if c, _, _ := h.signatureUpload(user1, "x.pdf", []byte("%PDF-1.4 not a picture"), "picture"); c != 400 {
		t.Errorf("pdf as picture: %d", c)
	}
	// Signature pictures are never collected (no draft refers to them).
	h.clock.Advance(48 * time.Hour)
	if _, err := h.svc.gcUploads(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c := h.do(user1, "GET", "/api/v1/uploads/"+up.ID, nil, nil); c != 200 {
		t.Fatalf("signature picture collected: %d", c)
	}
	// Another user can't read it.
	if c := h.do(user2, "GET", "/api/v1/uploads/"+up.ID, nil, nil); c != 404 {
		t.Errorf("other user: %d", c)
	}

	// The identity's signature refers to it by URL; the Hub adds the
	// signature at send time (no marker) and the picture travels as a
	// related part, not a link.
	sigHTML := fmt.Sprintf(`<p>Alice</p><img src="/api/v1/uploads/%s" width="%d" height="%d" alt="Handwritten signature">`, up.ID, up.Width, up.Height)
	h.core.AddIdentity(user1, mailapi.Identity{ID: "idn_sig", MailboxID: "mbx_work", Email: "alice.sig@acme.test", Name: "Alice Smith",
		SignatureHTML: sigHTML, SortOrder: 4})
	stop := h.runScheduler()
	defer stop()

	// 1) Hub adds the signature. 2) The composer put it in (marker block).
	// 3) A reply whose signature block was kept from a draft.
	drafts := []mailapi.DraftInput{
		{IdentityID: strp("idn_sig"), To: []mailapi.Address{{Email: "bob@partner.test"}}, Subject: "Hub adds", HTML: "<p>Hello</p>"},
		{IdentityID: strp("idn_sig"), To: []mailapi.Address{{Email: "bob@partner.test"}}, Subject: "In draft",
			HTML: `<p>Hello</p><div class="mc-signature" data-mc-signature="1">` + sigHTML + `</div>`},
	}
	for i, in := range drafts {
		d := h.createDraft(user1, in)
		if c, _ := h.send(d.ID, map[string]any{"undoSeconds": 0}); c != 200 {
			t.Fatalf("send %d: %d", i, c)
		}
		waitFor(t, "sent", func() bool { return len(h.core.Sent()) == i+1 })
	}
	png, _ := h.svc.readUpload(context.Background(), user1, up.ID)
	for _, m := range h.core.Adapter.Messages() {
		msg := string(m.Raw)
		if strings.Contains(msg, "/api/v1/uploads") {
			t.Errorf("upload URL left in the sent message:\n%s", msg)
		}
		if !strings.Contains(msg, "multipart/related") || !strings.Contains(msg, `src=3D"cid:`+up.ContentID) && !strings.Contains(msg, `src="cid:`+up.ContentID) {
			t.Errorf("signature picture not a cid part:\n%s", msg)
		}
		if !strings.Contains(msg, "Content-Id: <"+up.ContentID+">") {
			t.Errorf("no Content-ID header:\n%s", msg)
		}
		b64 := base64.StdEncoding.EncodeToString(png)
		if !strings.Contains(strings.ReplaceAll(msg, "\r\n", ""), b64[:60]) {
			t.Errorf("picture bytes missing")
		}
	}
}

func TestDataImagesBecomeRelatedParts(t *testing.T) {
	h := newHarness(t)
	stop := h.runScheduler()
	defer stop()
	pic := base64.StdEncoding.EncodeToString(strokePNG(t))
	d := h.createDraft(user1, mailapi.DraftInput{IdentityID: strp("idn_home"), To: []mailapi.Address{{Email: "bob@partner.test"}},
		Subject: "Data", HTML: `<p>Logo</p><img src="data:image/png;base64,` + pic + `" alt="Logo"><img src="data:image/png;base64,bm90IGEgcG5n">`})
	if c, _ := h.send(d.ID, map[string]any{"undoSeconds": 0}); c != 200 {
		t.Fatalf("send: %d", c)
	}
	waitFor(t, "sent", func() bool { return len(h.core.Sent()) == 1 })
	msg := string(h.core.Adapter.Messages()[0].Raw)
	if !strings.Contains(msg, "multipart/related") || strings.Count(msg, "Content-Id: <data1.") != 1 {
		t.Errorf("data image not a related part:\n%s", msg)
	}
	if strings.Contains(msg, "base64,"+pic[:40]) {
		t.Error("data URL kept in the HTML")
	}
}
