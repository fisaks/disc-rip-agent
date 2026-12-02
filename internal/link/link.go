// Package link is the connection to VID: registration, the proof of identity, and the open WebSocket.
package link

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fisaks/disc-rip-agent/internal/drives"
	"github.com/fisaks/disc-rip-agent/internal/identity"
	"github.com/fisaks/disc-rip-agent/internal/makemkv"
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
	// TempDir is where rips are written. Whatever is in it when the agent starts is not wanted.
	TempDir string

	token string
	// rips cancels the rip of each drive that is ripping, by drive id.
	ripsMu sync.Mutex
	rips   map[string]context.CancelFunc
	// writeMu: a WebSocket takes one writer at a time.
	writeMu sync.Mutex
}

type message struct {
	Type      string `json:"type"`
	Nonce     string `json:"nonce"`
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expiresAt"`
	Drive     string `json:"drive"`
	Titles    []int  `json:"titles"`
}

// Run registers, waits to be accepted, and stays connected until the context ends or the agent is revoked.
func (l *Link) Run(ctx context.Context) error {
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
		text, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		return fmt.Errorf("%s: %s", response.Status, text)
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
	go l.reportDrives(sessionCtx, conn)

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
			}
		case "eject":
			go l.eject(incoming.Drive)
		case "scan":
			go l.scan(ctx, conn, incoming.Drive)
		case "rip":
			go l.rip(sessionCtx, conn, incoming.Drive, incoming.Titles)
		case "rip_cancel":
			l.cancelRip(incoming.Drive)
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
func (l *Link) eject(id string) {
	for _, drive := range drives.List() {
		if drive.ID == id {
			if err := drives.Eject(id); err != nil {
				log.Printf("could not eject %s: %v", id, err)
			}
			return
		}
	}
	log.Printf("VID asked to eject %q, which is not an optical drive here", id)
}

// scan reads the titles of the disc in a drive and tells VID what it found, or why it found nothing.
func (l *Link) scan(ctx context.Context, conn *websocket.Conn, id string) {
	result := map[string]any{"type": "scan_result", "drive": id}
	if !l.hasDrive(id) {
		log.Printf("VID asked to scan %q, which is not an optical drive here", id)
		result["error"] = "That is not an optical drive of this computer"
	} else {
		log.Printf("scanning %s", id)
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

// maxRipTitles is far more than a disc has.
const maxRipTitles = 200

// rip saves the titles VID asks for into the temp folder and tells VID how it went. A connection that is lost stops the rip.
func (l *Link) rip(ctx context.Context, conn *websocket.Conn, id string, titles []int) {
	result := map[string]any{"type": "rip_result", "drive": id}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	switch {
	case !l.hasDrive(id):
		log.Printf("VID asked to rip %q, which is not an optical drive here", id)
		result["error"] = "That is not an optical drive of this computer"
	case len(titles) == 0 || len(titles) > maxRipTitles || slices.ContainsFunc(titles, func(t int) bool { return t < 0 }):
		result["error"] = "There are no titles to rip"
	case !l.startRip(id, cancel):
		result["error"] = "The drive is ripping already"
	default:
		defer l.endRip(id)
		dir := filepath.Join(l.TempDir, strings.TrimSuffix(id, ":"))
		_ = os.RemoveAll(dir)
		log.Printf("ripping titles %v of %s into %s", titles, id, dir)
		var lastSent time.Time
		saved, err := makemkv.Rip(ctx, id, titles, dir, func(p makemkv.RipProgress) {
			if time.Since(lastSent) < progressInterval {
				return
			}
			lastSent = time.Now()
			_ = l.write(conn, map[string]any{"type": "rip_progress", "drive": id, "title": p.Title, "percent": p.Percent, "stage": p.Stage})
		})
		if err != nil {
			log.Printf("rip of %s failed: %v", id, err)
			// Nothing of a failed or canceled rip is wanted: the disc is read again anyway.
			_ = os.RemoveAll(dir)
			result["error"] = err.Error()
			if ctx.Err() != nil {
				result["error"] = "The rip was stopped"
			}
		} else {
			log.Printf("rip of %s saved %d titles", id, len(saved))
			result["files"] = saved
		}
	}
	if err := l.write(conn, result); err != nil {
		log.Printf("could not tell VID about the rip: %v", err)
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
