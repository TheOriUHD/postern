package plus

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/encoding/charmap"
)

// Invoice is one row of GET /api/billing/invoices.
type Invoice struct {
	ID          string `json:"id"`
	Number      string `json:"number"`
	IssuedAt    string `json:"issuedAt"`
	PeriodStart string `json:"periodStart"`
	PeriodEnd   string `json:"periodEnd"`
	Description string `json:"description"`
	Subtotal    int    `json:"subtotal"`
	Discount    int    `json:"discount"`
	Total       int    `json:"total"`
	Tax         int    `json:"tax"`
	Currency    string `json:"currency"`
	Status      string `json:"status"`
	HTMLURL     string `json:"htmlUrl"`
	PDFURL      string `json:"pdfUrl"`

	billName, billEmail string
}

const invoiceCols = `id, number, issued_at, COALESCE(period_start, ''), COALESCE(period_end, ''), description, subtotal, discount, total, tax, currency, status, bill_name, bill_email`

func scanInvoice(sc rowScanner) (*Invoice, error) {
	var i Invoice
	if err := sc.Scan(&i.ID, &i.Number, &i.IssuedAt, &i.PeriodStart, &i.PeriodEnd, &i.Description, &i.Subtotal, &i.Discount, &i.Total, &i.Tax,
		&i.Currency, &i.Status, &i.billName, &i.billEmail); err != nil {
		return nil, err
	}
	i.HTMLURL = "/api/billing/invoices/" + i.ID + ".html"
	i.PDFURL = "/api/billing/invoices/" + i.ID + ".pdf"
	return &i, nil
}

func (s *Service) invoicesFor(ctx context.Context, accountID string) ([]Invoice, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+invoiceCols+` FROM invoices WHERE account_id = ? ORDER BY issued_at DESC`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Invoice{}
	for rows.Next() {
		i, err := scanInvoice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *i)
	}
	return out, rows.Err()
}

// nextInvoiceNumber is PP-<year>-<6 digits>, without gaps.
func nextInvoiceNumber(ctx context.Context, tx *sql.Tx, year int) (string, error) {
	key := "invoice-seq:" + strconv.Itoa(year)
	var v string
	err := tx.QueryRowContext(ctx, `SELECT value FROM kv WHERE key = ?`, key).Scan(&v)
	if err != nil && err != sql.ErrNoRows {
		return "", err
	}
	n, _ := strconv.Atoi(v)
	n++
	if _, err := tx.ExecContext(ctx, `INSERT INTO kv(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, strconv.Itoa(n)); err != nil {
		return "", err
	}
	return fmt.Sprintf("PP-%d-%06d", year, n), nil
}

func (s *Service) recordInvoice(ctx context.Context, sub *subscription, inv *EventInvoice, evType string) error {
	owner, err := scanAccount(s.db.QueryRowContext(ctx, `SELECT `+accountCols+` FROM accounts WHERE id = ?`, sub.AccountID))
	if err != nil {
		return err
	}
	status := map[string]string{"invoice.paid": "paid", "invoice.payment_failed": "failed", "refund.created": "refunded"}[evType]
	now := s.now()
	var id string
	err = s.db.tx(ctx, func(tx *sql.Tx) error {
		var cur string
		err := tx.QueryRowContext(ctx, `SELECT id, status FROM invoices WHERE provider_invoice_id = ?`, inv.ID).Scan(&id, &cur)
		if err == nil {
			_, err = tx.ExecContext(ctx, `UPDATE invoices SET status = ? WHERE id = ?`, status, id)
			return err
		}
		if err != sql.ErrNoRows {
			return err
		}
		num, err := nextInvoiceNumber(ctx, tx, now.UTC().Year())
		if err != nil {
			return err
		}
		id = newID("inv")
		_, err = tx.ExecContext(ctx, `INSERT INTO invoices(id, account_id, subscription_id, number, provider_invoice_id, description, period_start, period_end,
			subtotal, discount, tax, total, currency, status, bill_name, bill_email, issued_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, owner.ID, sub.ID, num, inv.ID, inv.Description, nullStr(inv.PeriodStart), nullStr(inv.PeriodEnd), inv.Subtotal, inv.Discount, inv.Tax,
			inv.Total, inv.Currency, status, owner.Name, owner.Email, ts(now))
		return err
	})
	if err != nil {
		return err
	}
	if status == "paid" && !owner.ClosedAt.Valid {
		i, err := scanInvoice(s.db.QueryRowContext(ctx, `SELECT `+invoiceCols+` FROM invoices WHERE id = ?`, id))
		if err == nil {
			s.sendBilling(ctx, owner, "invoice", map[string]string{"Number": i.Number, "Amount": money(i.Total, i.Currency, owner.Lang),
				"Link": s.cfg.URL + "/billing"})
		}
	}
	return nil
}

func (s *Service) hInvoices(w http.ResponseWriter, r *http.Request, p *principal) error {
	list, err := s.invoicesFor(r.Context(), p.acct.ID)
	if err != nil {
		return err
	}
	return ok(w, list)
}

func (s *Service) hInvoiceFile(w http.ResponseWriter, r *http.Request, p *principal) error {
	name := r.PathValue("file")
	id, ext, _ := strings.Cut(name, ".")
	i, err := scanInvoice(s.db.QueryRowContext(r.Context(), `SELECT `+invoiceCols+` FROM invoices WHERE id = ? AND account_id = ?`, id, p.acct.ID))
	if err != nil {
		return apiErr(404, "not_found", "That invoice doesn't exist.")
	}
	lang := p.acct.Lang
	switch ext {
	case "html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'self'")
		return invoiceHTML.Execute(w, s.invoiceView(i, lang))
	case "pdf":
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="`+i.Number+`.pdf"`)
		_, err := w.Write(invoicePDF(s.invoiceView(i, lang)))
		return err
	}
	return apiErr(404, "not_found", "Not found")
}

type invoiceLine struct{ Label, Value string }

type invoiceViewData struct {
	Lang, Title, Number, Issued, BillTo, Email, Description, Period, Status, Note string
	Lines                                                                         []invoiceLine
	Seller                                                                        []string
}

func money(cents int, currency, lang string) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	sym := currency + " "
	if currency == "EUR" {
		sym = "€"
	}
	if lang == "de" {
		return fmt.Sprintf("%s%d,%02d %s", sign, cents/100, cents%100, strings.TrimSpace(sym))
	}
	return fmt.Sprintf("%s%s%d.%02d", sign, sym, cents/100, cents%100)
}

func dateIn(s, lang string) string {
	t := parseTS(s)
	if t.IsZero() {
		return ""
	}
	if lang == "de" {
		return t.Format("02.01.2006")
	}
	return t.Format("2 January 2006")
}

func (s *Service) invoiceView(i *Invoice, lang string) invoiceViewData {
	de := lang == "de"
	tr := func(en, ge string) string {
		if de {
			return ge
		}
		return en
	}
	v := invoiceViewData{Lang: lang, Title: tr("Invoice", "Rechnung"), Number: i.Number, Issued: dateIn(i.IssuedAt, lang),
		BillTo: i.billName, Email: i.billEmail, Description: i.Description}
	if i.PeriodStart != "" {
		v.Period = dateIn(i.PeriodStart, lang) + " – " + dateIn(i.PeriodEnd, lang)
	}
	v.Status = map[string]string{"paid": tr("Paid", "Bezahlt"), "failed": tr("Payment failed", "Zahlung fehlgeschlagen"),
		"refunded": tr("Refunded", "Erstattet"), "open": tr("Open", "Offen")}[i.Status]
	v.Lines = []invoiceLine{{tr("Subtotal", "Zwischensumme"), money(i.Subtotal, i.Currency, lang)}}
	if i.Discount > 0 {
		v.Lines = append(v.Lines, invoiceLine{tr("Discount", "Rabatt"), money(-i.Discount, i.Currency, lang)})
	}
	v.Lines = append(v.Lines, invoiceLine{tr("Total (VAT included)", "Gesamt (inkl. MwSt.)"), money(i.Total, i.Currency, lang)})
	if i.Tax > 0 {
		v.Lines = append(v.Lines, invoiceLine{tr("of which VAT", "darin enthaltene MwSt."), money(i.Tax, i.Currency, lang)})
	}
	v.Seller = []string{"Postern+", "plus@posternmail.app"}
	if s.cfg.Billing == "fake" {
		v.Note = tr("Test invoice from the test payment provider. No money was charged.",
			"Testrechnung des Test-Zahlungsanbieters. Es wurde kein Geld abgebucht.")
	}
	return v
}

var invoiceHTML = template.Must(template.New("inv").Parse(`<!doctype html><html lang="{{.Lang}}"><meta charset="utf-8">
<title>{{.Title}} {{.Number}}</title>
<style>
body{font:14px/1.5 -apple-system,"Segoe UI",system-ui,sans-serif;color:#1c1c1e;max-width:44rem;margin:2.5rem auto;padding:0 1.5rem}
h1{font-size:1.6rem;margin:0 0 .25rem}.plus{color:#B38600}.muted{color:#6b6b70}
.top{display:flex;justify-content:space-between;gap:2rem;margin-bottom:2rem}
table{width:100%;border-collapse:collapse;margin-top:1.5rem}td{padding:.45rem 0;border-bottom:1px solid #e4e4e7}
td.r{text-align:right;font-variant-numeric:tabular-nums}tr.total td{font-weight:600}
.note{margin-top:2rem;padding:.75rem 1rem;background:#fff8db;border-radius:8px}
@media print{body{margin:0}.note{background:none;border:1px solid #ccc}}
</style>
<div class="top"><div><h1>Postern<span class="plus">+</span></h1>{{range .Seller}}<div class="muted">{{.}}</div>{{end}}</div>
<div style="text-align:right"><h1>{{.Title}}</h1><div>{{.Number}}</div><div class="muted">{{.Issued}}</div><div>{{.Status}}</div></div></div>
<div><strong>{{.BillTo}}</strong><div class="muted">{{.Email}}</div></div>
<table><tr><td>{{.Description}}{{if .Period}}<div class="muted">{{.Period}}</div>{{end}}</td><td></td></tr>
{{range $i, $l := .Lines}}<tr{{if eq $l.Label "Total (VAT included)" "Gesamt (inkl. MwSt.)"}} class="total"{{end}}><td>{{$l.Label}}</td><td class="r">{{$l.Value}}</td></tr>{{end}}
</table>
{{if .Note}}<p class="note">{{.Note}}</p>{{end}}
</html>`))

// ─── a small PDF writer (one page, Helvetica, WinAnsi) ───

func pdfText(s string) string {
	b, err := charmap.Windows1252.NewEncoder().String(s)
	if err != nil {
		var sb strings.Builder
		for _, r := range s {
			if e, err := charmap.Windows1252.NewEncoder().String(string(r)); err == nil {
				sb.WriteString(e)
			} else {
				sb.WriteByte('?')
			}
		}
		b = sb.String()
	}
	r := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`)
	return r.Replace(b)
}

func invoicePDF(v invoiceViewData) []byte {
	var c bytes.Buffer
	text := func(font string, size float64, x, y float64, s string) {
		fmt.Fprintf(&c, "BT /%s %.1f Tf %.1f %.1f Td (%s) Tj ET\n", font, size, x, y, pdfText(s))
	}
	right := func(font string, size float64, xr, y float64, s string) {
		// Helvetica averages ~0.52 em per character; good enough to right-align figures.
		w := float64(len([]rune(s))) * size * 0.52
		text(font, size, xr-w, y, s)
	}
	line := func(y float64) { fmt.Fprintf(&c, "0.85 G 0.6 w 56 %.1f m 539 %.1f l S 0 G\n", y, y) }
	text("F2", 22, 56, 770, "Postern")
	fmt.Fprintf(&c, "0.702 0.525 0 rg\n")
	text("F2", 22, 136, 770, "+")
	fmt.Fprintf(&c, "0 g\n")
	y := 750.0
	for _, l := range v.Seller {
		text("F1", 10, 56, y, l)
		y -= 14
	}
	right("F2", 18, 539, 770, v.Title)
	right("F1", 10, 539, 752, v.Number)
	right("F1", 10, 539, 738, v.Issued)
	right("F1", 10, 539, 724, v.Status)
	text("F2", 11, 56, 680, v.BillTo)
	text("F1", 10, 56, 665, v.Email)
	y = 620
	line(y + 14)
	text("F1", 11, 56, y, v.Description)
	if v.Period != "" {
		y -= 14
		text("F1", 9, 56, y, v.Period)
	}
	y -= 12
	line(y)
	for _, l := range v.Lines {
		y -= 20
		font := "F1"
		if strings.HasPrefix(l.Label, "Total") || strings.HasPrefix(l.Label, "Gesamt") {
			font = "F2"
		}
		text(font, 11, 56, y, l.Label)
		right(font, 11, 539, y, l.Value)
		line(y - 6)
	}
	if v.Note != "" {
		text("F1", 9, 56, y-40, v.Note)
	}
	content := c.Bytes()
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R /F2 5 0 R >> >> /Contents 6 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		fmt.Sprintf("<< /Title (%s) /Producer (Postern+) /CreationDate (D:%s) >>", pdfText(v.Title+" "+v.Number), time.Now().UTC().Format("20060102150405Z")),
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, len(objs), xref)
	return out.Bytes()
}
