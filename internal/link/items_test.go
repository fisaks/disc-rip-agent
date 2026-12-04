package link

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fisaks/disc-rip-agent/internal/work"
)

// converted makes a store with one title that is saved and converted: the MKV, the MP4 and a subtitle file are on the disk.
func converted(t *testing.T) (*Link, string, string) {
	t.Helper()
	store, err := work.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Begin(testJob, []int{3}); err != nil {
		t.Fatal(err)
	}
	mkv := filepath.Join(store.JobDir(testJob), "title3", "title_t03.mkv")
	mp4 := store.OutputBase(testJob, 3) + ".mp4"
	vtt := store.OutputBase(testJob, 3) + ".eng.vtt"
	for _, file := range []string{mkv, mp4, vtt} {
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Saved(testJob, 3, mkv, 1, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Converting(testJob, 3); err != nil {
		t.Fatal(err)
	}
	if err := store.Converted(testJob, 3, mp4, []string{vtt}); err != nil {
		t.Fatal(err)
	}
	return &Link{Work: store}, mkv, mp4
}

func TestReconvertKeepsTheMKVAndLetsTheMP4Go(t *testing.T) {
	l, mkv, mp4 := converted(t)
	l.setSent(testJob+"/3", true)
	l.itemReconvert(message{Job: testJob, Title: 3})
	if _, err := os.Stat(mkv); err != nil {
		t.Fatalf("the MKV is gone: %v", err)
	}
	if _, err := os.Stat(mp4); err == nil {
		t.Fatal("the MP4 is still there")
	}
	if item := l.Work.List()[0]; item.State != work.Ripped || item.Output != "" {
		t.Fatalf("item = %+v, want ripped without output", item)
	}
	if l.isSent(testJob + "/3") {
		t.Fatal("the title still counts as sent")
	}
}

func TestRemoveDeletesAllFilesButNotAWorkingItem(t *testing.T) {
	l, mkv, _ := converted(t)
	l.itemRemove(message{Job: testJob, Title: 3})
	if _, err := os.Stat(mkv); err == nil || len(l.Work.List()) != 0 {
		t.Fatal("the item or its MKV is left")
	}
	l, mkv, _ = converted(t)
	if _, err := l.Work.Converting(testJob, 3); err == nil {
		t.Fatal("converting a converted title should be refused")
	}
	l.itemReconvert(message{Job: testJob, Title: 3})
	if _, err := l.Work.Converting(testJob, 3); err != nil {
		t.Fatal(err)
	}
	l.itemRemove(message{Job: testJob, Title: 3})
	if _, err := os.Stat(mkv); err != nil {
		t.Fatal("an item that is being converted must not be removed")
	}
}

func TestConvertCancelStopsOnlyTheTitleThatRuns(t *testing.T) {
	l := &Link{}
	stopped := false
	l.setStopConvert(testJob, 3, func() { stopped = true })
	l.convertCancel(message{Job: testJob, Title: 4})
	l.convertCancel(message{Job: "fedcba9876543210fedcba9876543210", Title: 3})
	if stopped {
		t.Fatal("another title was stopped")
	}
	l.convertCancel(message{Job: testJob, Title: 3})
	if !stopped {
		t.Fatal("the running title was not stopped")
	}
	l.endConvert()
	l.convertCancel(message{Job: testJob, Title: 3})
}

func TestReconvertStopsTheUploadAndWaitsForIt(t *testing.T) {
	l, mkv, mp4 := converted(t)
	id := testJob + "/3"
	run := l.startUpload(context.Background(), id)
	ended := make(chan struct{})
	go func() {
		<-run.ctx.Done()
		time.Sleep(50 * time.Millisecond) // letting go of the file takes a moment
		l.endUpload(id, run)
		close(ended)
	}()
	l.itemReconvert(message{Job: testJob, Title: 3})
	select {
	case <-ended:
	default:
		t.Fatal("the files were handled before the upload had let go of them")
	}
	if _, err := os.Stat(mp4); err == nil {
		t.Fatal("the MP4 is still there")
	}
	if _, err := os.Stat(mkv); err != nil {
		t.Fatal("the MKV is gone")
	}
}
