package ffmpeg

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestProgressPercent(t *testing.T) {
	if got, ok := progressPercent("out_time_us=30000000", 120); !ok || got != 25 {
		t.Fatalf("30 s of 120 s is 25 %%: %v %v", got, ok)
	}
	if got, _ := progressPercent("out_time_us=999000000", 120); got != 100 {
		t.Fatalf("progress stops at 100: %v", got)
	}
	for _, line := range []string{"frame=12", "out_time_us=N/A", "out_time_us=-1"} {
		if _, ok := progressPercent(line, 120); ok {
			t.Fatalf("%q is not progress", line)
		}
	}
	if _, ok := progressPercent("out_time_us=1000", 0); ok {
		t.Fatal("without a length there is no percent")
	}
}

func makeZip(t *testing.T, names ...string) []byte {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range names {
		f, _ := w.Create(name)
		f.Write([]byte("tool " + name))
	}
	w.Close()
	return buf.Bytes()
}

func TestInstallChecksAndUnpacks(t *testing.T) {
	data := makeZip(t, "ffmpeg-x/bin/ffmpeg.exe", "ffmpeg-x/bin/ffprobe.exe", "ffmpeg-x/doc/readme.txt")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	defer server.Close()
	sum := sha256.Sum256(data)

	dir := filepath.Join(t.TempDir(), "ffmpeg")
	if err := (Download{URL: server.URL, SHA256: hex.EncodeToString(sum[:])}).Install(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ffmpeg.exe", "ffprobe.exe"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s should be unpacked: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "download.zip")); err == nil {
		t.Fatal("the zip is removed")
	}

	other := filepath.Join(t.TempDir(), "ffmpeg")
	if err := (Download{URL: server.URL, SHA256: "00"}).Install(context.Background(), other); err == nil {
		t.Fatal("a wrong checksum must fail")
	}
	if entries, _ := os.ReadDir(other); len(entries) != 0 {
		t.Fatalf("nothing is unpacked from a file that does not match: %v", entries)
	}
}

func TestConvertReportsProgressAndFails(t *testing.T) {
	exe, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "in.mkv")
	if out, err := exec.Command(exe, "-v", "error", "-f", "lavfi", "-i", "testsrc=d=4:s=160x120:r=10", "-f", "lavfi", "-i", "sine=d=4", "-shortest", source).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	output := filepath.Join(dir, "out.mp4")
	var last float64
	err = Convert(context.Background(), []string{"-i", "{input}", "-c:v", "libx264", "-c:a", "aac", "{output}"}, source, output, 4, func(p float64) { last = p })
	if err != nil || last < 90 {
		t.Fatalf("conversion should work and end near 100 %%: %v, %v", err, last)
	}
	if info, err := os.Stat(output); err != nil || info.Size() == 0 {
		t.Fatalf("no output: %v", err)
	}
	err = Convert(context.Background(), []string{"-i", "{input}", "-map", "0:s:5", "{output}"}, source, filepath.Join(dir, "bad.mp4"), 4, func(float64) {})
	if err == nil {
		t.Fatal("a map that does not exist must fail")
	}
	t.Log(err)
}

func TestParseHexDump(t *testing.T) {
	dump := "extradata=\n00000000: 2320 566f 6253 7562 2069 6e64 6578 2066  # VobSub index f\n00000010: 696c 65                                  ile\n"
	got, err := parseHexDump(dump)
	if err != nil || string(got) != "# VobSub index file" {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := parseHexDump("extradata=\n"); err == nil {
		t.Fatal("no dump is an error")
	}
}
