package mail

import (
	"context"
	"net"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/bimi"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/phish"
	"postern/hub/internal/store"
)

// Brand logos (BIMI): a sender domain's logo is looked up once a day in the
// background and kept in mail_bimi. A message shows it (Message.brand) only
// when it passed DMARC for that domain, so forged mail never wears the logo.

const (
	brandFresh    = 24 * time.Hour
	brandRetry    = time.Hour
	brandPath     = "/api/v1/proxy/bimi"
	brandURLPrefx = "bimi:"
)

type brandRow struct {
	svg      []byte
	verified bool
	checked  time.Time
}

func (s *Service) loadBrand(ctx context.Context, domain string) (*brandRow, bool) {
	var r brandRow
	var svg []byte
	var at string
	err := s.d.Store.R.QueryRowContext(ctx, `SELECT svg, verified, checked_at FROM mail_bimi WHERE domain = ?`, domain).
		Scan(&svg, &r.verified, &at)
	if err != nil {
		return nil, false
	}
	r.svg = svg
	r.checked, _ = store.ParseTime(at)
	return &r, true
}

// addBrands sets Message.brand on the messages of a thread that passed DMARC
// for a domain with a logo; it starts lookups of domains not known yet.
func (s *Service) addBrands(ctx context.Context, userID string, rows []*msgRow, msgs []mailapi.Message) {
	exp := s.urlExpiry()
	known := map[string]*brandRow{}
	for i, m := range rows {
		if m.Outgoing || m.Draft || i >= len(msgs) {
			continue
		}
		reg := phish.Registrable(lower(m.FromEmail))
		if reg == "" || phish.Freemail(reg) {
			continue
		}
		b, seen := known[reg]
		if !seen {
			var ok bool
			b, ok = s.loadBrand(ctx, reg)
			age := time.Duration(0)
			if ok {
				age = s.nowUTC().Sub(b.checked)
			}
			if !ok || len(b.svg) > 0 && age > brandFresh || len(b.svg) == 0 && age > brandRetry {
				s.lookupBrand(reg)
			}
			if !ok || len(b.svg) == 0 {
				b = nil
			}
			known[reg] = b
		}
		if b == nil {
			continue
		}
		hdr := m.Headers
		if hdr == nil {
			hdr = s.messageHeaders(ctx, m.ID)
		}
		if !phish.DMARCPassed(textproto.MIMEHeader(canonicalHeaders(hdr)), reg) || !s.verifiedSenderOf(ctx, m, hdr, reg) {
			continue
		}
		u := s.signer.UserURL(brandURLPrefx+reg, userID, exp)
		u = brandPath + u[strings.IndexByte(u, '?'):]
		msgs[i].Brand = &mailapi.Brand{Logo: u, Verified: b.verified}
	}
}

// lookupBrand resolves a domain's BIMI logo in the background (once at a time).
func (s *Service) lookupBrand(domain string) {
	s.brandMu.Lock()
	if s.brandFlights == nil {
		s.brandFlights = map[string]bool{}
	}
	if s.brandFlights[domain] {
		s.brandMu.Unlock()
		return
	}
	s.brandFlights[domain] = true
	s.brandMu.Unlock()
	s.bgWG.Add(1)
	go func() {
		defer s.bgWG.Done()
		defer func() {
			s.brandMu.Lock()
			delete(s.brandFlights, domain)
			s.brandMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(s.background(context.Background()), time.Minute)
		defer cancel()
		l := s.brandLookup
		if l == nil {
			l = &bimi.Lookup{
				TXT:   net.DefaultResolver.LookupTXT,
				Fetch: s.proxy.FetchBytes,
				Now:   s.nowUTC,
			}
		}
		res, err := l.Resolve(ctx, domain, phish.Registrable(domain))
		if err != nil {
			s.log.Debug("brand logo lookup", "domain", domain, "err", err)
			// The network failed, not the logo: a known one stays, and the
			// next look comes in an hour instead of a day.
			if old, ok := s.loadBrand(ctx, domain); ok && len(old.svg) > 0 {
				if _, err := s.d.Store.W.ExecContext(ctx, `UPDATE mail_bimi SET checked_at = ? WHERE domain = ?`,
					store.FormatTime(s.nowUTC().Add(brandRetry-brandFresh)), domain); err != nil {
					s.log.Warn("store brand logo", "domain", domain, "err", err)
				}
				return
			}
		}
		if _, err := s.d.Store.W.ExecContext(ctx, `INSERT INTO mail_bimi(domain, svg, verified, checked_at) VALUES (?, ?, ?, ?)
			ON CONFLICT(domain) DO UPDATE SET svg = excluded.svg, verified = excluded.verified, checked_at = excluded.checked_at`,
			domain, res.SVG, b2i(res.Verified), store.FormatTime(s.nowUTC())); err != nil {
			s.log.Warn("store brand logo", "domain", domain, "err", err)
		}
	}()
}

// hBrandLogo serves GET /api/v1/proxy/bimi?url=bimi:<domain>&u=…&exp=…&sig=…
// (signed like user-bound proxy URLs; no session needed).
func (s *Service) hBrandLogo(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if _, ok := s.signer.CheckUser(q, s.now()); !ok || !strings.HasPrefix(q.Get("url"), brandURLPrefx) {
		httpx.WriteError(w, r, s.log, httpx.E(http.StatusForbidden, "forbidden", "Invalid or expired signature"))
		return
	}
	b, ok := s.loadBrand(r.Context(), strings.TrimPrefix(q.Get("url"), brandURLPrefx))
	if !ok || len(b.svg) == 0 {
		httpx.WriteError(w, r, s.log, httpx.NotFound("Logo"))
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml")
	h.Set("Content-Length", strconv.Itoa(len(b.svg)))
	h.Set("Cache-Control", "private, max-age=86400")
	h.Set("X-Content-Type-Options", "nosniff")
	// An SVG opened on its own could run script: never here.
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	h.Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(b.svg)
	}
}
