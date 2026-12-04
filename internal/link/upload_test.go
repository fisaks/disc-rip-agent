package link

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/fisaks/disc-rip-agent/internal/work"
)

// fakeVID takes uploads like VID does: the POST says where the upload is, the PUT appends at the offset. `failPut` makes the n-th chunk
// answer 500 after its bytes were kept, as a broken connection would.
type fakeVID struct {
	mu      sync.Mutex
	data    []byte
	posts   int
	puts    int
	failPut int
	refuse  bool
}

func (f *fakeVID) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if f.refuse {
		f.posts++
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":{"code":"INVALID_STATE","params":{"reason":"noItem"}}}`))
		return
	}
	if r.Method == http.MethodPost {
		f.posts++
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "0123456789abcdef", "offset": len(f.data), "complete": false})
		return
	}
	f.puts++
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset != len(f.data) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":{"code":"CONFLICT"}}`))
		return
	}
	chunk, _ := io.ReadAll(r.Body)
	f.data = append(f.data, chunk...)
	if f.puts == f.failPut {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"id": "0123456789abcdef", "offset": len(f.data), "complete": len(f.data) >= 2*chunkBytes+100})
}

func linkTo(t *testing.T, server *httptest.Server) *Link {
	address, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &Link{Server: address, token: "token"}
}

func bigFile(t *testing.T) (string, []byte) {
	content := make([]byte, 2*chunkBytes+100)
	_, _ = rand.Read(content)
	path := filepath.Join(t.TempDir(), "converted.mp4")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, content
}

func TestUploadGoesOnAfterABrokenChunk(t *testing.T) {
	vid := &fakeVID{failPut: 2}
	server := httptest.NewServer(vid)
	defer server.Close()
	path, content := bigFile(t)

	size, err := linkTo(t, server).uploadFile(context.Background(), work.Item{Job: testJob, Title: 1}, "mp4", "", path, func(int64) {})
	if err != nil {
		t.Fatal(err)
	}
	if size != int64(len(content)) || !bytes.Equal(vid.data, content) {
		t.Fatalf("VID has %d bytes, the file has %d, or they differ", len(vid.data), len(content))
	}
	if vid.posts != 2 {
		t.Errorf("the upload was asked for %d times, want 2 (the second finds where it stopped)", vid.posts)
	}
}

func TestUploadGivesUpOnAnAnswerThatDoesNotChange(t *testing.T) {
	vid := &fakeVID{refuse: true}
	server := httptest.NewServer(vid)
	defer server.Close()
	path, _ := bigFile(t)

	if _, err := linkTo(t, server).uploadFile(context.Background(), work.Item{Job: testJob, Title: 1}, "mp4", "", path, func(int64) {}); err == nil {
		t.Fatal("an item VID does not know was sent")
	}
	if vid.posts != 1 {
		t.Errorf("the request was made %d times, want 1", vid.posts)
	}
}
