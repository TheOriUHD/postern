package plus

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Provisioner runs the Hubs: one postern-hub process per customer, with its
// own data folder, master key and shared secret.
type Provisioner interface {
	// Start runs when the service starts (the local provisioner starts the
	// Hubs it manages; systemd keeps them running by itself).
	Start(ctx context.Context, s *Service) error
	// Create writes the Hub's configuration and starts it. Running it again
	// for an existing Hub rewrites the configuration and restarts it.
	Create(ctx context.Context, h *hubRow, secret string) error
	Restart(ctx context.Context, h *hubRow) error
	Stop(ctx context.Context, h *hubRow) error
	// Destroy stops the Hub and removes its data, key and configuration.
	Destroy(ctx context.Context, h *hubRow) error
	PublicURL(h *hubRow) string
	// Transport is how the service reaches the Hub's API.
	Transport(h *hubRow) (base string, rt http.RoundTripper)
	Close()
}

func newProvisioner(cfg *Config, log *slog.Logger) (Provisioner, error) {
	switch cfg.Provisioner {
	case "systemd":
		return newSystemd(cfg, log), nil
	case "local":
		return newLocal(cfg, log), nil
	}
	return nil, fmt.Errorf("unknown provisioner %q", cfg.Provisioner)
}

// hubEnv is the environment of a hosted Hub.
func hubEnv(cfg *Config, h *hubRow, secret, publicURL, listen, dataDir, keyFile string) map[string]string {
	internal := "http://" + cfg.Listen
	if host, port, err := net.SplitHostPort(cfg.Listen); err == nil && (host == "" || host == "0.0.0.0" || host == "::") {
		internal = "http://127.0.0.1:" + port
	}
	e := map[string]string{
		"POSTERN_HOSTED":              "1",
		"POSTERN_HOSTED_ID":           h.ID,
		"POSTERN_HOSTED_SECRET":       secret,
		"POSTERN_PLUS_URL":            cfg.URL,
		"POSTERN_PLUS_INTERNAL_URL":   internal,
		"POSTERN_OAUTH_REDIRECT_BASE": cfg.URL,
		"POSTERN_PUBLIC_URL":          publicURL,
		"POSTERN_LISTEN":              listen,
		"POSTERN_DATA_DIR":            dataDir,
		"POSTERN_KEY_FILE":            keyFile,
		"POSTERN_RELAY_URL":           cfg.HubRelayURL,
		"POSTERN_LOG_FORMAT":          "json",
	}
	if cfg.GoogleClientID != "" {
		e["POSTERN_GOOGLE_CLIENT_ID"] = cfg.GoogleClientID
		e["POSTERN_GOOGLE_CLIENT_SECRET"] = cfg.GoogleSecret
	}
	if cfg.MicrosoftID != "" {
		e["POSTERN_MICROSOFT_CLIENT_ID"] = cfg.MicrosoftID
		if cfg.MicrosoftSecret != "" {
			e["POSTERN_MICROSOFT_CLIENT_SECRET"] = cfg.MicrosoftSecret
		}
	}
	if cfg.HubWebDir != "" {
		e["POSTERN_WEB_DIR"] = cfg.HubWebDir
	}
	if host := cfg.webmailHost(); host != "" {
		// The service forwards webmail requests over the Hub's socket or local port with
		// X-Forwarded-Host set to this host (see webmail.go).
		e["POSTERN_PUBLIC_ALIASES"] = host
		e["POSTERN_TRUST_PROXY"] = "true"
	}
	if cfg.Dev() {
		// Local development uses the test mail server on 127.0.0.1.
		e["POSTERN_HOSTED_ALLOW_PRIVATE_MAIL"] = "1"
	}
	return e
}

func envLines(e map[string]string) []string {
	keys := make([]string, 0, len(e))
	for k := range e {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+e[k])
	}
	return out
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ─── local: the service runs the Hub processes itself (development) ───

type localProv struct {
	cfg  *Config
	log  *slog.Logger
	s    *Service
	mu   sync.Mutex
	proc map[string]*exec.Cmd
	done map[string]chan struct{}
}

func newLocal(cfg *Config, log *slog.Logger) *localProv {
	return &localProv{cfg: cfg, log: log, proc: map[string]*exec.Cmd{}, done: map[string]chan struct{}{}}
}

func (l *localProv) dir(id string) string { return filepath.Join(l.cfg.HubsDir, id) }

func (l *localProv) PublicURL(h *hubRow) string {
	host := strings.ReplaceAll(l.cfg.LocalHost, "{id}", h.ID)
	return "http://" + host + ":" + strconv.FormatInt(h.Port.Int64, 10)
}

func (l *localProv) Transport(h *hubRow) (string, http.RoundTripper) {
	return "http://127.0.0.1:" + strconv.FormatInt(h.Port.Int64, 10), http.DefaultTransport
}

func (l *localProv) Start(ctx context.Context, s *Service) error {
	l.s = s
	rows, err := s.db.QueryContext(ctx, `SELECT `+hubCols+` FROM hubs WHERE status IN ('running', 'provisioning')`)
	if err != nil {
		return err
	}
	var hubs []*hubRow
	for rows.Next() {
		if h, err := scanHub(rows); err == nil {
			hubs = append(hubs, h)
		}
	}
	rows.Close()
	for _, h := range hubs {
		if h.Status == "provisioning" {
			s.goProvision(h.ID, h.OwnerAccountID)
			continue
		}
		secret, err := s.hubSecret(h)
		if err != nil {
			return err
		}
		if err := l.spawn(h, secret); err != nil {
			l.log.Error("starting a Hub failed", "hub", h.ID, "err", err)
			s.setHubStatus(ctx, h.ID, "failed", err.Error())
		}
	}
	return nil
}

func (l *localProv) freePort(ctx context.Context, h *hubRow) (int, error) {
	if h.Port.Valid {
		return int(h.Port.Int64), nil
	}
	used := map[int]bool{}
	rows, err := l.s.db.QueryContext(ctx, `SELECT port FROM hubs WHERE port IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var p int
		if rows.Scan(&p) == nil {
			used[p] = true
		}
	}
	rows.Close()
	for p := l.cfg.LocalPorts[0]; p <= l.cfg.LocalPorts[1]; p++ {
		if used[p] {
			continue
		}
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if err != nil {
			continue
		}
		ln.Close()
		if _, err := l.s.db.ExecContext(ctx, `UPDATE hubs SET port = ? WHERE id = ?`, p, h.ID); err != nil {
			return 0, err
		}
		h.Port.Int64, h.Port.Valid = int64(p), true
		return p, nil
	}
	return 0, errors.New("no free port for another Hub (POSTERN_PLUS_LOCAL_PORTS)")
}

func (l *localProv) Create(ctx context.Context, h *hubRow, secret string) error {
	if _, err := l.freePort(ctx, h); err != nil {
		return err
	}
	_ = l.stop(h.ID)
	return l.spawn(h, secret)
}

func (l *localProv) spawn(h *hubRow, secret string) error {
	dir := l.dir(h.ID)
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o700); err != nil {
		return err
	}
	port := strconv.FormatInt(h.Port.Int64, 10)
	env := hubEnv(l.cfg, h, secret, l.PublicURL(h), "127.0.0.1:"+port, filepath.Join(dir, "data"), filepath.Join(dir, "hub.key"))
	cmd := exec.Command(l.cfg.HubBin, "serve")
	cmd.Env = append(os.Environ(), envLines(env)...)
	logf, err := os.OpenFile(filepath.Join(dir, "hub.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		logf.Close()
		return fmt.Errorf("start %s: %w", l.cfg.HubBin, err)
	}
	done := make(chan struct{})
	l.mu.Lock()
	l.proc[h.ID], l.done[h.ID] = cmd, done
	l.mu.Unlock()
	go func() {
		err := cmd.Wait()
		logf.Close()
		close(done)
		l.mu.Lock()
		if l.proc[h.ID] == cmd {
			delete(l.proc, h.ID)
			delete(l.done, h.ID)
			l.log.Warn("hub process exited", "hub", h.ID, "err", err, "log", filepath.Join(dir, "hub.log"))
		}
		l.mu.Unlock()
	}()
	l.log.Info("hub process started", "hub", h.ID, "port", port, "pid", cmd.Process.Pid)
	return nil
}

func (l *localProv) stop(id string) error {
	l.mu.Lock()
	cmd, done := l.proc[id], l.done[id]
	delete(l.proc, id)
	delete(l.done, id)
	l.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
	return nil
}

func (l *localProv) Restart(ctx context.Context, h *hubRow) error {
	secret, err := l.s.hubSecret(h)
	if err != nil {
		return err
	}
	_ = l.stop(h.ID)
	return l.spawn(h, secret)
}

func (l *localProv) Stop(ctx context.Context, h *hubRow) error { return l.stop(h.ID) }

func (l *localProv) Destroy(ctx context.Context, h *hubRow) error {
	_ = l.stop(h.ID)
	return os.RemoveAll(l.dir(h.ID))
}

func (l *localProv) Close() {
	l.mu.Lock()
	ids := make([]string, 0, len(l.proc))
	for id := range l.proc {
		ids = append(ids, id)
	}
	l.mu.Unlock()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func() { defer wg.Done(); _ = l.stop(id) }()
	}
	wg.Wait()
}

// ─── systemd: template unit postern-hub@<id>.service behind Caddy ───

type systemdProv struct {
	cfg *Config
	log *slog.Logger
	// run is systemctl (replaced in tests).
	run func(ctx context.Context, args ...string) error
}

func newSystemd(cfg *Config, log *slog.Logger) *systemdProv {
	return &systemdProv{cfg: cfg, log: log, run: func(ctx context.Context, args ...string) error {
		cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		out, err := exec.CommandContext(cctx, "systemctl", append([]string{"--no-ask-password"}, args...)...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("systemctl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
		return nil
	}}
}

// Where systemd keeps a Hub's state (deploy/plus/postern-hub@.service:
// DynamicUser with StateDirectory=postern-hubs/%i postern-hub-keys/%i). The
// service never touches these folders: systemd creates them, and
// `systemctl clean` removes them.
const (
	hubStateRoot = "/var/lib/postern-hubs"
	hubKeyRoot   = "/var/lib/postern-hub-keys"
)

func unitName(id string) string { return "postern-hub@" + id + ".service" }

func (p *systemdProv) socket(id string) string { return filepath.Join(p.cfg.SocketDir, id, "hub.sock") }

func (p *systemdProv) PublicURL(h *hubRow) string { return "https://" + h.ID + "." + p.cfg.HubDomain }

func (p *systemdProv) Transport(h *hubRow) (string, http.RoundTripper) {
	sock := p.socket(h.ID)
	return "http://hub", &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		},
		MaxIdleConns: 4, IdleConnTimeout: 90 * time.Second,
	}
}

func (p *systemdProv) Start(ctx context.Context, s *Service) error {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return errors.New("POSTERN_PLUS_PROVISIONER=systemd needs systemctl")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, owner_account_id, status FROM hubs WHERE status IN ('provisioning', 'running')`)
	if err != nil {
		return err
	}
	type pr struct{ id, owner, status string }
	var list []pr
	for rows.Next() {
		var x pr
		if rows.Scan(&x.id, &x.owner, &x.status) == nil {
			list = append(list, x)
		}
	}
	rows.Close()
	// Hub units aren't enabled (that would need the right to enable any
	// unit file): the service starts the running ones when it starts, and
	// postern-plus.service starts at boot.
	for _, x := range list {
		if x.status == "provisioning" {
			s.goProvision(x.id, x.owner)
			continue
		}
		verb := "start"
		// The service's settings for the Hubs (webmail address, relay, sign-in apps) may have
		// changed: write the environment again and restart the Hubs whose environment did.
		if h, err := s.getHub(ctx, x.id); err == nil {
			if secret, err := s.hubSecret(h); err == nil {
				changed, err := p.writeEnv(h, secret)
				if err != nil {
					p.log.Error("writing a Hub's environment failed", "hub", x.id, "err", err)
				} else if changed {
					verb = "restart"
				}
			}
		}
		if err := p.run(ctx, verb, unitName(x.id)); err != nil {
			p.log.Error("starting a Hub failed", "hub", x.id, "err", err)
		}
	}
	return nil
}

// writeEnv writes the Hub's environment file; changed reports whether its content changed.
func (p *systemdProv) writeEnv(h *hubRow, secret string) (bool, error) {
	if err := os.MkdirAll(p.cfg.HubEnvDir, 0o750); err != nil {
		return false, err
	}
	env := hubEnv(p.cfg, h, secret, p.PublicURL(h), "unix:"+p.socket(h.ID), hubStateRoot+"/"+h.ID, hubKeyRoot+"/"+h.ID+"/hub.key")
	env["POSTERN_TRUST_PROXY"] = "true"
	data := "# Postern+ Hub " + h.ID + " (written by postern-plus; changes are overwritten)\n" + strings.Join(envLines(env), "\n") + "\n"
	path := filepath.Join(p.cfg.HubEnvDir, h.ID+".env")
	if old, err := os.ReadFile(path); err == nil && string(old) == data {
		return false, nil
	}
	return true, writeFileAtomic(path, []byte(data), 0o640)
}

func (p *systemdProv) Create(ctx context.Context, h *hubRow, secret string) error {
	if _, err := p.writeEnv(h, secret); err != nil {
		return err
	}
	return p.run(ctx, "restart", unitName(h.ID))
}

func (p *systemdProv) Restart(ctx context.Context, h *hubRow) error {
	return p.run(ctx, "restart", unitName(h.ID))
}

func (p *systemdProv) Stop(ctx context.Context, h *hubRow) error {
	return p.run(ctx, "stop", unitName(h.ID))
}

func (p *systemdProv) Destroy(ctx context.Context, h *hubRow) error {
	if err := p.run(ctx, "stop", unitName(h.ID)); err != nil {
		p.log.Warn("stopping a Hub unit failed", "hub", h.ID, "err", err)
	}
	// Removes the data and key folders (StateDirectory=) of the stopped unit.
	// fdstore: the unlocked keys systemd kept for the Hub (keykeep).
	if err := p.run(ctx, "clean", "--what=state", "--what=runtime", "--what=fdstore", unitName(h.ID)); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(p.cfg.HubEnvDir, h.ID+".env")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (p *systemdProv) Close() {}
