// Package ffmpeg runs ffprobe and ffmpeg for the files the agent has saved.
package ffmpeg

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// probeTimeout: reading the headers of a file takes a second or two, even for a 40 GB MKV.
const probeTimeout = 2 * time.Minute

// Home is the folder of the FFmpeg the agent downloaded itself; empty when it does not.
var Home string

// Locate finds a tool of FFmpeg ("ffprobe", "ffmpeg"). DISC_RIP_FFMPEG is a folder with the tools in it; without it they are looked for in
// the agent's own download and then on the path.
func Locate(tool string) (string, error) {
	if dir := os.Getenv("DISC_RIP_FFMPEG"); dir != "" {
		found, err := exec.LookPath(filepath.Join(dir, tool))
		if err != nil {
			return "", fmt.Errorf("%s is not in DISC_RIP_FFMPEG (%s)", tool, dir)
		}
		return found, nil
	}
	if Home != "" {
		if found, err := exec.LookPath(filepath.Join(Home, tool)); err == nil {
			return found, nil
		}
	}
	found, err := exec.LookPath(tool)
	if err != nil {
		return "", fmt.Errorf("%s is not installed: put FFmpeg on the path or point DISC_RIP_FFMPEG at its folder", tool)
	}
	return found, nil
}

// Probe is what ffprobe says about a file: the streams and the format, as JSON.
func Probe(ctx context.Context, file string) (json.RawMessage, error) {
	exe, err := Locate("ffprobe")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-v", "error", "-print_format", "json", "-show_streams", "-show_format", file)
	log.Printf("running: %s", cmd.String())
	started := time.Now()
	out, err := cmd.Output()
	log.Printf("ffprobe ended after %s: %v", time.Since(started).Round(time.Millisecond), err)
	if err != nil {
		return nil, fmt.Errorf("ffprobe could not read the file: %w", err)
	}
	if !json.Valid(out) {
		return nil, fmt.Errorf("ffprobe did not answer with JSON")
	}
	return out, nil
}
