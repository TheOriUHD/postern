package compose

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/textproto"
	"strings"
	"testing"

	gomail "github.com/emersion/go-message/mail"

	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/mail/mailapi"
)

func TestRestoreForwardImages(t *testing.T) {
	const in = `<img data-postern-image="https://cdn.example/photo?a=1&amp;b=2" alt="A &amp; B">` +
		`<img src="cid:edited" data-postern-image="https://cdn.example/old">` +
		`<img data-postern-image="javascript:alert(1)" alt="Invalid">`
	const want = `<img alt="A &amp; B" src="https://cdn.example/photo?a=1&amp;b=2">` +
		`<img src="cid:edited"><img alt="Invalid">`
	if got := restoreForwardImages(in); got != want {
		t.Errorf("restored images: %s", got)
	}
}

func TestComposeFontWrapperPlacement(t *testing.T) {
	serif := mailapi.Identity{ComposeFont: "serif", ComposeFontSize: 18}
	const wrap = `<div style="font-family:Georgia, 'Times New Roman', serif;font-size:18px">`
	cases := []struct {
		name  string
		ident mailapi.Identity
		in    string
		want  string
	}{
		{"no font: unchanged", mailapi.Identity{}, "<p>Hi</p>", "<p>Hi</p>"},
		{"whole text", serif, "<p>Hi</p><p>there</p>", wrap + "<p>Hi</p><p>there</p></div>"},
		{"size only", mailapi.Identity{ComposeFontSize: 12}, "<p>Hi</p>", `<div style="font-size:12px"><p>Hi</p></div>`},
		{"font only", mailapi.Identity{ComposeFont: "mono"}, "<p>Hi</p>",
			`<div style="font-family:'Courier New', Courier, monospace"><p>Hi</p></div>`},
		{"before the signature", serif,
			"<p>Hi</p>\n<div class=\"mc-signature\" data-mc-signature=\"idn\"><b>A</b></div>\n<div class=\"mc-quote\">q</div>",
			wrap + "<p>Hi</p></div>\n<div class=\"mc-signature\" data-mc-signature=\"idn\"><b>A</b></div>\n<div class=\"mc-quote\">q</div>"},
		{"before the quote", serif, `<p>Hi</p><div class="mc-quote"><blockquote type="cite">x</blockquote></div>`,
			wrap + `<p>Hi</p></div><div class="mc-quote"><blockquote type="cite">x</blockquote></div>`},
		{"before the forward block", serif, `<p>FYI</p><div class="mc-forward">---</div>`, wrap + `<p>FYI</p></div><div class="mc-forward">---</div>`},
		{"older markers", serif, `<p>Hi</p><div data-quote="1">q</div>`, wrap + `<p>Hi</p></div><div data-quote="1">q</div>`},
		{"removed signature marker", serif, `<p>Hi</p><span data-mc-signature="none"></span>`,
			wrap + `<p>Hi</p></div><span data-mc-signature="none"></span>`},
		{"open p closed by the signature div", serif, `<p>Hi<div data-mc-signature="x">S</div>`,
			wrap + `<p>Hi</div><div data-mc-signature="x">S</div>`},
		{"empty text: no wrapper", serif, `<div class="mc-quote">q</div>`, `<div class="mc-quote">q</div>`},
		{"marker nested in the text: unchanged", serif, `<div><p>Hi</p><div class="mc-quote">q</div></div>`,
			`<div><p>Hi</p><div class="mc-quote">q</div></div>`},
		{"words in the text are no marker", serif, `<p>class="mc-quote" data-mc-signature</p>`,
			wrap + `<p>class="mc-quote" data-mc-signature</p></div>`},
	}
	for _, c := range cases {
		if got := prepareRichHTML(c.in, c.ident); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

func TestTableStylesAtSend(t *testing.T) {
	const cell = "border:1px solid #d0d0d0;padding:4px 8px;vertical-align:top"
	cases := []struct{ name, in, want string }{
		{"bare table", `<table><tbody><tr><th>A</th><td colspan="2">B</td></tr></tbody></table>`,
			`<table style="border-collapse:collapse"><tbody><tr><th style="` + cell + `">A</th><td colspan="2" style="` + cell + `">B</td></tr></tbody></table>`},
		{"text-align kept first", `<table><tr><td style="text-align:center">x</td></tr></table>`,
			`<table style="border-collapse:collapse"><tr><td style="text-align:center;` + cell + `">x</td></tr></table>`},
		{"cell with its own border", `<table><tr><td style="border:0">x</td><td style="border-bottom:2px solid red">y</td></tr></table>`,
			`<table style="border-collapse:collapse"><tr><td style="border:0">x</td><td style="border-bottom:2px solid red">y</td></tr></table>`},
		{"styled table untouched", `<table style="width:100%"><tr><td>x</td></tr></table>`, `<table style="width:100%"><tr><td>x</td></tr></table>`},
		{"no table", `<p>a &amp; b</p>`, `<p>a &amp; b</p>`},
	}
	for _, c := range cases {
		if got := styleTables(c.in); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
	// Only the user's text: tables in the signature and the quote go out as they are.
	in := `<table><tr><td>mine</td></tr></table><div data-mc-signature="x"><table><tr><td>logo</td></tr></table></div>`
	got := prepareRichHTML(in, mailapi.Identity{})
	if !strings.HasPrefix(got, `<table style="border-collapse:collapse">`) || !strings.HasSuffix(got, `<div data-mc-signature="x"><table><tr><td>logo</td></tr></table></div>`) {
		t.Errorf("signature table touched: %s", got)
	}
}

func testImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 255 / w), uint8(y * 255 / h), 128, 255})
		}
	}
	return img
}

func encodeJPEG(t *testing.T, w, h int) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, testImage(w, h), &jpeg.Options{Quality: 70}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodePNG(t *testing.T, w, h int) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, testImage(w, h)); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestDownscaleImage(t *testing.T) {
	dims := func(data []byte) (string, int, int) {
		cfg, f, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return f, cfg.Width, cfg.Height
	}
	// JPEG wider than 2 × 320: scaled to 640, aspect kept, still JPEG.
	out, ok := downscaleImage(encodeJPEG(t, 1600, 1200), 640)
	if f, w, h := dims(out); !ok || f != "jpeg" || w != 640 || h != 480 {
		t.Errorf("jpeg: %v %s %dx%d", ok, f, w, h)
	}
	// PNG stays PNG.
	out, ok = downscaleImage(encodePNG(t, 1000, 500), 400)
	if f, w, h := dims(out); !ok || f != "png" || w != 400 || h != 200 {
		t.Errorf("png: %v %s %dx%d", ok, f, w, h)
	}
	// Not wider than 2 × W: unchanged.
	small := encodePNG(t, 600, 300)
	if out, ok := downscaleImage(small, 640); ok || !bytes.Equal(out, small) {
		t.Error("small png changed")
	}
	// GIF: sent as it is.
	var g bytes.Buffer
	pal := image.NewPaletted(image.Rect(0, 0, 1000, 100), color.Palette{color.Black, color.White})
	if err := gif.Encode(&g, pal, nil); err != nil {
		t.Fatal(err)
	}
	if out, ok := downscaleImage(g.Bytes(), 100); ok || !bytes.Equal(out, g.Bytes()) {
		t.Error("gif changed")
	}
	// Not a picture.
	if _, ok := downscaleImage([]byte("%PDF"), 100); ok {
		t.Error("pdf changed")
	}
}

func TestJPEGOrientation(t *testing.T) {
	// A JPEG with an EXIF APP1 segment (big-endian, orientation 6).
	exif := []byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00")
	base := encodeJPEG(t, 400, 200)
	app1 := append([]byte{0xFF, 0xE1, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}, exif...)
	data := append(append(append([]byte{}, base[:2]...), app1...), base[2:]...)
	if o := jpegOrientation(data); o != 6 {
		t.Fatalf("orientation %d", o)
	}
	// Shown 200 wide (rotated): scaled to 100 × 200.
	out, ok := downscaleImage(data, 100)
	cfg, _, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || !ok || cfg.Width != 100 || cfg.Height != 200 {
		t.Fatalf("rotated: %v %v %+v", ok, err, cfg)
	}
	if jpegOrientation(base) != 1 {
		t.Error("plain jpeg orientation")
	}
}

func TestImgWidthsByCID(t *testing.T) {
	got := imgWidthsByCID(`<img src="cid:a@x" width="320"><img src="CID:b@x" width="640px"><img src="cid:a@x" width="100">` +
		`<img src="cid:c@x"><img src="cid:c@x" width="320"><img src="https://x/y.png" width="10">`)
	if len(got) != 2 || got["a@x"] != 320 || got["b@x"] != 640 {
		t.Errorf("widths: %v", got)
	}
}

// sentParts returns the Content-Types of the sent message's leaf parts and
// their decoded bodies.
func sentParts(t *testing.T, raw []byte) ([]string, map[string][]byte) {
	t.Helper()
	mr, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var cts []string
	bodies := map[string][]byte{}
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		ct := p.Header.Get("Content-Type")
		b, _ := io.ReadAll(p.Body)
		cts = append(cts, ct)
		bodies[ct] = b
	}
	return cts, bodies
}

func TestSendRichAppliesFontTablesAndDownscale(t *testing.T) {
	h := newHarness(t)
	h.core.AddIdentity(user1, mailapi.Identity{ID: "idn_font", MailboxID: "mbx_work", Email: "font@acme.test", Name: "Font",
		SignatureHTML: "<p>Sig</p>", ComposeFont: "times", ComposeFontSize: 24})
	_, big, _ := h.upload(user1, "photo.jpg", "image/jpeg", encodeJPEG(t, 1400, 700), true)
	_, actual, _ := h.upload(user1, "actual.png", "image/png", encodePNG(t, 900, 300), true)
	d := h.createDraft(user1, mailapi.DraftInput{
		IdentityID: strp("idn_font"),
		To:         []mailapi.Address{{Email: "bob@partner.test"}},
		Subject:    "Rich",
		HTML: `<p>Hello</p><table><tr><td>a</td></tr></table><img src="/api/v1/uploads/` + big.ID + `" width="320">` +
			`<img src="cid:` + actual.ContentID + `">`,
		AttachmentIDs: []string{big.ID, actual.ID},
	})
	stop := h.runScheduler()
	defer stop()
	h.send(d.ID, map[string]any{"undoSeconds": 0})
	waitFor(t, "send", func() bool { return len(h.core.Sent()) == 1 })
	cts, bodies := sentParts(t, h.core.Adapter.Messages()[0].Raw)
	var html string
	for ct, b := range bodies {
		if strings.HasPrefix(ct, "text/html") {
			html = string(b)
		}
	}
	wrap := `<div style="font-family:'Times New Roman', Times, serif;font-size:24px"><p>Hello</p><table style="border-collapse:collapse"><tr><td style="border:1px solid #d0d0d0;padding:4px 8px;vertical-align:top">a</td></tr></table>`
	if !strings.Contains(html, wrap) {
		t.Fatalf("html:\n%s", html)
	}
	if i, j := strings.Index(html, "</div>"), strings.Index(html, "data-mc-signature"); i < 0 || j < 0 || i > j {
		t.Errorf("wrapper must end before the signature:\n%s", html)
	}
	for _, ct := range cts {
		b := bodies[ct]
		switch {
		case strings.HasPrefix(ct, "image/jpeg"):
			cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
			if err != nil || cfg.Width != 640 || cfg.Height != 320 {
				t.Errorf("jpeg not scaled: %v %+v", err, cfg)
			}
		case strings.HasPrefix(ct, "image/png"):
			cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
			if err != nil || cfg.Width != 900 {
				t.Errorf("actual-size png changed: %v %+v", err, cfg)
			}
		}
	}
}

func TestPlainTextDraftSendsFlowedText(t *testing.T) {
	h := newHarness(t)
	_, att, _ := h.upload(user1, "notes.txt", "text/plain", []byte("notes"), false)
	long := strings.Repeat("All work and no play makes a dull message. ", 4)
	d := h.createDraft(user1, mailapi.DraftInput{
		IdentityID:    strp("idn_work"),
		To:            []mailapi.Address{{Email: "bob@partner.test"}},
		Subject:       "Plain",
		HTML:          "<p>left over from the editor</p>",
		Text:          long + "\nFrom here on\n> quoted line\n-- \nAlice",
		PlainText:     true,
		AttachmentIDs: []string{att.ID},
	})
	if !d.PlainText || d.HTML != "" {
		t.Fatalf("plain draft: %+v", d)
	}
	// Stored and listed as plain text; an update keeps it.
	var list struct{ Drafts []mailapi.Draft }
	h.do(user1, "GET", "/api/v1/drafts", nil, &list)
	if len(list.Drafts) != 1 || !list.Drafts[0].PlainText {
		t.Fatalf("listed: %+v", list.Drafts)
	}
	var d2 mailapi.Draft
	in := mailapi.DraftInput{IdentityID: strp("idn_work"), To: d.To, Subject: "Plain", Text: d.Text, PlainText: true,
		AttachmentIDs: []string{att.ID}, BaseUpdatedAt: d.UpdatedAt}
	if c := h.do(user1, "PUT", "/api/v1/drafts/"+d.ID, in, &d2); c != 200 || !d2.PlainText {
		t.Fatalf("update: %d %+v", c, d2)
	}

	stop := h.runScheduler()
	defer stop()
	h.send(d.ID, map[string]any{"undoSeconds": 0})
	waitFor(t, "send", func() bool { return len(h.core.Sent()) == 1 })
	raw := h.core.Adapter.Messages()[0].Raw
	if bytes.Contains(raw, []byte("text/html")) || bytes.Contains(raw, []byte("multipart/alternative")) {
		t.Fatalf("plain draft sent with HTML:\n%s", raw)
	}
	cts, bodies := sentParts(t, raw)
	if len(cts) != 2 || cts[0] != mimebuild.FlowedContentType || !strings.HasPrefix(cts[1], "text/plain") {
		t.Fatalf("parts: %v", cts)
	}
	body := strings.ReplaceAll(string(bodies[cts[0]]), "\r\n", "\n")
	for _, want := range []string{" From here on\n", "\n> quoted line\n", "\n-- \nAlice"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q:\n%s", want, body)
		}
	}
	if strings.Count(body, "Alice") != 1 || strings.Contains(body, "Alice Smith") {
		t.Errorf("the Hub added a signature to a plain draft:\n%s", body)
	}
	for _, l := range strings.Split(body, "\n") {
		if len(l) > mimebuild.FlowedWidth {
			t.Errorf("line too long: %q", l)
		}
	}
}

func TestPrefillPlainText(t *testing.T) {
	h := newHarness(t)
	hdr := textproto.MIMEHeader{}
	hdr.Set("Date", "Mon, 2 Nov 2026 11:04:00 +0100")
	h.core.AddMessage(user1, mailapi.Content{Message: mailapi.Message{
		ID: "msg_p", ThreadID: "thr_p", MessageIDHeader: "p@mail.test", Date: "2026-11-02T10:04:00.000Z", MailboxID: "mbx_work",
		From: mailapi.Address{Name: "Carol Client", Email: "carol@client.test"}, To: []mailapi.Address{{Email: "alice@acme.test"}},
		Subject: "Offer",
	}, HTML: "<p>ignored when there is text</p>", Text: "Hi Alice,\r\n> earlier quote\r\n\r\nCarol  ", Headers: hdr,
		MailboxEmail: "alice@acme.test"})

	var in mailapi.DraftInput
	if c := h.do(user1, "POST", "/api/v1/compose/prefill", map[string]any{"mode": "reply", "messageId": "msg_p", "plainText": true}, &in); c != 200 {
		t.Fatalf("prefill: %d", c)
	}
	want := "\n\n-- \nAlice Smith\nACME\n\nOn Mon, 2 Nov 2026 at 11:04, Carol Client <carol@client.test> wrote:\n" +
		"> Hi Alice,\n> > earlier quote\n>\n> Carol\n"
	if !in.PlainText || in.HTML != "" || in.Text != want {
		t.Fatalf("plain reply: plain=%v html=%q\n got %q\nwant %q", in.PlainText, in.HTML, in.Text, want)
	}

	if c := h.do(user1, "POST", "/api/v1/compose/prefill", map[string]any{"mode": "forward", "messageId": "msg_p", "plainText": true}, &in); c != 200 {
		t.Fatalf("prefill forward: %d", c)
	}
	for _, w := range []string{"---------- Forwarded message ---------\nFrom: Carol Client <carol@client.test>\n", "Subject: Offer\n",
		"To: alice@acme.test\n\nHi Alice,\n> earlier quote\n\nCarol\n"} {
		if !strings.Contains(in.Text, w) {
			t.Errorf("plain forward missing %q:\n%s", w, in.Text)
		}
	}
	if in.HTML != "" || !strings.HasPrefix(in.Text, "\n\n-- \n") {
		t.Errorf("plain forward: %q", in.Text)
	}
	// Without plainText the answer stays HTML.
	in = mailapi.DraftInput{}
	if c := h.do(user1, "POST", "/api/v1/compose/prefill", map[string]any{"mode": "reply", "messageId": "msg_p"}, &in); c != 200 || in.HTML == "" || in.PlainText {
		t.Fatalf("rich prefill: %d %+v", c, in)
	}
}

// A device engine queues a mirrored draft through draftInputOf: plain text
// must survive the trip into its local outbox (it is then sent by the same
// prepareSend as on the Hub).
func TestDraftInputOfKeepsPlainText(t *testing.T) {
	if in := draftInputOf(mailapi.Draft{PlainText: true, Text: "x"}); !in.PlainText || in.Text != "x" {
		t.Fatalf("%+v", in)
	}
}
