package cloudlink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// GoogleDrive uploads r with a resumable upload (size -1 = unknown, then the final chunk tells
// the total) and shares it "anyone with the link can view". uploadBase normally
// "https://www.googleapis.com" (upload endpoint {uploadBase}/upload/drive/v3/files), apiBase
// normally "https://www.googleapis.com" ({apiBase}/drive/v3/files/...).
func GoogleDrive(ctx context.Context, hc *http.Client, uploadBase, apiBase, filename, contentType string, size int64, r io.Reader) (Link, error) {
	if size > maxSize {
		return Link{}, ErrTooLarge
	}
	if size < 0 {
		size = -1
	}
	name := strings.TrimSpace(cleanControl(filename))
	if name == "" {
		name = "file"
	}
	ct := contentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	uploadBase = strings.TrimRight(uploadBase, "/")
	apiBase = strings.TrimRight(apiBase, "/")

	hdr := map[string]string{"X-Upload-Content-Type": ct}
	if size >= 0 {
		hdr["X-Upload-Content-Length"] = strconv.FormatInt(size, 10)
	}
	h, err := doJSON(ctx, hc, http.MethodPost, uploadBase+"/upload/drive/v3/files?uploadType=resumable&fields=id,webViewLink",
		map[string]string{"name": name, "mimeType": ct}, hdr, nil)
	if err != nil {
		return Link{}, err
	}
	session := h.Get("Location")
	if err := sameOrigin(session, uploadBase); err != nil {
		return Link{}, err
	}
	file, err := gdriveChunks(ctx, hc, session, size, r)
	if err != nil {
		cancelUpload(hc, session)
		return Link{}, err
	}
	if file.ID == "" {
		return Link{}, errors.New("cloudlink: Google Drive answered without a file id")
	}

	fileURL := apiBase + "/drive/v3/files/" + url.PathEscape(file.ID)
	if _, err := doJSON(ctx, hc, http.MethodPost, fileURL+"/permissions?fields=id",
		map[string]string{"role": "reader", "type": "anyone"}, nil, nil); err != nil {
		return Link{}, err
	}
	if file.WebViewLink == "" {
		if _, err := doJSON(ctx, hc, http.MethodGet, fileURL+"?fields=webViewLink", nil, nil, &file); err != nil {
			return Link{}, err
		}
		if file.WebViewLink == "" {
			return Link{}, errors.New("cloudlink: Google Drive answered without a link")
		}
	}
	return Link{URL: file.WebViewLink, Scope: "anyone"}, nil
}

type gdriveFile struct {
	ID          string `json:"id"`
	WebViewLink string `json:"webViewLink"`
}

// sameOrigin refuses a session URI outside uploadBase's scheme and host: hc
// carries the token.
func sameOrigin(session, base string) error {
	su, err := url.Parse(session)
	bu, err2 := url.Parse(base)
	if session == "" || err != nil || err2 != nil || su.Scheme != bu.Scheme || !strings.EqualFold(su.Host, bu.Host) {
		return fmt.Errorf("cloudlink: Google Drive gave an upload session on another host (%q)", session)
	}
	return nil
}

func gdriveChunks(ctx context.Context, hc *http.Client, session string, size int64, r io.Reader) (gdriveFile, error) {
	chunk := int64(gdriveChunk)
	if size >= 0 {
		chunk = max(1, min(chunk, size))
	}
	buf := make([]byte, chunk)
	var carry []byte // one byte read ahead when the size is unknown
	var sent int64
	for {
		if err := ctx.Err(); err != nil {
			return gdriveFile{}, err
		}
		n := int64(copy(buf, carry))
		carry = carry[:0]
		want := chunk
		if size >= 0 {
			want = min(chunk, size-sent)
		}
		m, err := io.ReadFull(r, buf[n:want])
		n += int64(m)
		last := false
		switch {
		case err == io.EOF || err == io.ErrUnexpectedEOF:
			if size >= 0 {
				return gdriveFile{}, shortRead(err)
			}
			last = true
		case err != nil:
			return gdriveFile{}, shortRead(err)
		case size >= 0:
			last = sent+n == size
		default:
			var one [1]byte
			k, perr := io.ReadFull(r, one[:])
			switch {
			case k == 1:
				carry = append(carry, one[0])
			case perr == io.EOF:
				last = true
			default:
				return gdriveFile{}, shortRead(perr)
			}
		}
		if sent+n+int64(len(carry)) > maxSize {
			return gdriveFile{}, ErrTooLarge
		}

		var cr string
		switch {
		case n == 0:
			cr = fmt.Sprintf("bytes */%d", sent) // empty file
		case last:
			cr = fmt.Sprintf("bytes %d-%d/%d", sent, sent+n-1, sent+n)
		case size >= 0:
			cr = fmt.Sprintf("bytes %d-%d/%d", sent, sent+n-1, size)
		default:
			cr = fmt.Sprintf("bytes %d-%d/*", sent, sent+n-1)
		}
		res, err := putChunk(ctx, hc, session, buf[:n], cr)
		if err != nil {
			return gdriveFile{}, err
		}
		sent += n
		switch res.status {
		case http.StatusPermanentRedirect: // 308 Resume Incomplete
			if last {
				return gdriveFile{}, errors.New("cloudlink: Google Drive did not finish the upload after the last chunk")
			}
			var got int64
			if rg := res.header.Get("Range"); rg != "" {
				_, end, ok := strings.Cut(strings.TrimPrefix(rg, "bytes="), "-")
				e, perr := strconv.ParseInt(end, 10, 64)
				if !ok || perr != nil {
					return gdriveFile{}, fmt.Errorf("cloudlink: Google Drive sent a bad Range %q", rg)
				}
				got = e + 1
			}
			if got != sent {
				return gdriveFile{}, fmt.Errorf("cloudlink: Google Drive received %d of %d bytes; a stream cannot be rewound", got, sent)
			}
		case http.StatusOK, http.StatusCreated:
			if !last {
				return gdriveFile{}, fmt.Errorf("cloudlink: Google Drive finished the upload after %d bytes", sent)
			}
			var f gdriveFile
			if err := json.Unmarshal(res.body, &f); err != nil {
				return gdriveFile{}, fmt.Errorf("cloudlink: bad Google Drive answer: %w", err)
			}
			return f, nil
		default:
			return gdriveFile{}, httpError(res.status, res.body)
		}
	}
}
