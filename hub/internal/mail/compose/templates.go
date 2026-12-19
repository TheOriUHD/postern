package compose

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

var shortcutRe = regexp.MustCompile(`^[\p{L}\p{N}_-]{1,32}$`)

type templatePatch struct {
	ID        string  `json:"id"` // client-generated id (create only)
	Name      *string `json:"name"`
	Shortcut  *string `json:"shortcut"`
	Subject   *string `json:"subject"`
	HTML      *string `json:"html"`
	SortOrder *int    `json:"sortOrder"`
	// AttachmentIDs are upload ids of the template's files; nil = unchanged.
	AttachmentIDs *[]string `json:"attachmentIds"`
}

func scanTemplate(sc interface{ Scan(...any) error }) (*mailapi.Template, error) {
	var t mailapi.Template
	var shortcut, subject sql.NullString
	if err := sc.Scan(&t.ID, &t.Name, &shortcut, &subject, &t.HTML, &t.SortOrder); err != nil {
		return nil, err
	}
	t.Shortcut, t.Subject = shortcut.String, subject.String
	return &t, nil
}

const templateCols = `id, name, shortcut, subject, html, sort_order`

func (s *Service) listTemplates(ctx context.Context, userID string) ([]mailapi.Template, error) {
	rows, err := s.d.Store.R.QueryContext(ctx, `SELECT `+templateCols+` FROM compose_templates WHERE user_id = ? ORDER BY sort_order, created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []mailapi.Template{}
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	files, err := templateUploads(ctx, s.d.Store.R, userID, "")
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Attachments = files[out[i].ID]
	}
	return out, nil
}

// templateUploads loads the files of the user's templates (of one template
// when templateID is set), by template id.
func templateUploads(ctx context.Context, q querier, userID, templateID string) (map[string][]mailapi.Upload, error) {
	query := `SELECT tu.template_id, u.id, u.filename, u.content_type, u.size, u.content_id
		FROM compose_template_uploads tu JOIN compose_uploads u ON u.id = tu.upload_id
		WHERE u.user_id = ?`
	args := []any{userID}
	if templateID != "" {
		query += ` AND tu.template_id = ?`
		args = append(args, templateID)
	}
	rows, err := q.QueryContext(ctx, query+` ORDER BY tu.template_id, tu.position`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]mailapi.Upload{}
	for rows.Next() {
		var tid string
		var u mailapi.Upload
		var cid sql.NullString
		if err := rows.Scan(&tid, &u.ID, &u.Filename, &u.ContentType, &u.Size, &cid); err != nil {
			return nil, err
		}
		u.ContentID = cid.String
		out[tid] = append(out[tid], u)
	}
	return out, rows.Err()
}

// setTemplateUploads replaces a template's files with uploadIDs (owned by
// the user; unknown ids are refused).
func (s *Service) setTemplateUploads(ctx context.Context, tx *store.Tx, userID, templateID string, uploadIDs []string) error {
	var list []string
	seen := map[string]bool{}
	for _, id := range uploadIDs {
		if !seen[id] {
			seen[id] = true
			list = append(list, id)
		}
	}
	if len(list) > maxAttachments {
		return httpx.BadRequest("Too many files (at most %d)", maxAttachments)
	}
	if len(list) > 0 {
		args := []any{userID}
		for _, id := range list {
			args = append(args, id)
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM compose_uploads WHERE user_id = ? AND id IN (`+placeholders(len(list))+`)`,
			args...).Scan(&n); err != nil {
			return err
		}
		if n != len(list) {
			return httpx.BadRequest("Unknown attachment upload")
		}
	}
	if _, err := tx.Exec(`DELETE FROM compose_template_uploads WHERE template_id = ?`, templateID); err != nil {
		return err
	}
	for i, id := range list {
		if _, err := tx.Exec(`INSERT INTO compose_template_uploads(template_id, upload_id, position) VALUES (?, ?, ?)`, templateID, id, i); err != nil {
			return err
		}
	}
	return nil
}

// withTemplateFiles fills t.Attachments.
func withTemplateFiles(ctx context.Context, q querier, userID string, t *mailapi.Template) error {
	files, err := templateUploads(ctx, q, userID, t.ID)
	if err != nil {
		return err
	}
	t.Attachments = files[t.ID]
	return nil
}

func (s *Service) loadTemplate(ctx context.Context, q querier, userID, id string) (*mailapi.Template, error) {
	t, err := scanTemplate(q.QueryRowContext(ctx, `SELECT `+templateCols+` FROM compose_templates WHERE id = ? AND user_id = ?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, httpx.NotFound("Template")
	}
	if err != nil {
		return nil, httpx.Internal(err)
	}
	return t, nil
}

func validateTemplate(t *mailapi.Template) error {
	t.Name = strings.TrimSpace(t.Name)
	t.Shortcut = strings.TrimPrefix(strings.TrimSpace(t.Shortcut), ";")
	t.Subject = cleanHeaderText(t.Subject)
	if t.Name == "" {
		return httpx.BadRequest("Template name is required")
	}
	if len(t.Name) > 200 {
		return httpx.BadRequest("Template name is too long")
	}
	if t.Shortcut != "" && !shortcutRe.MatchString(t.Shortcut) {
		return httpx.BadRequest("Shortcuts may contain letters, digits, '-' and '_' (at most 32)")
	}
	if len(t.Subject) > maxSubjectLen {
		return httpx.BadRequest("Subject is too long")
	}
	if len(t.HTML) > 1<<20 {
		return tooLarge("Template is too large")
	}
	return nil
}

func checkShortcutFree(ctx context.Context, tx *store.Tx, userID, shortcut, exceptID string) error {
	if shortcut == "" {
		return nil
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM compose_templates WHERE user_id = ? AND lower(shortcut) = lower(?) AND id <> ?`,
		userID, shortcut, exceptID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return httpx.BadRequest("Another template already uses the shortcut %q", shortcut)
	}
	return nil
}

func (s *Service) handleListTemplates(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	list, err := s.listTemplates(r.Context(), p.UserID)
	if err != nil {
		return httpx.Internal(err)
	}
	return httpx.OK(w, map[string]any{"templates": list})
}

func (s *Service) handleCreateTemplate(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in templatePatch
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	id, err := clientID(in.ID, ids.Template)
	if err != nil {
		return err
	}
	if id != "" {
		var owner string
		if err := s.d.Store.R.QueryRowContext(r.Context(), `SELECT user_id FROM compose_templates WHERE id = ?`, id).Scan(&owner); err == nil {
			if owner != p.UserID {
				return httpx.Conflict("This id is already in use", nil)
			}
			t, err := s.loadTemplate(r.Context(), s.d.Store.R, p.UserID, id)
			if err != nil {
				return err
			}
			if err := withTemplateFiles(r.Context(), s.d.Store.R, p.UserID, t); err != nil {
				return httpx.Internal(err)
			}
			return httpx.OK(w, t)
		}
	} else {
		id = s.newID(ids.Template)
	}
	t := mailapi.Template{ID: id}
	if in.Name != nil {
		t.Name = *in.Name
	}
	if in.Shortcut != nil {
		t.Shortcut = *in.Shortcut
	}
	if in.Subject != nil {
		t.Subject = *in.Subject
	}
	if in.HTML != nil {
		t.HTML = *in.HTML
	}
	if err := validateTemplate(&t); err != nil {
		return err
	}
	now := store.FormatTime(s.clock.Now())
	err = s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		if err := checkShortcutFree(r.Context(), tx, p.UserID, t.Shortcut, t.ID); err != nil {
			return err
		}
		if in.SortOrder != nil {
			t.SortOrder = *in.SortOrder
		} else if err := tx.QueryRowContext(r.Context(), `SELECT COALESCE(MAX(sort_order) + 1, 0) FROM compose_templates WHERE user_id = ?`,
			p.UserID).Scan(&t.SortOrder); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO compose_templates(id, user_id, name, shortcut, subject, html, sort_order, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, t.ID, p.UserID, t.Name, nullString(t.Shortcut), nullString(t.Subject), t.HTML, t.SortOrder, now, now); err != nil {
			return err
		}
		if in.AttachmentIDs != nil {
			if err := s.setTemplateUploads(r.Context(), tx, p.UserID, t.ID, *in.AttachmentIDs); err != nil {
				return err
			}
			if err := withTemplateFiles(r.Context(), tx, p.UserID, &t); err != nil {
				return err
			}
		}
		return s.d.Changes.Upsert(tx, p.UserID, "template", t.ID, t)
	})
	if err != nil {
		return txErr(err)
	}
	return httpx.OK(w, t)
}

func (s *Service) handleUpdateTemplate(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	var in templatePatch
	if err := httpx.DecodeJSON(r, &in); err != nil {
		return err
	}
	var out mailapi.Template
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		t, err := s.loadTemplate(r.Context(), tx, p.UserID, r.PathValue("id"))
		if err != nil {
			return err
		}
		if in.Name != nil {
			t.Name = *in.Name
		}
		if in.Shortcut != nil {
			t.Shortcut = *in.Shortcut
		}
		if in.Subject != nil {
			t.Subject = *in.Subject
		}
		if in.HTML != nil {
			t.HTML = *in.HTML
		}
		if in.SortOrder != nil {
			t.SortOrder = *in.SortOrder
		}
		if err := validateTemplate(t); err != nil {
			return err
		}
		if err := checkShortcutFree(r.Context(), tx, p.UserID, t.Shortcut, t.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE compose_templates SET name = ?, shortcut = ?, subject = ?, html = ?, sort_order = ?, updated_at = ?
			WHERE id = ? AND user_id = ?`, t.Name, nullString(t.Shortcut), nullString(t.Subject), t.HTML, t.SortOrder,
			store.FormatTime(s.clock.Now()), t.ID, p.UserID); err != nil {
			return err
		}
		if in.AttachmentIDs != nil {
			if err := s.setTemplateUploads(r.Context(), tx, p.UserID, t.ID, *in.AttachmentIDs); err != nil {
				return err
			}
		}
		if err := withTemplateFiles(r.Context(), tx, p.UserID, t); err != nil {
			return err
		}
		out = *t
		return s.d.Changes.Upsert(tx, p.UserID, "template", t.ID, out)
	})
	if err != nil {
		return txErr(err)
	}
	return httpx.OK(w, out)
}

func (s *Service) handleDeleteTemplate(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	id := r.PathValue("id")
	err := s.d.Store.Tx(r.Context(), func(tx *store.Tx) error {
		res, err := tx.Exec(`DELETE FROM compose_templates WHERE id = ? AND user_id = ?`, id, p.UserID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil // already gone: deletes are idempotent
		}
		// Its files are left to upload housekeeping (unreferenced now).
		if _, err := tx.Exec(`DELETE FROM compose_template_uploads WHERE template_id = ?`, id); err != nil {
			return err
		}
		return s.d.Changes.Delete(tx, p.UserID, "template", id)
	})
	if err != nil {
		return txErr(err)
	}
	return httpx.NoContent(w)
}

// handleUseTemplate answers POST /templates/{id}/use: fresh copies of the
// template's files, to add to a draft (a draft owns its uploads; the
// template keeps its own).
func (s *Service) handleUseTemplate(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	t, err := s.loadTemplate(ctx, s.d.Store.R, p.UserID, r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := withTemplateFiles(ctx, s.d.Store.R, p.UserID, t); err != nil {
		return httpx.Internal(err)
	}
	out := make([]mailapi.Upload, 0, len(t.Attachments))
	for _, u := range t.Attachments {
		data, err := s.readUpload(ctx, p.UserID, u.ID)
		if err != nil {
			var he *httpx.Error
			if errors.As(err, &he) && he.Status == http.StatusNotFound {
				continue // a file whose bytes are gone is left out
			}
			return httpx.Internal(err)
		}
		cp := u
		cp.ID = s.newID(ids.Upload)
		if cp.ContentID != "" {
			cp.ContentID = cp.ID + "@postern"
		}
		if err := s.storeUploadAs(ctx, p.UserID, cp, data); err != nil {
			return err
		}
		out = append(out, cp)
	}
	return httpx.OK(w, map[string]any{"attachments": out})
}
