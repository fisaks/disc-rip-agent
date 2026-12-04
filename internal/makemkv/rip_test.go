package makemkv

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// fakeMakeMKV writes a shell script that answers like makemkvcon: the drive list, and a title that is saved (title 1), fails (title 2) or runs for a long time (title 3).
func fakeMakeMKV(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake MakeMKV is a shell script")
	}
	script := `#!/bin/sh
case "$*" in
*disc:9999*) echo 'DRV:0,2,999,12,"BD-RE","DISC","E:"'; exit 0;;
esac
title="$7"; dir="$8"
echo 'PRGT:5017,0,"Opening disc"'
echo 'PRGV:30,30,100'
echo 'PRGT:5018,0,"Saving to MKV file"'
case "$title" in
1) echo 'PRGV:50,50,100'; echo 'PRGV:100,100,100'; echo data > "$dir/title_t01.mkv"; exit 0;;
2) echo 'MSG:2003,0,0,"Failed to open the disc","x"'; echo 'MSG:5005,0,0,"Copy complete. 0 titles saved, 1 failed.","x"'; exit 1;;
3) exec sleep 30;;
esac
`
	path := filepath.Join(t.TempDir(), "makemkvcon")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DISC_RIP_MAKEMKV", path)
}

func TestRipSavesTitlesAndReportsProgress(t *testing.T) {
	fakeMakeMKV(t)
	dir := t.TempDir()
	var last RipProgress
	var seen []int
	var preparing []bool
	announced := 0
	saved, err := Rip(context.Background(), "E:", []int{1}, dir, func(p RipProgress) {
		last = p
		seen = append(seen, p.Percent)
		preparing = append(preparing, p.Preparing)
	}, func(Ripped) { announced++ })
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0].Title != 1 || saved[0].SizeBytes == 0 || filepath.Dir(saved[0].Path) != filepath.Join(dir, "title1") {
		t.Fatalf("unexpected result %+v", saved)
	}
	if announced != 1 {
		t.Fatalf("the saved title should be announced once, got %d", announced)
	}
	// The opening of the disc is marked as preparation (no percent is sent): once the title is being saved the percentage never goes down.
	saving := -1
	for i, prepared := range preparing {
		if !prepared && saving < 0 {
			saving = i
		}
		if prepared && saving >= 0 {
			t.Fatalf("preparation after the saving began: %v", preparing)
		}
		if saving >= 0 && i > saving && seen[i] < seen[i-1] {
			t.Fatalf("progress went back: %v", seen)
		}
	}
	if !preparing[0] || saving <= 0 {
		t.Fatalf("the first progress must be preparation and saving must follow: %v", preparing)
	}
	if last.Title != 1 || last.Percent != 100 || last.Preparing {
		t.Fatalf("unexpected progress %+v", last)
	}
}

func TestRipStopsAtTheFirstFailureAndKeepsTheMessage(t *testing.T) {
	fakeMakeMKV(t)
	saved, err := Rip(context.Background(), "E:", []int{1, 2}, t.TempDir(), func(RipProgress) {}, func(Ripped) {})
	if err == nil || err.Error() != "title 2 was not saved: Failed to open the disc | Copy complete. 0 titles saved, 1 failed." {
		t.Fatalf("unexpected error %v", err)
	}
	if len(saved) != 1 {
		t.Fatalf("title 1 should be saved before the failure, got %+v", saved)
	}
}

func TestRipStopsWhenCanceled(t *testing.T) {
	fakeMakeMKV(t)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := Rip(ctx, "E:", []int{3}, t.TempDir(), func(RipProgress) {}, func(Ripped) {})
	if err == nil || time.Since(started) > 10*time.Second {
		t.Fatalf("the rip should stop at once, err %v after %v", err, time.Since(started))
	}
}
