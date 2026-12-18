package envfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	m, err := Parse(strings.NewReader("\ufeff# c\n\nPOSTERN_LISTEN=127.0.0.1:8080\nexport A = \"x y\"\nB='q'\r\nC=\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"POSTERN_LISTEN": "127.0.0.1:8080", "A": "x y", "B": "q", "C": ""}
	if len(m) != len(want) {
		t.Fatalf("got %v", m)
	}
	for k, v := range want {
		if m[k] != v {
			t.Fatalf("%s = %q, want %q", k, m[k], v)
		}
	}
	if _, err := Parse(strings.NewReader("no equals sign\n")); err == nil {
		t.Fatal("accepted a line without =")
	}
}

func TestLoadKeepsEnvironment(t *testing.T) {
	p := filepath.Join(t.TempDir(), "hub.env")
	os.WriteFile(p, []byte("ENVFILE_TEST_A=file\nENVFILE_TEST_B=file\n"), 0o600)
	t.Setenv("ENVFILE_TEST_A", "env")
	os.Unsetenv("ENVFILE_TEST_B")
	t.Cleanup(func() { os.Unsetenv("ENVFILE_TEST_B") })
	if n, err := Load(p); err != nil || n != 1 {
		t.Fatalf("Load = %d, %v", n, err)
	}
	if os.Getenv("ENVFILE_TEST_A") != "env" || os.Getenv("ENVFILE_TEST_B") != "file" {
		t.Fatal("wrong values")
	}
}
