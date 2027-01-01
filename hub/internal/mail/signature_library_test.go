package mail

import (
	"encoding/json"
	"strings"
	"testing"

	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

type sigEnv struct {
	*testEnv
	t       *testing.T
	mailbox string
}

func newSigEnv(t *testing.T) *sigEnv {
	t.Helper()
	e := newTestEnv(t)
	if _, err := e.d.Store.W.Exec(`INSERT INTO mail_mailboxes(id, user_id, email, display_name, provider, provider_label, color, status,
		sort_order, config, credentials, caps, created_at, updated_at) VALUES ('mbx_sig', ?, 'me@example.com', 'Me', 'imap', 'IMAP', '#000000',
		'connected', 0, '{}', x'00', '{}', ?, ?)`, userA, store.Now(), store.Now()); err != nil {
		t.Fatal(err)
	}
	return &sigEnv{testEnv: e, t: t, mailbox: "mbx_sig"}
}

// old writes an identity row as a Hub from before the library did.
func (e *sigEnv) old(id, email, html, list, newRef, replyRef string) {
	e.t.Helper()
	if _, err := e.d.Store.W.Exec(`INSERT INTO mail_identities(id, user_id, mailbox_id, email, name, signature_html, reply_to, is_default,
		sort_order, created_at, signatures, signature_new, signature_reply, signature_placement) VALUES (?, ?, ?, ?, '', ?, '', 0, 0, ?, ?, ?, ?, '')`,
		id, userA, e.mailbox, email, html, id, list, newRef, replyRef); err != nil {
		e.t.Fatal(err)
	}
}

func (e *sigEnv) call(method, path string, body any, want int, out any) []byte {
	e.t.Helper()
	resp, b := e.do(method, path, userA, body)
	if resp.StatusCode != want {
		e.t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			e.t.Fatalf("%s %s: %v %s", method, path, err, b)
		}
	}
	return b
}

func (e *sigEnv) library() map[string]mailapi.LibrarySignature {
	e.t.Helper()
	var out struct{ Signatures []mailapi.LibrarySignature }
	e.call("GET", "/api/v1/signatures", nil, 200, &out)
	m := map[string]mailapi.LibrarySignature{}
	for _, s := range out.Signatures {
		m[s.ID] = s
	}
	return m
}

func (e *sigEnv) identities() map[string]mailapi.Identity {
	e.t.Helper()
	var out struct{ Identities []mailapi.Identity }
	e.call("GET", "/api/v1/identities", nil, 200, &out)
	m := map[string]mailapi.Identity{}
	for _, i := range out.Identities {
		m[i.ID] = i
	}
	return m
}

func TestSignatureLibraryMigration(t *testing.T) {
	e := newSigEnv(t)
	// The single signature from before several ones, the same on two addresses.
	e.old("idn_a", "a@example.com", "<p>Ana, ACME</p>", "", "", "")
	e.old("idn_b", "b@example.com", "<p>Ana, ACME</p>", "", "", "")
	// The same id with other content, an equal one under another id, an empty one.
	e.old("idn_c", "c@example.com", "", `[{"id":"sig_main","name":"Signature","html":"<p>Cee</p>"},`+
		`{"id":"sig_x","name":"Long","html":"<p>Ana, ACME</p>"},{"id":"sig_e","name":"Empty","html":""}]`, "sig_main", "sig_x")
	// An address with two equal ones of its own keeps both; a broken list is no list.
	e.old("idn_d", "d@example.com", "", `[{"id":"sig_d1","name":"One","html":"<p>Dee</p>"},{"id":"sig_d2","name":"Two","html":"<p>Dee</p>"}]`, "sig_d2", "")
	e.old("idn_f", "f@example.com", "<p>Eff</p>", "{broken", "", "")
	e.old("idn_g", "g@example.com", "", "[]", "", "")

	lib := e.library()
	ids := e.identities()
	a, b, c, d, f, g := ids["idn_a"], ids["idn_b"], ids["idn_c"], ids["idn_d"], ids["idn_f"], ids["idn_g"]
	if a.SignatureNewID != "sig_main" || b.SignatureNewID != "sig_main" || b.SignatureReplyID != "sig_main" || a.SignatureHTML != "<p>Ana, ACME</p>" {
		t.Fatalf("equal signatures: %+v %+v", a, b)
	}
	if c.SignatureNewID == "sig_main" || c.SignatureNewID == "" || c.SignatureHTML != "<p>Cee</p>" || c.SignatureReplyID != "sig_main" ||
		c.SignatureReplyHTML != "<p>Ana, ACME</p>" || len(c.Signatures) != 3 {
		t.Fatalf("clash: %+v", c)
	}
	if got := lib[c.SignatureNewID].Name; got != "Signature (c@example.com)" {
		t.Fatalf("duplicate name: %q", got)
	}
	if len(d.Signatures) != 2 || d.SignatureNewID != "sig_d2" || d.SignatureHTML != "<p>Dee</p>" || d.SignatureReplyID != "" {
		t.Fatalf("own duplicates: %+v", d)
	}
	if f.SignatureHTML != "<p>Eff</p>" || len(g.Signatures) != 0 || g.SignatureNewID != "" {
		t.Fatalf("broken and empty: %+v %+v", f, g)
	}
	if len(lib) != 6 { // Ana, Cee, Empty, One, Two, Eff
		t.Fatalf("library: %+v", lib)
	}

	// A second run changes nothing.
	before, _ := json.Marshal([]any{e.library(), e.identities()})
	var seq, seq2 int
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM change_log WHERE user_id = ?`, userA).Scan(&seq)
	if err := e.s.adoptAllSignatures(e.ctx); err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal([]any{e.library(), e.identities()})
	_ = e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM change_log WHERE user_id = ?`, userA).Scan(&seq2)
	if string(before) != string(after) || seq != seq2 {
		t.Fatalf("second run: %d %d\n%s\n%s", seq, seq2, before, after)
	}

	// An address that shows up unmigrated later (a restored row) joins the entry.
	e.old("idn_h", "h@example.com", "<p>Eff</p>", "", "", "")
	if got := e.identities()["idn_h"]; got.SignatureNewID != f.SignatureNewID {
		t.Fatalf("later row: %+v", got)
	}
}

func TestSignatureLibraryRoutesAndOldClients(t *testing.T) {
	e := newSigEnv(t)
	e.old("idn_a", "a@example.com", "", "[]", "", "")
	e.old("idn_b", "b@example.com", "", "[]", "", "")

	var sg mailapi.LibrarySignature
	e.call("POST", "/api/v1/signatures", map[string]any{"name": " Company ", "html": `<p>ACME</p><script>x()</script>`}, 200, &sg)
	if sg.Name != "Company" || strings.Contains(sg.HTML, "script") || !strings.HasPrefix(sg.ID, "sig_") {
		t.Fatalf("create: %+v", sg)
	}
	var again mailapi.LibrarySignature
	e.call("POST", "/api/v1/signatures", map[string]any{"id": sg.ID, "name": "Other"}, 200, &again)
	if again.Name != "Company" {
		t.Fatalf("repeated create: %+v", again)
	}
	e.call("POST", "/api/v1/signatures", map[string]any{"id": "Not an id"}, 400, nil)
	e.call("PATCH", "/api/v1/signatures/sig_nope", map[string]any{"name": "x"}, 404, nil)

	// Two addresses use it; editing it changes both.
	for _, id := range []string{"idn_a", "idn_b"} {
		e.call("PATCH", "/api/v1/identities/"+id, map[string]any{"signatureNewId": sg.ID, "signatureReplyId": sg.ID}, 200, nil)
	}
	e.call("PATCH", "/api/v1/signatures/"+sg.ID, map[string]any{"html": "<p>ACME GmbH</p>"}, 200, nil)
	for _, i := range e.identities() {
		if !strings.Contains(i.SignatureHTML, "<p>ACME GmbH</p>") || !strings.Contains(i.SignatureReplyHTML, "<p>ACME GmbH</p>") {
			t.Fatalf("edit everywhere: %+v", i)
		}
	}
	// None for new mail keeps it among the address's signatures.
	var a mailapi.Identity
	e.call("PATCH", "/api/v1/identities/idn_a", map[string]any{"signatureNewId": ""}, 200, &a)
	if a.SignatureHTML != "" || len(a.Signatures) != 1 {
		t.Fatalf("none: %+v", a)
	}

	// An older client: edits one, adds one, leaves one out.
	e.call("PATCH", "/api/v1/identities/idn_a", map[string]any{"signatures": []map[string]any{
		{"id": sg.ID, "name": "Company", "html": "<p>ACME AG</p>"}, {"id": "sig_mine", "name": "Company", "html": "<p>Mine</p>"}},
		"signatureNewId": "sig_mine", "signatureReplyId": sg.ID}, 200, &a)
	lib := e.library()
	if !strings.Contains(lib[sg.ID].HTML, "<p>ACME AG</p>") || lib["sig_mine"].Name != "Company (a@example.com)" || !strings.Contains(e.identities()["idn_b"].SignatureHTML, "<p>ACME AG</p>") {
		t.Fatalf("old write: %+v", lib)
	}
	e.call("PATCH", "/api/v1/identities/idn_a", map[string]any{"signatures": []map[string]any{}, "signatureNewId": "", "signatureReplyId": ""}, 200, &a)
	if len(a.Signatures) != 0 || len(e.library()) != 2 || e.identities()["idn_b"].SignatureNewID != sg.ID {
		t.Fatalf("left out: %+v %+v", a, e.library())
	}
	// The oldest clients: signatureHtml edits the new-mail entry, "" unassigns.
	var b mailapi.Identity
	e.call("PATCH", "/api/v1/identities/idn_b", map[string]any{"signatureHtml": "<p>Old app</p>"}, 200, &b)
	if b.SignatureNewID != sg.ID || !strings.Contains(e.library()[sg.ID].HTML, "<p>Old app</p>") {
		t.Fatalf("legacy edit: %+v", b)
	}
	e.call("PATCH", "/api/v1/identities/idn_b", map[string]any{"signatureHtml": ""}, 200, &b)
	if b.SignatureNewID != "" || b.SignatureReplyID != "" || !strings.Contains(e.library()[sg.ID].HTML, "<p>Old app</p>") {
		t.Fatalf("legacy clear: %+v", b)
	}
	// A new address's first "sig_main" is not another one's.
	e.call("PATCH", "/api/v1/identities/idn_a", map[string]any{"signatureHtml": "<p>A</p>"}, 200, &a)
	e.call("PATCH", "/api/v1/identities/idn_b", map[string]any{"signatures": []map[string]any{{"id": "sig_main", "name": "Signature", "html": "<p>B</p>"}},
		"signatureNewId": "sig_main", "signatureReplyId": "sig_main"}, 200, &b)
	if a.SignatureNewID != "sig_main" || b.SignatureNewID == "sig_main" || !strings.Contains(b.SignatureHTML, "<p>B</p>") || !strings.Contains(e.library()["sig_main"].HTML, "<p>A</p>") {
		t.Fatalf("sig_main: %+v %+v", a, b)
	}

	// Delete: gone and unassigned everywhere; twice is fine.
	e.call("DELETE", "/api/v1/signatures/sig_main", nil, 204, nil)
	e.call("DELETE", "/api/v1/signatures/sig_main", nil, 204, nil)
	if got := e.identities()["idn_a"]; got.SignatureNewID != "" || got.SignatureHTML != "" || len(got.Signatures) != 0 {
		t.Fatalf("delete: %+v", got)
	}

	// Another person sees none of it.
	resp, body := e.do("GET", "/api/v1/signatures", userB, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"signatures":[]`) {
		t.Fatalf("other user: %s", body)
	}

	// The limit.
	for n := len(e.library()); n < maxLibrarySignatures; n++ {
		e.call("POST", "/api/v1/signatures", map[string]any{"name": "x"}, 200, nil)
	}
	e.call("POST", "/api/v1/signatures", map[string]any{"name": "one too many"}, 400, nil)
}

// The library lives in mail.db (encrypted and backed up with the addresses)
// and goes with the account.
func TestSignatureLibraryGoesWithTheAccount(t *testing.T) {
	e := newSigEnv(t)
	e.call("POST", "/api/v1/signatures", map[string]any{"name": "x", "html": "<p>x</p>"}, 200, nil)
	var n int
	if err := e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM pragma_table_list WHERE schema = 'mail' AND name = 'mail_signature_library'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("not in mail.db: %d %v", n, err)
	}
	if err := e.s.deleteUser(e.ctx, userA); err != nil {
		t.Fatal(err)
	}
	if err := e.d.Store.R.QueryRow(`SELECT COUNT(*) FROM mail_signature_library`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("left behind: %d %v", n, err)
	}
}
