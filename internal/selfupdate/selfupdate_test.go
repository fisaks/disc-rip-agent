package selfupdate

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sum(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])
}

func TestDownloadChecks(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "agent.exe")
	if _, err := Download(strings.NewReader("new program"), exe, sum("other"), 11); err == nil {
		t.Fatal("a wrong checksum was accepted")
	}
	if _, err := os.Stat(exe + ".new"); err == nil {
		t.Fatal("the bad download was kept")
	}
	if _, err := Download(strings.NewReader("new program"), exe, sum("new program"), 5); err == nil {
		t.Fatal("a wrong size was accepted")
	}
	path, err := Download(strings.NewReader("new program"), exe, strings.ToUpper(sum("new program")), 11)
	if err != nil || path != exe+".new" {
		t.Fatalf("good download: %v %s", err, path)
	}
}

func TestSwap(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "agent.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	os.WriteFile(exe+".new", []byte("new"), 0o755)
	if err := Swap(exe, exe+".new"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "new" {
		t.Fatalf("exe is %q", got)
	}
	if got, _ := os.ReadFile(exe + ".old"); string(got) != "old" {
		t.Fatalf(".old is %q", got)
	}
	CleanUp(exe)
	if _, err := os.Stat(exe + ".old"); err == nil {
		t.Fatal(".old is still there")
	}
}

func TestSwapPutsTheOldBack(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "agent.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	if err := Swap(exe, exe+".missing"); err == nil {
		t.Fatal("swap with a missing file worked")
	}
	if got, _ := os.ReadFile(exe); string(got) != "old" {
		t.Fatalf("the old program was not put back: %q", got)
	}
}
