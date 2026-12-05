package app

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"postern/hub/internal/config"
)

// TestServeProcessHelper is not a test: it is `hub serve` inside the test
// binary, started as a child process by TestServeProcessStdin.
func TestServeProcessHelper(t *testing.T) {
	if os.Getenv("POSTERN_TEST_SERVE_PROCESS") != "1" {
		t.Skip("helper process")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, rest, err := config.Load([]string{"--data-dir", os.Getenv("POSTERN_TEST_SERVE_DIR"), "--listen", "127.0.0.1:0", "--log-level", "info"})
	if err != nil || len(rest) != 0 {
		os.Exit(2)
	}
	if err := Run(ctx, cfg); err != nil {
		os.Stderr.WriteString("serve: " + err.Error() + "\n")
		os.Exit(1)
	}
	os.Exit(0)
}

// `hub serve` stops when the parent closes its stdin only when opted in with
// POSTERN_EXIT_ON_STDIN_CLOSE=1 (the desktop app) and stdin is a pipe. A Hub run
// by a supervisor, with a closed pipe or /dev/null as stdin, keeps running.
// Real processes.
func TestServeProcessStdin(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	type proc struct {
		cmd    *exec.Cmd
		stdin  io.WriteCloser
		exited chan error
	}
	start := func(optIn, pipe bool) proc {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestServeProcessHelper$")
		flag := ""
		if optIn {
			flag = "1"
		}
		cmd.Env = append(os.Environ(), "POSTERN_TEST_SERVE_PROCESS=1", "POSTERN_TEST_SERVE_DIR="+t.TempDir(), EnvExitOnStdinClose+"="+flag)
		p := proc{cmd: cmd, exited: make(chan error, 1)}
		if pipe {
			var err error
			if p.stdin, err = cmd.StdinPipe(); err != nil {
				t.Fatal(err)
			}
		} // else: exec gives the child /dev/null
		logs, err := cmd.StderrPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		listening := make(chan struct{})
		go func() {
			sc := bufio.NewScanner(logs)
			seen := false
			for sc.Scan() {
				if !seen && strings.Contains(sc.Text(), "listening") {
					seen = true
					close(listening)
				}
			}
			p.exited <- cmd.Wait() // after the last read from stderr
		}()
		select {
		case <-listening:
		case err := <-p.exited:
			t.Fatalf("the Hub process exited during start-up: %v", err)
		case <-time.After(60 * time.Second):
			t.Fatal("the Hub process did not start listening")
		}
		return p
	}
	running := func(p proc, d time.Duration, what string) {
		t.Helper()
		select {
		case err := <-p.exited:
			t.Fatalf("%s: the Hub exited: %v", what, err)
		case <-time.After(d):
		}
	}
	exitsCleanly := func(p proc, what string) {
		t.Helper()
		select {
		case err := <-p.exited:
			if err != nil {
				t.Fatalf("%s: %v (want a clean exit, code 0)", what, err)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: the Hub kept running", what)
		}
	}
	interrupt := func(p proc, what string) {
		t.Helper()
		if err := p.cmd.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		exitsCleanly(p, what+", then SIGINT")
	}

	// Opted in, a pipe the parent holds: running while it is open, a clean
	// stop when it closes (the app quit or died).
	p := start(true, true)
	running(p, 500*time.Millisecond, "opted in, while the parent held the pipe")
	p.stdin.Close()
	exitsCleanly(p, "opted in, after the parent closed stdin")

	// Not opted in: closing the pipe changes nothing.
	p = start(false, true)
	p.stdin.Close()
	running(p, 700*time.Millisecond, "not opted in, stdin closed")
	interrupt(p, "not opted in")

	// Opted in but stdin is /dev/null: not a parent's pipe, nothing changes.
	p = start(true, false)
	running(p, 700*time.Millisecond, "opted in, /dev/null as stdin")
	interrupt(p, "opted in with /dev/null")
}
