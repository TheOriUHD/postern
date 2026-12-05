package clientmode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"postern/hub/internal/clientmode/fakehub"
	"postern/hub/internal/config"
)

// The engine stops when the parent closes the pipe it holds as the engine's
// stdin (desktop K-051 / K-037), and only then (lifecycle.TestStopWithStdin).
// One engine per data directory: a second one exits with ExitDataDirInUse.

// TestEngineProcessHelper is not a test: it is `hub engine` inside the test
// binary, started as a child process by TestEngineProcessStopsWithStdin.
func TestEngineProcessHelper(t *testing.T) {
	if os.Getenv("POSTERN_TEST_ENGINE_PROCESS") != "1" {
		t.Skip("helper process")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, rest, err := config.Load([]string{"--data-dir", os.Getenv("POSTERN_TEST_ENGINE_DIR"), "--log-level", "error"})
	if err != nil || len(rest) != 0 {
		os.Exit(2)
	}
	if err := Run(ctx, cfg, []string{"--hub", os.Getenv("POSTERN_TEST_ENGINE_HUB")}); err != nil {
		os.Stderr.WriteString("engine: " + err.Error() + "\n")
		os.Exit(1)
	}
	os.Exit(0)
}

// engineProcess is `hub engine` in a child process (TestEngineProcessHelper).
type engineProcess struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser // nil: the child got /dev/null
	ready  <-chan string  // the ready line
	exited <-chan error   // cmd.Wait
	stderr *bytes.Buffer  // read only after exited
}

func startEngineProcess(t *testing.T, hub *fakehub.Hub, dir string, pipe bool) *engineProcess {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestEngineProcessHelper$")
	cmd.Env = append(os.Environ(), "POSTERN_TEST_ENGINE_PROCESS=1", "POSTERN_TEST_ENGINE_DIR="+dir,
		"POSTERN_TEST_ENGINE_HUB="+hub.URL, "POSTERN_HUB_TOKEN="+hub.Token, "POSTERN_LISTEN=127.0.0.1:0")
	p := &engineProcess{cmd: cmd, stderr: &bytes.Buffer{}}
	if pipe {
		var err error
		if p.stdin, err = cmd.StdinPipe(); err != nil {
			t.Fatal(err)
		}
	} // else: exec gives the child /dev/null
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = p.stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ready := make(chan string, 1)
	exited := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			if strings.Contains(sc.Text(), `"event":"ready"`) {
				ready <- sc.Text()
			}
		}
		exited <- cmd.Wait() // after the last read from stdout
	}()
	p.ready, p.exited = ready, exited
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return p
}

// waitReady fails the test unless the engine prints its ready line.
func (p *engineProcess) waitReady(t *testing.T) {
	t.Helper()
	select {
	case line := <-p.ready:
		var ev map[string]string
		if json.Unmarshal([]byte(line), &ev) != nil || ev["url"] == "" {
			t.Fatalf("ready line: %s", line)
		}
	case err := <-p.exited:
		t.Fatalf("the engine process exited before it was ready: %v\n%s", err, p.stderr)
	case <-time.After(30 * time.Second):
		_ = p.cmd.Process.Kill()
		t.Fatal("the engine process did not get ready")
	}
}

// waitExit returns the exit code, failing the test if it takes too long.
func (p *engineProcess) waitExit(t *testing.T, within time.Duration, what string) int {
	t.Helper()
	select {
	case <-p.exited:
		return p.cmd.ProcessState.ExitCode()
	case <-time.After(within):
		_ = p.cmd.Process.Kill()
		t.Fatalf("%s: the engine kept running", what)
		return -1
	}
}

// stillRunning fails the test if the engine exits within d.
func (p *engineProcess) stillRunning(t *testing.T, d time.Duration, what string) {
	t.Helper()
	select {
	case err := <-p.exited:
		t.Fatalf("%s: the engine exited: %v\n%s", what, err, p.stderr)
	case <-time.After(d):
	}
}

// The whole thing with real processes: an engine whose parent closes its
// stdin exits with code 0; one started with /dev/null keeps running.
func TestEngineProcessStopsWithStdin(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	hub := fakehub.New()
	defer hub.Close()

	// The parent holds a pipe and closes it (the app quit or died).
	p := startEngineProcess(t, hub, t.TempDir(), true)
	p.waitReady(t)
	p.stillRunning(t, 500*time.Millisecond, "while its parent held the pipe")
	p.stdin.Close()
	if code := p.waitExit(t, 20*time.Second, "after its parent closed stdin"); code != 0 {
		t.Fatalf("exit after stdin closed: code %d (want a clean exit, code 0)\n%s", code, p.stderr)
	}

	// Started with /dev/null (a service, "stdio: ignore"): it stays up until
	// it is told to stop.
	p = startEngineProcess(t, hub, t.TempDir(), false)
	p.waitReady(t)
	p.stillRunning(t, 700*time.Millisecond, "with /dev/null as stdin")
	if err := p.cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	if code := p.waitExit(t, 20*time.Second, "after SIGINT"); code != 0 {
		t.Fatalf("exit after SIGINT: code %d", code)
	}
}

// One engine per data directory, with real processes: a second engine on the
// same folder fails at once with ExitDataDirInUse and a clear message; the
// lock goes with the first one, whether it stopped cleanly or was killed.
func TestEngineProcessDataDirLock(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	hub := fakehub.New()
	defer hub.Close()
	dir := t.TempDir()

	first := startEngineProcess(t, hub, dir, true)
	first.waitReady(t)
	second := startEngineProcess(t, hub, dir, true)
	if code := second.waitExit(t, 10*time.Second, "a second engine on the same folder"); code != ExitDataDirInUse {
		t.Fatalf("second engine: exit code %d, want %d\n%s", code, ExitDataDirInUse, second.stderr)
	}
	if msg := second.stderr.String(); !strings.Contains(msg, "another mail engine is running on "+dir) {
		t.Fatalf("second engine's message: %q", msg)
	}
	first.stillRunning(t, 200*time.Millisecond, "the first engine, after the second was refused")

	// A clean stop releases the lock.
	first.stdin.Close()
	if code := first.waitExit(t, 20*time.Second, "after stdin closed"); code != 0 {
		t.Fatalf("first engine: exit code %d", code)
	}
	third := startEngineProcess(t, hub, dir, true)
	third.waitReady(t)

	// A crash does not leave a lock behind: the lock file is still there,
	// but the next engine starts.
	if err := third.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	third.waitExit(t, 10*time.Second, "after SIGKILL")
	if _, err := os.Stat(filepath.Join(dir, engineLock)); err != nil {
		t.Fatalf("lock file: %v", err)
	}
	fourth := startEngineProcess(t, hub, dir, true)
	fourth.waitReady(t)
	fourth.stdin.Close()
	if code := fourth.waitExit(t, 20*time.Second, "after stdin closed"); code != 0 {
		t.Fatalf("fourth engine: exit code %d\n%s", code, fourth.stderr)
	}
}
