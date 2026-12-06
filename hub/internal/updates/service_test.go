package updates

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type memKV struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *memKV) Get(_ context.Context, key string) (string, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.m[key]
	return v, ok, nil
}

func (k *memKV) Set(_ context.Context, key, value string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil {
		k.m = map[string]string{}
	}
	k.m[key] = value
	return nil
}

func (k *memKV) Delete(_ context.Context, key string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.m, key)
	return nil
}

type fakeInstaller struct {
	mu         sync.Mutex
	prepared   []string
	installed  []string
	prepareErr error
	waitErr    error
	reason     string
}

func (f *fakeInstaller) Prepare(_ context.Context, m *Manifest, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prepared = append(f.prepared, m.Version)
	return f.prepareErr
}

func (f *fakeInstaller) Install(_ context.Context, m *Manifest, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.installed = append(f.installed, m.Version)
	return nil
}

func (f *fakeInstaller) Wait(context.Context, string) error { return f.waitErr }
func (f *fakeInstaller) FailureReason(context.Context, string) string {
	return f.reason
}
func (f *fakeInstaller) Started(context.Context) {}

func (f *fakeInstaller) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.prepared), len(f.installed)
}

// feed serves stable/latest.json and beta/latest.json.
func feed(t *testing.T, stable, beta string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/stable/latest.json":
			_, _ = w.Write([]byte(`{"schema":1,"version":"` + stable + `","notes":"https://example.org/n","files":{}}`))
		case "/beta/latest.json":
			_, _ = w.Write([]byte(`{"schema":1,"version":"` + beta + `","files":{}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type harness struct {
	s       *Service
	inst    *fakeInstaller
	kv      *memKV
	now     time.Time
	quiet   atomic.Bool
	mu      sync.Mutex
	announc []string
}

func newHarness(t *testing.T, current, stable, beta string) *harness {
	t.Helper()
	quietPoll, announceLead = 5*time.Millisecond, 0
	t.Cleanup(func() { quietPoll, announceLead = quietPollDefault, announceLeadDefault })
	h := &harness{inst: &fakeInstaller{waitErr: errors.New("the new version didn't come up")}, kv: &memKV{}, now: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)}
	h.quiet.Store(true)
	srv := feed(t, stable, beta)
	h.s = New(Options{
		Current:   current,
		Feed:      srv.URL + "/",
		Method:    MethodSystemd,
		Installer: h.inst,
		KV:        h.kv,
		Quiet:     h.quiet.Load,
		Busy:      func() []string { return []string{"send"} },
		Announce: func(v string, on bool) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if on {
				h.announc = append(h.announc, "on "+v)
			} else {
				h.announc = append(h.announc, "off "+v)
			}
		},
		Now:   func() time.Time { return h.now },
		Every: 50 * time.Millisecond,
	})
	return h
}

func TestServiceStatusAndChannels(t *testing.T) {
	h := newHarness(t, "0.9.0", "0.9.1", "0.9.2-beta.1")
	ctx := context.Background()
	st := h.s.Status(ctx)
	if st.Channel != "stable" || !st.Auto || st.Latest != nil || st.Available || !st.CanInstall || st.Method != MethodSystemd || st.State != "idle" {
		t.Fatalf("before a check: %+v", st)
	}
	if _, err := h.s.Check(ctx); err != nil {
		t.Fatal(err)
	}
	st = h.s.Status(ctx)
	if st.Latest == nil || st.Latest.Version != "0.9.1" || st.Latest.Notes != "https://example.org/n" || !st.Available || st.CheckedAt == "" {
		t.Fatalf("after check: %+v", st)
	}
	beta, off := ChannelBeta, false
	if err := h.s.SetSettings(ctx, &off, &beta); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.Check(ctx); err != nil {
		t.Fatal(err)
	}
	st = h.s.Status(ctx)
	if st.Channel != "beta" || st.Auto || st.Latest.Version != "0.9.2-beta.1" || !st.Available {
		t.Fatalf("beta: %+v", st)
	}
	bad := "nightly"
	if err := h.s.SetSettings(ctx, nil, &bad); err == nil {
		t.Fatal("unknown channel accepted")
	}
}

func TestServiceCheckErrors(t *testing.T) {
	h := newHarness(t, "0.9.0", "0.9.1", "0.9.2-beta.1")
	h.s.o.Feed = "http://127.0.0.1:1" // nothing listens
	if _, err := h.s.Check(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if st := h.s.Status(context.Background()); st.CheckError == "" || st.Latest != nil {
		t.Fatalf("%+v", st)
	}
}

func TestServiceAutoInstallBacksOff(t *testing.T) {
	h := newHarness(t, "0.9.0", "0.9.1", "0.9.1")
	ctx := context.Background()
	h.s.cycle(ctx)
	if p, i := h.inst.counts(); p != 1 || i != 1 {
		t.Fatalf("prepared %d installed %d", p, i)
	}
	st := h.s.Status(ctx)
	if st.State != "failed" || st.FailedVersion != "0.9.1" || !strings.Contains(st.Error, "didn't come up") || st.RetryAt == "" {
		t.Fatalf("after failure: %+v", st)
	}
	if strings.Join(h.announc, ",") != "on 0.9.1,off 0.9.1" {
		t.Fatalf("announcements %v", h.announc)
	}
	if _, ok, _ := h.kv.Get(ctx, kvPending); ok {
		t.Fatal("pending left after a failure the Hub saw itself")
	}
	// Not again within 5 minutes.
	h.now = h.now.Add(4 * time.Minute)
	h.s.cycle(ctx)
	if _, i := h.inst.counts(); i != 1 {
		t.Fatalf("retried after 4 minutes")
	}
	h.now = h.now.Add(time.Minute)
	h.s.cycle(ctx)
	if _, i := h.inst.counts(); i != 2 {
		t.Fatalf("not retried after 5 minutes")
	}
	// Then 15 minutes.
	h.now = h.now.Add(14 * time.Minute)
	h.s.cycle(ctx)
	if _, i := h.inst.counts(); i != 2 {
		t.Fatalf("retried after 14 minutes")
	}
	h.now = h.now.Add(time.Minute)
	h.s.cycle(ctx)
	if _, i := h.inst.counts(); i != 3 {
		t.Fatalf("not retried after 15 minutes")
	}
	// Then hourly.
	h.now = h.now.Add(59 * time.Minute)
	h.s.cycle(ctx)
	if _, i := h.inst.counts(); i != 3 {
		t.Fatalf("retried after 59 minutes")
	}
	// "Update now" doesn't wait for the pause.
	if err := h.s.InstallNow(ctx); err != nil {
		t.Fatal(err)
	}
	h.s.cycle(ctx)
	if _, i := h.inst.counts(); i != 4 {
		t.Fatalf("Update now didn't install")
	}
}

func TestServiceWaitsForQuiet(t *testing.T) {
	h := newHarness(t, "0.9.0", "0.9.1", "0.9.1")
	ctx := context.Background()
	h.quiet.Store(false)
	h.s.o.Every = time.Hour
	h.s.o.Now = time.Now // the quiet wait measures real time
	done := make(chan struct{})
	go func() {
		h.s.cycle(ctx)
		close(done)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for h.s.Status(ctx).State != "waiting" {
		if time.Now().After(deadline) {
			t.Fatalf("state %s", h.s.Status(ctx).State)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if st := h.s.Status(ctx); len(st.Busy) != 1 || st.Busy[0] != "send" {
		t.Fatalf("busy %v", st.Busy)
	}
	if p, i := h.inst.counts(); p != 1 || i != 0 {
		t.Fatalf("installed while busy: prepared %d installed %d", p, i)
	}
	h.quiet.Store(true)
	<-done
	if _, i := h.inst.counts(); i != 1 {
		t.Fatal("not installed once quiet")
	}
}

func TestServiceGivesUpWaitingUntilNextCheck(t *testing.T) {
	h := newHarness(t, "0.9.0", "0.9.1", "0.9.1")
	h.quiet.Store(false)
	h.s.o.Now = time.Now
	h.s.o.Every = 30 * time.Millisecond
	h.s.cycle(context.Background())
	if _, i := h.inst.counts(); i != 0 {
		t.Fatal("installed while busy")
	}
	if st := h.s.Status(context.Background()); st.State != "idle" || st.FailedVersion != "" {
		t.Fatalf("a busy Hub isn't a failure: %+v", st)
	}
}

func TestServiceRespectsSettingsAndVersions(t *testing.T) {
	ctx := context.Background()
	// Auto off: nothing happens by itself.
	h := newHarness(t, "0.9.0", "0.9.1", "0.9.1")
	off := false
	_ = h.s.SetSettings(ctx, &off, nil)
	h.s.cycle(ctx)
	if p, _ := h.inst.counts(); p != 0 {
		t.Fatal("installed with auto off")
	}
	// Up to date.
	h = newHarness(t, "0.9.1", "0.9.1", "0.9.1")
	h.s.cycle(ctx)
	if p, _ := h.inst.counts(); p != 0 {
		t.Fatal("installed the running version")
	}
	// Stable never installs a beta.
	h = newHarness(t, "0.9.0", "0.9.1-beta.1", "0.9.1-beta.1")
	h.s.cycle(ctx)
	if p, _ := h.inst.counts(); p != 0 {
		t.Fatal("stable installed a prerelease")
	}
	// Built from source: shows the newest version, installs nothing.
	h = newHarness(t, "dev", "0.9.1", "0.9.1")
	h.s.cycle(ctx)
	if p, _ := h.inst.counts(); p != 0 || h.s.CanInstall() {
		t.Fatal("a dev build updated itself")
	}
	if err := h.s.InstallNow(ctx); err == nil {
		t.Fatal("Update now on a dev build")
	}
}

func TestServicePrepareFailure(t *testing.T) {
	h := newHarness(t, "0.9.0", "0.9.1", "0.9.1")
	h.inst.prepareErr = ErrBadSignature
	h.s.cycle(context.Background())
	if _, i := h.inst.counts(); i != 0 {
		t.Fatal("installed after a bad signature")
	}
	if st := h.s.Status(context.Background()); st.FailedVersion != "0.9.1" || !strings.Contains(st.Error, "signature") {
		t.Fatalf("%+v", st)
	}
	if len(h.announc) != 0 {
		t.Fatalf("announced %v", h.announc)
	}
}

func TestServiceReconcile(t *testing.T) {
	ctx := context.Background()
	// The new version runs: the pending note and the version's failures go.
	h := newHarness(t, "0.9.1", "0.9.1", "0.9.1")
	_ = h.kv.Set(ctx, kvPending, `{"version":"0.9.1","from":"0.9.0"}`)
	_ = h.kv.Set(ctx, kvFailure, `{"version":"0.9.1","count":1,"reason":"x"}`)
	h.s.Reconcile(ctx)
	if _, ok, _ := h.kv.Get(ctx, kvPending); ok {
		t.Fatal("pending kept")
	}
	if h.s.failure(ctx) != nil {
		t.Fatal("failure kept after the update worked")
	}
	// The old version runs again: rolled back, remembered with the helper's reason.
	h = newHarness(t, "0.9.0", "0.9.1", "0.9.1")
	h.inst.reason = "Version 0.9.1 didn't start within 2m0s, so the Hub went back to 0.9.0."
	_ = h.kv.Set(ctx, kvPending, `{"version":"0.9.1","from":"0.9.0"}`)
	h.s.Reconcile(ctx)
	f := h.s.failure(ctx)
	if f == nil || f.Version != "0.9.1" || f.Reason != h.inst.reason || f.RetryAt != h.now.Add(5*time.Minute) {
		t.Fatalf("failure %+v", f)
	}
	// Without a reason from the installer.
	h = newHarness(t, "0.9.0", "0.9.1", "0.9.1")
	_ = h.kv.Set(ctx, kvPending, `{"version":"0.9.1","from":"0.9.0"}`)
	h.s.Reconcile(ctx)
	if f := h.s.failure(ctx); f == nil || !strings.Contains(f.Reason, "went back to 0.9.0") {
		t.Fatalf("failure %+v", f)
	}
}

func TestServiceOff(t *testing.T) {
	h := newHarness(t, "0.9.0", "0.9.1", "0.9.1")
	h.s.o.Off = true
	if _, err := h.s.Check(context.Background()); err == nil {
		t.Fatal("checked while off")
	}
	if st := h.s.Status(context.Background()); st.CanInstall || st.CheckError == "" {
		t.Fatalf("%+v", st)
	}
}

func TestDetectMethod(t *testing.T) {
	host := func(env map[string]string, exe string, files ...string) Host {
		return Host{
			Getenv: func(k string) string { return env[k] },
			Exists: func(p string) bool {
				for _, f := range files {
					if f == p {
						return true
					}
				}
				return false
			},
			Exe:  exe,
			GOOS: "linux",
		}
	}
	systemd := map[string]string{EnvSelfUpdate: "systemd", "INVOCATION_ID": "abc"}
	cases := []struct {
		name string
		h    Host
		want Method
	}{
		{"installer with helper units", host(systemd, "/usr/local/bin/postern-hub"), MethodSystemd},
		{"package with helper units", host(systemd, "/usr/bin/postern-hub", "/var/lib/dpkg/info/postern-hub.list"), MethodSystemd},
		{"systemd in a container", host(systemd, "/usr/local/bin/postern-hub", "/.dockerenv"), MethodSystemd},
		{"drop-in but not started by systemd", host(map[string]string{EnvSelfUpdate: "systemd"}, "/usr/local/bin/postern-hub"), MethodManual},
		{"installer without helper units", host(map[string]string{"INVOCATION_ID": "abc"}, "/usr/local/bin/postern-hub"), MethodManual},
		{"live 0.8 install (mailclient-hub)", host(map[string]string{"INVOCATION_ID": "abc", "MC_DATA_DIR": "/var/lib/mailclient"}, "/usr/bin/mailclient-hub"), MethodManual},
		{"mailclient binary even with the drop-in", host(systemd, "/usr/bin/mailclient-hub"), MethodManual},
		{"deb", host(nil, "/usr/bin/postern-hub", "/var/lib/dpkg/info/postern-hub.list"), MethodPackage},
		{"rpm", host(nil, "/usr/bin/postern-hub", "/usr/share/doc/postern-hub"), MethodPackage},
		{"docker with updater", host(map[string]string{EnvUpdaterURL: "http://updater:7342"}, "/usr/local/bin/postern-hub", "/.dockerenv"), MethodDocker},
		{"docker without updater", host(nil, "/usr/local/bin/postern-hub", "/.dockerenv"), MethodDockerManual},
		{"podman", host(nil, "/usr/local/bin/postern-hub", "/run/.containerenv"), MethodDockerManual},
		{"desktop app", host(map[string]string{"POSTERN_EXIT_ON_STDIN_CLOSE": "1"}, "/Applications/Postern.app/Contents/Resources/postern-hub"), MethodDesktop},
		{"from source", host(nil, "/home/me/postern/hub/bin/postern-hub"), MethodManual},
	}
	for _, c := range cases {
		if got := DetectMethod(c.h); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	mac := host(systemd, "/usr/local/bin/postern-hub")
	mac.GOOS = "darwin"
	if DetectMethod(mac) != MethodManual {
		t.Error("systemd outside Linux")
	}
	for _, m := range []Method{MethodDocker, MethodDockerManual, MethodPackage, MethodDesktop, MethodManual, MethodSystemd} {
		if HowTo(m) == "" {
			t.Errorf("no how-to for %s", m)
		}
	}
}
