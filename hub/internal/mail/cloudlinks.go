package mail

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"

	"postern/hub/internal/httpx"
	"postern/hub/internal/mail/cloudlink"
	"postern/hub/internal/provider"
)

// Cloud links (capability "cloudLinks", Hub only: device engines pass the
// route through to the Hub). POST /cloud-links, multipart/form-data with
// "mailboxId" first and then "file" (streamed) or "uploadId" (a Hub upload),
// puts the file in the mailbox account's OneDrive ("Postern attachments") or
// Google Drive (app-created files only, drive.file) and answers a view-only
// link. Needs Mailbox.extras.granted "cloudFiles" (403 otherwise).
//
// Google's resumable upload takes a stream of unknown length, so nothing is
// kept. OneDrive's upload sessions need the size up front: a file that fits in
// one chunk is held in memory; a larger one is spooled to a temporary file
// encrypted with a key that only lives in memory for the request, and the file
// is removed when the request ends.

const cloudLinkSpoolChunk = 10 << 20

// CloudLink is protocol CloudLink.
type CloudLink struct {
	URL      string `json:"url"`
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	Provider string `json:"provider"`
	Scope    string `json:"scope"`
}

func (s *Service) driveUploadBase() string {
	if s.oauthEP.DriveUploadBase != "" {
		return s.oauthEP.DriveUploadBase
	}
	return "https://www.googleapis.com"
}

func (s *Service) driveBase() string {
	if s.oauthEP.DriveBase != "" {
		return s.oauthEP.DriveBase
	}
	return "https://www.googleapis.com"
}

func (s *Service) hCloudLink(w http.ResponseWriter, r *http.Request) error {
	p := httpx.MustPrincipal(r)
	ctx := r.Context()
	mr, err := r.MultipartReader()
	if err != nil {
		return httpx.BadRequest("Send the file as multipart/form-data")
	}
	var m *mailboxRow
	var hc *http.Client
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return httpx.BadRequest("file or uploadId is required")
		}
		if err != nil {
			return httpx.BadRequest("Malformed upload")
		}
		switch part.FormName() {
		case "mailboxId":
			b, _ := io.ReadAll(io.LimitReader(part, 200))
			if m, err = s.loadMailbox(ctx, s.d.Store.R, p.UserID, strings.TrimSpace(string(b))); err != nil {
				return httpx.NotFound("Mailbox")
			}
			if !m.hasGrant(provider.GrantCloudFiles) {
				return httpx.Forbidden("Links to large files aren't allowed for this mailbox. Allow them in the mailbox settings first.")
			}
			creds, err := s.loadCreds(ctx, m.UserID, m.ID)
			if err != nil {
				return err
			}
			if hc, err = s.oauthClient(ctx, m, creds); err != nil {
				return providerErr(err, "Couldn't reach the cloud storage")
			}
		case "uploadId":
			if m == nil {
				return httpx.BadRequest("mailboxId must come first")
			}
			b, _ := io.ReadAll(io.LimitReader(part, 200))
			up, data, err := s.compose.OpenUpload(ctx, p.UserID, strings.TrimSpace(string(b)))
			if err != nil {
				return err
			}
			return s.cloudLink(w, r, m, hc, up.Filename, up.ContentType, int64(len(data)), bytes.NewReader(data))
		case "file":
			if m == nil {
				return httpx.BadRequest("mailboxId must come first")
			}
			name := path.Base(strings.ReplaceAll(part.FileName(), "\\", "/"))
			if name == "." || name == "/" || name == "" {
				name = "file"
			}
			ct := part.Header.Get("Content-Type")
			if mt, _, err := mime.ParseMediaType(ct); err != nil || mt == "" {
				ct = "application/octet-stream"
			}
			return s.cloudLink(w, r, m, hc, name, ct, -1, part)
		default:
			_, _ = io.Copy(io.Discard, io.LimitReader(part, 1<<20))
		}
	}
}

// cloudLink uploads body (size -1 = unknown) and answers the link.
func (s *Service) cloudLink(w http.ResponseWriter, r *http.Request, m *mailboxRow, hc *http.Client, name, ct string, size int64, body io.Reader) error {
	ctx := r.Context()
	var (
		link cloudlink.Link
		err  error
		n    int64
		out  = CloudLink{Filename: name}
	)
	switch provider.Kind(m.Provider) {
	case provider.KindGmail:
		out.Provider = "googledrive"
		cr := &countingReader{r: body}
		link, err = cloudlink.GoogleDrive(ctx, hc, s.driveUploadBase(), s.driveBase(), name, ct, size, cr)
		n = cr.n
	case provider.KindMicrosoft:
		out.Provider = "onedrive"
		var rd io.Reader
		var cleanup func()
		rd, n, cleanup, err = sizedReader(body, size)
		if errors.Is(err, cloudlink.ErrTooLarge) {
			return cloudLinkError(err)
		}
		if err != nil {
			return err
		}
		defer cleanup()
		link, err = cloudlink.OneDrive(ctx, hc, s.plainClient(), s.graphBase(), "/me", name, n, rd)
	default:
		return httpx.Forbidden("This mailbox has no cloud storage.")
	}
	if err != nil {
		return cloudLinkError(err)
	}
	out.URL, out.Scope, out.Size = link.URL, link.Scope, n
	return httpx.OK(w, out)
}

// plainClient carries no token (OneDrive's pre-authenticated upload URLs).
func (s *Service) plainClient() *http.Client {
	return &http.Client{Transport: s.httpClient.Transport}
}

func cloudLinkError(err error) error {
	var he *cloudlink.HTTPError
	switch {
	case errors.Is(err, cloudlink.ErrTooLarge):
		return httpx.E(http.StatusRequestEntityTooLarge, "too_large", "Files up to 2 GB can be shared as a link.")
	case errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden):
		return &httpx.Error{Status: http.StatusForbidden, Code: httpx.CodeForbidden, Err: err,
			Message: "The cloud storage refused the file. Allow links to large files again in the mailbox settings."}
	case errors.As(err, &he) && he.Status == http.StatusInsufficientStorage:
		return &httpx.Error{Status: http.StatusInsufficientStorage, Code: httpx.CodeProviderError, Err: err, Message: "Your cloud storage is full."}
	case provider.IsAuthError(err):
		return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: httpx.CodeAuthFailed, Err: err, Message: "Sign in to the mailbox again."}
	}
	return (&httpx.Error{Status: http.StatusBadGateway, Code: httpx.CodeProviderError,
		Message: "The file wasn't uploaded: the cloud storage didn't answer. Try again in a moment."}).WithDetail(err)
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// sizedReader returns body with its size known: as it is when size is
// given, from memory when it fits in one chunk, else spooled to an encrypted
// temporary file (removed by cleanup).
func sizedReader(body io.Reader, size int64) (io.Reader, int64, func(), error) {
	noop := func() {}
	if size >= 0 {
		return body, size, noop, nil
	}
	head := make([]byte, cloudLinkSpoolChunk)
	n, err := io.ReadFull(body, head)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return bytes.NewReader(head[:n]), int64(n), noop, nil
	}
	if err != nil {
		return nil, 0, noop, httpx.BadRequest("The upload was interrupted")
	}
	f, err := os.CreateTemp("", "postern-cloudlink-*")
	if err != nil {
		return nil, 0, noop, err
	}
	cleanup := func() { _ = f.Close(); _ = os.Remove(f.Name()) }
	key := make([]byte, 32)
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(key); err != nil {
		cleanup()
		return nil, 0, noop, err
	}
	if _, err := rand.Read(iv); err != nil {
		cleanup()
		return nil, 0, noop, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		cleanup()
		return nil, 0, noop, err
	}
	enc := &cipher.StreamWriter{S: cipher.NewCTR(block, iv), W: f}
	total, err := io.Copy(enc, io.LimitReader(io.MultiReader(bytes.NewReader(head), body), cloudlink.MaxSize+1))
	if err != nil {
		cleanup()
		return nil, 0, noop, httpx.BadRequest("The upload was interrupted")
	}
	if total > cloudlink.MaxSize {
		cleanup()
		return nil, 0, noop, cloudlink.ErrTooLarge
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return nil, 0, noop, err
	}
	return &cipher.StreamReader{S: cipher.NewCTR(block, iv), R: f}, total, cleanup, nil
}
