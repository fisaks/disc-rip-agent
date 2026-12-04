package link

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

// updateServer is a VID with a build to give; `missing` makes it answer 404 like a VID that has none.
func updateServer(version, content string, missing bool) *httptest.Server {
	sum := sha256.Sum256([]byte(content))
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case missing:
			w.WriteHeader(http.StatusNotFound)
		case r.Header.Get("Authorization") != "Bearer token":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == updatePath:
			_, _ = w.Write([]byte(`{"version":"` + version + `","sha256":"` + hex.EncodeToString(sum[:]) + `","sizeBytes":` + itoa(len(content)) + `}`))
		case r.URL.Path == updateFilePath:
			_, _ = w.Write([]byte(content))
		}
	}))
}

func itoa(n int) string { return string(rune('0'+n/10)) + string(rune('0'+n%10)) }

func updateLink(t *testing.T, server *httptest.Server, version string) (*Link, string, *string) {
	exe := filepath.Join(t.TempDir(), "agent.exe")
	if err := os.WriteFile(exe, []byte("old program"), 0o755); err != nil {
		t.Fatal(err)
	}
	address, _ := url.Parse(server.URL)
	restarted := ""
	l := &Link{Server: address, Version: version, token: "token", Executable: exe, Restart: func(e string) { restarted = e }}
	return l, exe, &restarted
}

func TestUpdateReplacesTheProgram(t *testing.T) {
	server := updateServer("2.0", "new program!", false)
	defer server.Close()
	l, exe, restarted := updateLink(t, server, "1.0")
	if err := l.checkUpdate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "new program!" || *restarted != exe {
		t.Fatalf("exe %q restarted %q", got, *restarted)
	}
}

func TestUpdateDoesNothingForTheSameVersionOrNoBuild(t *testing.T) {
	server := updateServer("1.0", "new program!", false)
	defer server.Close()
	l, exe, restarted := updateLink(t, server, "1.0")
	if err := l.checkUpdate(t.Context()); err != nil || *restarted != "" {
		t.Fatalf("same version: %v %q", err, *restarted)
	}
	none := updateServer("2.0", "x", true)
	defer none.Close()
	l, _, restarted = updateLink(t, none, "1.0")
	if err := l.checkUpdate(t.Context()); err != nil || *restarted != "" {
		t.Fatalf("no build: %v %q", err, *restarted)
	}
	if got, _ := os.ReadFile(exe); string(got) != "old program" {
		t.Fatalf("exe changed: %q", got)
	}
}

func TestUpdateWaitsWhileBusy(t *testing.T) {
	server := updateServer("2.0", "new program!", false)
	defer server.Close()
	l, exe, restarted := updateLink(t, server, "1.0")
	l.converting = true
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		// The agent stays busy: nothing is touched until the context ends.
		cancel()
	}()
	if err := l.checkUpdate(ctx); err == nil {
		t.Fatal("a busy agent updated")
	}
	if got, _ := os.ReadFile(exe); string(got) != "old program" || *restarted != "" {
		t.Fatalf("exe %q restarted %q", got, *restarted)
	}
}
