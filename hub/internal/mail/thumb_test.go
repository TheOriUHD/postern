package mail

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"
)

func pngOf(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 200, A: 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// W-028: ?thumb=<px> answers a scaled copy of an image attachment, kept for
// the next time; anything that is not a decodable, larger image gets the
// original.
func TestAttachmentThumbnails(t *testing.T) {
	acct := imapAccount("me@example.com")
	e := newTestEnv(t, acct)
	big, small := pngOf(900, 300), pngOf(40, 40)
	// A PNG header that claims 60000 × 60000 pixels (a decompression bomb).
	bomb := append([]byte(nil), small...)
	copy(bomb[16:24], []byte{0, 0, 0xea, 0x60, 0, 0, 0xea, 0x60})
	part := func(name, ct string, data []byte) string {
		return "--b\r\nContent-Type: " + ct + "; name=\"" + name + "\"\r\nContent-Disposition: attachment; filename=\"" + name +
			"\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" + base64.StdEncoding.EncodeToString(data) + "\r\n"
	}
	raw := "From: a@x.com\r\nSubject: Pictures\r\nMessage-ID: <pics@x>\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"b\"\r\n\r\n" +
		"--b\r\nContent-Type: text/plain\r\n\r\nSee pictures\r\n" +
		part("big.png", "image/png", big) + part("small.png", "image/png", small) + part("bomb.png", "image/png", bomb) +
		part("doc.pdf", "application/pdf", []byte("%PDF-1.4 not an image")) + "--b--\r\n"
	acct.Deliver("INBOX", msg("pics@x", "Pictures", addr("A", "a@x.com"), e.clock.now().Add(-time.Hour)))
	acct.SetRaw("pics@x", []byte(raw))
	mbx := e.addMailbox(userA, acct)
	e.sync(mbx.ID)
	m := e.msgByHeader(userA, "pics@x")
	if _, err := e.s.messageBody(e.ctx, userA, m.ID, ""); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	rows, _ := e.d.Store.R.Query(`SELECT filename, id FROM mail_attachments WHERE message_id = ?`, m.ID)
	for rows.Next() {
		var n, id string
		_ = rows.Scan(&n, &id)
		ids[n] = id
	}
	rows.Close()
	get := func(name, q string) (int, string, []byte) {
		r, b := e.do("GET", "/api/v1/attachments/"+ids[name]+q, userA, nil)
		return r.StatusCode, r.Header.Get("Content-Type"), b
	}
	for i := 0; i < 2; i++ { // the second answer comes from the kept copy
		code, ct, b := get("big.png", "?thumb=100")
		if code != 200 || ct != "image/png" {
			t.Fatalf("thumbnail: %d %s", code, ct)
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil || img.Bounds().Dx() != 128 || img.Bounds().Dy() != 42 {
			t.Fatalf("thumbnail size %v (%v), want 128×42", img.Bounds(), err)
		}
	}
	if code, _, b := get("big.png", "?thumb=999999"); code != 200 || len(b) == 0 {
		t.Fatalf("an oversized request is capped: %d", code)
	} else if img, err := png.Decode(bytes.NewReader(b)); err != nil || img.Bounds().Dx() != 900 {
		// 1024 is the largest size; the 900 px original is smaller than that.
		t.Fatalf("capped request: %v %v", img.Bounds(), err)
	}
	for _, name := range []string{"small.png", "bomb.png", "doc.pdf"} {
		var want []byte
		switch name {
		case "small.png":
			want = small
		case "bomb.png":
			want = bomb
		default:
			want = []byte("%PDF-1.4 not an image")
		}
		if code, _, b := get(name, "?thumb=64"); code != 200 || !bytes.Equal(b, want) {
			t.Fatalf("%s: %d, %d bytes (want the original, %d)", name, code, len(b), len(want))
		}
	}
	if code, _, _ := get("big.png", "?thumb=abc"); code != 400 {
		t.Fatalf("thumb=abc: %d", code)
	}
	if _, err := e.s.readBlob(e.ctx, userA, m.ID, thumbBlob(2, 128)); err != nil {
		t.Fatalf("thumbnail not kept: %v", err)
	}
	e.s.removeBlobs(userA, m.ID)
	if _, err := e.s.readBlob(e.ctx, userA, m.ID, thumbBlob(2, 128)); err == nil || !strings.Contains(err.Error(), "no such file") {
		t.Fatalf("kept thumbnail survived the message: %v", err)
	}
}
