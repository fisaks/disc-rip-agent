// Package tesseract provides the OCR program the agent turns picture subtitles into text with: found on the computer, or downloaded
// (pinned) and installed into the agent's own folder.
package tesseract

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
)

// Home is the folder of the Tesseract the agent installed itself; Data the folder of the language data it downloaded. Empty when it has none.
var (
	Home string
	Data string
)

// Pinned is the Tesseract installer for Windows (the upstream release 5.5.3) the agent uses when it finds none.
var Pinned = Download{
	URL:    "https://github.com/tesseract-ocr/tesseract/releases/download/5.5.3/tesseract-ocr-w64-setup-5.5.3.20260724.exe",
	SHA256: "bee9e3434bd94fd65387d9be28cd467a41f61b1275383b55b0f59a1331270ae4",
}

// Languages are the language data the agent downloads, by ISO 639-2 code, the tessdata_fast files of one fixed commit of that repository.
var Languages = map[string]Download{
	"eng": {URL: dataURL("eng"), SHA256: "7d4322bd2a7749724879683fc3912cb542f19906c83bcc1a52132556427170b2"},
	"swe": {URL: dataURL("swe"), SHA256: "f7304988d41f833efebcc2d529df54b1903ecebbc3da1faabd19a0fddd4fe586"},
	"fin": {URL: dataURL("fin"), SHA256: "61a04cd62b507c3d9ae0e1cda399e6715ebf49dea9df47897c8acdcd3bd3e13c"},
}

func dataURL(language string) string {
	return "https://raw.githubusercontent.com/tesseract-ocr/tessdata_fast/87416418657359cb625c412a48b6e1d6d41c29bd/" + language + ".traineddata"
}

// Download is a file with the checksum it must have.
type Download struct {
	URL    string
	SHA256 string
}

// Locate finds tesseract. DISC_RIP_TESSERACT is a folder with it in it; without that it is looked for in the agent's own install, on the
// path, and in the usual folder of the installer.
func Locate() (string, error) {
	name := "tesseract"
	if dir := os.Getenv("DISC_RIP_TESSERACT"); dir != "" {
		found, err := exec.LookPath(filepath.Join(dir, name))
		if err != nil {
			return "", fmt.Errorf("tesseract is not in DISC_RIP_TESSERACT (%s)", dir)
		}
		return found, nil
	}
	candidates := []string{}
	if Home != "" {
		candidates = append(candidates, filepath.Join(Home, name))
	}
	if programFiles := os.Getenv("ProgramFiles"); programFiles != "" {
		candidates = append(candidates, filepath.Join(programFiles, "Tesseract-OCR", name))
	}
	for _, candidate := range candidates {
		if found, err := exec.LookPath(candidate); err == nil {
			return found, nil
		}
	}
	if found, err := exec.LookPath(name); err == nil {
		return found, nil
	}
	return "", fmt.Errorf("tesseract is not installed: put it on the path or point DISC_RIP_TESSERACT at its folder")
}

// DataDir is the --tessdata-dir to run tesseract with: the downloaded language data when there is some, else "" (its own).
func DataDir() string {
	if Data == "" {
		return ""
	}
	if _, err := os.Stat(Data); err != nil {
		return ""
	}
	return Data
}

// Install downloads the installer, checks it against the checksum, and runs it silently into dir, which must not exist (the uninstaller
// removes the whole folder it was installed in). Nothing runs from a file that does not match.
func (d Download) Install(ctx context.Context, dir string) error {
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("%s exists already: the installer is only run into a new folder", dir)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	installer := dir + "-setup.exe"
	defer os.Remove(installer)
	log.Printf("downloading Tesseract from %s", d.URL)
	if err := d.Fetch(ctx, installer); err != nil {
		return err
	}
	if err := runInstaller(ctx, installer, dir); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "tesseract.exe")); err != nil {
		return fmt.Errorf("the installer ran, but there is no tesseract.exe in %s", dir)
	}
	return nil
}

// InstallData downloads the language data of the languages the agent has none of yet into dir.
func InstallData(ctx context.Context, dir string, languages []string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for _, language := range languages {
		download, ok := Languages[language]
		if !ok {
			return fmt.Errorf("no language data is pinned for %q", language)
		}
		to := filepath.Join(dir, language+".traineddata")
		if _, err := os.Stat(to); err == nil {
			continue
		}
		log.Printf("downloading the %s language data", language)
		// Through a temporary name, so that a stop never leaves half a file that would be used.
		if err := download.Fetch(ctx, to+".tmp"); err != nil {
			return err
		}
		if err := os.Rename(to+".tmp", to); err != nil {
			return err
		}
	}
	return nil
}

// Fetch downloads the file to the path; a file with another checksum is removed again.
func (d Download) Fetch(ctx context.Context, to string) error {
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
		return fmt.Errorf("download of %s: %s", d.URL, response.Status)
	}
	file, err := os.Create(to)
	if err != nil {
		return err
	}
	sum := sha256.New()
	_, err = io.Copy(io.MultiWriter(file, sum), response.Body)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		if got := hex.EncodeToString(sum.Sum(nil)); got != d.SHA256 {
			err = fmt.Errorf("the download of %s has checksum %s, not the pinned %s", d.URL, got, d.SHA256)
		}
	}
	if err != nil {
		os.Remove(to)
	}
	return err
}
