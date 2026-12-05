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
	"strings"
	"testing"
	"time"

	"github.com/fisaks/disc-rip-agent/internal/work"
	"github.com/gorilla/websocket"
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

// listen opens a WebSocket to a test server and returns what the agent sends over it, so the states it tells VID can be read.
func listen(t *testing.T, l *Link) <-chan map[string]any {
	messages := make(chan map[string]any, 16)
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		for {
			var message map[string]any
			if conn.ReadJSON(&message) != nil {
				return
			}
			messages <- message
		}
	}))
	t.Cleanup(server.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	l.setCurrent(conn)
	return messages
}

func nextState(t *testing.T, messages <-chan map[string]any) string {
	select {
	case message := <-messages:
		if message["type"] != "update_state" {
			t.Fatalf("unexpected message %v", message)
		}
		return message["state"].(string)
	case <-time.After(5 * time.Second):
		t.Fatal("no update_state")
		return ""
	}
}

func TestUpdateNowChecksAtOnce(t *testing.T) {
	server := updateServer("1.0", "twelve bytes", false)
	defer server.Close()
	l, _, _ := updateLink(t, server, "1.0")
	l.updateNow = make(chan struct{}, 1)
	messages := listen(t, l)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go l.updateLoop(ctx)
	if got := nextState(t, messages); got != updateCurrent {
		t.Fatalf("first check: %s", got)
	}
	// The timer is 30 minutes: only the kick can make the second check come.
	l.checkNow()
	if got := nextState(t, messages); got != updateCurrent {
		t.Fatalf("kicked check: %s", got)
	}
}

func TestUpdateNowWaitsForWorkToEndAndSaysSo(t *testing.T) {
	server := updateServer("2.0", "new program!", false)
	defer server.Close()
	l, exe, restarted := updateLink(t, server, "1.0")
	l.converting = true
	idleWait = 10 * time.Millisecond
	t.Cleanup(func() { idleWait = 10 * time.Second })
	messages := listen(t, l)
	done := make(chan error, 1)
	go func() { done <- l.checkUpdate(t.Context()) }()
	if got := nextState(t, messages); got != updateWaiting {
		t.Fatalf("busy: %s", got)
	}
	l.ripsMu.Lock()
	l.converting = false
	l.ripsMu.Unlock()
	if got := nextState(t, messages); got != updateDownloading {
		t.Fatalf("idle: %s", got)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "new program!" || *restarted != exe {
		t.Fatalf("exe %q restarted %q", got, *restarted)
	}
}

func TestUpdateNowOfAnAgentThatDoesNotUpdateSaysFailed(t *testing.T) {
	l := &Link{updateNow: make(chan struct{}, 1)}
	messages := listen(t, l)
	l.checkNow()
	if got := nextState(t, messages); got != updateFailed {
		t.Fatalf("got %s", got)
	}
}

func TestBusyWhileTheManifestHasWorkInProgress(t *testing.T) {
	store, err := work.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l := &Link{Work: store}
	if l.busy() {
		t.Fatal("busy with an empty manifest")
	}
	// Nothing runs in the agent's own state, but the title is being ripped: that is work, e.g. in the moment between two steps.
	if err := store.Begin("0123456789abcdef0123456789abcdef", []int{1}); err != nil {
		t.Fatal(err)
	}
	if !l.busy() {
		t.Fatal("not busy while a title is ripping")
	}
}

func TestBusyWhileAScanRuns(t *testing.T) {
	l := &Link{}
	l.countScan(1)
	if !l.busy() {
		t.Fatal("not busy during a scan")
	}
	l.countScan(-1)
	if l.busy() {
		t.Fatal("busy after the scan")
	}
}
