package updates

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSplitImage(t *testing.T) {
	cases := map[string][2]string{
		"ghcr.io/theoriuhd/postern-hub:latest":        {"ghcr.io/theoriuhd/postern-hub", "latest"},
		"ghcr.io/theoriuhd/postern-hub":               {"ghcr.io/theoriuhd/postern-hub", "latest"},
		"ghcr.io/theoriuhd/postern-hub:0.9.0":         {"ghcr.io/theoriuhd/postern-hub", "0.9.0"},
		"localhost:5000/postern-hub:1.0.0":            {"localhost:5000/postern-hub", "1.0.0"},
		"localhost:5000/postern-hub":                  {"localhost:5000/postern-hub", "latest"},
		"ghcr.io/theoriuhd/postern-hub@sha256:abc":    {"ghcr.io/theoriuhd/postern-hub", "latest"},
		"ghcr.io/theoriuhd/postern-hub:1.0@sha256:ab": {"ghcr.io/theoriuhd/postern-hub", "1.0"},
	}
	for in, want := range cases {
		if r, tag := SplitImage(in); r != want[0] || tag != want[1] {
			t.Errorf("SplitImage(%s) = %s %s", in, r, tag)
		}
	}
}

func TestUpdaterPlan(t *testing.T) {
	u := &Updater{Repo: DefaultImageRepo}
	c := &container{}
	for image, ok := range map[string]bool{
		"ghcr.io/theoriuhd/postern-hub:latest": true,
		"ghcr.io/theoriuhd/postern-hub":        true,
		"ghcr.io/theoriuhd/postern-hub:0.8.0":  false, // pinned in .env
		"ghcr.io/theoriuhd/postern-hub:local":  false, // built from source
		"postern-hub:latest":                   false,
		"ghcr.io/someone/postern-hub:latest":   false,
	} {
		c.Config.Image = image
		_, _, err := u.plan(c)
		if (err == nil) != ok {
			t.Errorf("%s: %v", image, err)
		}
	}
	c.Config.Image = "ghcr.io/theoriuhd/postern-hub:0.8.0"
	if _, _, err := u.plan(c); err == nil || !strings.Contains(err.Error(), "POSTERN_VERSION") {
		t.Errorf("pinned tag explanation: %v", err)
	}
}

const inspectJSON = `{
  "Id": "aaaaaaaaaaaa1111111111111111111111111111111111111111111111111111",
  "Name": "/postern-hub-1",
  "Image": "sha256:old",
  "Config": {
    "Hostname": "aaaaaaaaaaaa",
    "Image": "ghcr.io/theoriuhd/postern-hub:latest",
    "Env": ["POSTERN_DATA_DIR=/data"],
    "Labels": {
      "com.docker.compose.project": "postern",
      "com.docker.compose.service": "hub",
      "com.docker.compose.image": "sha256:old",
      "org.opencontainers.image.version": "0.8.0"
    }
  },
  "HostConfig": {"Binds": null, "Mounts": [{"Type": "volume", "Source": "postern_postern-data", "Target": "/data"}], "Tmpfs": {"/tmp": ""}, "ReadonlyRootfs": true},
  "Mounts": [
    {"Type": "volume", "Name": "postern_postern-data", "Destination": "/data", "RW": true},
    {"Type": "volume", "Name": "0123anon", "Destination": "/key", "RW": true}
  ],
  "NetworkSettings": {"Networks": {
    "postern_default": {"Aliases": ["postern-hub-1", "hub", "aaaaaaaaaaaa"]},
    "postern_updater": {"Aliases": ["hub"], "IPAMConfig": null}
  }}
}`

func TestCreateBody(t *testing.T) {
	var raw map[string]json.RawMessage
	_ = json.Unmarshal([]byte(inspectJSON), &raw)
	var c container
	_ = json.Unmarshal([]byte(inspectJSON), &c)
	c.Raw = raw
	body, err := createBody(&c, "sha256:new")
	if err != nil {
		t.Fatal(err)
	}
	if body["Image"] != "ghcr.io/theoriuhd/postern-hub:latest" {
		t.Errorf("image %v (must stay the compose file's name)", body["Image"])
	}
	if _, ok := body["Hostname"]; ok {
		t.Error("the old container's id kept as hostname")
	}
	labels := body["Labels"].(map[string]any)
	if labels["com.docker.compose.image"] != "sha256:new" || labels["org.opencontainers.image.version"] != nil || labels["com.docker.compose.service"] != "hub" {
		t.Errorf("labels %v", labels)
	}
	host := body["HostConfig"].(map[string]any)
	if host["ReadonlyRootfs"] != true {
		t.Error("host config lost")
	}
	mounts := host["Mounts"].([]any)
	if len(mounts) != 2 || mounts[1].(map[string]any)["Source"] != "0123anon" || mounts[1].(map[string]any)["Target"] != "/key" {
		t.Errorf("mounts %v (the anonymous /key volume must come along)", mounts)
	}
	eps := body["NetworkingConfig"].(map[string]any)["EndpointsConfig"].(map[string]any)
	def := eps["postern_default"].(map[string]any)["Aliases"].([]string)
	if strings.Join(def, ",") != "postern-hub-1,hub" {
		t.Errorf("aliases %v", def)
	}
	if _, ok := eps["postern_updater"]; !ok {
		t.Error("second network lost")
	}
}

// fakeDocker is enough of the Engine API for one update.
type fakeDocker struct {
	mu        sync.Mutex
	calls     []string
	pullErr   string
	created   map[string]any
	hubHealth func() string // the version the Hub answers with
	newID     string
	started   []string
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	p := r.URL.Path
	switch {
	case r.Method == "GET" && p == "/containers/updater-id/json":
		_, _ = io.WriteString(w, `{"Id":"updater-id","Name":"/postern-updater-1","Config":{"Image":"x","Labels":{"com.docker.compose.project":"postern"}}}`)
	case r.Method == "GET" && p == "/containers/json":
		if !strings.Contains(r.URL.Query().Get("filters"), "com.docker.compose.service=hub") {
			http.Error(w, "bad filter", 400)
			return
		}
		_, _ = io.WriteString(w, `[{"Id":"aaaaaaaaaaaa1111111111111111111111111111111111111111111111111111"}]`)
	case r.Method == "GET" && strings.HasPrefix(p, "/containers/aaaaaaaaaaaa"):
		_, _ = io.WriteString(w, inspectJSON)
	case r.Method == "POST" && p == "/images/create":
		if f.pullErr != "" {
			_, _ = io.WriteString(w, `{"status":"Pulling"}`+"\n"+`{"error":"`+f.pullErr+`"}`+"\n")
			return
		}
		_, _ = io.WriteString(w, `{"status":"Pulling"}`+"\n"+`{"status":"Downloaded newer image"}`+"\n")
	case r.Method == "GET" && strings.HasPrefix(p, "/images/") && strings.HasSuffix(p, "/json"):
		_, _ = io.WriteString(w, `{"Id":"sha256:new"}`)
	case r.Method == "POST" && strings.HasSuffix(p, "/tag"):
		f.calls[len(f.calls)-1] += " " + r.URL.Query().Get("repo") + ":" + r.URL.Query().Get("tag")
		w.WriteHeader(201)
	case r.Method == "POST" && p == "/containers/create":
		_ = json.NewDecoder(r.Body).Decode(&f.created)
		f.newID = "bbbb"
		_, _ = io.WriteString(w, `{"Id":"bbbb"}`)
	case r.Method == "POST" && strings.HasSuffix(p, "/start"):
		f.started = append(f.started, p)
		w.WriteHeader(204)
	case r.Method == "POST" && (strings.HasSuffix(p, "/stop") || strings.HasSuffix(p, "/rename")):
		if strings.HasSuffix(p, "/rename") {
			f.calls[len(f.calls)-1] += " " + r.URL.Query().Get("name")
		}
		w.WriteHeader(204)
	case r.Method == "DELETE":
		w.WriteHeader(204)
	default:
		http.Error(w, `{"message":"unexpected `+r.Method+" "+p+`"}`, 500)
	}
}

func (f *fakeDocker) callList() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, "\n")
}

func newTestUpdater(t *testing.T, version func() string) (*Updater, *fakeDocker, string) {
	t.Helper()
	fd := &fakeDocker{}
	docker := httptest.NewServer(fd)
	t.Cleanup(docker.Close)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"version":"`+version()+`"}`)
	}))
	t.Cleanup(hub.Close)
	tok := filepath.Join(t.TempDir(), "updater", "token")
	u := &Updater{
		Docker:        NewDockerAPI("tcp://" + strings.TrimPrefix(docker.URL, "http://")),
		Self:          "updater-id",
		Service:       "hub",
		Repo:          DefaultImageRepo,
		HealthURL:     hub.URL + "/api/v1/info",
		HealthTimeout: 300 * time.Millisecond,
		StopTimeout:   time.Second,
		TokenFile:     tok,
		Log:           slog.New(slog.DiscardHandler),
		HTTP:          &http.Client{Timeout: time.Second},
	}
	if err := u.ensureToken(); err != nil {
		t.Fatal(err)
	}
	return u, fd, tok
}

func waitJob(t *testing.T, u *Updater, states ...string) UpdaterJob {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		j := u.Job()
		for _, s := range states {
			if j.State == s {
				return j
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job stuck in %+v", u.Job())
	return UpdaterJob{}
}

func TestUpdaterRecreatesHub(t *testing.T) {
	var mu sync.Mutex
	running := "0.8.0"
	u, fd, tok := newTestUpdater(t, func() string { mu.Lock(); defer mu.Unlock(); return running })
	srv := httptest.NewServer(u)
	defer srv.Close()
	di := NewDockerInstaller(srv.URL, tok)
	di.Poll = 5 * time.Millisecond
	ctx := context.Background()

	st, err := di.Status(ctx)
	if err != nil || st.Problem != "" || st.Image != "ghcr.io/theoriuhd/postern-hub:latest" {
		t.Fatalf("status %+v %v", st, err)
	}
	digest := "sha256:" + strings.Repeat("cd", 32)
	m := &Manifest{Version: "0.9.0", Files: map[string]FileEntry{ImageTarget: {Image: DefaultImageRepo, Tag: "0.9.0", Digest: digest}}}
	if err := di.Prepare(ctx, m, "stable"); err != nil {
		t.Fatal(err)
	}
	if j := u.Job(); j.State != "pulled" || j.Version != "0.9.0" {
		t.Fatalf("after pull %+v", j)
	}
	// The new container answers with the new version once started.
	mu.Lock()
	running = "0.9.0"
	mu.Unlock()
	if err := di.Install(ctx, m, "stable"); err != nil {
		t.Fatal(err)
	}
	j := waitJob(t, u, "done", "failed")
	if j.State != "done" {
		t.Fatalf("job %+v\n%s", j, fd.callList())
	}
	calls := fd.callList()
	for _, want := range []string{
		"POST /images/create",
		"GET /images/ghcr.io/theoriuhd/postern-hub@" + digest + "/json",
		"POST /images/sha256:new/tag ghcr.io/theoriuhd/postern-hub:0.9.0",
		"POST /images/sha256:new/tag ghcr.io/theoriuhd/postern-hub:latest",
		"POST /containers/aaaaaaaaaaaa1111111111111111111111111111111111111111111111111111/stop",
		"rename postern-hub-1-old",
		"POST /containers/create",
		"POST /containers/bbbb/start",
		"DELETE /containers/aaaaaaaaaaaa",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("missing %q in\n%s", want, calls)
		}
	}
	if fd.created["Image"] != "ghcr.io/theoriuhd/postern-hub:latest" {
		t.Errorf("created %v", fd.created["Image"])
	}
}

func TestUpdaterRollsBack(t *testing.T) {
	u, fd, tok := newTestUpdater(t, func() string { return "0.8.0" }) // the new version never answers
	srv := httptest.NewServer(u)
	defer srv.Close()
	di := NewDockerInstaller(srv.URL, tok)
	di.Poll = 5 * time.Millisecond
	m := &Manifest{Version: "0.9.0", Files: map[string]FileEntry{ImageTarget: {Image: DefaultImageRepo, Tag: "0.9.0"}}}
	if err := di.Install(context.Background(), m, "stable"); err != nil {
		t.Fatal(err)
	}
	j := waitJob(t, u, "done", "failed")
	if j.State != "failed" || !strings.Contains(j.Message, "went back to the old version") {
		t.Fatalf("job %+v", j)
	}
	// The job says "failed" just before the old Hub starts (it asks for the reason then).
	oldStart := "POST /containers/aaaaaaaaaaaa1111111111111111111111111111111111111111111111111111/start"
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end) && !strings.Contains(fd.callList(), oldStart); {
		time.Sleep(5 * time.Millisecond)
	}
	calls := fd.callList()
	for _, want := range []string{
		"POST /containers/bbbb/stop",
		"DELETE /containers/bbbb",
		"POST /images/sha256:old/tag ghcr.io/theoriuhd/postern-hub:latest",
		"rename postern-hub-1\n",
		"POST /containers/aaaaaaaaaaaa1111111111111111111111111111111111111111111111111111/start",
	} {
		if !strings.Contains(calls+"\n", want) {
			t.Errorf("missing %q in\n%s", want, calls)
		}
	}
	if strings.Contains(calls, "DELETE /containers/aaaa") {
		t.Error("removed the old container")
	}
	// The Hub that starts again learns why.
	if r := di.FailureReason(context.Background(), "0.9.0"); !strings.Contains(r, "went back") {
		t.Fatalf("reason %q", r)
	}
}

func TestUpdaterPullFailure(t *testing.T) {
	u, fd, tok := newTestUpdater(t, func() string { return "0.8.0" })
	fd.pullErr = "manifest unknown"
	srv := httptest.NewServer(u)
	defer srv.Close()
	di := NewDockerInstaller(srv.URL, tok)
	di.Poll = 5 * time.Millisecond
	m := &Manifest{Version: "0.9.0", Files: map[string]FileEntry{ImageTarget: {Image: DefaultImageRepo, Tag: "0.9.0"}}}
	err := di.Prepare(context.Background(), m, "stable")
	if err == nil || !strings.Contains(err.Error(), "manifest unknown") {
		t.Fatalf("%v", err)
	}
	if strings.Contains(fd.callList(), "/stop") {
		t.Fatal("stopped the Hub after a failed pull")
	}
}

func TestUpdaterAuth(t *testing.T) {
	u, _, tok := newTestUpdater(t, func() string { return "0.8.0" })
	srv := httptest.NewServer(u)
	defer srv.Close()
	for _, h := range []string{"", "Bearer wrong", "Basic x"} {
		req, _ := http.NewRequest("POST", srv.URL+"/update?version=0.9.0", nil)
		if h != "" {
			req.Header.Set("Authorization", h)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 401 {
			t.Errorf("%q: %d", h, res.StatusCode)
		}
	}
	b, _ := os.ReadFile(tok)
	if fi, _ := os.Stat(tok); (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o644) || len(strings.TrimSpace(string(b))) != 64 {
		t.Fatalf("token file %v %q", fi.Mode(), b)
	}
	// Bad versions are refused before anything happens.
	di := NewDockerInstaller(srv.URL, tok)
	for _, v := range []string{"latest", "v1.0.0", "1.0.0;rm", "../x"} {
		if err := di.call(context.Background(), "POST", "/pull", map[string][]string{"version": {v}}, nil); err == nil {
			t.Errorf("version %q accepted", v)
		}
	}
	// A token is kept across restarts.
	before, _ := os.ReadFile(tok)
	_ = u.ensureToken()
	if after, _ := os.ReadFile(tok); string(after) != string(before) {
		t.Fatal("token changed on restart")
	}
}

func TestDockerInstallerImageChecks(t *testing.T) {
	if _, err := imageQuery(&Manifest{Version: "0.9.0", Files: map[string]FileEntry{}}); err == nil {
		t.Error("no image target accepted")
	}
	if _, err := imageQuery(&Manifest{Version: "0.9.0", Files: map[string]FileEntry{ImageTarget: {Image: "x", Tag: "0.8.0"}}}); err == nil {
		t.Error("mismatched tag accepted")
	}
	if _, err := imageQuery(&Manifest{Version: "0.9.0", Files: map[string]FileEntry{ImageTarget: {Image: "x", Tag: "0.9.0", Digest: "sha256:abc"}}}); err == nil {
		t.Error("bad digest accepted")
	}
	d := "sha256:" + strings.Repeat("ab", 32)
	q, err := imageQuery(&Manifest{Version: "0.9.0", Files: map[string]FileEntry{ImageTarget: {Image: "x", Tag: "0.9.0", Digest: d}}})
	if err != nil || q.Get("digest") != d || q.Get("version") != "0.9.0" {
		t.Errorf("%v %v", q, err)
	}
	di := NewDockerInstaller("http://127.0.0.1:1", filepath.Join(t.TempDir(), "missing"))
	if _, err := di.Status(context.Background()); err == nil || !strings.Contains(err.Error(), "token") {
		t.Errorf("missing token: %v", err)
	}
}
