package link

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/fisaks/disc-rip-agent/internal/selfupdate"
	"github.com/fisaks/disc-rip-agent/internal/work"
)

const (
	updatePath     = "/agent-api/update"
	updateFilePath = "/agent-api/update/file"
	// updateInterval is how often VID is asked for a newer build: 30 minutes.
	updateInterval = 30 * time.Minute
	// downloadTimeout is how long the download of the program may take.
	downloadTimeout = 10 * time.Minute
)

// idleWait is how often a waiting update looks again whether the agent has stopped working.
var idleWait = 10 * time.Second

// busy is true while a scan, a rip, a conversion or an upload runs: the agent restarts only when none does. The manifest is asked as well: a title
// that is ripping, converting or waits to be sent is work in progress even in the moment between two of the steps, when nothing runs.
func (l *Link) busy() bool {
	l.ripsMu.Lock()
	working := l.converting || len(l.rips) > 0 || l.scans > 0
	l.ripsMu.Unlock()
	l.filedMu.Lock()
	uploading := len(l.uploads) > 0
	l.filedMu.Unlock()
	if working || uploading {
		return true
	}
	if l.Work == nil {
		return false
	}
	for _, item := range l.Work.List() {
		if item.State == work.Ripping || item.State == work.Converting || item.State == work.Converted {
			return true
		}
	}
	return false
}

// Busy is true while a scan, a rip, a conversion or an upload runs.
func (l *Link) Busy() bool { return l.busy() }

// What the agent tells VID about the update, for the line on its card.
const (
	updateCurrent     = "current"
	updateWaiting     = "waiting"
	updateDownloading = "downloading"
	updateFailed      = "failed"
)

// updateLoop asks VID for the current build now and then, and replaces this program with it when the version differs.
// The user's Update now only ends the wait, so it is the same check with the same wait for idle.
func (l *Link) updateLoop(ctx context.Context) {
	for {
		if err := l.checkUpdate(ctx); err != nil {
			log.Printf("update: %v", err)
			l.updateState(updateFailed, err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-l.updateNow:
		case <-time.After(updateInterval):
		}
	}
}

// updateState tells VID how the update stands; offline nobody hears it, and the next check says it again.
func (l *Link) updateState(state, failure string) {
	message := map[string]any{"type": "update_state", "state": state}
	if failure != "" {
		message["error"] = failure
	}
	_ = l.send(message)
}

// checkNow makes the update loop check at once. An agent that does not update itself says so.
func (l *Link) checkNow() {
	if l.Executable == "" || l.Restart == nil {
		l.updateState(updateFailed, "This agent does not update itself")
		return
	}
	select {
	case l.updateNow <- struct{}{}:
	default:
	}
}

// checkUpdate does one round. It ends when this program was replaced (Restart was called), when there is nothing newer, or on an error.
func (l *Link) checkUpdate(ctx context.Context) error {
	var build struct {
		Version   string `json:"version"`
		SHA256    string `json:"sha256"`
		SizeBytes int64  `json:"sizeBytes"`
	}
	if err := l.call(ctx, http.MethodGet, updatePath, nil, &build); err != nil {
		// VID with no build to give answers 404: nothing to do.
		if failure, ok := err.(*httpError); ok && failure.Status == http.StatusNotFound {
			l.updateState(updateCurrent, "")
			return nil
		}
		return err
	}
	if build.Version == "" || build.Version == l.Version {
		l.updateState(updateCurrent, "")
		return nil
	}
	log.Printf("update: VID has version %s, this is %s", build.Version, l.Version)
	// Download only once there is nothing to disturb: a rip must not be lost to a restart.
	if l.busy() {
		l.updateState(updateWaiting, "")
	}
	for l.busy() {
		if !sleep(ctx, idleWait) {
			return ctx.Err()
		}
	}
	l.updateState(updateDownloading, "")
	fresh, err := l.download(ctx, build.SHA256, build.SizeBytes)
	if err != nil {
		return err
	}
	if l.busy() {
		// Work started during the download: the next round picks the file up again.
		return fmt.Errorf("work started while the update was downloaded, it waits for the next round")
	}
	if err := selfupdate.Swap(l.Executable, fresh); err != nil {
		return err
	}
	log.Printf("update: replaced %s with version %s, restarting", l.Executable, build.Version)
	l.Restart(l.Executable)
	return nil
}

func (l *Link) download(ctx context.Context, sha string, size int64) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, l.Server.JoinPath(updateFilePath).String(), nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("Authorization", "Bearer "+l.token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", newHTTPError(response)
	}
	log.Printf("update: downloading %d bytes", size)
	return selfupdate.Download(response.Body, l.Executable, sha, size)
}
