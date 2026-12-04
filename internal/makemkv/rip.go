package makemkv

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// Ripped is one title that was saved.
type Ripped struct {
	Title int `json:"title"`
	// Path of the MKV file on this computer.
	Path      string `json:"-"`
	SizeBytes int64  `json:"sizeBytes"`
}

// RipProgress is how far a rip has come: the title it is on, and how far that title is.
type RipProgress struct {
	Title int
	Progress
	// Preparing is true until the title is being saved: MakeMKV opens the disc first (about 50 s), and nothing says how far that has come.
	Preparing bool
}

// Rip saves the titles of the disc in a drive as MKV files, one MakeMKV run per title so a failed title does not lose the others.
// Every title gets a folder of its own under dir. onProgress is called whenever MakeMKV reports a change, onSaved when a title is
// complete. It stops at the first failure and returns what was saved before it; what was written of the failed title is removed.
func Rip(ctx context.Context, drive string, titles []int, dir string, onProgress func(RipProgress), onSaved func(Ripped)) ([]Ripped, error) {
	exe, err := locate()
	if err != nil {
		return nil, err
	}
	index, err := discIndex(ctx, exe, drive)
	if err != nil {
		return nil, err
	}
	var saved []Ripped
	for _, title := range titles {
		folder := filepath.Join(dir, fmt.Sprintf("title%d", title))
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return saved, err
		}
		var progress progressReader
		var messages []string
		saving := false
		output, err := runExit(ctx, func(line string) {
			if message, ok := messageText(line); ok {
				messages = append(messages, message)
				log.Printf("makemkv: %s", message)
				saving = saving || isSaving(message)
			}
			if p, changed := progress.line(line); changed {
				// Before the title is being saved MakeMKV counts its own preparation, which then starts over at 0: not a percent of the title.
				if !saving && isSaving(p.Stage) {
					saving = true
					log.Printf("makemkv: saving title %d begins", title)
				}
				onProgress(RipProgress{Title: title, Progress: p, Preparing: !saving})
			}
		}, exe, "-r", "--progress=-same", "--cache=1024", "--minlength=0", "mkv", fmt.Sprintf("disc:%d", index), fmt.Sprint(title), folder)
		file, size, found := findMKV(folder)
		if ctx.Err() != nil || err != nil || !found {
			_ = os.RemoveAll(folder)
		}
		if ctx.Err() != nil {
			return saved, ctx.Err()
		}
		if err != nil || !found {
			return saved, fmt.Errorf("title %d was not saved: %s", title, failureText(err, messages, output))
		}
		ripped := Ripped{Title: title, Path: file, SizeBytes: size}
		saved = append(saved, ripped)
		onSaved(ripped)
	}
	return saved, nil
}

// isSaving tells from the text MakeMKV prints (a stage name or a message) that it has begun to save the title: "Saving to MKV file",
// "Saving 1 titles into directory ...". Before that it counts its own preparation.
func isSaving(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), "Saving")
}

// failureMessages is how many of the last MakeMKV messages a failure shows.
const failureMessages = 4

// messageText is the text of a MSG line: "MSG:code,flags,count,"text",...".
func messageText(line string) (string, bool) {
	rest, ok := strings.CutPrefix(line, "MSG:")
	if !ok {
		return "", false
	}
	f := fields(rest)
	if len(f) < 4 {
		return "", false
	}
	return f[3], true
}

// failureText is what MakeMKV said last. Its final line is only a summary ("Copy complete. 0 titles saved"), the reason is before it.
func failureText(err error, messages []string, output string) string {
	switch {
	case len(messages) > 0:
		return strings.Join(messages[max(0, len(messages)-failureMessages):], " | ")
	case err != nil:
		return err.Error()
	case output == "":
		return "MakeMKV said nothing"
	}
	return "no file was written"
}

// findMKV finds the one MKV file MakeMKV wrote in the folder of a title.
func findMKV(folder string) (string, int64, bool) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return "", 0, false
	}
	for _, entry := range entries {
		if strings.EqualFold(filepath.Ext(entry.Name()), ".mkv") {
			if info, err := entry.Info(); err == nil && info.Size() > 0 {
				return filepath.Join(folder, entry.Name()), info.Size(), true
			}
		}
	}
	return "", 0, false
}
