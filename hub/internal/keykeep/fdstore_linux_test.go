//go:build linux

package keykeep

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// TestSystemdProbe checks the hand-off with real systemd. Skipped unless
// KEYKEEP_PROBE is set ("stay": keep running after storing, as a Hub does).
// Run the test binary from a unit file with the Hub unit's fdstore settings
// (a transient systemd-run unit is unloaded, with its store, when it exits):
// the first start stores a value, after systemctl restart it is found.
func TestSystemdProbe(t *testing.T) {
	if os.Getenv("KEYKEEP_PROBE") == "" {
		t.Skip("set KEYKEEP_PROBE and run under systemd")
	}
	if !supported() {
		t.Fatal("no NOTIFY_SOCKET")
	}
	s := systemdStore{}
	got, err := s.Take(FDName)
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		fmt.Printf("PROBE: found %q\n", got)
		if err := s.Remove(FDName); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := s.Put(FDName, []byte("kept across a restart")); err != nil {
		t.Fatal(err)
	}
	fmt.Println("PROBE: stored")
	if os.Getenv("KEYKEEP_PROBE") == "stay" {
		time.Sleep(time.Minute) // still running when it is restarted, as a Hub is
	}
}
