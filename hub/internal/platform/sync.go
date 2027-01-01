package platform

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"postern/hub/internal/api"
	"postern/hub/internal/changelog"
	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
)

type requestKey struct{}

// withRequest stores the HTTP request in ctx so bootstrap contributors that
// depend on it (HubInfo: base URL, passkey availability) can reach it.
func withRequest(ctx context.Context, r *http.Request) context.Context {
	return context.WithValue(ctx, requestKey{}, r)
}

func requestFrom(ctx context.Context) *http.Request {
	r, _ := ctx.Value(requestKey{}).(*http.Request)
	return r
}

// bootstrapArrays are the protocol Bootstrap array keys owned by other
// subsystems; missing ones are sent as [] so clients always get the full shape.
var bootstrapArrays = []string{
	"mailboxes", "folders", "identities", "signatures", "spaces", "tags", "rules", "splits", "templates", "drafts", "outbox",
}

func fillBootstrapArrays(m map[string]any) {
	for _, k := range bootstrapArrays {
		if _, ok := m[k]; !ok {
			m[k] = []any{}
		}
	}
}

func (p *Platform) registerBootstrap(s *api.Server) {
	s.AddBootstrap("hub", func(ctx context.Context, pr *core.Principal) (any, error) {
		return p.hubInfo(ctx, requestFrom(ctx))
	})
	s.AddBootstrap("user", func(ctx context.Context, pr *core.Principal) (any, error) {
		u, err := getUser(ctx, p.d.Store.R, pr.UserID)
		if err != nil {
			return nil, err
		}
		return userJSON(ctx, p.d.Store.R, u)
	})
	s.AddBootstrap("device", func(ctx context.Context, pr *core.Principal) (any, error) {
		d, err := getDevice(ctx, p.d.Store.R, pr.UserID, pr.DeviceID)
		if err != nil {
			return nil, err
		}
		return d.json(pr.DeviceID), nil
	})
	s.AddBootstrap("settings", func(ctx context.Context, pr *core.Principal) (any, error) {
		return p.settingsFor(ctx, pr.UserID, pr.DeviceID)
	})
}

func (p *Platform) handleBootstrap(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := withRequest(r.Context(), r)
	// Head first: anything committed while the snapshot is assembled will be
	// delivered again by /sync/changes.
	cursor, err := p.d.Changes.Head(ctx)
	if err != nil {
		return internal(err)
	}
	out, err := p.srv.Bootstrap(ctx, pr)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errSessionExpired
		}
		return internal(err)
	}
	fillBootstrapArrays(out)
	out["cursor"] = cursor
	out["serverTime"] = store.Now()
	p.refreshCookie(w, r, pr)
	return httpx.OK(w, out)
}

// ChangesPage is the protocol ChangesPage.
type ChangesPage struct {
	Cursor  int64              `json:"cursor"`
	Changes []changelog.Change `json:"changes"`
	HasMore bool               `json:"hasMore"`
}

func (p *Platform) handleChanges(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	q := r.URL.Query()
	cursor, err := strconv.ParseInt(q.Get("cursor"), 10, 64)
	if err != nil || cursor < 0 {
		return httpx.BadRequest("cursor must be a non-negative integer (from /sync/bootstrap)")
	}
	limit := 1000
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return httpx.BadRequest("limit must be a positive integer")
		}
		limit = min(n, 5000)
	}
	changes, next, more, err := p.d.Changes.Since(r.Context(), pr.UserID, cursor, limit)
	if errors.Is(err, changelog.ErrCursorExpired) {
		return httpx.E(http.StatusGone, httpx.CodeGone, "Your sync cursor has expired. Please re-bootstrap.")
	}
	if err != nil {
		return internal(err)
	}
	if changes == nil {
		changes = make([]changelog.Change, 0)
	}
	return httpx.OK(w, ChangesPage{Cursor: next, Changes: changes, HasMore: more})
}
