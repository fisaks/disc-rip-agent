package makemkv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Home is the folder of the MakeMKV the agent installed itself. Empty when it has none.
var Home string

// Site is where MakeMKV is published. A variable so that the tests can use their own server.
var Site = "https://www.makemkv.com"

const (
	programName = "makemkvcon64.exe"
	versionFile = "version.txt"
	// downloadTimeout: the installer is about 20 MB.
	downloadTimeout = 10 * time.Minute
	// checkInterval is how often makemkv.com is looked at for a newer version. The beta stops working after 60 days, a release replaces it.
	checkInterval = 24 * time.Hour
	// idleWait is how often a waiting update looks again whether the agent has stopped working.
	idleWait = 10 * time.Second
)

var installerName = regexp.MustCompile(`Setup_MakeMKV_v([0-9][0-9.]*[0-9])\.exe`)

// Release is the Windows installer MakeMKV offers now, with the checksum its own sha file gives it.
type Release struct {
	Version string
	URL     string
	SHA256  string
}

// Latest reads the download page for the installer's file name (the version is in it, there is no "latest" address) and the sha file of
// that version for its checksum.
func Latest(ctx context.Context) (*Release, error) {
	page, err := fetchText(ctx, Site+"/download/")
	if err != nil {
		return nil, err
	}
	found := installerName.FindStringSubmatch(page)
	if found == nil {
		return nil, errors.New("makemkv.com has no Windows installer on its download page")
	}
	file, version := found[0], found[1]
	sums, err := fetchText(ctx, Site+"/download/makemkv-sha-"+version+".txt")
	if err != nil {
		return nil, err
	}
	sum := checksumOf(sums, file)
	if sum == "" {
		return nil, fmt.Errorf("the sha file of MakeMKV %s has no checksum for %s", version, file)
	}
	return &Release{Version: version, URL: Site + "/download/" + file, SHA256: sum}, nil
}

// checksumOf finds the line "<sha256>  <file>" in the (PGP signed) sha file.
func checksumOf(sums, file string) string {
	for _, line := range strings.Split(sums, "\n") {
		parts := strings.Fields(line)
		if len(parts) == 2 && parts[1] == file && len(parts[0]) == 64 {
			return strings.ToLower(parts[0])
		}
	}
	return ""
}

func fetchText(ctx context.Context, address string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return "", err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", address, response.Status)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	return string(body), err
}

// Install downloads the release, checks it against its checksum, and runs it silently into dir, which must not exist: an existing
// MakeMKV is never written over. The version is written next to the program, which has no way to say it by itself.
func (r Release) Install(ctx context.Context, dir string) error {
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("%s exists already", dir)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	installer := dir + ".setup.exe"
	defer os.Remove(installer)
	log.Printf("downloading MakeMKV %s from %s", r.Version, r.URL)
	if err := r.fetch(ctx, installer); err != nil {
		return err
	}
	if err := runInstaller(ctx, installer, dir); err != nil {
		os.RemoveAll(dir)
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, programName)); err != nil {
		os.RemoveAll(dir)
		return fmt.Errorf("the MakeMKV installer did not put %s in %s", programName, dir)
	}
	return os.WriteFile(filepath.Join(dir, versionFile), []byte(r.Version+"\n"), 0o600)
}

func (r Release) fetch(ctx context.Context, to string) error {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, r.URL, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download of MakeMKV: %s", response.Status)
	}
	file, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		return err
	}
	defer file.Close()
	sum := sha256.New()
	if _, err := io.Copy(io.MultiWriter(file, sum), response.Body); err != nil {
		return err
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != r.SHA256 {
		return fmt.Errorf("the MakeMKV download has checksum %s, not %s from makemkv.com", got, r.SHA256)
	}
	return nil
}

// installedVersion is the version of the MakeMKV in Home, "" when there is none.
func installedVersion() string {
	text, err := os.ReadFile(filepath.Join(Home, versionFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(text))
}

// Provision installs MakeMKV into Home when the computer has none. A MakeMKV that is found anywhere is left alone.
func Provision(ctx context.Context) error {
	if _, err := locate(); err == nil {
		return nil
	}
	release, err := Latest(ctx)
	if err != nil {
		return err
	}
	return release.Install(ctx, Home)
}

// KeepCurrent looks at makemkv.com once a day and replaces the MakeMKV in Home with a newer one: the beta stops working after 60 days.
// The new one is installed next to the old, and swapped in when idle() says nothing is using MakeMKV. It does nothing for a MakeMKV the
// agent did not install itself.
func KeepCurrent(ctx context.Context, idle func() bool) {
	for {
		if err := update(ctx, idle); err != nil {
			log.Printf("makemkv update: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(checkInterval):
		}
	}
}

func update(ctx context.Context, idle func() bool) error {
	current := installedVersion()
	if current == "" {
		return nil
	}
	release, err := Latest(ctx)
	if err != nil {
		return err
	}
	if release.Version == current {
		return nil
	}
	log.Printf("makemkv update: makemkv.com has %s, installed is %s", release.Version, current)
	fresh, old := Home+".new", Home+".old"
	os.RemoveAll(fresh)
	if err := release.Install(ctx, fresh); err != nil {
		return err
	}
	for !idle() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(idleWait):
		}
	}
	os.RemoveAll(old)
	if err := os.Rename(Home, old); err != nil {
		os.RemoveAll(fresh)
		return err
	}
	if err := os.Rename(fresh, Home); err != nil {
		os.Rename(old, Home)
		os.RemoveAll(fresh)
		return err
	}
	os.RemoveAll(old)
	log.Printf("makemkv update: now %s", release.Version)
	return nil
}
