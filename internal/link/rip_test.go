package link

import (
	"context"
	"os"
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
