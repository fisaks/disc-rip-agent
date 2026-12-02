package link

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/fisaks/disc-rip-agent/internal/work"
)

const testJob = "0123456789abcdef0123456789abcdef"

// fakeTools puts a fake MakeMKV (title 1 is saved, title 2 fails) and a fake ffprobe where the agent looks for them.
func fakeTools(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fakes are shell scripts")
	}
	dir := t.TempDir()
	makemkv := `#!/bin/sh
case "$*" in
*disc:9999*) echo 'DRV:0,2,999,12,"BD-RE","DISC","E:"'; exit 0;;
esac
title="$7"; dir="$8"
case "$title" in
1) echo data > "$dir/title_t01.mkv"; exit 0;;
*) echo 'MSG:2003,0,0,"Failed to open the disc","x"'; exit 1;;
esac
`
	ffprobe := "#!/bin/sh\necho '{\"streams\":[],\"format\":{\"format_name\":\"matroska\"}}'\n"
	for name, script := range map[string]string{"makemkvcon": makemkv, "ffprobe": ffprobe} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DISC_RIP_MAKEMKV", filepath.Join(dir, "makemkvcon"))
	t.Setenv("DISC_RIP_FFMPEG", dir)
}

func TestRipKeepsSavedTitlesAndFailsTheRest(t *testing.T) {
	fakeTools(t)
	store, err := work.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l := &Link{Work: store}
	result := map[string]any{}
	l.ripTitles(context.Background(), "E:", testJob, []int{1, 2, 3}, 0, result)

	if result["error"] == nil {
		t.Fatal("title 2 failed, so the rip failed")
	}
	got := map[int]work.Item{}
	for _, item := range store.List() {
		got[item.Title] = item
	}
	if got[1].State != work.Ripped || len(got[1].Probe) == 0 {
		t.Fatalf("title 1 should be saved with its probe: %+v", got[1])
	}
	if got[2].State != work.Failed || got[2].Error == "" || got[3].State != work.Failed {
		t.Fatalf("title 2 failed and title 3 was never started: %+v %+v", got[2], got[3])
	}
	if _, err := os.Stat(got[1].File); err != nil {
		t.Fatalf("the saved file must stay: %v", err)
	}
}

func TestRipRefusesWhenThereIsNoRoom(t *testing.T) {
	fakeTools(t)
	store, _ := work.Open(t.TempDir())
	l := &Link{Work: store}
	result := map[string]any{}
	l.ripTitles(context.Background(), "E:", testJob, []int{1}, 1<<60, result)
	if result["error"] == nil || len(store.List()) != 0 {
		t.Fatalf("a rip that does not fit must not start: %+v %+v", result, store.List())
	}
}

func TestConvertMakesTheMP4AndKeepsTheMKVOnFailure(t *testing.T) {
	ffmpegExe, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	t.Setenv("DISC_RIP_FFMPEG", filepath.Dir(ffmpegExe))
	store, _ := work.Open(t.TempDir())
	if err := store.Begin(testJob, []int{1}); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(store.JobDir(testJob), "title1")
	os.MkdirAll(folder, 0o700)
	source := filepath.Join(folder, "t.mkv")
	if out, err := exec.Command(ffmpegExe, "-v", "error", "-f", "lavfi", "-i", "testsrc=d=2:s=160x120:r=10", "-f", "lavfi", "-i", "sine=d=2", "-shortest", source).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	store.Saved(testJob, 1, source, 1, []byte(`{}`))
	l := &Link{Work: store}

	bad := message{Job: testJob, Title: 1, FfmpegArgs: []string{"-i", "{input}", "-map", "0:s:5", "{output}"}}
	if err := l.makeMP4(context.Background(), bad); err == nil {
		t.Fatal("a bad map must fail")
	}
	if item := store.List()[0]; item.State != work.Ripped {
		t.Fatalf("a failed conversion leaves the title saved: %+v", item)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatal("the MKV stays")
	}

	good := message{Job: testJob, Title: 1, FfmpegArgs: []string{"-i", "{input}", "-c:v", "libx264", "-c:a", "aac", "{output}"}}
	good.SubtitleTracks = append(good.SubtitleTracks, struct {
		Suffix     string   `json:"suffix"`
		FfmpegArgs []string `json:"ffmpegArgs"`
	}{Suffix: "../evil.vtt"})
	if err := l.makeMP4(context.Background(), good); err == nil {
		t.Fatal("a suffix that leaves the folder is refused")
	}
	good.SubtitleTracks = nil
	if err := l.makeMP4(context.Background(), good); err != nil {
		t.Fatal(err)
	}
	item := store.List()[0]
	if item.State != work.Converted || item.Output == "" {
		t.Fatalf("converted: %+v", item)
	}
	if _, err := os.Stat(item.Output); err != nil {
		t.Fatal(err)
	}
}
