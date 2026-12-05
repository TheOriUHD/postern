package compose

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

func TestDraftCRUDAndConflict(t *testing.T) {
	h := newHarness(t)
	d := h.createDraft(user1, mailapi.DraftInput{
		IdentityID: strp("idn_work"),
		To:         []mailapi.Address{{Name: "Bob", Email: " bob@example.org "}, {Email: ""}},
		Subject:    "Hello\r\nBcc: evil@x",
		HTML:       "<p>Hi</p>",
	})
	if d.ID == "" || d.LastDeviceID != "dev_test" || d.CreatedAt == "" || d.UpdatedAt != d.CreatedAt {
		t.Fatalf("draft: %+v", d)
	}
	if len(d.To) != 1 || d.To[0].Email != "bob@example.org" || d.Subject != "Hello Bcc: evil@x" {
		t.Errorf("normalization: to=%+v subject=%q", d.To, d.Subject)
	}
	if d.Cc == nil || d.Bcc == nil || d.Attachments == nil {
		t.Error("arrays must encode as []")
	}
	if c := h.env.LastChange(t, user1, "draft", d.ID); c == nil || c.Op != "upsert" {
		t.Errorf("missing draft change: %+v", c)
	}

	// Update with the right base.
	h.clock.Advance(time.Second)
	var d2 mailapi.Draft
	in := mailapi.DraftInput{IdentityID: strp("idn_work"), To: d.To, Subject: "Hello v2", HTML: "<p>v2</p>", BaseUpdatedAt: d.UpdatedAt}
	if code := h.do(user1, "PUT", "/api/v1/drafts/"+d.ID, in, &d2); code != 200 {
		t.Fatalf("update: %d", code)
	}
	if d2.UpdatedAt == d.UpdatedAt || d2.Subject != "Hello v2" || d2.CreatedAt != d.CreatedAt {
		t.Errorf("update result: %+v", d2)
	}

	// Stale base → 409 with the current draft.
	in.BaseUpdatedAt = d.UpdatedAt
	in.Subject = "stale write"
	var conflict struct {
		Error struct {
			Code    string `json:"code"`
			Details struct {
				Draft mailapi.Draft `json:"draft"`
			} `json:"details"`
		} `json:"error"`
	}
	if code := h.do(user1, "PUT", "/api/v1/drafts/"+d.ID, in, &conflict); code != 409 {
		t.Fatalf("stale update: %d", code)
	}
	if conflict.Error.Code != "conflict" || conflict.Error.Details.Draft.Subject != "Hello v2" {
		t.Errorf("conflict body: %+v", conflict)
	}
	// Without base: last write wins.
	in.BaseUpdatedAt = ""
	if code := h.do(user1, "PUT", "/api/v1/drafts/"+d.ID, in, &d2); code != 200 || d2.Subject != "stale write" {
		t.Errorf("unconditional update: %d %q", code, d2.Subject)
	}

	// Same millisecond updates still produce increasing versions.
	// (A save of unchanged content stores nothing: TestUnchangedDraftSaveWritesNothing.)
	prev := d2.UpdatedAt
	var d3 mailapi.Draft
	in.Subject = "same millisecond"
	h.do(user1, "PUT", "/api/v1/drafts/"+d.ID, in, &d3)
	if !(d3.UpdatedAt > prev) {
		t.Errorf("updatedAt not increasing: %s then %s", prev, d3.UpdatedAt)
	}

	// Other users see nothing.
	if code := h.do(user2, "PUT", "/api/v1/drafts/"+d.ID, in, nil); code != 404 {
		t.Errorf("other user update: %d", code)
	}
	var list struct{ Drafts []mailapi.Draft }
	h.do(user2, "GET", "/api/v1/drafts", nil, &list)
	if len(list.Drafts) != 0 {
		t.Errorf("other user list: %+v", list)
	}
	h.do(user1, "GET", "/api/v1/drafts", nil, &list)
	if len(list.Drafts) != 1 {
		t.Errorf("list: %+v", list)
	}

	// Validation.
	if code := h.do(user1, "POST", "/api/v1/drafts", mailapi.DraftInput{IdentityID: strp("idn_bob")}, nil); code != 400 {
		t.Errorf("foreign identity accepted: %d", code)
	}
	if code := h.do(user1, "POST", "/api/v1/drafts", mailapi.DraftInput{AttachmentIDs: []string{"upl_nope"}}, nil); code != 400 {
		t.Errorf("unknown upload accepted: %d", code)
	}

	// Delete.
	// Deletes are idempotent (offline-first replays): another user's draft is
	// "missing" for them — 204, and nothing is deleted.
	if code := h.do(user2, "DELETE", "/api/v1/drafts/"+d.ID, nil, nil); code != 204 {
		t.Errorf("other user delete: %d", code)
	}
	if code := h.do(user1, "GET", "/api/v1/drafts", nil, nil); code != 200 || h.env.LastChange(t, user1, "draft", d.ID).Op == "delete" {
		t.Errorf("other user's delete removed the draft")
	}
	if code := h.do(user1, "DELETE", "/api/v1/drafts/"+d.ID, nil, nil); code != 204 {
		t.Errorf("delete: %d", code)
	}
	if c := h.env.LastChange(t, user1, "draft", d.ID); c == nil || c.Op != "delete" {
		t.Errorf("missing delete change: %+v", c)
	}

	// Bootstrap contributions encode empty arrays.
	ds, _ := h.svc.listDrafts(context.Background(), user1)
	b, _ := json.Marshal(ds)
	if string(b) != "[]" {
		t.Errorf("bootstrap drafts: %s", b)
	}
}

func TestUploadsSealedOwnerOnlyAndValidated(t *testing.T) {
	h := newHarness(t)
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, 64)...)

	code, up, raw := h.upload(user1, "../../photo.png", "image/png", png, true)
	if code != 200 {
		t.Fatalf("upload: %d %s", code, raw)
	}
	if up.Filename != "photo.png" || up.ContentType != "image/png" || up.Size != int64(len(png)) || up.ContentID != up.ID+"@postern" {
		t.Errorf("upload: %+v", up)
	}
	// Sealed at rest.
	onDisk, err := os.ReadFile(filepath.Join(h.env.Deps.Config.BlobDir(), "uploads", user1, up.ID))
	if err != nil || bytes.Contains(onDisk, png[8:]) {
		t.Errorf("upload not sealed (err=%v)", err)
	}

	get := func(user string) (int, []byte, http.Header) {
		req, _ := http.NewRequest("GET", h.srv.URL+"/api/v1/uploads/"+up.ID, nil)
		req.Header.Set("X-Test-User", user)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, b, res.Header
	}
	if c, b, hd := get(user1); c != 200 || !bytes.Equal(b, png) || hd.Get("Content-Type") != "image/png" {
		t.Errorf("download: %d %q", c, hd.Get("Content-Type"))
	}
	if c, _, _ := get(user2); c != 404 {
		t.Errorf("other user download: %d", c)
	}

	// Inline uploads must be images.
	if c, _, _ := h.upload(user1, "x.png", "image/png", []byte("<html><script>alert(1)</script>"), true); c != 400 {
		t.Errorf("fake inline image accepted: %d", c)
	}
	// A declared image type contradicted by the bytes is downgraded.
	c, fake, _ := h.upload(user1, "x.png", "image/png", []byte("<html><script>alert(1)</script>"), false)
	if c != 200 || fake.ContentType != "application/octet-stream" {
		t.Errorf("mismatched type: %d %+v", c, fake)
	}
	// Extension fallback and RFC-compatible names.
	_, pdf, _ := h.upload(user1, "Prüfbericht.pdf", "application/octet-stream", []byte("%PDF-1.4"), false)
	if pdf.ContentType != "application/pdf" || pdf.Filename != "Prüfbericht.pdf" || pdf.ContentID != "" {
		t.Errorf("pdf: %+v", pdf)
	}
	// Size limit (MaxUploadMB = 1 in tests).
	if c, _, _ := h.upload(user1, "big.bin", "", bytes.Repeat([]byte("x"), 1<<20+10), false); c != 413 {
		t.Errorf("oversized upload: %d", c)
	}

	// Draft references and GC.
	d := h.createDraft(user1, mailapi.DraftInput{AttachmentIDs: []string{pdf.ID, up.ID}})
	if len(d.Attachments) != 2 || d.Attachments[0].ID != pdf.ID || d.Attachments[1].ContentID == "" {
		t.Errorf("draft attachments: %+v", d.Attachments)
	}
	if c := h.do(user2, "POST", "/api/v1/drafts", mailapi.DraftInput{AttachmentIDs: []string{pdf.ID}}, nil); c != 400 {
		t.Errorf("other user's upload attached: %d", c)
	}
	h.clock.Advance(23 * time.Hour)
	if n, _ := h.svc.gcUploads(context.Background()); n != 0 {
		t.Errorf("gc too early: %d", n)
	}
	h.clock.Advance(2 * time.Hour)
	n, err := h.svc.gcUploads(context.Background())
	if err != nil || n != 1 { // only the unreferenced "fake" upload
		t.Errorf("gc: n=%d err=%v", n, err)
	}
	if c, _, _ := get(user1); c != 200 {
		t.Errorf("referenced upload collected: %d", c)
	}
	var cnt int
	h.env.Deps.Store.R.QueryRow(`SELECT count(*) FROM compose_uploads WHERE id = ?`, fake.ID).Scan(&cnt)
	if cnt != 0 {
		t.Error("unreferenced upload kept")
	}
	if _, err := os.Stat(filepath.Join(h.env.Deps.Config.BlobDir(), "uploads", user1, fake.ID)); !os.IsNotExist(err) {
		t.Errorf("blob not removed: %v", err)
	}
}

func TestTemplatesCRUD(t *testing.T) {
	h := newHarness(t)
	var tpl mailapi.Template
	if c := h.do(user1, "POST", "/api/v1/templates", map[string]any{"name": "Thanks", "shortcut": ";thx", "html": "<p>Thanks!</p>"}, &tpl); c != 200 {
		t.Fatalf("create: %d", c)
	}
	if tpl.ID == "" || tpl.Shortcut != "thx" || tpl.SortOrder != 0 {
		t.Errorf("template: %+v", tpl)
	}
	if c := h.do(user1, "POST", "/api/v1/templates", map[string]any{"name": "Dup", "shortcut": "THX", "html": "x"}, nil); c != 400 {
		t.Errorf("duplicate shortcut: %d", c)
	}
	if c := h.do(user1, "POST", "/api/v1/templates", map[string]any{"name": " ", "html": "x"}, nil); c != 400 {
		t.Errorf("empty name: %d", c)
	}
	var t2 mailapi.Template
	h.do(user1, "POST", "/api/v1/templates", map[string]any{"name": "Second", "html": "y", "subject": "Re: offer"}, &t2)
	if t2.SortOrder != 1 {
		t.Errorf("sortOrder: %d", t2.SortOrder)
	}
	var up mailapi.Template
	if c := h.do(user1, "PATCH", "/api/v1/templates/"+tpl.ID, map[string]any{"shortcut": "", "subject": "Thank you"}, &up); c != 200 {
		t.Fatalf("patch: %d", c)
	}
	if up.Shortcut != "" || up.Subject != "Thank you" || up.Name != "Thanks" || up.HTML != "<p>Thanks!</p>" {
		t.Errorf("patched: %+v", up)
	}
	if c := h.do(user2, "PATCH", "/api/v1/templates/"+tpl.ID, map[string]any{"name": "x"}, nil); c != 404 {
		t.Errorf("other user patch: %d", c)
	}
	var list struct{ Templates []mailapi.Template }
	h.do(user1, "GET", "/api/v1/templates", nil, &list)
	if len(list.Templates) != 2 || list.Templates[0].ID != tpl.ID {
		t.Errorf("list: %+v", list)
	}
	if c := h.do(user1, "DELETE", "/api/v1/templates/"+tpl.ID, nil, nil); c != 204 {
		t.Errorf("delete: %d", c)
	}
	if ch := h.env.LastChange(t, user1, "template", tpl.ID); ch == nil || ch.Op != "delete" {
		t.Errorf("template delete change: %+v", ch)
	}
}

func TestDeleteUserData(t *testing.T) {
	h := newHarness(t)
	_, up, _ := h.upload(user1, "a.txt", "text/plain", []byte("hello"), false)
	h.createDraft(user1, mailapi.DraftInput{AttachmentIDs: []string{up.ID}})
	if err := h.env.Deps.Hooks.UserDeleted(context.Background(), user1); err != nil {
		t.Fatal(err)
	}
	var n int
	h.env.Deps.Store.R.QueryRow(`SELECT (SELECT count(*) FROM compose_drafts) + (SELECT count(*) FROM compose_uploads)`).Scan(&n)
	if n != 0 {
		t.Errorf("rows left: %d", n)
	}
	if _, err := os.Stat(filepath.Join(h.env.Deps.Config.BlobDir(), "uploads", user1)); !os.IsNotExist(err) {
		t.Errorf("blobs left: %v", err)
	}
	_ = store.Now()
}

// An autosave that carries what is already stored (D-030) writes nothing and
// logs nothing: no new updatedAt, no change for the other devices.
func TestUnchangedDraftSaveWritesNothing(t *testing.T) {
	h := newHarness(t)
	in := mailapi.DraftInput{IdentityID: strp("idn_work"), To: []mailapi.Address{{Email: "bob@partner.test"}}, Subject: "Hi", HTML: "<p>Hello</p>"}
	d := h.createDraft(user1, in)
	head := func() int64 {
		_, cur, _, err := h.env.Deps.Changes.Since(context.Background(), user1, 0, 5000)
		if err != nil {
			t.Fatal(err)
		}
		return cur
	}
	before := head()
	h.clock.Advance(time.Minute)
	var same mailapi.Draft
	in.BaseUpdatedAt = d.UpdatedAt
	if c := h.do(user1, "PUT", "/api/v1/drafts/"+d.ID, in, &same); c != 200 {
		t.Fatalf("save: %d", c)
	}
	if same.UpdatedAt != d.UpdatedAt || head() != before {
		t.Fatalf("an unchanged save was written: updatedAt %s → %s, feed %d → %d", d.UpdatedAt, same.UpdatedAt, before, head())
	}
	// A real change is still stored and announced.
	in.HTML = "<p>Hello there</p>"
	var changed mailapi.Draft
	if c := h.do(user1, "PUT", "/api/v1/drafts/"+d.ID, in, &changed); c != 200 {
		t.Fatalf("save: %d", c)
	}
	if changed.UpdatedAt == d.UpdatedAt || head() == before || changed.HTML != in.HTML {
		t.Fatalf("a changed save was not stored: %+v", changed)
	}
}
