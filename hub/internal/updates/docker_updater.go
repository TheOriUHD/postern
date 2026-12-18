package updates

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Updater is the compose `updater` service: `postern-hub updater`. It holds
// the Docker socket so the Hub never does, and it can do exactly two things:
// download the Hub image of a version, and recreate the Hub's container from
// it, putting the old container back if the new Hub doesn't answer with the
// new version in time. It talks to the Docker Engine API directly (no
// docker CLI in the image).
type Updater struct {
	Docker *DockerAPI
	// Self is this container's id (its hostname); the Hub is the container
	// of the same compose project whose service is Service.
	Self    string
	Service string
	// Repo is the image the Hub must run (ghcr.io/theoriuhd/postern-hub).
	Repo string
	// HealthURL answers with the Hub's HubInfo (http://hub:8080/api/v1/info).
	HealthURL     string
	HealthTimeout time.Duration
	StopTimeout   time.Duration
	TokenFile     string
	Log           *slog.Logger
	HTTP          *http.Client

	mu      sync.Mutex
	job     UpdaterJob
	running bool
}

// DefaultImageRepo is the Hub's image.
const DefaultImageRepo = "ghcr.io/theoriuhd/postern-hub"

// UpdaterFeatures lists what this updater can do (GET /status).
var UpdaterFeatures = []string{"pull", "update", "rollback"}

// RunUpdater starts the updater from the environment and serves until ctx ends.
func RunUpdater(ctx context.Context, getenv func(string) string, log *slog.Logger) error {
	env := func(k, def string) string {
		if v := getenv(k); v != "" {
			return v
		}
		return def
	}
	host, _ := os.Hostname()
	u := &Updater{
		Docker:        NewDockerAPI(env("DOCKER_HOST", "unix:///var/run/docker.sock")),
		Self:          env("HOSTNAME", host),
		Service:       env("POSTERN_UPDATER_SERVICE", "hub"),
		Repo:          env("POSTERN_UPDATER_IMAGE", DefaultImageRepo),
		HealthURL:     env("POSTERN_UPDATER_HUB_URL", "http://hub:8080") + "/api/v1/info",
		HealthTimeout: 2 * time.Minute,
		StopTimeout:   30 * time.Second,
		TokenFile:     env(EnvUpdaterTokenFile, DefaultUpdaterTokenFile),
		Log:           log,
		HTTP:          &http.Client{Timeout: 5 * time.Second},
	}
	if d, err := time.ParseDuration(getenv("POSTERN_UPDATER_HEALTH_TIMEOUT")); err == nil && d > 0 {
		u.HealthTimeout = d
	}
	if err := u.ensureToken(); err != nil {
		return err
	}
	addr := env("POSTERN_UPDATER_LISTEN", ":7342")
	srv := &http.Server{Addr: addr, Handler: u, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("updater listening", "addr", addr, "service", u.Service, "image", u.Repo)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// ensureToken creates the shared token on first start. The file is
// readable by the Hub's user (the volume is mounted read-only there).
func (u *Updater) ensureToken() error {
	if b, err := os.ReadFile(u.TokenFile); err == nil && len(bytes.TrimSpace(b)) >= 32 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(u.TokenFile), 0o755); err != nil {
		return err
	}
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return err
	}
	return writeFileAtomic(u.TokenFile, []byte(hex.EncodeToString(b[:])+"\n"), 0o644, false)
}

func (u *Updater) authorized(r *http.Request) bool {
	b, err := os.ReadFile(u.TokenFile)
	if err != nil {
		return false
	}
	want := strings.TrimSpace(string(b))
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && want != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// ServeHTTP is the updater's API: GET /status, POST /pull?version=,
// POST /update?version=.
func (u *Updater) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !u.authorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized."})
		return
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/status":
		st := UpdaterStatus{Features: UpdaterFeatures, Job: u.Job()}
		if c, err := u.hubContainer(r.Context()); err != nil {
			st.Problem = err.Error()
		} else {
			st.Image = c.Config.Image
			if _, _, err := u.plan(c); err != nil {
				st.Problem = err.Error()
			}
		}
		writeJSON(w, http.StatusOK, st)
	case r.Method == http.MethodPost && (r.URL.Path == "/pull" || r.URL.Path == "/update"):
		v := r.URL.Query().Get("version")
		if _, ok := ParseVersion(v); !ok || strings.HasPrefix(v, "v") || len(v) > 64 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("%q isn't a version.", truncate(v, 40))})
			return
		}
		digest := r.URL.Query().Get("digest")
		if digest != "" && !ValidDigest(digest) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "That isn't an image digest."})
			return
		}
		u.mu.Lock()
		if u.running {
			job := u.job
			u.mu.Unlock()
			writeJSON(w, http.StatusConflict, map[string]any{"error": "An update is already running.", "job": job})
			return
		}
		u.running = true
		state := "pulling"
		u.job = UpdaterJob{State: state, Version: v, StartedAt: time.Now().UTC()}
		job := u.job
		u.mu.Unlock()
		restart := r.URL.Path == "/update"
		// Answered before the work: recreating the Hub ends the connection that asked.
		go u.run(context.WithoutCancel(r.Context()), v, digest, restart)
		writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Not found."})
	}
}

// Job is the current or last job.
func (u *Updater) Job() UpdaterJob {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.job.State == "" {
		return UpdaterJob{State: "idle"}
	}
	return u.job
}

func (u *Updater) setJob(state, msg string) {
	u.mu.Lock()
	u.job.State, u.job.Message = state, msg
	if state == "pulled" || state == "done" || state == "failed" {
		u.job.FinishedAt = time.Now().UTC()
	}
	u.mu.Unlock()
}

func (u *Updater) run(ctx context.Context, version, digest string, restart bool) {
	defer func() {
		u.mu.Lock()
		u.running = false
		u.mu.Unlock()
	}()
	err := u.update(ctx, version, digest, restart)
	if err != nil {
		u.Log.Error("update failed", "version", version, "err", err)
		// setJob(failed) happens in update before the old Hub starts again
		// (it asks for the reason on start); this covers the other paths.
		if j := u.Job(); j.State != "failed" {
			u.setJob("failed", err.Error())
		}
		return
	}
	if restart {
		u.setJob("done", "")
		u.Log.Info("updated", "version", version)
	} else {
		u.setJob("pulled", "")
	}
}

// plan checks the Hub's container can be updated here: it runs Postern's
// own image under the moving tag "latest". It returns the repository and tag.
func (u *Updater) plan(c *container) (repo, tag string, err error) {
	repo, tag = SplitImage(c.Config.Image)
	if repo != u.Repo {
		return "", "", fmt.Errorf("this Hub runs the image %s, not %s; update it by building its image again", c.Config.Image, u.Repo)
	}
	if tag != "latest" {
		return "", "", fmt.Errorf("the compose file pins the Hub's image to %s (POSTERN_VERSION in .env). Set POSTERN_VERSION=latest (or remove it) and run docker compose up -d once to let the Hub update itself", tag)
	}
	return repo, tag, nil
}

// SplitImage splits "registry/repo:tag" (tag "latest" when there is none;
// a digest is dropped).
func SplitImage(image string) (repo, tag string) {
	name, _, _ := strings.Cut(image, "@")
	slash := strings.LastIndex(name, "/")
	if i := strings.LastIndex(name, ":"); i > slash {
		return name[:i], name[i+1:]
	}
	return name, "latest"
}

func (u *Updater) update(ctx context.Context, version, digest string, restart bool) error {
	c, err := u.hubContainer(ctx)
	if err != nil {
		return err
	}
	repo, tag, err := u.plan(c)
	if err != nil {
		return err
	}
	target := repo + ":" + version
	if digest != "" {
		// Exactly the image the release published, then named by its version.
		if err := u.Docker.Pull(ctx, repo, digest); err != nil {
			return fmt.Errorf("the image %s@%s can't be downloaded: %w", repo, digest, err)
		}
		id, err := u.Docker.ImageID(ctx, repo+"@"+digest)
		if err != nil {
			return err
		}
		if err := u.Docker.Tag(ctx, id, repo, version); err != nil {
			return err
		}
	} else if err := u.Docker.Pull(ctx, repo, version); err != nil {
		return fmt.Errorf("the image %s can't be downloaded: %w", target, err)
	}
	if !restart {
		return nil
	}
	u.setJob("restarting", "")
	newImage, err := u.Docker.ImageID(ctx, target)
	if err != nil {
		return err
	}
	if newImage == c.Image {
		return fmt.Errorf("the Hub already runs the image of %s", version)
	}
	return u.recreate(ctx, c, repo, tag, newImage, version)
}

// recreate replaces the Hub's container by one from newImage with the same
// settings, and puts the old one back if the new Hub doesn't come up.
func (u *Updater) recreate(ctx context.Context, c *container, repo, tag, newImage, version string) error {
	d := u.Docker
	name := strings.TrimPrefix(c.Name, "/")
	oldName := name + "-old"
	// The compose file's tag follows the new image, so `docker compose up -d`
	// keeps the new version instead of going back to the old one.
	if err := d.Tag(ctx, newImage, repo, tag); err != nil {
		return err
	}
	body, err := createBody(c, newImage)
	if err != nil {
		return err
	}
	u.Log.Info("stopping the Hub", "container", name)
	if err := d.Stop(ctx, c.ID, u.StopTimeout); err != nil {
		_ = d.Tag(ctx, c.Image, repo, tag)
		return err
	}
	if err := d.Rename(ctx, c.ID, oldName); err != nil {
		_ = d.Tag(ctx, c.Image, repo, tag)
		_ = d.Start(ctx, c.ID)
		return err
	}
	newID, err := d.Create(ctx, name, body)
	if err == nil {
		err = d.Start(ctx, newID)
	}
	if err == nil && u.waitHealthy(ctx, version) {
		_ = d.Remove(ctx, c.ID)
		return nil
	}
	reason := fmt.Sprintf("Version %s didn't start within %s, so the Hub went back to the old version.", version, u.HealthTimeout)
	if err != nil {
		reason = fmt.Sprintf("Version %s couldn't be started (%v), so the Hub went back to the old version.", version, err)
	}
	u.Log.Warn("rolling back", "reason", reason)
	if newID != "" {
		_ = d.Stop(ctx, newID, 10*time.Second)
		_ = d.Remove(ctx, newID)
	}
	_ = d.Tag(ctx, c.Image, repo, tag)
	if rerr := d.Rename(ctx, c.ID, name); rerr != nil {
		reason += " Renaming the old container back failed: " + rerr.Error()
	}
	// Failed before the old Hub starts: it asks for the reason on start.
	u.setJob("failed", reason)
	if serr := d.Start(ctx, c.ID); serr != nil {
		reason += " Starting it again failed: " + serr.Error()
		u.setJob("failed", reason)
	}
	return errors.New(reason)
}

func (u *Updater) waitHealthy(ctx context.Context, version string) bool {
	deadline := time.Now().Add(u.HealthTimeout)
	for time.Now().Before(deadline) {
		if v, err := u.hubVersion(ctx); err == nil && v == version {
			return true
		}
		if !sleep(ctx, time.Second) {
			return false
		}
	}
	return false
}

func (u *Updater) hubVersion(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.HealthURL, nil)
	if err != nil {
		return "", err
	}
	res, err := u.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var info struct {
		Version string `json:"version"`
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s", res.Status)
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&info)
	return info.Version, err
}

// hubContainer finds the Hub's container: same compose project as this one.
func (u *Updater) hubContainer(ctx context.Context) (*container, error) {
	me, err := u.Docker.Inspect(ctx, u.Self)
	if err != nil {
		return nil, fmt.Errorf("the updater can't inspect itself (is the Docker socket mounted?): %w", err)
	}
	project := me.Config.Labels["com.docker.compose.project"]
	if project == "" {
		return nil, errors.New("the updater must run as a service of the Postern compose project")
	}
	ids, err := u.Docker.List(ctx, map[string][]string{"label": {
		"com.docker.compose.project=" + project,
		"com.docker.compose.service=" + u.Service,
	}})
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("no %s container in the compose project %s", u.Service, project)
	}
	return u.Docker.Inspect(ctx, ids[0])
}

// container is the part of `docker inspect` the updater uses; Raw keeps
// the whole answer for the recreate.
type container struct {
	ID     string `json:"Id"`
	Name   string `json:"Name"`
	Image  string `json:"Image"`
	Config struct {
		Image    string            `json:"Image"`
		Hostname string            `json:"Hostname"`
		Labels   map[string]string `json:"Labels"`
	} `json:"Config"`
	Raw map[string]json.RawMessage `json:"-"`
}

// createBody turns an inspected container into a create request for the
// same container on newImage: same config, mounts, networks and aliases.
func createBody(c *container, newImage string) (map[string]any, error) {
	var cfg map[string]any
	if err := json.Unmarshal(c.Raw["Config"], &cfg); err != nil {
		return nil, fmt.Errorf("container config: %w", err)
	}
	var host map[string]any
	if err := json.Unmarshal(c.Raw["HostConfig"], &host); err != nil {
		return nil, fmt.Errorf("container host config: %w", err)
	}
	var netset struct {
		Networks map[string]struct {
			Aliases    []string       `json:"Aliases"`
			IPAMConfig map[string]any `json:"IPAMConfig"`
			Links      []string       `json:"Links"`
			DriverOpts map[string]any `json:"DriverOpts"`
		} `json:"Networks"`
	}
	_ = json.Unmarshal(c.Raw["NetworkSettings"], &netset)
	var mounts []struct {
		Type        string `json:"Type"`
		Name        string `json:"Name"`
		Destination string `json:"Destination"`
		RW          bool   `json:"RW"`
	}
	_ = json.Unmarshal(c.Raw["Mounts"], &mounts)
	// Volumes the container got without the compose file naming them (the
	// image's VOLUME /data and /key when no volume is mounted there): the
	// new container must get the same ones, or the data would seem gone.
	declared := map[string]bool{}
	if binds, ok := host["Binds"].([]any); ok {
		for _, b := range binds {
			if parts := strings.Split(fmt.Sprint(b), ":"); len(parts) >= 2 {
				declared[parts[1]] = true
			}
		}
	}
	hostMounts, _ := host["Mounts"].([]any)
	for _, m := range hostMounts {
		if mm, ok := m.(map[string]any); ok {
			declared[fmt.Sprint(mm["Target"])] = true
		}
	}
	if tmpfs, ok := host["Tmpfs"].(map[string]any); ok {
		for k := range tmpfs {
			declared[k] = true
		}
	}
	for _, m := range mounts {
		if m.Type == "volume" && m.Name != "" && !declared[m.Destination] {
			hostMounts = append(hostMounts, map[string]any{"Type": "volume", "Source": m.Name, "Target": m.Destination, "ReadOnly": !m.RW})
		}
	}
	if len(hostMounts) > 0 {
		host["Mounts"] = hostMounts
	}

	// Config.Image keeps its name (repo:latest, now the new image): that
	// is what compose compares with the compose file.
	if h, _ := cfg["Hostname"].(string); h != "" && strings.HasPrefix(c.ID, h) {
		delete(cfg, "Hostname") // the old container's id
	}
	if labels, ok := cfg["Labels"].(map[string]any); ok {
		for k := range labels {
			// The old image's labels (version, revision) come from the image again.
			if strings.HasPrefix(k, "org.opencontainers.image.") {
				delete(labels, k)
			}
		}
		if _, ok := labels["com.docker.compose.image"]; ok {
			labels["com.docker.compose.image"] = newImage
		}
	}
	short := c.ID
	if len(short) > 12 {
		short = short[:12]
	}
	endpoints := map[string]any{}
	for name, n := range netset.Networks {
		var aliases []string
		for _, a := range n.Aliases {
			if a != short && a != c.ID {
				aliases = append(aliases, a)
			}
		}
		ep := map[string]any{"Aliases": aliases}
		if n.IPAMConfig != nil {
			ep["IPAMConfig"] = n.IPAMConfig
		}
		if len(n.Links) > 0 {
			ep["Links"] = n.Links
		}
		if n.DriverOpts != nil {
			ep["DriverOpts"] = n.DriverOpts
		}
		endpoints[name] = ep
	}
	cfg["HostConfig"] = host
	cfg["NetworkingConfig"] = map[string]any{"EndpointsConfig": endpoints}
	return cfg, nil
}

// ─── Docker Engine API ───

// DockerAPI is a minimal Docker Engine API client.
type DockerAPI struct {
	c    *http.Client
	base string
}

// NewDockerAPI connects to host ("unix:///var/run/docker.sock" or "tcp://h:2375").
func NewDockerAPI(host string) *DockerAPI {
	if sock, ok := strings.CutPrefix(host, "unix://"); ok {
		tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		}}
		return &DockerAPI{c: &http.Client{Transport: tr}, base: "http://docker"}
	}
	return &DockerAPI{c: &http.Client{}, base: "http://" + strings.TrimPrefix(host, "tcp://")}
}

func (d *DockerAPI) do(ctx context.Context, method, path string, q url.Values, body any) (*http.Response, error) {
	u := d.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := d.c.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 && res.StatusCode != http.StatusNotModified {
		defer res.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		var e struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(b, &e) == nil && e.Message != "" {
			return nil, fmt.Errorf("docker: %s", e.Message)
		}
		return nil, fmt.Errorf("docker: %s %s: %s", method, path, res.Status)
	}
	return res, nil
}

func (d *DockerAPI) simple(ctx context.Context, method, path string, q url.Values, body, out any) error {
	res, err := d.do(ctx, method, path, q, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if out != nil {
		return json.NewDecoder(res.Body).Decode(out)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	return nil
}

// Inspect returns a container.
func (d *DockerAPI) Inspect(ctx context.Context, id string) (*container, error) {
	var raw map[string]json.RawMessage
	if err := d.simple(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/json", nil, nil, &raw); err != nil {
		return nil, err
	}
	b, _ := json.Marshal(raw)
	var c container
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	c.Raw = raw
	return &c, nil
}

// List returns the ids of all containers matching filters.
func (d *DockerAPI) List(ctx context.Context, filters map[string][]string) ([]string, error) {
	f, _ := json.Marshal(filters)
	var out []struct {
		ID string `json:"Id"`
	}
	if err := d.simple(ctx, http.MethodGet, "/containers/json", url.Values{"all": {"1"}, "filters": {string(f)}}, nil, &out); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(out))
	for _, c := range out {
		ids = append(ids, c.ID)
	}
	return ids, nil
}

// Pull downloads repo:tag; the error is the one the registry gave.
func (d *DockerAPI) Pull(ctx context.Context, repo, tag string) error {
	res, err := d.do(ctx, http.MethodPost, "/images/create", url.Values{"fromImage": {repo}, "tag": {tag}}, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var ev struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) == nil && ev.Error != "" {
			return errors.New(ev.Error)
		}
	}
	return sc.Err()
}

// ImageID returns the id of an image reference.
func (d *DockerAPI) ImageID(ctx context.Context, ref string) (string, error) {
	var out struct {
		ID string `json:"Id"`
	}
	if err := d.simple(ctx, http.MethodGet, "/images/"+ref+"/json", nil, nil, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// Tag tags image as repo:tag.
func (d *DockerAPI) Tag(ctx context.Context, image, repo, tag string) error {
	return d.simple(ctx, http.MethodPost, "/images/"+image+"/tag", url.Values{"repo": {repo}, "tag": {tag}}, nil, nil)
}

// Stop stops a container (no error when it is stopped already).
func (d *DockerAPI) Stop(ctx context.Context, id string, timeout time.Duration) error {
	return d.simple(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/stop", url.Values{"t": {fmt.Sprint(int(timeout.Seconds()))}}, nil, nil)
}

// Start starts a container.
func (d *DockerAPI) Start(ctx context.Context, id string) error {
	return d.simple(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/start", nil, nil, nil)
}

// Rename renames a container.
func (d *DockerAPI) Rename(ctx context.Context, id, name string) error {
	return d.simple(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/rename", url.Values{"name": {name}}, nil, nil)
}

// Remove removes a container; its volumes stay (the new one uses them).
func (d *DockerAPI) Remove(ctx context.Context, id string) error {
	return d.simple(ctx, http.MethodDelete, "/containers/"+url.PathEscape(id), url.Values{"force": {"1"}}, nil, nil)
}

// Create creates a container and returns its id.
func (d *DockerAPI) Create(ctx context.Context, name string, body map[string]any) (string, error) {
	var out struct {
		ID string `json:"Id"`
	}
	if err := d.simple(ctx, http.MethodPost, "/containers/create", url.Values{"name": {name}}, body, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}
