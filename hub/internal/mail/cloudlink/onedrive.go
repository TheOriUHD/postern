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

const oneDriveFolder = "/drive/root:/Postern%20attachments/"

// OneDrive uploads r (exactly size bytes) to {userPath}/drive/root:/Postern attachments/{filename}
// with an upload session and makes a view link. hc adds the bearer token (an oauth2 client);
// plain is a client WITHOUT auth used for the pre-authenticated uploadUrl (the token must never
// be sent to the upload URL). base is Graph v1.0 ("https://graph.microsoft.com/v1.0"), userPath "/me" or "/users/{email}".
func OneDrive(ctx context.Context, hc, plain *http.Client, base, userPath, filename string, size int64, r io.Reader) (Link, error) {
	if size > maxSize {
		return Link{}, ErrTooLarge
	}
	if size < 0 {
		return Link{}, errors.New("cloudlink: OneDrive needs the file size")
	}
	name := oneDriveName(filename)
	root := strings.TrimRight(base, "/") + userPath
	item := root + oneDriveFolder + url.PathEscape(name)

	var id string
	var err error
	if size == 0 {
		// Upload sessions need at least one byte; an empty file is a simple PUT.
		var it struct {
			ID string `json:"id"`
		}
		_, err = doJSON(ctx, hc, http.MethodPut, item+":/content?@microsoft.graph.conflictBehavior=rename", nil, nil, &it)
		id = it.ID
	} else {
		id, err = oneDriveUpload(ctx, hc, plain, item, name, size, r)
	}
	if err != nil {
		return Link{}, err
	}
	if id == "" {
		return Link{}, errors.New("cloudlink: OneDrive answered without an item id")
	}
	return oneDriveLink(ctx, hc, root, id)
}

func oneDriveUpload(ctx context.Context, hc, plain *http.Client, item, name string, size int64, r io.Reader) (string, error) {
	var sess struct {
		UploadURL string `json:"uploadUrl"`
	}
	body := map[string]any{"item": map[string]any{
		"@microsoft.graph.conflictBehavior": "rename",
		"name":                              name,
	}}
	if _, err := doJSON(ctx, hc, http.MethodPost, item+":/createUploadSession", body, nil, &sess); err != nil {
		return "", err
	}
	uu, err := url.Parse(sess.UploadURL)
	if err != nil || uu.Host == "" || !(uu.Scheme == "https" || (uu.Scheme == "http" && isLocalHost(uu))) {
		if sess.UploadURL != "" {
			cancelUpload(plain, sess.UploadURL)
		}
		return "", errors.New("cloudlink: OneDrive gave an unusable upload URL")
	}
	id, err := oneDriveChunks(ctx, plain, sess.UploadURL, size, r)
	if err != nil {
		cancelUpload(plain, sess.UploadURL)
		return "", err
	}
	return id, nil
}

func oneDriveChunks(ctx context.Context, plain *http.Client, uploadURL string, size int64, r io.Reader) (string, error) {
	buf := make([]byte, min(int64(oneDriveChunk), size))
	var off int64
	for off < size {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n := min(int64(len(buf)), size-off)
		if _, err := io.ReadFull(r, buf[:n]); err != nil {
			return "", shortRead(err)
		}
		cr := fmt.Sprintf("bytes %d-%d/%d", off, off+n-1, size)
		res, err := putChunk(ctx, plain, uploadURL, buf[:n], cr)
		if err != nil {
			return "", err
		}
		off += n
		switch {
		case res.status == http.StatusAccepted:
			var p struct {
				NextExpectedRanges []string `json:"nextExpectedRanges"`
			}
			_ = json.Unmarshal(res.body, &p)
			if len(p.NextExpectedRanges) > 0 {
				startStr, _, _ := strings.Cut(p.NextExpectedRanges[0], "-")
				next, err := strconv.ParseInt(startStr, 10, 64)
				if err != nil {
					return "", fmt.Errorf("cloudlink: OneDrive sent a bad next range %q", p.NextExpectedRanges[0])
				}
				if next != off {
					return "", fmt.Errorf("cloudlink: OneDrive expects byte %d but %d were sent; a stream cannot be rewound", next, off)
				}
			}
			if off >= size {
				return "", errors.New("cloudlink: OneDrive did not finish the upload after the last chunk")
			}
		case res.status == http.StatusOK || res.status == http.StatusCreated:
			if off != size {
				return "", fmt.Errorf("cloudlink: OneDrive finished the upload after %d of %d bytes", off, size)
			}
			var it struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(res.body, &it); err != nil {
				return "", fmt.Errorf("cloudlink: bad OneDrive answer: %w", err)
			}
			return it.ID, nil
		default:
			return "", httpError(res.status, res.body)
		}
	}
	return "", errors.New("cloudlink: OneDrive upload did not complete")
}

// oneDriveLink makes an anonymous view link, falling back to an
// organization-only link when the tenant forbids anonymous links.
func oneDriveLink(ctx context.Context, hc *http.Client, root, id string) (Link, error) {
	u := root + "/drive/items/" + url.PathEscape(id) + "/createLink"
	var out struct {
		Link struct {
			WebURL string `json:"webUrl"`
		} `json:"link"`
	}
	scope := "anyone"
	_, err := doJSON(ctx, hc, http.MethodPost, u, map[string]string{"type": "view", "scope": "anonymous"}, nil, &out)
	var he *HTTPError
	if errors.As(err, &he) && (he.Status == http.StatusBadRequest || he.Status == http.StatusForbidden) {
		scope = "organization"
		_, err = doJSON(ctx, hc, http.MethodPost, u, map[string]string{"type": "view", "scope": "organization"}, nil, &out)
	}
	if err != nil {
		return Link{}, err
	}
	if out.Link.WebURL == "" {
		return Link{}, errors.New("cloudlink: OneDrive answered without a link")
	}
	return Link{URL: out.Link.WebURL, Scope: scope}, nil
}

// oneDriveName makes filename acceptable to OneDrive.
func oneDriveName(s string) string {
	var b strings.Builder
	for _, r := range cleanControl(s) {
		switch {
		case r == '/' || r == '\\':
		case strings.ContainsRune(`:*?"<>|#%`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	name := strings.TrimRight(strings.TrimSpace(b.String()), ". ")
	if name == "" {
		return "file"
	}
	return name
}
