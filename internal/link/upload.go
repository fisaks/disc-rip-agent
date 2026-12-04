package link

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fisaks/disc-rip-agent/internal/work"
)

const (
	uploadsPath = "/agent-api/uploads"
	// chunkBytes is the size of one request: 8 MiB, the most VID takes.
	chunkBytes = 8 << 20
	// chunkTimeout is how long one chunk may take.
	chunkTimeout = 2 * time.Minute
	// uploadStage is what VID shows while the files are sent.
	uploadStage = "Sending to VID"
	// refusedRetry is how long an item that VID refused waits before it is offered again.
	refusedRetry = 10 * time.Second
)

// httpError is an answer of VID that is not a success. Code is the `error.code` of its body, Reason its `params.reason`.
type httpError struct {
	Status int
	Text   string
	Code   string
	Reason string
}

func (e *httpError) Error() string { return fmt.Sprintf("%d: %s", e.Status, e.Text) }

func newHTTPError(response *http.Response) *httpError {
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 512))
	failure := &httpError{Status: response.StatusCode, Text: string(raw)}
	var body struct {
		Error struct {
			Code   string `json:"code"`
			Params struct {
				Reason string `json:"reason"`
			} `json:"params"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &body) == nil {
		failure.Code, failure.Reason = body.Error.Code, body.Error.Params.Reason
	}
	return failure
}

// permanent is an answer that waiting does not change: the item is not there any more, or the request is not one VID takes. A file that did
// not match its hash is not one of them: VID removed it, and sending it again from the start is the cure.
func (e *httpError) permanent() bool {
	switch e.Code {
	case "INVALID_STATE", "NOT_FOUND", "FILE_TOO_LARGE":
		return true
	case "VALIDATION":
		return e.Reason != "hash"
	}
	return false
}

type uploadSession struct {
	ID       string `json:"id"`
	Offset   int64  `json:"offset"`
	Complete bool   `json:"complete"`
}

// uploadLoop sends the converted items to VID, one at a time, while the connection lasts. An item that VID refuses is tried again after a
// while: right after a connection VID may not have taken in the agent's list yet, so it can still say that nothing waits for the file. One
// that went through waits for VID to say that it is filed (`item_filed`), and only then are its files deleted.
func (l *Link) uploadLoop(ctx context.Context) {
	sent := map[string]bool{}
	retryAt := map[string]time.Time{}
	for {
		for _, item := range l.Work.List() {
			id := fmt.Sprintf("%s/%d", item.Job, item.Title)
			if item.State != work.Converted || sent[id] || time.Now().Before(retryAt[id]) {
				continue
			}
			if err := l.uploadItem(ctx, item); err != nil {
				if ctx.Err() != nil {
					return
				}
				log.Printf("title %d of %s was not sent to VID, trying again in %s: %v", item.Title, item.Job, refusedRetry, err)
				retryAt[id] = time.Now().Add(refusedRetry)
				continue
			}
			sent[id] = true
			log.Printf("title %d of %s is at VID", item.Title, item.Job)
		}
		if !sleep(ctx, drivePollInterval) {
			return
		}
	}
}

// itemFiled deletes the files of an item that VID has put in its library.
func (l *Link) itemFiled(request message) {
	if !jobPattern.MatchString(request.Job) {
		return
	}
	if err := l.Work.Remove(request.Job, []int{request.Title}); err != nil {
		log.Printf("could not delete the files of title %d of %s: %v", request.Title, request.Job, err)
		return
	}
	log.Printf("title %d of %s is in the library, its files are deleted", request.Title, request.Job)
}

// uploadItem sends the subtitle files and then the MP4: the MP4 is what completes the item at VID.
func (l *Link) uploadItem(ctx context.Context, item work.Item) error {
	type file struct{ path, kind, suffix string }
	var files []file
	for _, path := range item.Subtitles {
		suffix := strings.TrimPrefix(filepath.Base(path), filepath.Base(l.Work.OutputBase(item.Job, item.Title)))
		if !subtitleSuffix.MatchString(suffix) {
			return fmt.Errorf("%q is not a name for a subtitle file", suffix)
		}
		files = append(files, file{path, "subtitle", suffix})
	}
	files = append(files, file{item.Output, "mp4", ""})
	var total int64
	for _, f := range files {
		info, err := os.Stat(f.path)
		if err != nil {
			return err
		}
		total += info.Size()
	}
	var before int64
	var lastSent time.Time
	for _, f := range files {
		size, err := l.uploadFile(ctx, item, f.kind, f.suffix, f.path, func(sent int64) {
			if time.Since(lastSent) < progressInterval {
				return
			}
			lastSent = time.Now()
			_ = l.send(map[string]any{
				"type": "convert_progress", "job": item.Job, "title": item.Title, "upload": true, "stage": uploadStage,
				"percent": float64(before+sent) * 100 / float64(total),
			})
		})
		if err != nil {
			return err
		}
		before += size
	}
	return nil
}

// uploadFile sends one file, and goes on after a break from where VID has it. It gives up only on an answer that is permanent, or when the
// connection of the agent ends.
func (l *Link) uploadFile(ctx context.Context, item work.Item, kind, suffix, path string, progress func(sent int64)) (int64, error) {
	sum, size, err := hashFile(path)
	if err != nil {
		return 0, err
	}
	request := map[string]any{"job": item.Job, "title": item.Title, "kind": kind, "sizeBytes": size, "sha256": sum}
	if suffix != "" {
		request["suffix"] = suffix
	}
	body, _ := json.Marshal(request)
	backoff := minBackoff
	for {
		err := l.sendFile(ctx, body, path, size, progress)
		if err == nil {
			return size, nil
		}
		var failure *httpError
		if ctx.Err() != nil || (errors.As(err, &failure) && failure.permanent()) {
			return 0, err
		}
		log.Printf("sending %s of title %d failed, trying again in %s: %v", filepath.Base(path), item.Title, backoff, err)
		if !sleep(ctx, backoff) {
			return 0, ctx.Err()
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

// sendFile asks VID where the upload is and sends what is missing, chunk by chunk.
func (l *Link) sendFile(ctx context.Context, body []byte, path string, size int64, progress func(sent int64)) error {
	var session uploadSession
	if err := l.call(ctx, http.MethodPost, uploadsPath, body, &session); err != nil {
		return err
	}
	if session.Complete {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	buffer := make([]byte, chunkBytes)
	for session.Offset < size {
		progress(session.Offset)
		n, err := file.ReadAt(buffer, session.Offset)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if session, err = l.putChunk(ctx, session.ID, session.Offset, buffer[:n]); err != nil {
			return err
		}
	}
	if !session.Complete {
		return errors.New("VID has all the bytes but does not take the file as complete")
	}
	return nil
}

func (l *Link) putChunk(ctx context.Context, id string, offset int64, data []byte) (uploadSession, error) {
	var session uploadSession
	ctx, cancel := context.WithTimeout(ctx, chunkTimeout)
	defer cancel()
	target := l.Server.JoinPath(uploadsPath, id)
	target.RawQuery = fmt.Sprintf("offset=%d", offset)
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, target.String(), bytes.NewReader(data))
	if err != nil {
		return session, err
	}
	request.Header.Set("Content-Type", "application/octet-stream")
	request.Header.Set("Authorization", "Bearer "+l.token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return session, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return session, newHTTPError(response)
	}
	return session, json.NewDecoder(response.Body).Decode(&session)
}

// hashFile is the SHA-256 of a file, as hex, and its size.
func hashFile(path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	return hex.EncodeToString(hash.Sum(nil)), size, err
}
