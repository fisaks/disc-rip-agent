package tesseract

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func sum(data string) string {
	s := sha256.Sum256([]byte(data))
	return hex.EncodeToString(s[:])
}

func TestFetchChecksum(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("data")) }))
	defer server.Close()
	dir := t.TempDir()

	good := filepath.Join(dir, "good")
	if err := (Download{URL: server.URL, SHA256: sum("data")}).Fetch(context.Background(), good); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "bad")
	if err := (Download{URL: server.URL, SHA256: sum("other")}).Fetch(context.Background(), bad); err == nil {
		t.Fatal("a wrong checksum was accepted")
	}
	if _, err := os.Stat(bad); err == nil {
		t.Fatal("the file with the wrong checksum was left behind")
	}
}

func TestInstallDataSkipsWhatIsThere(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "eng.traineddata"), []byte("have"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := InstallData(context.Background(), dir, []string{"eng"}); err != nil {
		t.Fatal(err)
	}
	if err := InstallData(context.Background(), dir, []string{"xxx"}); err == nil {
		t.Fatal("a language without pinned data was accepted")
	}
}

func TestInstallRefusesExistingFolder(t *testing.T) {
	if err := Pinned.Install(context.Background(), t.TempDir()); err == nil {
		t.Fatal("an existing folder was accepted")
	}
}
