package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// The Docker install: the compose file's `updater` service (the Hub's own
// image, `postern-hub updater`, docker_updater.go) holds the Docker socket;
// the Hub never does. They share an internal network and a token the
// updater writes into a volume the Hub mounts read-only.

// DefaultUpdaterTokenFile is where the Hub reads the updater's token.
const DefaultUpdaterTokenFile = "/updater/token"

// UpdaterJob is the updater's current or last job.
type UpdaterJob struct {
	// State: idle | pulling | pulled | restarting | done | failed.
	State      string    `json:"state"`
	Version    string    `json:"version,omitempty"`
	Message    string    `json:"message,omitempty"`
	StartedAt  time.Time `json:"startedAt,omitzero"`
	FinishedAt time.Time `json:"finishedAt,omitzero"`
}

// UpdaterStatus is GET /status of the updater.
type UpdaterStatus struct {
	Features []string   `json:"features"`
	Job      UpdaterJob `json:"job"`
	Image    string     `json:"image,omitempty"`
	// Problem says why the updater can't update this Hub (a pinned tag, an
	// image built from source); empty when it can.
	Problem string `json:"problem,omitempty"`
}

// DockerInstaller is the Hub's side of the Docker install.
type DockerInstaller struct {
	URL       string // http://updater:7342
	TokenFile string
	HTTP      *http.Client
	// PullTimeout bounds the image download; InstallTimeout how long this
	// process may keep running after it asked for the recreate.
	PullTimeout, InstallTimeout time.Duration
	Poll                        time.Duration
}

// NewDockerInstaller returns the installer that talks to the updater at u.
func NewDockerInstaller(u, tokenFile string) *DockerInstaller {
	if tokenFile == "" {
		tokenFile = DefaultUpdaterTokenFile
	}
	return &DockerInstaller{
		URL:            strings.TrimRight(u, "/"),
		TokenFile:      tokenFile,
		HTTP:           &http.Client{Timeout: 30 * time.Second},
		PullTimeout:    30 * time.Minute,
		InstallTimeout: 10 * time.Minute,
		Poll:           2 * time.Second,
	}
}

func (di *DockerInstaller) token() (string, error) {
	b, err := os.ReadFile(di.TokenFile)
	if err != nil {
		return "", fmt.Errorf("the updater's token can't be read (%s): is the updater service running?", di.TokenFile)
	}
	t := strings.TrimSpace(string(b))
	if t == "" {
		return "", errors.New("the updater's token is empty")
	}
	return t, nil
}

func (di *DockerInstaller) call(ctx context.Context, method, path string, q url.Values, out any) error {
	tok, err := di.token()
	if err != nil {
		return err
	}
	u := di.URL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := di.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("the updater can't be reached: %w", unwrapURL(err))
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return fmt.Errorf("the updater answered %s", res.Status)
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// Status asks the updater how it is.
func (di *DockerInstaller) Status(ctx context.Context) (*UpdaterStatus, error) {
	var st UpdaterStatus
	if err := di.call(ctx, http.MethodGet, "/status", nil, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// imageQuery is what the updater is asked for: the version and, when the
// feed has it, the image's digest.
func imageQuery(m *Manifest) (url.Values, error) {
	e, ok := m.Files[ImageTarget]
	if !ok || e.Image == "" {
		return nil, fmt.Errorf("version %s has no Docker image", m.Version)
	}
	if e.Tag != m.Version {
		return nil, fmt.Errorf("the update feed's image tag %q doesn't match version %s", truncate(e.Tag, 40), m.Version)
	}
	q := url.Values{"version": {e.Tag}}
	if e.Digest != "" {
		if !ValidDigest(e.Digest) {
			return nil, fmt.Errorf("the update feed's image digest %q isn't valid", truncate(e.Digest, 80))
		}
		q.Set("digest", e.Digest)
	}
	return q, nil
}

// Prepare has the updater download the new image (the Hub keeps running).
func (di *DockerInstaller) Prepare(ctx context.Context, m *Manifest, _ string) error {
	q, err := imageQuery(m)
	if err != nil {
		return err
	}
	v := q.Get("version")
	st, err := di.Status(ctx)
	if err != nil {
		return err
	}
	if st.Problem != "" {
		return errors.New(st.Problem)
	}
	if st.Job.State == "pulled" && st.Job.Version == v {
		return nil
	}
	if err := di.call(ctx, http.MethodPost, "/pull", q, nil); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, di.PullTimeout)
	defer cancel()
	for {
		if !sleep(ctx, di.Poll) {
			return errors.New("downloading the new image took too long")
		}
		st, err := di.Status(ctx)
		if err != nil {
			continue
		}
		if st.Job.Version != v {
			continue
		}
		switch st.Job.State {
		case "pulled":
			return nil
		case "failed":
			return errors.New(st.Job.Message)
		}
	}
}

// Install asks the updater to recreate the Hub from the new image.
func (di *DockerInstaller) Install(ctx context.Context, m *Manifest, _ string) error {
	q, err := imageQuery(m)
	if err != nil {
		return err
	}
	return di.call(ctx, http.MethodPost, "/update", q, nil)
}

// Wait returns the updater's reason once it reports the job failed.
func (di *DockerInstaller) Wait(ctx context.Context, version string) error {
	ctx, cancel := context.WithTimeout(ctx, di.InstallTimeout)
	defer cancel()
	for sleep(ctx, di.Poll) {
		st, err := di.Status(ctx)
		if err == nil && st.Job.Version == version && st.Job.State == "failed" {
			return errors.New(st.Job.Message)
		}
	}
	return errors.New("the updater didn't finish the update in time")
}

// FailureReason asks the updater why version isn't running.
func (di *DockerInstaller) FailureReason(ctx context.Context, version string) string {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	st, err := di.Status(ctx)
	if err == nil && st.Job.Version == version && st.Job.State == "failed" {
		return st.Job.Message
	}
	return ""
}

// Started does nothing: the updater checks the new Hub over HTTP.
func (di *DockerInstaller) Started(context.Context) {}
