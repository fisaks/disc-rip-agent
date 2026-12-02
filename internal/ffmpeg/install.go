package ffmpeg

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Pinned is the FFmpeg the agent downloads on Windows when it finds none: this version, with this checksum, and no other.
var Pinned = Download{
	URL:    "https://github.com/GyanD/codexffmpeg/releases/download/7.1.1/ffmpeg-7.1.1-essentials_build.zip",
	SHA256: "04861d3339c5ebe38b56c19a15cf2c0cc97f5de4fa8910e4d47e5e6404e4a2d4",
}

// Download is a zip with `bin/ffmpeg.exe` and `bin/ffprobe.exe` in it.
type Download struct {
	URL    string
	SHA256 string
}

// Install downloads the zip into dir, checks it against the checksum, and unpacks the two tools next to each other in dir. Nothing is
// unpacked from a file that does not match.
func (d Download) Install(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	zipPath := filepath.Join(dir, "download.zip")
	defer os.Remove(zipPath)
	log.Printf("downloading FFmpeg from %s", d.URL)
	if err := d.fetch(ctx, zipPath); err != nil {
		return err
	}
	return unpack(zipPath, dir)
}

func (d Download) fetch(ctx context.Context, to string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, d.URL, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download of FFmpeg: %s", response.Status)
	}
	file, err := os.Create(to)
	if err != nil {
		return err
	}
	defer file.Close()
	sum := sha256.New()
	if _, err := io.Copy(io.MultiWriter(file, sum), response.Body); err != nil {
		return err
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != d.SHA256 {
		return fmt.Errorf("the FFmpeg download has checksum %s, not the pinned %s", got, d.SHA256)
	}
	return nil
}

// unpack takes ffmpeg.exe and ffprobe.exe out of the zip, wherever the folder of the build is.
func unpack(zipPath, dir string) error {
	archive, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer archive.Close()
	found := 0
	for _, entry := range archive.File {
		name := path.Base(entry.Name)
		if (name != "ffmpeg.exe" && name != "ffprobe.exe") || !strings.HasSuffix(path.Dir(entry.Name), "bin") {
			continue
		}
		if err := extract(entry, filepath.Join(dir, name)); err != nil {
			return err
		}
		found++
	}
	if found != 2 {
		return fmt.Errorf("the FFmpeg download does not have ffmpeg.exe and ffprobe.exe in it")
	}
	return nil
}

// extract writes through a temporary name, so that a stop never leaves half of a tool that Locate would find.
func extract(entry *zip.File, to string) error {
	source, err := entry.Open()
	if err != nil {
		return err
	}
	defer source.Close()
	file, err := os.OpenFile(to+".tmp", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, source); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(to+".tmp", to)
}
