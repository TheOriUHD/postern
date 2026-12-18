// Package updates keeps the Hub up to date (docs/dev/UPDATES.md): it reads
// <feed>/<channel>/latest.json every 10 minutes, shows the newest version in
// Settings › Admin and, with "Update automatically" on, installs it once the
// Hub is quiet — through the root helper on a systemd install
// (helper.go) or the compose updater in Docker (docker.go).
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"
)

// KV stores the update settings and memory (the Hub's kv table).
type KV interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string) error
	Delete(ctx context.Context, key string) error
}

// KV keys.
const (
	kvAuto    = "updates:auto"
	kvChannel = "updates:channel"
	kvFailure = "updates:failure" // Failure
	kvPending = "updates:pending" // pending
)

// pending is written just before an install hands over, so the Hub that
// starts next knows whether it worked.
type pending struct {
	Version string    `json:"version"`
	From    string    `json:"from"`
	Method  Method    `json:"method"`
	At      time.Time `json:"at"`
}

// Installer does the method-specific work.
type Installer interface {
	// Prepare downloads and verifies the update (before waiting for quiet).
	Prepare(ctx context.Context, m *Manifest, channel string) error
	// Install hands over to whoever replaces the Hub; the process is then
	// stopped and a new one started.
	Install(ctx context.Context, m *Manifest, channel string) error
	// Wait returns when the install is known to have failed (with why) or
	// ctx ends. A successful install never returns: it stops this process.
	Wait(ctx context.Context, version string) error
	// FailureReason explains, on the next start, why version isn't running ("" when unknown).
	FailureReason(ctx context.Context, version string) string
	// Started is called once the Hub serves requests (the health signal).
	Started(ctx context.Context)
}

// Status is the protocol HubUpdateStatus (GET /api/v1/admin/updates).
type Status struct {
	Current    string        `json:"current"`
	Channel    string        `json:"channel"`
	Auto       bool          `json:"auto"`
	Method     Method        `json:"method"`
	CanInstall bool          `json:"canInstall"`
	HowTo      string        `json:"howTo,omitempty"`
	Latest     *LatestStatus `json:"latest,omitempty"`
	Available  bool          `json:"available"`
	CheckedAt  string        `json:"checkedAt,omitempty"`
	CheckError string        `json:"checkError,omitempty"`
	// State: idle | checking | downloading | waiting | installing | failed.
	State string `json:"state"`
	// Busy is what the Hub waits for while State is "waiting".
	Busy          []string `json:"busy,omitempty"`
	Error         string   `json:"error,omitempty"`
	FailedVersion string   `json:"failedVersion,omitempty"`
	// Problem says why a Hub that could update itself can't right now (the
	// Docker updater is missing or the compose file pins a version).
	Problem string `json:"problem,omitempty"`
	RetryAt string `json:"retryAt,omitempty"`
}

// LatestStatus is the newest version on the channel.
type LatestStatus struct {
	Version string `json:"version"`
	Date    string `json:"date,omitempty"`
	Notes   string `json:"notes,omitempty"`
}

// Options configures a Service.
type Options struct {
	Current   string // the running version
	Feed      string
	Method    Method
	Installer Installer // nil when the Hub can't update itself
	KV        KV
	Log       *slog.Logger
	HTTP      *http.Client
	// Quiet reports whether nothing that must not be cut off is in flight;
	// Busy names what is.
	Quiet func() bool
	Busy  func() []string
	// Announce tells connected apps that the Hub is about to restart into
	// version (on) or that it won't after all (off).
	Announce func(version string, on bool)
	Now      func() time.Time
	// Every is the time between checks (10 minutes).
	Every time.Duration
	// Off: no checks at all (POSTERN_UPDATE_FEED=off).
	Off bool
	// HowTo overrides HowTo(Method) (HowToFor).
	HowTo string
}

// howTo is how this Hub is updated by hand.
func (s *Service) howTo() string {
	if s.o.HowTo != "" {
		return s.o.HowTo
	}
	return HowTo(s.o.Method)
}

// Service runs the checks and installs.
type Service struct {
	o    Options
	wake chan struct{}

	mu         sync.Mutex
	latest     *Manifest
	checkedAt  time.Time
	checkErr   string
	state      string
	busy       []string
	lastErr    string
	installNow bool
	running    bool
}

// Timings.
const (
	DefaultEvery = 10 * time.Minute
	// manualQuietWait: "Update now" waits this long for the Hub to become
	// quiet, then installs anyway (work in flight finishes during the
	// graceful shutdown; an outbox item is recovered on the next start).
	manualQuietWait     = 2 * time.Minute
	quietPollDefault    = 5 * time.Second
	announceLeadDefault = 1500 * time.Millisecond
)

// Changed by tests.
var (
	quietPoll    = quietPollDefault
	announceLead = announceLeadDefault
)

// New creates the service.
func New(o Options) *Service {
	if o.Feed == "" {
		o.Feed = DefaultFeed
	}
	o.Feed = strings.TrimRight(o.Feed, "/")
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.HTTP == nil {
		o.HTTP = &http.Client{Timeout: 30 * time.Second}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Every <= 0 {
		o.Every = DefaultEvery
	}
	if o.Quiet == nil {
		o.Quiet = func() bool { return true }
	}
	if o.Busy == nil {
		o.Busy = func() []string { return nil }
	}
	if o.Announce == nil {
		o.Announce = func(string, bool) {}
	}
	return &Service{o: o, wake: make(chan struct{}, 1), state: "idle"}
}

// CanInstall reports whether this Hub can update itself.
func (s *Service) CanInstall() bool {
	_, ok := ParseVersion(s.o.Current)
	return s.o.Installer != nil && ok
}

// ─── settings ───

// Settings are the admin's choices.
type Settings struct {
	Auto    bool
	Channel string
}

// Settings reads the admin's choices (auto on and stable by default).
func (s *Service) Settings(ctx context.Context) Settings {
	st := Settings{Auto: true, Channel: ChannelStable}
	if v, ok, _ := s.o.KV.Get(ctx, kvAuto); ok {
		st.Auto = v != "0"
	}
	if v, ok, _ := s.o.KV.Get(ctx, kvChannel); ok && ValidChannel(v) {
		st.Channel = v
	}
	return st
}

// SetSettings changes them; nil leaves a setting as it is. A new channel is
// checked at once.
func (s *Service) SetSettings(ctx context.Context, auto *bool, channel *string) error {
	if channel != nil && !ValidChannel(*channel) {
		return fmt.Errorf("unknown channel %q", *channel)
	}
	if auto != nil {
		v := "1"
		if !*auto {
			v = "0"
		}
		if err := s.o.KV.Set(ctx, kvAuto, v); err != nil {
			return err
		}
	}
	if channel != nil {
		if err := s.o.KV.Set(ctx, kvChannel, *channel); err != nil {
			return err
		}
		s.mu.Lock()
		s.latest, s.checkErr = nil, ""
		s.mu.Unlock()
	}
	s.poke()
	return nil
}

func (s *Service) failure(ctx context.Context) *Failure {
	v, ok, err := s.o.KV.Get(ctx, kvFailure)
	if err != nil || !ok {
		return nil
	}
	var f Failure
	if json.Unmarshal([]byte(v), &f) != nil || f.Version == "" {
		return nil
	}
	return &f
}

func (s *Service) recordFailure(ctx context.Context, version, reason string) {
	f := RecordFailure(s.failure(ctx), version, reason, s.o.Now())
	b, _ := json.Marshal(f)
	if err := s.o.KV.Set(ctx, kvFailure, string(b)); err != nil {
		s.o.Log.Warn("update: remember failure", "err", err)
	}
	s.o.Log.Warn("update failed", "version", version, "reason", reason, "failures", f.Count, "retryAt", f.RetryAt.Format(time.RFC3339))
	s.mu.Lock()
	s.state, s.lastErr = "failed", reason
	s.mu.Unlock()
}

// ─── status ───

// Status assembles what Settings › Admin shows.
func (s *Service) Status(ctx context.Context) Status {
	set := s.Settings(ctx)
	st := Status{
		Current:    s.o.Current,
		Channel:    set.Channel,
		Auto:       set.Auto,
		Method:     s.o.Method,
		CanInstall: s.CanInstall(),
	}
	if !st.CanInstall || s.o.Method == MethodDocker {
		st.HowTo = s.howTo()
	}
	s.mu.Lock()
	m, checked, checkErr, state, busy, lastErr := s.latest, s.checkedAt, s.checkErr, s.state, s.busy, s.lastErr
	s.mu.Unlock()
	if m != nil {
		st.Latest = &LatestStatus{Version: m.Version, Date: m.Date, Notes: m.NotesURL()}
		st.Available = Offered(set.Channel, s.o.Current, m.Version)
	}
	if !checked.IsZero() {
		st.CheckedAt = checked.UTC().Format(time.RFC3339)
	}
	st.CheckError = checkErr
	if s.o.Off {
		st.CheckError = "Update checks are turned off (POSTERN_UPDATE_FEED=off)."
		st.CanInstall = false
		st.HowTo = s.howTo()
	}
	st.State = state
	if state == "waiting" {
		st.Busy = busy
	}
	if f := s.failure(ctx); f != nil && (m == nil || f.Version == m.Version) {
		st.FailedVersion = f.Version
		st.Error = f.Reason
		if st.State == "idle" {
			st.State = "failed"
		}
		if s.o.Now().Before(f.RetryAt) {
			st.RetryAt = f.RetryAt.UTC().Format(time.RFC3339)
		}
	} else if state == "failed" {
		st.Error = lastErr
	}
	return st
}

// ─── checking ───

func (s *Service) manifestURL(channel string) string {
	return s.o.Feed + "/" + channel + "/latest.json"
}

// Check reads the channel's manifest now.
func (s *Service) Check(ctx context.Context) (*Manifest, error) {
	if s.o.Off {
		return nil, errors.New("update checks are turned off")
	}
	channel := s.Settings(ctx).Channel
	m, err := s.fetchManifest(ctx, channel)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.checkedAt = s.o.Now()
	if err != nil {
		s.checkErr = err.Error()
		return nil, err
	}
	s.latest, s.checkErr = m, ""
	return m, nil
}

func (s *Service) fetchManifest(ctx context.Context, channel string) (*Manifest, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.manifestURL(channel), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "postern-hub/"+s.o.Current+" ("+runtime.GOOS+"/"+runtime.GOARCH+")")
	req.Header.Set("Cache-Control", "no-cache")
	res, err := s.o.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the update feed can't be reached: %w", unwrapURL(err))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the update feed answered %s", res.Status)
	}
	return ReadManifest(res.Body)
}

func unwrapURL(err error) error {
	var ue interface{ Unwrap() error }
	if errors.As(err, &ue) {
		if inner := ue.Unwrap(); inner != nil {
			return inner
		}
	}
	return err
}

// ─── the loop ───

func (s *Service) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// InstallNow asks for the newest version to be installed now, whatever the
// automatic setting and the retry pause say.
func (s *Service) InstallNow(ctx context.Context) error {
	if !s.CanInstall() {
		return errors.New("this Hub can't update itself; update it by hand")
	}
	s.mu.Lock()
	if s.state == "installing" {
		s.mu.Unlock()
		return errors.New("an update is already being installed")
	}
	s.installNow = true
	s.state = "checking"
	s.mu.Unlock()
	s.poke()
	return nil
}

// CheckNow asks for a check now (the loop does it; the answer comes with the next status).
func (s *Service) CheckNow() { s.poke() }

// Run checks at start (after a short pause) and every Every until ctx ends.
func (s *Service) Run(ctx context.Context) error {
	s.Reconcile(ctx)
	if s.o.Off {
		return nil
	}
	first := time.NewTimer(20 * time.Second)
	defer first.Stop()
	select {
	case <-ctx.Done():
		return nil
	case <-first.C:
	case <-s.wake:
	}
	for {
		s.cycle(ctx)
		t := time.NewTimer(s.o.Every)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil
		case <-t.C:
		case <-s.wake:
			t.Stop()
		}
	}
}

func (s *Service) cycle(ctx context.Context) {
	s.mu.Lock()
	manual := s.installNow
	s.installNow = false
	s.mu.Unlock()
	m, err := s.Check(ctx)
	s.mu.Lock()
	if s.state == "checking" {
		s.state = "idle"
	}
	s.mu.Unlock()
	if err != nil {
		s.o.Log.Info("update check failed", "err", err)
		return
	}
	set := s.Settings(ctx)
	if !Offered(set.Channel, s.o.Current, m.Version) || !s.CanInstall() {
		return
	}
	if !manual {
		if !set.Auto || !s.failure(ctx).MayTry(m.Version, s.o.Now()) {
			return
		}
	}
	s.install(ctx, m, set.Channel, manual)
}

func (s *Service) setState(state string, busy []string) {
	s.mu.Lock()
	s.state, s.busy = state, busy
	s.mu.Unlock()
}

// install downloads, waits for quiet, hands over and waits for the outcome.
func (s *Service) install(ctx context.Context, m *Manifest, channel string, manual bool) {
	inst := s.o.Installer
	s.o.Log.Info("updating", "from", s.o.Current, "to", m.Version, "method", s.o.Method, "manual", manual)
	s.setState("downloading", nil)
	if err := inst.Prepare(ctx, m, channel); err != nil {
		if ctx.Err() == nil {
			s.recordFailure(ctx, m.Version, err.Error())
		}
		return
	}
	if !s.waitQuiet(ctx, manual) {
		// Still busy at the next check (automatic) or shutting down: the
		// download is kept and the next cycle tries again.
		s.setState("idle", nil)
		return
	}
	s.setState("installing", nil)
	p := pending{Version: m.Version, From: s.o.Current, Method: s.o.Method, At: s.o.Now()}
	b, _ := json.Marshal(p)
	if err := s.o.KV.Set(ctx, kvPending, string(b)); err != nil {
		s.recordFailure(ctx, m.Version, "the Hub couldn't note the update: "+err.Error())
		return
	}
	s.o.Announce(m.Version, true)
	sleep(ctx, announceLead) // let the apps hear it before the connection drops
	err := inst.Install(ctx, m, channel)
	if err == nil {
		err = inst.Wait(ctx, m.Version)
	}
	if ctx.Err() != nil {
		return // stopped: by the install (the next start reconciles) or by a shutdown
	}
	_ = s.o.KV.Delete(ctx, kvPending)
	s.o.Announce(m.Version, false)
	if err == nil {
		err = errors.New("the update didn't finish")
	}
	s.recordFailure(ctx, m.Version, err.Error())
}

// waitQuiet waits until nothing is in flight. Automatic installs wait up to
// the next check; "Update now" up to manualQuietWait, then goes ahead.
func (s *Service) waitQuiet(ctx context.Context, manual bool) bool {
	limit := s.o.Every
	if manual {
		limit = manualQuietWait
	}
	deadline := s.o.Now().Add(limit)
	for !s.o.Quiet() {
		s.setState("waiting", s.o.Busy())
		if !s.o.Now().Before(deadline) {
			return manual
		}
		if !sleep(ctx, quietPoll) {
			return false
		}
	}
	return ctx.Err() == nil
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// Reconcile runs at start: after an install the Hub either runs the new
// version (done) or the old one (the install failed or was rolled back,
// which is remembered so it isn't retried at once).
func (s *Service) Reconcile(ctx context.Context) {
	v, ok, err := s.o.KV.Get(ctx, kvPending)
	if err != nil || !ok {
		return
	}
	_ = s.o.KV.Delete(ctx, kvPending)
	var p pending
	if json.Unmarshal([]byte(v), &p) != nil || p.Version == "" {
		return
	}
	switch Outcome(p.Version, s.o.Current) {
	case OutcomeUpdated:
		s.o.Log.Info("updated", "from", p.From, "to", s.o.Current)
		if f := s.failure(ctx); f != nil && f.Version == p.Version {
			_ = s.o.KV.Delete(ctx, kvFailure)
		}
	case OutcomeRolledBack:
		reason := ""
		if s.o.Installer != nil {
			reason = s.o.Installer.FailureReason(ctx, p.Version)
		}
		if reason == "" {
			reason = fmt.Sprintf("Version %s didn't start properly, so the Hub went back to %s.", p.Version, s.o.Current)
		}
		s.recordFailure(ctx, p.Version, reason)
	}
}

// Outcomes of an install, seen by the Hub that starts after it.
const (
	OutcomeUpdated    = "updated"
	OutcomeRolledBack = "rolled back"
)

// Outcome compares the version an install was for with the one running.
func Outcome(wanted, running string) string {
	if wanted == running {
		return OutcomeUpdated
	}
	return OutcomeRolledBack
}

// Started is called once the Hub serves requests.
func (s *Service) Started(ctx context.Context) {
	if s.o.Installer != nil {
		s.o.Installer.Started(ctx)
	}
}
