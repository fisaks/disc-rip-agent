package work

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

const job = "0123456789abcdef0123456789abcdef"

func write(t *testing.T, s *Store, title int) string {
	folder := filepath.Join(s.JobDir(job), "title"+string(rune('0'+title)))
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(folder, "t.mkv")
	if err := os.WriteFile(file, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestRestartKeepsCompleteTitlesAndFailsTheRest(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Begin(job, []int{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	file := write(t, s, 1)
	if err := s.Saved(job, 1, file, 4, []byte(`{"streams":[]}`)); err != nil {
		t.Fatal(err)
	}
	half := write(t, s, 2) // title 2 is half written when the agent stops
	orphan := filepath.Join(s.JobDir("fedcba9876543210fedcba9876543210"), "title0")
	if err := os.MkdirAll(orphan, 0o700); err != nil {
		t.Fatal(err)
	}

	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int]Item{}
	for _, item := range s.List() {
		got[item.Title] = item
	}
	if got[1].State != Ripped || got[1].File != file || !bytes.Contains(bytes.Join(bytes.Fields(got[1].Probe), nil), []byte(`"streams":[]`)) {
		t.Fatalf("title 1 should be kept: %+v", got[1])
	}
	if got[2].State != Failed || got[3].State != Failed || got[2].Error == "" {
		t.Fatalf("titles 2 and 3 should have failed: %+v %+v", got[2], got[3])
	}
	for _, gone := range []string{half, orphan} {
		if _, err := os.Stat(gone); err == nil {
			t.Fatalf("%s should be removed", gone)
		}
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the complete file must stay: %v", err)
	}
}

func TestBeginReplacesFailedAndRefusesSaved(t *testing.T) {
	s, _ := Open(t.TempDir())
	_ = s.Begin(job, []int{1})
	_ = s.Fail(job, 1, "boom")
	if err := s.Begin(job, []int{1}); err != nil {
		t.Fatalf("a failed title can be ripped again: %v", err)
	}
	_ = s.Saved(job, 1, write(t, s, 1), 4, nil)
	if err := s.Begin(job, []int{1}); err == nil {
		t.Fatal("a saved title must not be ripped over")
	}
}

func TestRemoveUnsavedKeepsSavedTitles(t *testing.T) {
	s, _ := Open(t.TempDir())
	_ = s.Begin(job, []int{1, 2, 3})
	file := write(t, s, 1)
	_ = s.Saved(job, 1, file, 4, nil)
	_ = s.Fail(job, 2, "stopped")
	if err := s.RemoveUnsaved(job, []int{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	items := s.List()
	if len(items) != 1 || items[0].Title != 1 || items[0].State != Ripped {
		t.Fatalf("only the saved title should be left: %+v", items)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the saved file must stay: %v", err)
	}
}

func TestFileLostWhileStoppedDropsTheItem(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	_ = s.Begin(job, []int{1})
	file := write(t, s, 1)
	_ = s.Saved(job, 1, file, 4, nil)
	_ = os.Remove(file)
	s, _ = Open(dir)
	if len(s.List()) != 0 {
		t.Fatalf("an item without its file cannot be kept: %+v", s.List())
	}
}

func TestRemoveDeletesFilesAndItems(t *testing.T) {
	s, _ := Open(t.TempDir())
	_ = s.Begin(job, []int{1})
	file := write(t, s, 1)
	_ = s.Saved(job, 1, file, 4, nil)
	if err := s.Remove(job, []int{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err == nil || len(s.List()) != 0 {
		t.Fatal("file and item should be gone")
	}
}
