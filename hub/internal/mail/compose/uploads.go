package compose

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"postern/hub/internal/httpx"
	"postern/hub/internal/ids"
	"postern/hub/internal/mail/compose/mimebuild"
	"postern/hub/internal/mail/compose/sigimage"
	"postern/hub/internal/mail/mailapi"
	"postern/hub/internal/store"
)

// uploadTTL is how long an upload survives without being referenced by a draft.
const uploadTTL = 24 * time.Hour

var inlineImageTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/gif":  true,
	"image/webp": true,
	"image/bmp":  true,
}

func (s *Service) maxUploadBytes() int64 {
	mb := 25
	if s.d.Config != nil && s.d.Config.MaxUploadMB > 0 {
		mb = s.d.Config.MaxUploadMB
	}
	return int64(mb) << 20
}

func uploadAAD(id string) string { return "upload:" + id }

func validID(id, prefix string) bool {
	if !ids.HasPrefix(id, prefix) || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

func (s *Service) handleUpload(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	max := s.maxUploadBytes()
	r.Body = http.MaxBytesReader(w, r.Body, max+(1<<20))
	mr, err := r.MultipartReader()
	if err != nil {
		return httpx.BadRequest("Expected a multipart/form-data body with a \"file\" field")
	}
	var (
		data     []byte
		filename string
		declared string
		gotFile  bool
		inline   bool
		sigKind  sigimage.Kind
	)
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				return tooLarge(fmt.Sprintf("Files can be at most %d MB", max>>20))
			}
			return httpx.BadRequest("Malformed multipart body")
		}
		switch part.FormName() {
		case "file":
			if gotFile {
				_, _ = io.Copy(io.Discard, part)
				continue
			}
			gotFile = true
			filename = part.FileName()
			declared = part.Header.Get("Content-Type")
			data, err = io.ReadAll(io.LimitReader(part, max+1))
			if err != nil {
				var mbe *http.MaxBytesError
				if errors.As(err, &mbe) {
					return tooLarge(fmt.Sprintf("Files can be at most %d MB", max>>20))
				}
				return httpx.BadRequest("Could not read the uploaded file")
			}
			if int64(len(data)) > max {
				return tooLarge(fmt.Sprintf("Files can be at most %d MB", max>>20))
			}
		case "signature":
			v, _ := io.ReadAll(io.LimitReader(part, 32))
			switch k := sigimage.Kind(strings.ToLower(strings.TrimSpace(string(v)))); k {
			case sigimage.Picture, sigimage.Handwriting:
				sigKind = k
			default:
				return httpx.BadRequest("\"signature\" must be \"picture\" or \"handwriting\"")
			}
		case "inline":
			v, _ := io.ReadAll(io.LimitReader(part, 16))
			switch strings.ToLower(strings.TrimSpace(string(v))) {
			case "1", "true", "yes", "on":
				inline = true
			}
		default:
			_, _ = io.Copy(io.Discard, io.LimitReader(part, 1<<20))
		}
	}
	if !gotFile {
		return httpx.BadRequest("Missing \"file\" field")
	}
	if sigKind != "" {
		up, err := s.storeSignatureImage(r.Context(), p.UserID, filename, data, sigKind)
		if err != nil {
			return err
		}
		return httpx.OK(w, up)
	}
	up, err := s.storeUpload(r.Context(), p.UserID, filename, declared, data, inline)
	if err != nil {
		return err
	}
	return httpx.OK(w, up)
}

// maxSignatureImages bounds how many signature pictures one user keeps.
const maxSignatureImages = 300

// storeSignatureImage prepares a picture for a signature (re-encoded without
// metadata, scaled down; a handwritten one also loses its paper and margins)
// and keeps it as an inline upload that is never collected: signatures refer
// to it by its URL, /api/v1/uploads/<id>, and sending turns that into a
// cid: part of the message.
func (s *Service) storeSignatureImage(ctx context.Context, userID, filename string, data []byte, kind sigimage.Kind) (*mailapi.Upload, error) {
	var n int
	if err := s.d.Store.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM compose_uploads WHERE user_id = ? AND kind = 'signature'`, userID).Scan(&n); err != nil {
		return nil, httpx.Internal(err)
	}
	if n >= maxSignatureImages {
		return nil, httpx.BadRequest("You have reached the limit of %d signature pictures", maxSignatureImages)
	}
	res, err := sigimage.Prepare(data, kind)
	switch {
	case errors.Is(err, sigimage.ErrFormat):
		return nil, httpx.BadRequest("Signature pictures must be PNG, JPEG or GIF files")
	case errors.Is(err, sigimage.ErrTooLarge):
		return nil, tooLarge("This picture is too large for a signature")
	case errors.Is(err, sigimage.ErrEmpty):
		return nil, httpx.BadRequest("The signature is empty: draw or choose a picture with something on it")
	case err != nil:
		return nil, httpx.Internal(err)
	}
	name := strings.TrimSuffix(mimebuild.SanitizeFilename(filename), filepath.Ext(filename))
	if name == "" || name == "attachment" {
		name = "signature"
	}
	if res.ContentType == "image/png" {
		name += ".png"
	} else {
		name += ".jpg"
	}
	up, err := s.storeUploadKind(ctx, userID, name, res.ContentType, res.Data, true, "signature")
	if err != nil {
		return nil, err
	}
	up.Width, up.Height = res.Width, res.Height
	return up, nil
}

// storeUpload validates, seals and records an upload.
func (s *Service) storeUpload(ctx context.Context, userID, filename, declared string, data []byte, inline bool) (*mailapi.Upload, error) {
	ct, err := detectContentType(filename, declared, data, inline)
	if err != nil {
		return nil, err
	}
	return s.storeUploadKind(ctx, userID, filename, ct, data, inline, "")
}

// storeUploadKind seals and records an upload of a known content type.
func (s *Service) storeUploadKind(ctx context.Context, userID, filename, ct string, data []byte, inline bool, kind string) (*mailapi.Upload, error) {
	up := &mailapi.Upload{
		ID:          s.newID(ids.Upload),
		Filename:    mimebuild.SanitizeFilename(filename),
		ContentType: ct,
		Size:        int64(len(data)),
	}
	if inline {
		up.ContentID = up.ID + "@postern"
	}
	sealed, err := s.d.Vault.Seal(ctx, userID, data, uploadAAD(up.ID))
	if err != nil {
		return nil, httpx.Internal(err)
	}
	dir := s.uploadsDir(userID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, httpx.Internal(err)
	}
	path := filepath.Join(dir, up.ID)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		return nil, httpx.Internal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return nil, httpx.Internal(err)
	}
	err = s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		_, err := tx.Exec(`INSERT INTO compose_uploads(id, user_id, filename, content_type, size, content_id, created_at, kind)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, up.ID, userID, up.Filename, up.ContentType, up.Size, nullString(up.ContentID),
			store.FormatTime(s.clock.Now()), kind)
		return err
	})
	if err != nil {
		_ = os.Remove(path)
		return nil, httpx.Internal(err)
	}
	return up, nil
}

// detectContentType decides the stored content type from the declared type,
// the file extension and the sniffed bytes. Inline images must really be
// raster images; a declared image type that the bytes contradict is
// downgraded to application/octet-stream.
func detectContentType(filename, declared string, data []byte, inline bool) (string, error) {
	sniffed, _, _ := mime.ParseMediaType(http.DetectContentType(data))
	if inline {
		if !inlineImageTypes[sniffed] {
			return "", httpx.BadRequest("Inline images must be PNG, JPEG, GIF, WebP or BMP files")
		}
		return sniffed, nil
	}
	declMT, declParams, err := mime.ParseMediaType(declared)
	if err != nil {
		declMT, declParams = "", nil
	}
	declMT = strings.ToLower(declMT)
	ct := declMT
	if ct == "" || ct == "application/octet-stream" {
		if ext := strings.ToLower(filepath.Ext(filename)); ext != "" {
			if byExt, _, err := mime.ParseMediaType(mime.TypeByExtension(ext)); err == nil {
				ct = byExt
			}
		}
	}
	if ct == "" {
		ct = sniffed
	}
	if !strings.Contains(ct, "/") || strings.ContainsAny(ct, " ;,\"") {
		ct = "application/octet-stream"
	}
	if strings.HasPrefix(ct, "image/") && ct != "image/svg+xml" && sniffed != ct && !(ct == "image/jpg" && sniffed == "image/jpeg") {
		if strings.HasPrefix(sniffed, "image/") {
			ct = sniffed
		} else {
			ct = "application/octet-stream"
		}
	}
	if strings.HasPrefix(ct, "text/") {
		cs := "utf-8"
		if v := declParams["charset"]; v != "" {
			cs = strings.ToLower(v)
		}
		ct = mime.FormatMediaType(ct, map[string]string{"charset": cs})
	}
	return ct, nil
}

// uploadMeta loads upload metadata (owner-scoped).
func (s *Service) uploadMeta(ctx context.Context, q querier, userID, id string) (*mailapi.Upload, string, error) {
	var up mailapi.Upload
	var cid sql.NullString
	var created string
	err := q.QueryRowContext(ctx, `SELECT id, filename, content_type, size, content_id, created_at FROM compose_uploads
		WHERE id = ? AND user_id = ?`, id, userID).Scan(&up.ID, &up.Filename, &up.ContentType, &up.Size, &cid, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", httpx.NotFound("Upload")
	}
	if err != nil {
		return nil, "", httpx.Internal(err)
	}
	up.ContentID = cid.String
	return &up, created, nil
}

// readUpload decrypts an upload's bytes.
func (s *Service) readUpload(ctx context.Context, userID, id string) ([]byte, error) {
	if !validID(id, ids.Upload) {
		return nil, httpx.NotFound("Upload")
	}
	sealed, err := os.ReadFile(filepath.Join(s.uploadsDir(userID), id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, httpx.NotFound("Upload")
		}
		return nil, err
	}
	return s.d.Vault.Open(ctx, userID, sealed, uploadAAD(id))
}

func (s *Service) handleDownload(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	id := r.PathValue("id")
	if !validID(id, ids.Upload) {
		return httpx.NotFound("Upload")
	}
	up, _, err := s.uploadMeta(r.Context(), s.d.Store.R, p.UserID, id)
	if err != nil {
		return err
	}
	data, err := s.readUpload(r.Context(), p.UserID, id)
	if err != nil {
		return err
	}
	disp := "attachment"
	mt, _, _ := mime.ParseMediaType(up.ContentType)
	if inlineImageTypes[mt] && r.URL.Query().Get("download") != "1" {
		disp = "inline"
	}
	h := w.Header()
	h.Set("Content-Type", up.ContentType)
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": up.Filename}))
	h.Set("Cache-Control", "private, max-age=3600")
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; sandbox")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, bytes.NewReader(data))
	}
	return nil
}

// gcUploads deletes uploads older than uploadTTL that no draft references.
// Signature pictures stay: signatures refer to them by URL.
func (s *Service) gcUploads(ctx context.Context) (int, error) {
	cutoff := store.FormatTime(s.clock.Now().Add(-uploadTTL))
	type victim struct{ id, user string }
	var victims []victim
	err := s.d.Store.Tx(ctx, func(tx *store.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id, user_id FROM compose_uploads u
			WHERE created_at < ? AND kind <> 'signature' AND NOT EXISTS (SELECT 1 FROM compose_draft_uploads du WHERE du.upload_id = u.id)
			AND NOT EXISTS (SELECT 1 FROM compose_template_uploads tu WHERE tu.upload_id = u.id)
			LIMIT 500`, cutoff)
		if err != nil {
			return err
		}
		for rows.Next() {
			var v victim
			if err := rows.Scan(&v.id, &v.user); err != nil {
				rows.Close()
				return err
			}
			victims = append(victims, v)
		}
		rows.Close()
		for _, v := range victims {
			if _, err := tx.Exec(`DELETE FROM compose_uploads WHERE id = ?`, v.id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, v := range victims {
		if validID(v.id, ids.Upload) {
			_ = os.Remove(filepath.Join(s.uploadsDir(v.user), v.id))
		}
	}
	return len(victims), nil
}
