// Package work is what the agent has on its disk for VID: the titles that are being ripped and the MKV files that were saved. It is
// written to a manifest in the temp folder, so a restart of the agent or a lost connection loses nothing that was complete.
package work

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// State is where a title is on this computer.
type State string

const (
	// Ripping: MakeMKV is saving it, or is to save it next.
	Ripping State = "ripping"
	// Ripped: the MKV is complete and waits for its conversion.
	Ripped State = "ripped"
	// Converting: ffmpeg is making the MP4 from the MKV.
	Converting State = "converting"
	// Converted: the MP4 is complete, next to the MKV, and waits to go to VID.
	Converted State = "converted"
	// Failed: it was not saved. Only the reason is kept.
	Failed State = "failed"
)

const manifestName = "manifest.json"

// Item is one title of a VID job.
type Item struct {
	Job       string `json:"job"`
	Title     int    `json:"title"`
	State     State  `json:"state"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
	// File is the MKV, once there is one.
	File  string `json:"file,omitempty"`
	Error string `json:"error,omitempty"`
	// Probe is what ffprobe said about the MKV.
	Probe json.RawMessage `json:"probe,omitempty"`
	// Output is the MP4, and Subtitles are the WebVTT files, once the item is converted.
	Output    string   `json:"output,omitempty"`
	Subtitles []string `json:"subtitles,omitempty"`
}

// Reported is what VID is told of an item: where the files are is the agent's business.
type Reported struct {
	Job       string `json:"job"`
	Title     int    `json:"title"`
	State     State  `json:"state"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
	// OutputBytes is the size of the MP4, once it is made.
	OutputBytes int64           `json:"outputBytes,omitempty"`
	Error       string          `json:"error,omitempty"`
	Probe       json.RawMessage `json:"probe,omitempty"`
}

// Store keeps the items in memory and in the manifest.
type Store struct {
	dir     string
	mu      sync.Mutex
	items   []Item
	version uint64
}

// Open reads the manifest of the folder. What was being ripped when the agent stopped has failed (a half-written title is of no use),
// what was being converted is ripped again (ffmpeg cannot resume; the MKV is still there), and folders that no item points at are removed.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	data, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		var saved struct {
			Items []Item `json:"items"`
		}
		if err := json.Unmarshal(data, &saved); err != nil {
			return nil, fmt.Errorf("%s is not readable, move it away to start over: %w", manifestName, err)
		}
		s.items = saved.Items
	}
	var kept []Item
	for _, item := range s.items {
		switch {
		case item.State == Ripping:
			item.State, item.Error, item.File, item.SizeBytes = Failed, "The agent was stopped while it was ripping", "", 0
		case item.File != "" && !fileExists(item.File):
			continue
		case item.State == Converting || (item.State == Converted && !fileExists(item.Output)):
			item.State = Ripped
			item.Output, item.Subtitles = "", nil
			s.removeConverted(item.Job, item.Title)
		}
		kept = append(kept, item)
	}
	s.items = kept
	s.removeUnknownFolders()
	return s, s.save()
}

// JobDir is where the titles of a job are saved.
func (s *Store) JobDir(job string) string {
	return filepath.Join(s.dir, job)
}

// FreeBytes is what is free on the disk the rips are written to.
func (s *Store) FreeBytes() (uint64, error) {
	return freeBytes(s.dir)
}

// UsedBytes is what the files in the temp folder take: rips, converted files, everything but the manifest.
func (s *Store) UsedBytes() int64 {
	var total int64
	_ = filepath.WalkDir(s.dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		if info, infoErr := entry.Info(); infoErr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

// Begin records that the titles are to be ripped. A failed title of the same job is replaced; a saved or ripping one is an error.
func (s *Store) Begin(job string, titles []int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, title := range titles {
		if i := s.index(job, title); i >= 0 && s.items[i].State != Failed {
			return fmt.Errorf("title %d of this job is saved already", title)
		}
	}
	for _, title := range titles {
		if i := s.index(job, title); i >= 0 {
			s.items = append(s.items[:i], s.items[i+1:]...)
		}
		s.items = append(s.items, Item{Job: job, Title: title, State: Ripping})
	}
	return s.save()
}

// Saved records a complete MKV.
func (s *Store) Saved(job string, title int, file string, sizeBytes int64, probe json.RawMessage) error {
	return s.update(job, title, func(item *Item) {
		*item = Item{Job: job, Title: title, State: Ripped, File: file, SizeBytes: sizeBytes, Probe: probe}
	})
}

// OutputBase is the path the MP4 of a title is written to, without the extension: the subtitle files go next to it.
func (s *Store) OutputBase(job string, title int) string {
	return filepath.Join(s.JobDir(job), fmt.Sprintf("title%d", title), "converted")
}

// Converting records that ffmpeg is making the MP4 of a saved title. It is an error when the title is not saved or is converting already.
func (s *Store) Converting(job string, title int) (Item, error) {
	var found Item
	var waiting bool
	err := s.update(job, title, func(item *Item) {
		if waiting = item.State == Ripped; waiting {
			item.State = Converting
		}
		found = *item
	})
	if err == nil && !waiting {
		err = fmt.Errorf("title %d of this job is not waiting for its conversion", title)
	}
	return found, err
}

// Converted records the finished MP4 and the subtitle files.
func (s *Store) Converted(job string, title int, output string, subtitles []string) error {
	return s.update(job, title, func(item *Item) {
		item.State, item.Output, item.Subtitles = Converted, output, subtitles
	})
}

// ConvertFailed puts a title back to saved, and removes what was made of the conversion: the MKV is what is kept.
func (s *Store) ConvertFailed(job string, title int) {
	_ = s.update(job, title, func(item *Item) {
		item.State, item.Output, item.Subtitles = Ripped, "", nil
	})
	s.removeConverted(job, title)
}

// Fail records that a title was not saved, and removes what was written of it.
func (s *Store) Fail(job string, title int, reason string) error {
	_ = os.RemoveAll(filepath.Join(s.JobDir(job), fmt.Sprintf("title%d", title)))
	return s.update(job, title, func(item *Item) {
		*item = Item{Job: job, Title: title, State: Failed, Error: reason}
	})
}

// FailRipping fails every title of the job that is still ripping.
func (s *Store) FailRipping(job string, reason string) {
	for _, item := range s.List() {
		if item.Job == job && item.State == Ripping {
			_ = s.Fail(job, item.Title, reason)
		}
	}
}

// RemoveUnsaved deletes the titles that are not saved (being ripped, waiting for their turn, or failed). What is saved stays.
func (s *Store) RemoveUnsaved(job string, titles []int) error {
	var unsaved []int
	for _, item := range s.List() {
		if item.Job == job && (item.State == Ripping || item.State == Failed) && slices.Contains(titles, item.Title) {
			unsaved = append(unsaved, item.Title)
		}
	}
	return s.Remove(job, unsaved)
}

// Remove deletes the titles of a job: the files and the items.
func (s *Store) Remove(job string, titles []int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, title := range titles {
		_ = os.RemoveAll(filepath.Join(s.JobDir(job), fmt.Sprintf("title%d", title)))
		if i := s.index(job, title); i >= 0 {
			s.items = append(s.items[:i], s.items[i+1:]...)
		}
	}
	_ = os.Remove(s.JobDir(job))
	return s.save()
}

// List is a copy of the items.
func (s *Store) List() []Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Item(nil), s.items...)
}

// Report is what VID is told: every item without its path.
func (s *Store) Report() []Reported {
	items := s.List()
	reported := make([]Reported, 0, len(items))
	for _, item := range items {
		r := Reported{Job: item.Job, Title: item.Title, State: item.State, SizeBytes: item.SizeBytes, Error: item.Error, Probe: item.Probe}
		if info, err := os.Stat(item.Output); item.Output != "" && err == nil {
			r.OutputBytes = info.Size()
		}
		reported = append(reported, r)
	}
	return reported
}

// Version grows with every change, so that a reporter can tell that there is something new.
func (s *Store) Version() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.version
}

func (s *Store) update(job string, title int, change func(*Item)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(job, title)
	if i < 0 {
		return fmt.Errorf("title %d of job %s is not known", title, job)
	}
	change(&s.items[i])
	return s.save()
}

func (s *Store) index(job string, title int) int {
	for i, item := range s.items {
		if item.Job == job && item.Title == title {
			return i
		}
	}
	return -1
}

// save writes the manifest through a temporary file, so that a stop never leaves half of it. The caller holds the lock or is the only user.
func (s *Store) save() error {
	s.version++
	data, err := json.MarshalIndent(map[string]any{"items": s.items}, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, manifestName)
	if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// removeUnknownFolders deletes the title folders that no item has a file in: what a stopped rip left behind.
func (s *Store) removeUnknownFolders() {
	wanted := map[string]bool{}
	for _, item := range s.items {
		if item.File != "" {
			wanted[filepath.Dir(item.File)] = true
		}
	}
	jobs, _ := os.ReadDir(s.dir)
	for _, job := range jobs {
		if !job.IsDir() {
			continue
		}
		jobDir := filepath.Join(s.dir, job.Name())
		titles, _ := os.ReadDir(jobDir)
		for _, title := range titles {
			if folder := filepath.Join(jobDir, title.Name()); !strings.HasPrefix(title.Name(), "title") || !wanted[folder] {
				_ = os.RemoveAll(folder)
			}
		}
		_ = os.Remove(jobDir)
	}
}

// removeConverted deletes the MP4 and the subtitle files of a title, and what is left of one that was not finished.
func (s *Store) removeConverted(job string, title int) {
	files, _ := filepath.Glob(s.OutputBase(job, title) + ".*")
	for _, file := range files {
		_ = os.Remove(file)
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
