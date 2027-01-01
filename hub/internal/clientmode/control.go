package clientmode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"postern/hub/internal/changelog"
	"postern/hub/internal/core"
	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/mail/rulematch"
	"postern/hub/internal/store"
)

// Control-plane requests (DIRECT-MODE.md §3, §11.1). With the Hub reachable
// and nothing queued they are proxied as before (the Hub's answer is
// authoritative). Otherwise writes are applied locally (optimistically:
// mirror + mail-core, re-emitted into the local feed), queued in
// client_outbox for replay, and answered in the Hub's response shape; list
// reads are served from the mirror. Hub-only routes answer 503 provider_error.

// ctlRoute is a classified control-plane request.
type ctlRoute struct {
	kind   string // list | create | update | delete | settings | marks | senders | send | cancel | sendNow | session
	entity string // identity, space, tag, split, rule, template, draft, outbox, settings, marks, senders, mailbox, folderPref
	id     string
}

// collection paths → entity.
var collections = map[string]string{
	"identities": "identity", "signatures": entSignature, "spaces": "space", "tags": "tag", "splits": "split",
	"rules": entRule, "templates": entTemplate, "drafts": entDraft,
}

// ctlEntity describes a write-behind entity.
type ctlEntity struct {
	prefix   string   // id prefix
	listKey  string   // bootstrap key / list response key
	mail     bool     // owned by mail-core (applied through mailapi.Mirror)
	keys     []string // input fields copied into the entity
	required []string
}

var ctlEntities = map[string]ctlEntity{
	"identity": {prefix: ids.Identity, listKey: "identities", mail: true, required: []string{"mailboxId", "email"},
		keys: []string{"mailboxId", "email", "name", "signatureHtml", "replyTo", "isDefault", "sortOrder", "composeFont", "composeFontSize",
			"signatures", "signatureNewId", "signatureReplyId", "signaturePlacement"}},
	entSignature: {prefix: "sig", listKey: "signatures", mail: true, required: []string{"name"}, keys: []string{"name", "html", "sortOrder"}},
	"space": {prefix: ids.Space, listKey: "spaces", mail: true, required: []string{"name"},
		keys: []string{"name", "color", "icon", "mailboxIds", "sortOrder"}},
	"tag":   {prefix: ids.Tag, listKey: "tags", mail: true, required: []string{"name"}, keys: []string{"name", "color", "sortOrder"}},
	"split": {prefix: ids.Split, listKey: "splits", mail: true, required: []string{"name", "query"}, keys: []string{"name", "query", "enabled", "sortOrder", "placement"}},
	entRule: {prefix: ids.Rule, listKey: "rules", required: []string{"name"},
		keys: []string{"name", "enabled", "query", "mailboxIds", "conditions", "exceptions", "match", "mode", "actions", "steps",
			"stopProcessing", "sortOrder", "trigger", "intervalMinutes", "folderIds", "quickStep"}},
	entTemplate: {prefix: ids.Template, listKey: "templates", required: []string{"name"}, keys: []string{"name", "shortcut", "subject", "html", "sortOrder"}},
	entDraft:    {prefix: ids.Draft, listKey: "drafts"},
}

func classify(method, p string) (ctlRoute, bool) {
	const prefix = "/api/v1/"
	if !strings.HasPrefix(p, prefix) {
		return ctlRoute{}, false
	}
	segs := strings.Split(strings.TrimSuffix(p[len(prefix):], "/"), "/")
	n := len(segs)
	get := method == http.MethodGet || method == http.MethodHead
	if ent, ok := collections[segs[0]]; ok {
		switch {
		case n == 1 && get:
			return ctlRoute{kind: "list", entity: ent}, true
		case n == 1 && method == http.MethodPost:
			return ctlRoute{kind: "create", entity: ent}, true
		case n == 2 && (method == http.MethodPatch || (ent == entDraft && method == http.MethodPut)):
			if ent == entDraft && method == http.MethodPatch {
				return ctlRoute{}, false
			}
			return ctlRoute{kind: "update", entity: ent, id: segs[1]}, true
		case n == 2 && method == http.MethodDelete:
			return ctlRoute{kind: "delete", entity: ent, id: segs[1]}, true
		case n == 3 && ent == entDraft && segs[2] == "send" && method == http.MethodPost:
			return ctlRoute{kind: "send", entity: ent, id: segs[1]}, true
		}
		return ctlRoute{}, false
	}
	switch segs[0] {
	case "outbox":
		switch {
		case n == 1 && get:
			return ctlRoute{kind: "list", entity: entOutbox}, true
		case n == 3 && method == http.MethodPost && segs[2] == "cancel":
			return ctlRoute{kind: "cancel", entity: entOutbox, id: segs[1]}, true
		case n == 3 && method == http.MethodPost && segs[2] == "send-now":
			return ctlRoute{kind: "sendNow", entity: entOutbox, id: segs[1]}, true
		}
	case "settings":
		if n == 1 && get {
			return ctlRoute{kind: "list", entity: entSettings}, true
		}
		if n == 1 && method == http.MethodPatch {
			return ctlRoute{kind: "settings", entity: entSettings}, true
		}
	case "marks", "senders":
		if n == 1 && get {
			return ctlRoute{kind: "list", entity: segs[0]}, true
		}
		if n == 1 && method == http.MethodPost {
			return ctlRoute{kind: segs[0], entity: segs[0]}, true
		}
	case "mailboxes":
		switch {
		case n == 1 && method == http.MethodPost:
			return ctlRoute{kind: "addMailbox", entity: "mailbox"}, true
		case n == 2 && segs[1] == "discover" && method == http.MethodPost:
			return ctlRoute{kind: "discover", entity: "mailbox"}, true
		case n == 2 && method == http.MethodPatch:
			return ctlRoute{kind: "update", entity: "mailbox", id: segs[1]}, true
		case n == 2 && method == http.MethodDelete:
			return ctlRoute{kind: "delete", entity: "mailbox", id: segs[1]}, true
		case n == 3 && segs[2] == "credentials" && method == http.MethodPut:
			return ctlRoute{kind: "credentials", entity: "mailbox", id: segs[1]}, true
		case n == 4 && segs[1] == "oauth" && segs[2] == "device" && segs[3] == "start" && method == http.MethodPost:
			return ctlRoute{kind: "deviceStart", entity: "mailbox"}, true
		case n == 4 && segs[1] == "oauth" && segs[2] == "device" && get:
			return ctlRoute{kind: "deviceStatus", entity: "mailbox", id: segs[3]}, true
		}
	case "folders":
		if n == 2 && method == http.MethodPatch {
			return ctlRoute{kind: "update", entity: "folderPref", id: segs[1]}, true
		}
	case "auth":
		if n == 2 && segs[1] == "session" && get {
			return ctlRoute{kind: "session"}, true
		}
	}
	return ctlRoute{}, false
}

// writes are applied locally while the Hub is away.
func (r ctlRoute) write() bool {
	switch r.kind {
	case "create", "update", "delete", "settings", "marks", "senders":
		return true
	}
	return false
}

type fallbackKey struct{}

// serveControl handles every request that isProxied.
func (e *Engine) serveControl(w http.ResponseWriter, r *http.Request) {
	if err := e.withPasswordProof(r); err != nil {
		httpx.WriteError(w, r, e.log, err)
		return
	}
	rt, ok := classify(r.Method, r.URL.Path)
	if !ok {
		e.proxy.ServeHTTP(w, r)
		return
	}
	run := func(h func(http.ResponseWriter, *http.Request, ctlRoute, []byte) error, body []byte) {
		if err := h(w, r, rt, body); err != nil {
			httpx.WriteError(w, r, e.log, err)
		}
	}
	ctx := r.Context()
	p := httpx.MustPrincipal(r)
	// Always local: sending from the device, its own outbox items, the
	// drafts list (locally queued drafts are hidden), device sign-in flows.
	switch rt.kind {
	case "send":
		body, err := readBody(r)
		if err != nil {
			httpx.WriteError(w, r, e.log, err)
			return
		}
		run(e.handleSend, body)
		return
	case "cancel", "sendNow":
		if e.mail.Compose().LocalItem(ctx, p.UserID, rt.id) {
			run(e.handleLocalOutboxAction, nil)
			return
		}
	case "list":
		if rt.entity == entOutbox || rt.entity == entDraft {
			run(e.serveList, nil)
			return
		}
	case "deviceStatus":
		if e.localFlow(rt.id) != nil {
			run(e.handleDeviceStatus, nil)
			return
		}
	}
	offline := e.writeBehindNow()
	switch {
	case rt.kind == "session":
		if !e.hubOnline.Load() {
			run(e.serveSession, nil)
			return
		}
		e.proxyOr(w, r, nil, func(w http.ResponseWriter, r *http.Request) { run(e.serveSession, nil) })
		return
	case rt.kind == "list":
		if offline {
			run(e.serveList, nil)
			return
		}
		e.proxyOr(w, r, nil, func(w http.ResponseWriter, r *http.Request) { run(e.serveList, nil) })
		return
	case rt.write() || rt.kind == "addMailbox" || rt.kind == "credentials" || rt.kind == "deviceStart" || rt.kind == "discover" ||
		rt.kind == "cancel" || rt.kind == "sendNow":
		body, err := readBody(r)
		if err != nil {
			httpx.WriteError(w, r, e.log, err)
			return
		}
		local := e.localHandler(rt)
		if rt.kind == "discover" || rt.kind == "deviceStart" {
			offline = !e.hubOnline.Load() // no ordering with queued writes needed
		}
		if offline && local != nil {
			run(local, body)
			return
		}
		var fb func(http.ResponseWriter, *http.Request)
		if local != nil {
			fb = func(w http.ResponseWriter, r *http.Request) {
				if err := local(w, r, rt, body); err != nil {
					httpx.WriteError(w, r, e.log, err)
				}
			}
		}
		e.proxyOr(w, r, body, fb)
		return
	}
	e.proxy.ServeHTTP(w, r)
}

func (e *Engine) localHandler(rt ctlRoute) func(http.ResponseWriter, *http.Request, ctlRoute, []byte) error {
	switch rt.kind {
	case "create":
		return e.localCreate
	case "update":
		return e.localUpdate
	case "delete":
		return e.localDelete
	case "settings":
		return e.localSettingsPatch
	case "marks":
		return e.localMarks
	case "senders":
		return e.localSenders
	case "addMailbox":
		return e.localAddMailbox
	case "credentials":
		return e.localCredentials
	case "deviceStart":
		return e.localDeviceStart
	case "discover":
		return e.localDiscover
	}
	return nil // cancel / send-now of a Hub-owned item: needs the Hub
}

// proxyOr proxies the request (with the buffered body); when the Hub can't
// be reached the fallback answers instead (nil = 503).
func (e *Engine) proxyOr(w http.ResponseWriter, r *http.Request, body []byte, fallback func(http.ResponseWriter, *http.Request)) {
	r2 := r
	if fallback != nil {
		r2 = r.WithContext(context.WithValue(r.Context(), fallbackKey{}, fallback))
	}
	if body != nil {
		r2.Body = io.NopCloser(bytes.NewReader(body))
		r2.ContentLength = int64(len(body))
	}
	e.proxy.ServeHTTP(w, r2)
}

func readBody(r *http.Request) ([]byte, error) {
	if r.Body == nil || r.Body == http.NoBody {
		return []byte{}, nil
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, httpx.MaxJSONBody+1))
	if err != nil {
		return nil, httpx.BadRequest("Couldn't read the request body")
	}
	if int64(len(b)) > httpx.MaxJSONBody {
		return nil, httpx.E(http.StatusRequestEntityTooLarge, httpx.CodeTooLarge, "Request body too large")
	}
	return b, nil
}

func decodeObject(body []byte) (map[string]json.RawMessage, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return map[string]json.RawMessage{}, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil || m == nil {
		return nil, httpx.BadRequest("Invalid JSON body")
	}
	return m, nil
}

// ─── local reads ───

// localList returns the local copy of a control-plane collection.
func (e *Engine) localList(ctx context.Context, p *core.Principal, entity string) ([]json.RawMessage, error) {
	switch entity {
	case entRule, entTemplate, entDraft:
		return e.mirrorList(ctx, entity)
	case entOutbox:
		items, err := e.mirrorList(ctx, entOutbox)
		if err != nil {
			return nil, err
		}
		for i, it := range items {
			items[i] = withDefault(it, "owner", `"hub"`)
		}
		local, err := e.mail.Compose().LocalOutbox(ctx, p.UserID)
		if err != nil {
			return nil, err
		}
		for _, it := range local {
			b, _ := json.Marshal(it)
			items = append(items, b)
		}
		sort.SliceStable(items, func(i, j int) bool { return sendAtOf(items[i]) < sendAtOf(items[j]) })
		return items, nil
	}
	key := entity
	if spec, ok := ctlEntities[entity]; ok {
		key = spec.listKey
	}
	switch entity {
	case "mailbox":
		key = "mailboxes"
	case "folder":
		key = "folders"
	}
	v, ok, err := e.srv.BootstrapKey(ctx, p, key)
	if err != nil || !ok {
		return []json.RawMessage{}, err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out []json.RawMessage
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []json.RawMessage{}
	}
	return out, nil
}

func sendAtOf(raw json.RawMessage) string {
	var v struct {
		SendAt string `json:"sendAt"`
	}
	_ = json.Unmarshal(raw, &v)
	return v.SendAt
}

// withDefault sets key to val in a JSON object when it is missing.
func withDefault(raw json.RawMessage, key, val string) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return raw
	}
	if _, ok := m[key]; ok {
		return raw
	}
	m[key] = json.RawMessage(val)
	b, _ := json.Marshal(m)
	return b
}

func (e *Engine) localFind(ctx context.Context, p *core.Principal, entity, id string) (map[string]json.RawMessage, bool, error) {
	if ownEntities[entity] {
		raw, ok := e.mirrorGet(ctx, entity, id)
		if !ok {
			return nil, false, nil
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, false, err
		}
		return m, true, nil
	}
	list, err := e.localList(ctx, p, entity)
	if err != nil {
		return nil, false, err
	}
	for _, it := range list {
		if objectID(it) == id {
			var m map[string]json.RawMessage
			if err := json.Unmarshal(it, &m); err != nil {
				return nil, false, err
			}
			return m, true, nil
		}
	}
	return nil, false, nil
}

func (e *Engine) serveList(w http.ResponseWriter, r *http.Request, rt ctlRoute, _ []byte) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	if rt.entity == entSettings {
		return httpx.OK(w, e.localSettings(ctx, p.DeviceID))
	}
	list, err := e.localList(ctx, p, rt.entity)
	if err != nil {
		return httpx.Internal(err)
	}
	key := rt.entity
	if spec, ok := ctlEntities[rt.entity]; ok {
		key = spec.listKey
	}
	if rt.entity == entOutbox {
		key = "items"
	}
	return httpx.OK(w, map[string]any{key: list})
}

// serveSession answers GET /auth/session from the mirror while the Hub is
// away (the app stays signed in).
func (e *Engine) serveSession(w http.ResponseWriter, r *http.Request, _ ctlRoute, _ []byte) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	user, ok := e.mirrorGet(ctx, entUser, p.UserID)
	if !ok {
		return errUnreachable(errors.New("no cached session"))
	}
	dev, ok := e.mirrorGet(ctx, entDevice, p.DeviceID)
	if !ok {
		return errUnreachable(errors.New("no cached device"))
	}
	return httpx.OK(w, map[string]any{"user": user, "device": withDefault(dev, "current", "true")})
}

// ─── local writes ───

func (e *Engine) localCreate(w http.ResponseWriter, r *http.Request, rt ctlRoute, body []byte) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	spec := ctlEntities[rt.entity]
	in, err := decodeObject(body)
	if err != nil {
		return err
	}
	if err := checkIdentityFont(rt.entity, in); err != nil {
		return err
	}
	var id string
	if raw, ok := in["id"]; ok && string(raw) != "null" {
		if err := json.Unmarshal(raw, &id); err != nil || !ids.Valid(id, spec.prefix) {
			return httpx.BadRequest("Invalid id (expected %s_ followed by 26 lowercase letters or digits)", spec.prefix)
		}
	}
	if id == "" {
		id = ids.New(spec.prefix)
		in["id"], _ = json.Marshal(id)
	}
	if cur, ok, err := e.localFind(ctx, p, rt.entity, id); err != nil {
		return httpx.Internal(err)
	} else if ok {
		return httpx.OK(w, cur) // repeated create: the existing entity
	}
	var ent map[string]json.RawMessage
	if rt.entity == entDraft {
		ent, err = e.draftEntity(ctx, p, id, in, nil)
	} else {
		ent, err = e.newEntity(ctx, p, rt.entity, spec, in)
	}
	if err != nil {
		return err
	}
	ent["id"], _ = json.Marshal(id)
	data, _ := json.Marshal(ent)
	if err := e.applyLocal(ctx, p, rt.entity, changelog.OpUpsert, id, data); err != nil {
		return err
	}
	replay, _ := json.Marshal(in)
	if err := e.enqueue(ctx, queuedReq{Method: http.MethodPost, Path: r.URL.Path, Body: replay, Kind: qCreate, Entity: rt.entity, EntityID: id}); err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, json.RawMessage(data))
}

// newEntity builds an entity from the input and the Hub's defaults.
func (e *Engine) newEntity(ctx context.Context, p *core.Principal, entity string, spec ctlEntity, in map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	for _, k := range spec.required {
		v, ok := in[k]
		if !ok || string(v) == "null" || string(v) == `""` {
			return nil, httpx.BadRequest("%s is required", k)
		}
	}
	list, err := e.localList(ctx, p, entity)
	if err != nil {
		return nil, httpx.Internal(err)
	}
	n := len(list)
	ent := map[string]json.RawMessage{}
	set := func(k string, v any) { ent[k], _ = json.Marshal(v) }
	switch entity {
	case "tag":
		palette := []string{"#3b6cf6", "#e5484d", "#30a46c", "#f5a524", "#8e4ec6", "#12a594", "#d6409f", "#6e56cf"}
		set("color", palette[n%len(palette)])
		set("sortOrder", n)
	case "space":
		set("color", "")
		set("mailboxIds", []string{})
		set("sortOrder", n)
	case entSignature:
		set("html", "")
		set("sortOrder", n)
		set("updatedAt", store.FormatTime(e.clock()))
	case "identity":
		set("name", "")
		set("signatureHtml", "")
		set("isDefault", false)
		set("sortOrder", n)
	case "split":
		set("builtin", false)
		set("enabled", true)
		set("sortOrder", n)
	case entRule:
		set("enabled", true)
		set("query", "")
		set("mailboxIds", []string{})
		set("conditions", []any{})
		set("exceptions", []any{})
		set("match", "all")
		set("mode", ruleDefaultMode(in))
		set("actions", map[string]any{})
		set("steps", []any{})
		set("stopProcessing", false)
		set("sortOrder", n)
		set("matchCount", 0)
		set("createdAt", store.FormatTime(e.clock()))
	case entTemplate:
		set("html", "")
		set("sortOrder", n)
	}
	for _, k := range spec.keys {
		if v, ok := in[k]; ok && string(v) != "null" {
			ent[k] = v
		}
	}
	return ent, nil
}

// draftEntity builds the optimistic Draft for a create (cur == nil) or a PUT.
func (e *Engine) draftEntity(ctx context.Context, p *core.Principal, id string, in, cur map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	var d mailapi.DraftInput
	b, _ := json.Marshal(in)
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, httpx.BadRequest("Invalid draft")
	}
	now := e.clock().UTC().Truncate(time.Millisecond)
	out := mailapi.Draft{
		ID: id, IdentityID: d.IdentityID, To: nonNil(d.To), Cc: nonNil(d.Cc), Bcc: nonNil(d.Bcc), Subject: d.Subject, HTML: d.HTML,
		Text: d.Text, Attachments: []mailapi.Upload{}, ReplyMode: d.ReplyMode, InReplyToMessageID: d.InReplyToMessageID,
		ForwardOfMessageID: d.ForwardOfMessageID, IncludeOriginalAttachments: d.IncludeOriginalAttachments, PlainText: d.PlainText,
		InReplyToHeader: strings.Trim(d.InReplyToHeader, "<> "), ReferencesHeader: d.ReferencesHeader,
		CreatedAt: store.FormatTime(now), UpdatedAt: store.FormatTime(now), LastDeviceID: p.DeviceID,
	}
	if out.IdentityID != nil && *out.IdentityID == "" {
		out.IdentityID = nil
	}
	if out.PlainText {
		out.HTML = "" // as the Hub stores it (COMPOSE-HTML.md §7)
	}
	if d.InReplyToMessageID != "" {
		if m, err := e.mail.Message(ctx, p.UserID, d.InReplyToMessageID); err == nil {
			out.ThreadID = m.ThreadID
		}
	}
	var prevAtt []mailapi.Upload
	if cur != nil {
		var c mailapi.Draft
		cb, _ := json.Marshal(cur)
		_ = json.Unmarshal(cb, &c)
		out.CreatedAt, prevAtt = c.CreatedAt, c.Attachments
		if t, err := store.ParseTime(c.UpdatedAt); err == nil && !now.After(t) {
			out.UpdatedAt = store.FormatTime(t.Add(time.Millisecond))
		}
	}
	for _, aid := range d.AttachmentIDs {
		out.Attachments = append(out.Attachments, e.uploadMeta(ctx, aid, prevAtt))
	}
	ob, _ := json.Marshal(out)
	var m map[string]json.RawMessage
	_ = json.Unmarshal(ob, &m)
	return m, nil
}

func (e *Engine) localUpdate(w http.ResponseWriter, r *http.Request, rt ctlRoute, body []byte) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	in, err := decodeObject(body)
	if err != nil {
		return err
	}
	switch rt.entity {
	case "mailbox":
		return e.localMailboxPatch(w, r, rt, in, body)
	case "folderPref":
		return e.localFolderPatch(w, r, rt, in, body)
	}
	if err := checkIdentityFont(rt.entity, in); err != nil {
		return err
	}
	spec := ctlEntities[rt.entity]
	cur, ok, err := e.localFind(ctx, p, rt.entity, rt.id)
	if err != nil {
		return httpx.Internal(err)
	}
	if !ok {
		return httpx.NotFound(strings.ToUpper(rt.entity[:1]) + rt.entity[1:])
	}
	kind := qUpdate
	var ent map[string]json.RawMessage
	if rt.entity == entDraft {
		kind = qDraftPut
		var base string
		_ = json.Unmarshal(in["baseUpdatedAt"], &base)
		var curUpdated string
		_ = json.Unmarshal(cur["updatedAt"], &curUpdated)
		if base != "" && !sameTime(base, curUpdated) {
			return httpx.Conflict("The draft was changed on another device", map[string]any{"draft": cur})
		}
		if ent, err = e.draftEntity(ctx, p, rt.id, in, cur); err != nil {
			return err
		}
	} else {
		ent = cur
		for _, k := range spec.keys {
			if v, ok := in[k]; ok && string(v) != "null" {
				ent[k] = v
			}
		}
	}
	ent["id"], _ = json.Marshal(rt.id)
	data, _ := json.Marshal(ent)
	if err := e.applyLocal(ctx, p, rt.entity, changelog.OpUpsert, rt.id, data); err != nil {
		return err
	}
	if err := e.enqueue(ctx, queuedReq{Method: r.Method, Path: r.URL.Path, Body: body, Kind: kind, Entity: rt.entity, EntityID: rt.id}); err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, json.RawMessage(data))
}

func (e *Engine) localDelete(w http.ResponseWriter, r *http.Request, rt ctlRoute, _ []byte) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	if rt.entity == "mailbox" {
		if err := e.dropLocalMailbox(ctx, p, rt.id); err != nil {
			return err
		}
	} else if err := e.applyLocal(ctx, p, rt.entity, changelog.OpDelete, rt.id, nil); err != nil {
		return err
	}
	if err := e.enqueue(ctx, queuedReq{Method: http.MethodDelete, Path: r.URL.Path, Kind: qDelete, Entity: rt.entity, EntityID: rt.id}); err != nil {
		return httpx.Internal(err)
	}
	return httpx.NoContent(w)
}

// applyLocal writes an optimistic change to the mirror (engine-owned
// entities) or mail-core (mail-owned ones); both re-emit it locally.
func (e *Engine) applyLocal(ctx context.Context, p *core.Principal, entity, op, id string, data json.RawMessage) error {
	if ownEntities[entity] {
		err := e.st.Tx(ctx, func(tx *store.Tx) error {
			if op == changelog.OpDelete {
				return e.mirrorDelete(tx, p.UserID, entity, id, true)
			}
			return e.mirrorUpsert(tx, p.UserID, entity, id, data)
		})
		if err != nil {
			return httpx.Internal(err)
		}
		return nil
	}
	if err := e.mirror.ApplyControl(ctx, p.UserID, entity, op, id, data); err != nil {
		return httpx.BadRequest("Couldn't save the change: %v", err)
	}
	return nil
}

func (e *Engine) localSettingsPatch(w http.ResponseWriter, r *http.Request, _ ctlRoute, body []byte) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	var in struct {
		Account map[string]json.RawMessage `json:"account"`
		Device  map[string]json.RawMessage `json:"device"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return httpx.BadRequest("Invalid JSON body")
	}
	cur := e.localSettings(ctx, p.DeviceID)
	merge := func(raw json.RawMessage, patch map[string]json.RawMessage) json.RawMessage {
		var m map[string]json.RawMessage
		_ = json.Unmarshal(raw, &m)
		if m == nil {
			m = map[string]json.RawMessage{}
		}
		for k, v := range patch {
			m[k] = v
		}
		b, _ := json.Marshal(m)
		return b
	}
	err := e.st.Tx(ctx, func(tx *store.Tx) error {
		if len(in.Account) > 0 {
			if err := e.mirrorUpsert(tx, p.UserID, entSettings, "account", merge(cur["account"], in.Account)); err != nil {
				return err
			}
		}
		if len(in.Device) > 0 {
			return e.mirrorUpsert(tx, p.UserID, entDeviceSettings, p.DeviceID, merge(cur["device"], in.Device))
		}
		return nil
	})
	if err != nil {
		return httpx.Internal(err)
	}
	if err := e.enqueue(ctx, queuedReq{Method: http.MethodPatch, Path: r.URL.Path, Body: body, Entity: entSettings}); err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, e.localSettings(ctx, p.DeviceID))
}

// parseMarkUpdates decodes protocol MarkUpdates (null clears a date).
func parseMarkUpdates(raw json.RawMessage) ([]mailapi.MarkUpdate, error) {
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, httpx.BadRequest("updates must be an array")
	}
	out := make([]mailapi.MarkUpdate, 0, len(list))
	for _, m := range list {
		var u mailapi.MarkUpdate
		if err := json.Unmarshal(m["messageIdHeaders"], &u.MessageIDHeaders); err != nil {
			return nil, httpx.BadRequest("messageIdHeaders is required")
		}
		for k, dst := range map[string]any{"flagColor": &u.FlagColor, "flagDueAt": &u.FlagDueAt, "color": &u.Color, "aiCheck": &u.AICheck, "markedSafe": &u.MarkedSafe, "receiptState": &u.ReceiptState,
			"nudgeDismissed": &u.NudgeDismissed} {
			if v, ok := m[k]; ok && json.Unmarshal(v, dst) != nil {
				return nil, httpx.BadRequest("Invalid %s", k)
			}
		}
		for k, dst := range map[string]**bool{"pinned": &u.Pinned, "muted": &u.Muted, "screened": &u.Screened, "notifyReplies": &u.NotifyReplies} {
			if v, ok := m[k]; ok && string(v) != "null" {
				var b bool
				if json.Unmarshal(v, &b) != nil {
					return nil, httpx.BadRequest("%s must be a boolean", k)
				}
				*dst = &b
			}
		}
		for k, dst := range map[string]**string{"snoozedUntil": &u.SnoozedUntil, "followUpAt": &u.FollowUpAt} {
			v, ok := m[k]
			if !ok {
				continue
			}
			s := ""
			if string(v) != "null" && json.Unmarshal(v, &s) != nil {
				return nil, httpx.BadRequest("%s must be a date or null", k)
			}
			*dst = &s
		}
		out = append(out, u)
	}
	return out, nil
}

func (e *Engine) localMarks(w http.ResponseWriter, r *http.Request, _ ctlRoute, body []byte) error {
	p := httpx.MustPrincipal(r)
	in, err := decodeObject(body)
	if err != nil {
		return err
	}
	ups, err := parseMarkUpdates(in["updates"])
	if err != nil {
		return err
	}
	marks, err := e.mail.ApplyMarkUpdatesLocal(r.Context(), p.UserID, ups)
	if err != nil {
		return err
	}
	if err := e.enqueue(r.Context(), queuedReq{Method: http.MethodPost, Path: r.URL.Path, Body: body, Entity: "marks"}); err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, map[string]any{"marks": nonNil(marks)})
}

func (e *Engine) localSenders(w http.ResponseWriter, r *http.Request, _ ctlRoute, body []byte) error {
	p := httpx.MustPrincipal(r)
	var u mailapi.SenderUpdate
	if err := json.Unmarshal(body, &u); err != nil {
		return httpx.BadRequest("Invalid JSON body")
	}
	snd, err := e.mail.ApplySenderUpdateLocal(r.Context(), p.UserID, u)
	if err != nil {
		return err
	}
	if err := e.enqueue(r.Context(), queuedReq{Method: http.MethodPost, Path: r.URL.Path, Body: body, Entity: "senders"}); err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, snd)
}

// localMailboxPatch: displayName, color, notify, sound, sortOrder, paused.
func (e *Engine) localMailboxPatch(w http.ResponseWriter, r *http.Request, rt ctlRoute, in map[string]json.RawMessage, body []byte) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	raw, ok := e.mirrorGet(ctx, entHubMailbox, rt.id)
	if !ok {
		return httpx.NotFound("Mailbox")
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return httpx.Internal(err)
	}
	for _, k := range []string{"displayName", "color", "notify", "sound", "sortOrder"} {
		if v, ok := in[k]; ok && string(v) != "null" {
			m[k] = v
		}
	}
	if v, ok := in["paused"]; ok {
		var paused bool
		_ = json.Unmarshal(v, &paused)
		if paused {
			m["status"] = json.RawMessage(`"paused"`)
		} else if string(m["status"]) == `"paused"` {
			m["status"] = json.RawMessage(`"connecting"`)
		}
	}
	data, _ := json.Marshal(m)
	if err := e.st.Tx(ctx, func(tx *store.Tx) error {
		_, err := e.mirrorPut(tx, p.UserID, entHubMailbox, rt.id, data, -1, false)
		return err
	}); err != nil {
		return httpx.Internal(err)
	}
	if err := e.mirror.ApplyControl(ctx, p.UserID, "mailbox", changelog.OpUpsert, rt.id, data); err != nil {
		return httpx.BadRequest("Couldn't update the mailbox: %v", err)
	}
	if err := e.enqueue(ctx, queuedReq{Method: http.MethodPatch, Path: r.URL.Path, Body: body, Kind: qUpdate, Entity: "mailbox", EntityID: rt.id}); err != nil {
		return httpx.Internal(err)
	}
	cur, _, err := e.localFind(ctx, p, "mailbox", rt.id)
	if err != nil || cur == nil {
		return httpx.OK(w, json.RawMessage(data))
	}
	return httpx.OK(w, cur)
}

// dropLocalMailbox removes a mailbox from this device (DELETE while offline).
func (e *Engine) dropLocalMailbox(ctx context.Context, p *core.Principal, id string) error {
	if err := e.mirror.ApplyControl(ctx, p.UserID, "mailbox", changelog.OpDelete, id, nil); err != nil {
		return httpx.Internal(err)
	}
	err := e.st.Tx(ctx, func(tx *store.Tx) error {
		if err := e.mirrorDelete(tx, p.UserID, entHubMailbox, id, false); err != nil {
			return err
		}
		// Pending credential upsyncs of the mailbox are moot now.
		if _, err := tx.Exec(`DELETE FROM client_outbox WHERE entity = 'vault' AND entity_id = ?`, id); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM client_vault WHERE mailbox_id = ?`, id)
		return err
	})
	e.afterQueueChange(ctx)
	e.dropCreds(id)
	if err != nil {
		return httpx.Internal(err)
	}
	return nil
}

// localFolderPatch: folder prefs (favorite, hidden, sortOrder).
func (e *Engine) localFolderPatch(w http.ResponseWriter, r *http.Request, rt ctlRoute, in map[string]json.RawMessage, body []byte) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	f, ok, err := e.localFind(ctx, p, "folder", rt.id)
	if err != nil {
		return httpx.Internal(err)
	}
	if !ok {
		return httpx.NotFound("Folder")
	}
	pref := map[string]json.RawMessage{"id": f["id"], "mailboxId": f["mailboxId"], "favorite": f["favorite"], "hidden": f["hidden"],
		"sortOrder": f["sortOrder"]}
	for _, k := range []string{"favorite", "hidden", "sortOrder"} {
		if v, ok := in[k]; ok && string(v) != "null" {
			pref[k] = v
		}
	}
	data, _ := json.Marshal(pref)
	if err := e.mirror.ApplyControl(ctx, p.UserID, "folderPref", changelog.OpUpsert, rt.id, data); err != nil {
		return httpx.BadRequest("Couldn't update the folder: %v", err)
	}
	if err := e.enqueue(ctx, queuedReq{Method: http.MethodPatch, Path: r.URL.Path, Body: body, Kind: qUpdate, Entity: "folderPref", EntityID: rt.id}); err != nil {
		return httpx.Internal(err)
	}
	if cur, ok, _ := e.localFind(ctx, p, "folder", rt.id); ok {
		return httpx.OK(w, cur)
	}
	return httpx.OK(w, json.RawMessage(data))
}

func sameTime(a, b string) bool {
	if a == b {
		return true
	}
	ta, err1 := store.ParseTime(a)
	tb, err2 := store.ParseTime(b)
	return err1 == nil && err2 == nil && ta.Equal(tb)
}

// ruleDefaultMode mirrors the Hub's default for an optimistic rule create:
// a rule with a sending step starts in test mode.
func ruleDefaultMode(in map[string]json.RawMessage) string {
	var steps []mailapi.RuleStep
	if raw, ok := in["steps"]; ok {
		_ = json.Unmarshal(raw, &steps)
	}
	if rulematch.HasSending(steps) {
		return mailapi.RuleModeTest
	}
	return mailapi.RuleModeLive
}
