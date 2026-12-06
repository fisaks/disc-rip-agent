// Package link is the connection to VID: registration, the proof of identity, and the open WebSocket.
package link

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/fisaks/disc-rip-agent/internal/drives"
	"github.com/fisaks/disc-rip-agent/internal/ffmpeg"
	"github.com/fisaks/disc-rip-agent/internal/identity"
	"github.com/fisaks/disc-rip-agent/internal/makemkv"
	"github.com/fisaks/disc-rip-agent/internal/subtitle"
	"github.com/fisaks/disc-rip-agent/internal/tesseract"
	"github.com/fisaks/disc-rip-agent/internal/work"
	"github.com/gorilla/websocket"
)

const (
	registerPath = "/agent-api/register"
	mePath       = "/agent-api/me"
	wsPath       = "/agent-ws"
	// authContext is the prefix of what is signed, so a signature made for another purpose never passes.
	authContext = "vid-agent-auth\n"

	pendingPollInterval = 5 * time.Second
	drivePollInterval   = 2 * time.Second
	progressInterval    = time.Second
	minBackoff          = 2 * time.Second
	maxBackoff          = 30 * time.Second
	requestTimeout      = 10 * time.Second

	closeRevoked = 4001
)

// errRevoked ends the agent: a revoked key can never link again.
var errRevoked = errors.New("this computer was revoked in VID; run the agent with --reset to link it again as a new agent")

// Link keeps this computer linked to the one VID it was built for.
type Link struct {
	Identity *identity.Identity
	// Server is the base address of VID, e.g. http://vid.example:3051.
	Server  *url.URL
	Name    string
	Version string
	// Work is what is on the disk: the rips are written in its folder, and it is what VID is told about.
	Work *work.Store
	// Executable is this program's file. When it is set the agent replaces it with the build VID has when that differs, and calls Restart.
	Executable string
	Restart    func(executable string)
	// Quit ends the agent the way Ctrl+C does; VID's Stop agent calls it.
	Quit func()

	token string
	// updateNow wakes the update loop before its timer runs out.
	updateNow chan struct{}
	// rips cancels the rip of each drive that is ripping, by drive id.
	ripsMu sync.Mutex
	rips   map[string]context.CancelFunc
	// writeMu: a WebSocket takes one writer at a time.
	writeMu sync.Mutex
	// scans is how many scans run: an update would cut one short.
	scans int
	// converting is set while ffmpeg runs: one conversion at a time, whatever VID asks.
	converting bool
	// stopConvert ends the conversion that runs, and says which title it is: VID can ask to stop it.
	stopConvert  context.CancelFunc
	convertJob   string
	convertTitle int
	// filed marks the items whose files went to VID in this run, so that they are not sent again; `itemReconvert` and `itemRemove` clear it.
	filedMu sync.Mutex
	filed   map[string]bool
	// uploads are the uploads that run, by item: `stopUpload` ends one and waits until it has let go of its files.
	uploads map[string]*upload
	// current is the open connection, which a rip that outlives one connection reports to; nil while there is none.
	current *websocket.Conn
}

type pictureSubtitle struct {
	Suffix   string `json:"suffix"`
	Language string `json:"language"`
	Stream   int    `json:"stream"`
	// Codec is the ffmpeg codec name of the track; "" is a DVD subtitle.
	Codec string `json:"codec"`
}

type message struct {
	Type      string `json:"type"`
	Nonce     string `json:"nonce"`
	Token     string `json:"token"`
	Key       string `json:"key"` // the MakeMKV key of a makemkv_key message, never logged
	ExpiresAt int64  `json:"expiresAt"`
	Drive     string `json:"drive"`
	Job       string `json:"job"`
	Titles    []int  `json:"titles"`
	// Title is the one title of a convert message.
	Title int `json:"title"`
	// NeedBytes is what the titles take, as far as VID knows: the rip is refused when the disk has less.
	NeedBytes int64 `json:"needBytes"`
	// What a convert message carries: the arguments of ffmpeg for the MP4 and for each subtitle file, and the length of the film.
	FfmpegArgs     []string `json:"ffmpegArgs"`
	SubtitleTracks []struct {
		Suffix     string   `json:"suffix"`
		FfmpegArgs []string `json:"ffmpegArgs"`
	} `json:"subtitleTracks"`
	// The picture subtitles (DVD) to read into text: `stream` counts among the subtitle streams of the MKV.
	PictureSubtitles []pictureSubtitle `json:"pictureSubtitles"`
	Expected         struct {
		DurationSeconds float64 `json:"durationSeconds"`
	} `json:"expected"`
}

// Run registers, waits to be accepted, and stays connected until the context ends or the agent is revoked.
func (l *Link) Run(ctx context.Context) error {
	l.updateNow = make(chan struct{}, 1)
	log.Printf("agent %s, fingerprint %s", l.Identity.ID(), l.Identity.Short())
	backoff := minBackoff
	for ctx.Err() == nil {
		status, err := l.register(ctx)
		switch {
		case err != nil:
			log.Printf("cannot reach VID at %s: %v", l.Server, err)
		case status == "revoked":
			return errRevoked
		case status == "pending":
			log.Printf("waiting to be accepted in VID: accept only if it shows the fingerprint %s", l.Identity.Short())
			sleep(ctx, pendingPollInterval)
			continue
		default:
			started := time.Now()
			err = l.session(ctx)
			if errors.Is(err, errRevoked) {
				return err
			}
			if time.Since(started) > maxBackoff {
				backoff = minBackoff
			}
			log.Printf("connection to VID lost: %v", err)
		}
		sleep(ctx, backoff)
		backoff = min(backoff*2, maxBackoff)
	}
	return nil
}

// register tells VID about this computer. Asking again is how a pending agent finds out that it was accepted.
func (l *Link) register(ctx context.Context) (string, error) {
	body, _ := json.Marshal(map[string]string{"publicKey": l.Identity.PublicKey, "name": l.Name, "version": l.Version})
	var response struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := l.call(ctx, http.MethodPost, registerPath, body, &response); err != nil {
		return "", err
	}
	if response.ID != l.Identity.ID() {
		return "", fmt.Errorf("VID answered with agent id %s, expected %s", response.ID, l.Identity.ID())
	}
	return response.Status, nil
}

func (l *Link) call(ctx context.Context, method, path string, body []byte, into any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, l.Server.JoinPath(path).String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if l.token != "" {
		request.Header.Set("Authorization", "Bearer "+l.token)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return newHTTPError(response)
	}
	return json.NewDecoder(response.Body).Decode(into)
}

// session is one connection: prove the key, then serve VID until the connection ends.
func (l *Link) session(ctx context.Context) error {
	wsURL := *l.Server
	wsURL.Scheme = map[string]string{"https": "wss"}[wsURL.Scheme]
	if wsURL.Scheme == "" {
		wsURL.Scheme = "ws"
	}
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL.JoinPath(wsPath).String(), nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	go func() {
		<-ctx.Done()
		conn.Close()
	}()

	var challenge message
	if err := conn.ReadJSON(&challenge); err != nil {
		return err
	}
	nonce, err := base64.StdEncoding.DecodeString(challenge.Nonce)
	if err != nil || challenge.Type != "challenge" {
		return errors.New("VID did not send a challenge")
	}
	signature := l.Identity.Sign(append([]byte(authContext), nonce...))
	if err := l.write(conn, map[string]string{"type": "auth", "id": l.Identity.ID(), "signature": signature, "version": l.Version}); err != nil {
		return err
	}

	sessionCtx, stop := context.WithCancel(ctx)
	defer stop()
	l.setCurrent(conn)
	defer l.clearCurrent(conn)
	go l.reportDrives(sessionCtx, conn)
	go l.reportItems(sessionCtx)
	go l.reportSpace(sessionCtx)
	go l.uploadLoop(sessionCtx)

	first := true
	for {
		var incoming message
		if err := conn.ReadJSON(&incoming); err != nil {
			var closed *websocket.CloseError
			if errors.As(err, &closed) && closed.Code == closeRevoked {
				return errRevoked
			}
			return err
		}
		switch incoming.Type {
		case "token":
			l.token = incoming.Token
			if first {
				first = false
				l.confirmLink(ctx)
				if l.Executable != "" && l.Restart != nil {
					go l.updateLoop(sessionCtx)
				}
			}
		case "makemkv_key":
			// Not in a goroutine: a scan or rip VID sends next must start with this key.
			if err := makemkv.ApplyKey(makemkv.RegistryKeyStore(), incoming.Key); err != nil {
				log.Printf("could not apply the MakeMKV key from VID: %v", err)
			}
		case "eject":
			go l.eject(incoming.Drive)
		case "close_tray":
			go l.closeTray(incoming.Drive)
		case "stop":
			log.Printf("VID asked the agent to stop")
			if l.Quit != nil {
				l.Quit()
			}
		case "update":
			l.checkNow()
		case "scan":
			go l.scan(ctx, conn, incoming.Drive)
		case "rip":
			go l.rip(ctx, incoming.Drive, incoming.Job, incoming.Titles, incoming.NeedBytes)
		case "rip_cancel":
			l.cancelRip(incoming.Drive)
		case "convert":
			go l.convert(ctx, incoming)
		case "convert_cancel":
			l.convertCancel(incoming)
		case "item_filed":
			go l.itemFiled(incoming)
		case "item_remove":
			l.itemRemove(incoming)
		case "item_reconvert":
			// Not in a goroutine: VID sends `convert` for the title right after it, and that one must find the MP4 gone.
			l.itemReconvert(incoming)
		}
	}
}

// confirmLink asks VID who the token belongs to, so the console tells that the HTTP side works too.
func (l *Link) confirmLink(ctx context.Context) {
	var me struct {
		Name string `json:"name"`
	}
	if err := l.call(ctx, http.MethodGet, mePath, nil, &me); err != nil {
		log.Printf("linked, but VID did not accept the token: %v", err)
		return
	}
	log.Printf("linked to VID as %q", me.Name)
}

// eject only opens a drive that was found by the agent itself: VID cannot point it at any other device.
func (l *Link) eject(id string) { l.driveAction(id, "eject", drives.Eject) }

// closeTray pulls the tray in, with the same limit. A drive that is closed already, or has no motor, does nothing.
func (l *Link) closeTray(id string) { l.driveAction(id, "close the tray of", drives.CloseTray) }

func (l *Link) driveAction(id, what string, act func(string) error) {
	for _, drive := range drives.List() {
		if drive.ID == id {
			if err := act(id); err != nil {
				log.Printf("could not %s %s: %v", what, id, err)
			}
			return
		}
	}
	log.Printf("VID asked to %s %q, which is not an optical drive here", what, id)
}

// scan reads the titles of the disc in a drive and tells VID what it found, or why it found nothing.
func (l *Link) scan(ctx context.Context, conn *websocket.Conn, id string) {
	result := map[string]any{"type": "scan_result", "drive": id}
	if !l.hasDrive(id) {
		log.Printf("VID asked to scan %q, which is not an optical drive here", id)
		result["error"] = "That is not an optical drive of this computer"
	} else {
		log.Printf("scanning %s", id)
		l.countScan(1)
		defer l.countScan(-1)
		// MakeMKV reports many times a second: VID gets a change at most once per interval.
		var lastSent time.Time
		disc, err := makemkv.Scan(ctx, id, func(p makemkv.Progress) {
			if time.Since(lastSent) < progressInterval {
				return
			}
			lastSent = time.Now()
			_ = l.write(conn, map[string]any{"type": "scan_progress", "drive": id, "percent": p.Percent, "stage": p.Stage})
		})
		if err != nil {
			log.Printf("scan of %s failed: %v", id, err)
			result["error"] = err.Error()
		} else {
			log.Printf("scan of %s found %d titles", id, len(disc.Titles))
			result["disc"] = disc
		}
	}
	if err := l.write(conn, result); err != nil {
		log.Printf("could not tell VID about the scan: %v", err)
	}
}

func (l *Link) countScan(change int) {
	l.ripsMu.Lock()
	defer l.ripsMu.Unlock()
	l.scans += change
}

// maxRipTitles is far more than a disc has.
const maxRipTitles = 200

// spaceMargin is kept free beyond what the titles take: 1 GB (1 024 MB).
const spaceMargin = 1 << 30

var jobPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// rip saves the titles VID asks for into the folder of the job and tells VID how it went. It does not stop when the connection is lost:
// what it saves is in the manifest, and VID is told when the agent connects again.
func (l *Link) rip(ctx context.Context, id string, job string, titles []int, needBytes int64) {
	result := map[string]any{"type": "rip_result", "drive": id}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	switch {
	case !l.hasDrive(id):
		log.Printf("VID asked to rip %q, which is not an optical drive here", id)
		result["error"] = "That is not an optical drive of this computer"
	case !jobPattern.MatchString(job) || len(titles) == 0 || len(titles) > maxRipTitles || slices.ContainsFunc(titles, func(t int) bool { return t < 0 }):
		result["error"] = "There are no titles to rip"
	case !l.startRip(id, cancel):
		result["error"] = "The drive is ripping already"
	default:
		defer l.endRip(id)
		l.ripTitles(ctx, id, job, titles, needBytes, result)
	}
	if err := l.send(result); err != nil {
		log.Printf("could not tell VID about the rip: %v", err)
	}
}

// ripTitles does the work of a rip and puts how it went in result.
func (l *Link) ripTitles(ctx context.Context, id, job string, titles []int, needBytes int64, result map[string]any) {
	if _, err := ffmpeg.Locate("ffprobe"); err != nil {
		result["error"] = err.Error()
		return
	}
	if free, err := l.Work.FreeBytes(); err == nil && needBytes > 0 && free < uint64(needBytes)+spaceMargin {
		result["error"] = fmt.Sprintf("There is not enough room on this computer: %d GB are needed, %d GB are free", (uint64(needBytes)+spaceMargin)>>30, free>>30)
		return
	}
	if err := l.Work.Begin(job, titles); err != nil {
		result["error"] = err.Error()
		return
	}
	dir := l.Work.JobDir(job)
	log.Printf("ripping titles %v of %s into %s", titles, id, dir)
	var lastSent time.Time
	saved, err := makemkv.Rip(ctx, id, titles, dir, func(p makemkv.RipProgress) {
		if time.Since(lastSent) < progressInterval {
			return
		}
		lastSent = time.Now()
		message := map[string]any{"type": "rip_progress", "drive": id, "title": p.Title, "stage": p.Stage}
		if !p.Preparing {
			// No percent while the disc is being opened: VID shows a bar that only moves.
			message["percent"] = p.Percent
		}
		_ = l.send(message)
	}, func(title makemkv.Ripped) { l.titleSaved(ctx, id, job, title) })
	if err != nil {
		log.Printf("rip of %s failed: %v", id, err)
		result["error"] = err.Error()
		if ctx.Err() != nil {
			// Stopping a rip stops the ripping: the titles it had saved stay, the others are dropped.
			result["error"] = "The rip was stopped"
			_ = l.Work.RemoveUnsaved(job, titles)
		} else {
			l.Work.FailRipping(job, err.Error())
		}
		return
	}
	log.Printf("rip of %s saved %d titles", id, len(saved))
	result["files"] = saved
}

// titleSaved reads the MKV that MakeMKV finished and tells VID, so that its conversion can start while the next title is ripped.
func (l *Link) titleSaved(ctx context.Context, drive, job string, title makemkv.Ripped) {
	probe, err := ffmpeg.Probe(ctx, title.Path)
	if err != nil {
		log.Printf("title %d of %s: %v", title.Title, job, err)
		_ = l.Work.Fail(job, title.Title, err.Error())
		return
	}
	if err := l.Work.Saved(job, title.Title, title.Path, title.SizeBytes, probe); err != nil {
		log.Printf("could not record title %d of %s: %v", title.Title, job, err)
		return
	}
	_ = l.send(map[string]any{"type": "rip_title_saved", "drive": drive, "job": job, "title": title.Title, "sizeBytes": title.SizeBytes, "probe": probe})
}

// subtitleSuffix is what the end of a subtitle file name may be: VID chooses it, and it must not reach outside the folder of the title.
var subtitleSuffix = regexp.MustCompile(`^\.[A-Za-z0-9_-]{1,20}\.vtt$`)

// convert makes the MP4 (and the subtitle files) of a saved title and tells VID how it went. Like the rip it does not stop when the connection
// is lost: the item in the manifest says what happened, and VID is told when the agent connects again. A failure keeps the MKV.
func (l *Link) convert(ctx context.Context, request message) {
	result := map[string]any{"type": "convert_result", "job": request.Job, "title": request.Title}
	if err := l.makeMP4(ctx, request); err != nil {
		log.Printf("conversion of title %d of %s failed: %v", request.Title, request.Job, err)
		result["error"] = err.Error()
	} else if info, statErr := os.Stat(l.Work.OutputBase(request.Job, request.Title) + ".mp4"); statErr == nil {
		result["outputBytes"] = info.Size()
	}
	if err := l.send(result); err != nil {
		log.Printf("could not tell VID about the conversion: %v", err)
	}
}

// convertProgress tells VID how far the conversion of a title is: `phase` of `phases` (the MP4 is the first), `stage` names a phase that is
// not the MP4, percent is of that phase.
func (l *Link) convertProgress(request message, phase, phases int, percent float64, stage string) {
	progress := map[string]any{"type": "convert_progress", "job": request.Job, "title": request.Title, "percent": percent, "phase": phase, "phases": phases}
	if stage != "" {
		progress["stage"] = stage
	}
	_ = l.send(progress)
}

func (l *Link) makeMP4(ctx context.Context, request message) error {
	if !jobPattern.MatchString(request.Job) {
		return errors.New("That is not a job of this agent")
	}
	for _, track := range request.SubtitleTracks {
		if !subtitleSuffix.MatchString(track.Suffix) {
			return fmt.Errorf("%q is not a name for a subtitle file", track.Suffix)
		}
	}
	for _, track := range request.PictureSubtitles {
		if !subtitleSuffix.MatchString(track.Suffix) || track.Stream < 0 {
			return fmt.Errorf("%q (stream %d) is not a picture subtitle of this agent", track.Suffix, track.Stream)
		}
	}
	if !l.startConvert() {
		return errors.New("The agent is converting another title")
	}
	defer l.endConvert()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	l.setStopConvert(request.Job, request.Title, cancel)
	item, err := l.Work.Converting(request.Job, request.Title)
	if err != nil {
		return err
	}
	base := l.Work.OutputBase(request.Job, request.Title)
	output := base + ".mp4"
	var lastSent time.Time
	phases := 1 + len(readablePictureSubtitles(request))
	err = ffmpeg.Convert(ctx, request.FfmpegArgs, item.File, output, request.Expected.DurationSeconds, func(percent float64) {
		if time.Since(lastSent) < progressInterval {
			return
		}
		lastSent = time.Now()
		l.convertProgress(request, 1, phases, percent, "")
	})
	subtitles := []string{}
	for _, track := range request.SubtitleTracks {
		if err != nil {
			break
		}
		file := base + track.Suffix
		subtitles = append(subtitles, file)
		err = ffmpeg.Convert(ctx, track.FfmpegArgs, item.File, file, 0, func(float64) {})
	}
	if err == nil {
		var more []string
		more, err = l.readPictureSubtitles(ctx, request, item.File, base, phases)
		subtitles = append(subtitles, more...)
	}
	if err != nil {
		l.Work.ConvertFailed(request.Job, request.Title)
		return err
	}
	return l.Work.Converted(request.Job, request.Title, output, subtitles)
}

// readPictureSubtitles reads the picture subtitles of the MKV into WebVTT files next to the MP4 and returns them. A language the agent has no
// OCR data for is left out (logged); no tesseract at all, or a failure of it, fails the conversion.
func (l *Link) readPictureSubtitles(ctx context.Context, request message, mkv, base string, phases int) ([]string, error) {
	var lastSent time.Time
	var files []string
	tracks := readablePictureSubtitles(request)
	if len(tracks) == 0 {
		return files, nil
	}
	exe, err := tesseract.Locate()
	if err != nil {
		return nil, err
	}
	recognizer := subtitle.Recognizer{Exe: exe, DataDir: tesseract.DataDir()}
	for i, track := range tracks {
		file := base + track.Suffix
		phase := 2 + i
		stage := "Reading subtitles (" + track.Language + ")"
		l.convertProgress(request, phase, phases, 0, stage)
		convert := recognizer.ConvertDVD
		if track.Codec == "hdmv_pgs_subtitle" {
			convert = recognizer.ConvertPGS
		}
		err := convert(ctx, mkv, track.Stream, track.Language, file, func(percent float64) {
			if time.Since(lastSent) < progressInterval {
				return
			}
			lastSent = time.Now()
			l.convertProgress(request, phase, phases, percent, stage)
		})
		if err != nil {
			return files, fmt.Errorf("subtitles %s: %w", track.Language, err)
		}
		files = append(files, file)
	}
	return files, nil
}

// readablePictureSubtitles are the picture subtitles of the request the agent has OCR language data for; for the others it logs that they
// are not converted.
func readablePictureSubtitles(request message) []pictureSubtitle {
	var readable []pictureSubtitle
	for _, track := range request.PictureSubtitles {
		if _, ok := tesseract.Languages[track.Language]; !ok {
			log.Printf("no OCR language data for %q: subtitle stream %d is not converted", track.Language, track.Stream)
			continue
		}
		readable = append(readable, track)
	}
	return readable
}

func (l *Link) startConvert() bool {
	l.ripsMu.Lock()
	defer l.ripsMu.Unlock()
	busy := l.converting
	l.converting = true
	return !busy
}

func (l *Link) endConvert() {
	l.ripsMu.Lock()
	defer l.ripsMu.Unlock()
	l.converting = false
	l.stopConvert = nil
}

func (l *Link) setStopConvert(job string, title int, stop context.CancelFunc) {
	l.ripsMu.Lock()
	defer l.ripsMu.Unlock()
	l.stopConvert, l.convertJob, l.convertTitle = stop, job, title
}

// convertCancel stops the conversion of the title if it is the one that runs. The conversion then ends like a failed one: its MP4 and
// subtitle files are deleted and the MKV is kept.
func (l *Link) convertCancel(request message) {
	l.ripsMu.Lock()
	defer l.ripsMu.Unlock()
	if l.stopConvert != nil && l.convertJob == request.Job && l.convertTitle == request.Title {
		log.Printf("stopping the conversion of title %d of %s", request.Title, request.Job)
		l.stopConvert()
	}
}

// startRip reserves the drive for a rip; false when it is ripping already.
func (l *Link) startRip(id string, cancel context.CancelFunc) bool {
	l.ripsMu.Lock()
	defer l.ripsMu.Unlock()
	if _, busy := l.rips[id]; busy {
		return false
	}
	if l.rips == nil {
		l.rips = map[string]context.CancelFunc{}
	}
	l.rips[id] = cancel
	return true
}

func (l *Link) endRip(id string) {
	l.ripsMu.Lock()
	defer l.ripsMu.Unlock()
	delete(l.rips, id)
}

func (l *Link) cancelRip(id string) {
	l.ripsMu.Lock()
	defer l.ripsMu.Unlock()
	if cancel, ok := l.rips[id]; ok {
		cancel()
	}
}

func (l *Link) hasDrive(id string) bool {
	for _, drive := range drives.List() {
		if drive.ID == id && drive.HasDisc {
			return true
		}
	}
	return false
}

// reportItems tells VID what is on this computer when the connection is up and again whenever it changes. VID takes the list as the truth
// about the files, so it also finds out about what happened while it was not connected.
func (l *Link) reportItems(ctx context.Context) {
	var sent uint64
	first := true
	for {
		if version := l.Work.Version(); first || version != sent {
			if err := l.send(map[string]any{"type": "items", "items": l.Work.Report()}); err != nil {
				return
			}
			first, sent = false, version
		}
		if !sleep(ctx, drivePollInterval) {
			return
		}
	}
}

// spaceInterval is how often the space of the temp folder is looked at while connected: a rip fills it without any change of the list.
const spaceInterval = 30 * time.Second

// reportSpace tells VID what the temp folder takes and what is free on its disk, when the connection is up and again when it changes.
func (l *Link) reportSpace(ctx context.Context) {
	var used int64
	var free uint64
	first := true
	for {
		currentUsed := l.Work.UsedBytes()
		currentFree, err := l.Work.FreeBytes()
		if err == nil && (first || currentUsed != used || currentFree != free) {
			if err := l.send(map[string]any{"type": "space", "usedBytes": currentUsed, "freeBytes": currentFree}); err != nil {
				return
			}
			first, used, free = false, currentUsed, currentFree
		}
		if !sleep(ctx, spaceInterval) {
			return
		}
	}
}

// reportDrives sends the drives when the connection is up and again whenever something changes.
func (l *Link) reportDrives(ctx context.Context, conn *websocket.Conn) {
	var sent []drives.Drive
	first := true
	for {
		current := drives.List()
		if first || !reflect.DeepEqual(current, sent) {
			if current == nil {
				current = []drives.Drive{}
			}
			if err := l.write(conn, map[string]any{"type": "drives", "drives": current}); err != nil {
				return
			}
			first, sent = false, current
			for _, drive := range current {
				log.Printf("drive %s: %s", drive.ID, describe(drive))
			}
		}
		if !sleep(ctx, drivePollInterval) {
			return
		}
	}
}

func describe(drive drives.Drive) string {
	switch {
	case !drive.HasDisc:
		return "no disc"
	case drive.Title != "":
		return fmt.Sprintf("%s (%s)", drive.Title, drive.Label)
	default:
		return drive.Label
	}
}

// send writes to the connection that is open now; it fails when there is none.
func (l *Link) send(value any) error {
	l.writeMu.Lock()
	defer l.writeMu.Unlock()
	if l.current == nil {
		return errors.New("not connected")
	}
	return l.current.WriteJSON(value)
}

func (l *Link) setCurrent(conn *websocket.Conn) {
	l.writeMu.Lock()
	defer l.writeMu.Unlock()
	l.current = conn
}

func (l *Link) clearCurrent(conn *websocket.Conn) {
	l.writeMu.Lock()
	defer l.writeMu.Unlock()
	if l.current == conn {
		l.current = nil
	}
}

func (l *Link) write(conn *websocket.Conn, value any) error {
	l.writeMu.Lock()
	defer l.writeMu.Unlock()
	return conn.WriteJSON(value)
}

// sleep waits, and returns false when the context ended first.
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
