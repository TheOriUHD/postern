package clientmode

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"strconv"

	"postern/hub/internal/api"
	"postern/hub/internal/changelog"
	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/store"
	"postern/hub/internal/webui"
)

// localRoutes registers the routes the engine serves itself (after
// mail-core's): /info, /sync/*, /ws, /auth/local, /healthz and the web UI.
func (e *Engine) localRoutes(s *api.Server) {
	pub, authed := api.Public, api.Authed
	s.Handle("GET /api/v1/info", pub, e.handleInfo)
	s.Handle("GET /api/v1/auth/local", pub, e.handleAuthLocal)
	s.Handle("GET /api/v1/sync/bootstrap", authed, e.handleBootstrap)
	s.Handle("GET /api/v1/sync/changes", authed, e.handleChanges)
	// Zero-access (unlock.go): the app's account key, or the password to get it.
	s.Handle("PUT /api/v1/engine/account-key", authed, e.handleSetAccountKey)
	s.Handle("POST /api/v1/engine/unlock", authed, e.handleUnlockWithPassword)
	s.HandleHTTP("GET /api/v1/ws", pub, http.HandlerFunc(e.handleWS))
	s.HandleHTTP("GET /healthz", pub, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte("ok\n"))
	}))

	// Bootstrap keys mirrored by the engine. A key mail-core already
	// registered (e.g. while it still runs its Hub-mode contributors) is
	// overridden in handleBootstrap instead: these are Hub-owned.
	e.bootOverrides = map[string]api.BootstrapFunc{}
	contrib := map[string]api.BootstrapFunc{
		"hub": func(ctx context.Context, p *core.Principal) (any, error) { return e.localInfo(ctx), nil },
		"user": func(ctx context.Context, p *core.Principal) (any, error) {
			raw, ok := e.mirrorGet(ctx, entUser, p.UserID)
			if !ok {
				return nil, store.ErrNotFound
			}
			return raw, nil
		},
		"device": func(ctx context.Context, p *core.Principal) (any, error) {
			raw, ok := e.mirrorGet(ctx, entDevice, p.DeviceID)
			if !ok {
				return nil, store.ErrNotFound
			}
			var m map[string]json.RawMessage
			if json.Unmarshal(raw, &m) == nil {
				m["current"] = json.RawMessage("true")
				return m, nil
			}
			return raw, nil
		},
		"settings": func(ctx context.Context, p *core.Principal) (any, error) {
			return e.localSettings(ctx, p.DeviceID), nil
		},
	}
	for key, entity := range ownListKeys {
		entity := entity
		contrib[key] = func(ctx context.Context, p *core.Principal) (any, error) { return e.localList(ctx, p, entity) }
	}
	for _, key := range []string{"hub", "user", "device", "settings", "rules", "templates", "drafts", "outbox"} {
		if !tryAddBootstrap(s, key, contrib[key]) {
			e.bootOverrides[key] = contrib[key]
		}
	}

	// Web UI: catch-all, registered last.
	s.HandleHTTP("GET /", pub, webui.Handler(e.cfg, e.log))
}

// tryAddBootstrap registers fn unless key is taken (api.Server panics on
// duplicates).
func tryAddBootstrap(s *api.Server, key string, fn api.BootstrapFunc) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	s.AddBootstrap(key, fn)
	return true
}

// rootHandler routes control-plane requests to the Hub proxy and everything
// else to the local server.
func (e *Engine) rootHandler() http.Handler {
	local := e.srv.Handler()
	proxy := e.psrv.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !e.hostAllowed(r) {
			httpx.WriteError(w, r, nil, httpx.E(http.StatusMisdirectedRequest, httpx.CodeForbidden, "Unexpected Host header"))
			return
		}
		p := r.URL.Path
		if isProxied(r.Method, p) && path.Clean(p) == p {
			proxy.ServeHTTP(w, r)
			return
		}
		local.ServeHTTP(w, r)
	})
}

func (e *Engine) handleInfo(w http.ResponseWriter, r *http.Request) error {
	info := e.localInfo(r.Context())
	info["hubOnline"], _ = json.Marshal(e.hubOnline.Load())
	info["pendingChanges"], _ = json.Marshal(e.PendingChanges())
	return httpx.OK(w, info)
}

// handleBootstrap serves the local GET /api/v1/sync/bootstrap: the engine's
// mirrored keys plus mail-core's contributors, with the LOCAL cursor.
func (e *Engine) handleBootstrap(w http.ResponseWriter, r *http.Request) error {
	pr := httpx.MustPrincipal(r)
	ctx := r.Context()
	cursor, err := e.changes.Head(ctx) // head first: see platform's bootstrap
	if err != nil {
		return httpx.Internal(err)
	}
	out, err := e.srv.Bootstrap(ctx, pr)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return httpx.Unauthorized("The engine has no session yet")
		}
		return httpx.Internal(err)
	}
	for k, fn := range e.bootOverrides {
		v, err := fn(ctx, pr)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return httpx.Unauthorized("The engine has no session yet")
			}
			return httpx.Internal(err)
		}
		out[k] = v
	}
	for _, k := range localArrayKeys {
		if v, ok := out[k]; !ok || v == nil {
			out[k] = []any{}
		}
	}
	out["cursor"] = cursor
	out["serverTime"] = store.Now()
	return httpx.OK(w, out)
}

type changesPageOut struct {
	Cursor  int64              `json:"cursor"`
	Changes []changelog.Change `json:"changes"`
	HasMore bool               `json:"hasMore"`
}

// handleChanges serves the local GET /api/v1/sync/changes (same semantics as
// the Hub's: coalesced, 410 when the cursor expired).
func (e *Engine) handleChanges(w http.ResponseWriter, r *http.Request) error {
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
	changes, next, more, err := e.changes.Since(r.Context(), pr.UserID, cursor, limit)
	if errors.Is(err, changelog.ErrCursorExpired) {
		return httpx.E(http.StatusGone, httpx.CodeGone, "Your sync cursor has expired. Please re-bootstrap.")
	}
	if err != nil {
		return httpx.Internal(err)
	}
	if changes == nil {
		changes = make([]changelog.Change, 0)
	}
	return httpx.OK(w, changesPageOut{Cursor: next, Changes: changes, HasMore: more})
}
