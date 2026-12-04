package subtitle

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ocrWorkers is how many tesseract programs run at once (each one reads one picture).
const ocrWorkers = 4

// Recognizer reads the text of cue pictures with a tesseract program.
type Recognizer struct {
	// Exe is the tesseract program; DataDir its --tessdata-dir ("" = its own language data).
	Exe     string
	DataDir string
}

// Recognize reads every cue in `language` (ISO 639-2, the name of its traineddata): the text of the cue at the same place in the list, "" when
// nothing was read. It stops at the first failure of tesseract itself. onProgress is told how many cues are read, one call at a time.
func (r Recognizer) Recognize(ctx context.Context, cues []Cue, language string, onProgress func(done int)) ([]string, error) {
	dir, err := os.MkdirTemp("", "disc-rip-ocr-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	texts := make([]string, len(cues))
	jobs := make(chan int)
	var wg sync.WaitGroup
	var once sync.Once
	var failure error
	var done int
	var progressMu sync.Mutex
	started := time.Now()
	for range ocrWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				text, err := r.read(ctx, dir, i, cues[i], language)
				if err != nil {
					once.Do(func() { failure = err; cancel() })
					return
				}
				texts[i] = text
				progressMu.Lock()
				done++
				onProgress(done)
				progressMu.Unlock()
			}
		}()
	}
feed:
	for i := range cues {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	if failure != nil {
		return nil, failure
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	log.Printf("tesseract read %d %s subtitles in %s", len(cues), language, time.Since(started).Round(time.Millisecond))
	return texts, nil
}

func (r Recognizer) read(ctx context.Context, dir string, i int, cue Cue, language string) (string, error) {
	prepared := Prepare(cue.Image)
	if prepared == nil {
		return "", nil
	}
	file := filepath.Join(dir, fmt.Sprintf("cue%d.png", i))
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, prepared); err != nil {
		return "", err
	}
	if err := os.WriteFile(file, encoded.Bytes(), 0o600); err != nil {
		return "", err
	}
	defer os.Remove(file)

	args := []string{file, "stdout", "--psm", "6", "-l", language}
	if r.DataDir != "" {
		args = append(args, "--tessdata-dir", r.DataDir)
	}
	cmd := exec.CommandContext(ctx, r.Exe, args...)
	if i == 0 {
		log.Printf("running: %s (and the same for each of the other pictures)", cmd.String())
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("tesseract failed on subtitle %d: %v: %s", i, err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}
