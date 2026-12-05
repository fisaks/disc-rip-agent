// Package makemkv runs MakeMKV's command line tool and reads its robot output.
package makemkv

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// scanTimeout is generous: a Blu-ray with many playlists takes minutes to read. 20 min.
const scanTimeout = 20 * time.Minute

// minLength is the shortest title, in seconds, MakeMKV lists, and it numbers the titles it lists from 0. The scan and the rip must use the same
// value: with another one the same number is another title (a rip of title 3 saved a 31 s clip where the scan's title 3 was an episode).
const minLength = "--minlength=120"

// Stream is one track of a title.
type Stream struct {
	Type     string `json:"type"`
	Language string `json:"language,omitempty"`
	Codec    string `json:"codec,omitempty"`
	Channels int    `json:"channels,omitempty"`
	Size     string `json:"size,omitempty"`
	// FrameRate is video only.
	FrameRate string `json:"frameRate,omitempty"`
}

// Title is one playlist (Blu-ray) or program (DVD) of the disc.
type Title struct {
	Index           int      `json:"index"`
	Name            string   `json:"name,omitempty"`
	DurationSeconds int      `json:"durationSeconds"`
	SizeBytes       int64    `json:"sizeBytes"`
	Chapters        int      `json:"chapters"`
	SourceFile      string   `json:"sourceFile,omitempty"`
	Streams         []Stream `json:"streams"`
}

// Disc is what a scan found.
type Disc struct {
	DiscType string  `json:"discType,omitempty"`
	Name     string  `json:"name,omitempty"`
	Titles   []Title `json:"titles"`
}

// Progress is how far a MakeMKV run has come.
type Progress struct {
	// Percent of the whole run, 0 to 100.
	Percent int `json:"percent"`
	// Stage is what MakeMKV says it is doing, e.g. "Processing titles".
	Stage string `json:"stage,omitempty"`
}

// Scan reads the titles of the disc in a drive, e.g. "E:". onProgress is called whenever MakeMKV reports a change while it reads the disc.
func Scan(ctx context.Context, drive string, onProgress func(Progress)) (*Disc, error) {
	exe, err := locate()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()

	index, err := discIndex(ctx, exe, drive)
	if err != nil {
		return nil, err
	}
	var progress progressReader
	output, err := run(ctx, func(line string) {
		if p, changed := progress.line(line); changed {
			onProgress(p)
		}
	}, exe, "-r", "--progress=-same", "--cache=1", minLength, "info", fmt.Sprintf("disc:%d", index))
	if err != nil {
		return nil, err
	}
	return parseInfo(strings.NewReader(output))
}

// discIndex turns a drive letter into MakeMKV's own number for the drive, through its list of drives.
func discIndex(ctx context.Context, exe, drive string) (int, error) {
	output, err := run(ctx, nil, exe, "-r", "--cache=1", "info", "disc:9999")
	if err != nil {
		return 0, err
	}
	return driveIndexFromOutput(output, drive)
}

// driveIndexFromOutput is the drive number in the drive list, or ErrKey when the list is missing because of the key.
func driveIndexFromOutput(output, drive string) (int, error) {
	if err := keyError(output); err != nil {
		return 0, err
	}
	return driveIndex(output, drive)
}

// MakeMKV's messages when its key does not work: 5020 the stored key is invalid, 5021 the version is too old and wants a key (what an
// expired beta key gives). With either it lists no drives, so the scan would only say that it does not list the drive.
const (
	msgKeyInvalid = "5020"
	msgKeyNeeded  = "5021"
)

// ErrKey is what a scan or rip fails with when MakeMKV refuses to work for want of a valid key. VID shows it as it is.
var ErrKey = errors.New("MakeMKV has no valid key: set a new MAKEMKV_KEY in VID")

// keyError returns ErrKey when the robot output holds one of the key messages.
func keyError(output string) error {
	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		rest, ok := strings.CutPrefix(scanner.Text(), "MSG:")
		if !ok {
			continue
		}
		if code, _, _ := strings.Cut(rest, ","); code == msgKeyInvalid || code == msgKeyNeeded {
			return ErrKey
		}
	}
	return nil
}

// run starts MakeMKV and returns all of its output, calling onLine (when not nil) with each line as it arrives.
func run(ctx context.Context, onLine func(string), exe string, args ...string) (string, error) {
	output, err := runExit(ctx, onLine, exe, args...)
	if err != nil {
		logMessages(output)
	}
	// MakeMKV exits non-zero when it only found nothing to read; the robot output tells what happened.
	if err != nil && output == "" {
		return "", fmt.Errorf("makemkvcon failed: %w", err)
	}
	return output, nil
}

// logMessages writes the MSG lines of a run that ended abnormally to the log, so a failed scan says why. Rip logs its messages as they come.
func logMessages(output string) {
	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		if message, ok := messageText(scanner.Text()); ok {
			log.Printf("makemkv: %s", message)
		}
	}
}

// runExit is run that also returns how MakeMKV ended: nil only for a clean exit.
func runExit(ctx context.Context, onLine func(string), exe string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, exe, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	log.Printf("running: %s", cmd.String())
	started := time.Now()
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("makemkvcon failed: %w", err)
	}
	var all strings.Builder
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		all.WriteString(scanner.Text())
		all.WriteByte('\n')
		if onLine != nil {
			onLine(scanner.Text())
		}
	}
	err = cmd.Wait()
	log.Printf("makemkvcon ended after %s: %v", time.Since(started).Round(time.Second), err)
	return all.String(), err
}

// progressReader turns the PRGV (numbers) and PRGT/PRGC (text) lines of the robot output into Progress.
type progressReader struct {
	current Progress
}

// line takes one line of output and reports the progress when the line changed it.
func (r *progressReader) line(line string) (Progress, bool) {
	kind, rest, ok := strings.Cut(line, ":")
	if !ok {
		return r.current, false
	}
	f := fields(rest)
	before := r.current
	switch kind {
	case "PRGV":
		// PRGV:current,total,max: total is the whole run
		if len(f) >= 3 {
			if max := atoi(f[2]); max > 0 {
				r.current.Percent = min(100, atoi(f[1])*100/max)
			}
		}
	case "PRGT", "PRGC":
		// PRGT:code,id,"text": the title of the stage; PRGC is the same for its part
		if len(f) >= 3 {
			r.current.Stage = f[2]
		}
	}
	return r.current, r.current != before
}

// locate finds makemkvcon: where the installer puts it, then the path.
func locate() (string, error) {
	candidates := []string{
		os.Getenv("DISC_RIP_MAKEMKV"),
	}
	if Home != "" {
		candidates = append(candidates, filepath.Join(Home, programName))
	}
	candidates = append(candidates,
		`C:\Program Files (x86)\MakeMKV\makemkvcon64.exe`,
		`C:\Program Files\MakeMKV\makemkvcon64.exe`,
	)
	for _, path := range candidates {
		if path == "" {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}
	for _, name := range []string{"makemkvcon64", "makemkvcon"} {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", errors.New("MakeMKV is not installed on this computer (makemkvcon64 not found)")
}

// fields splits a robot line after its "TYPE:" prefix into comma separated values, where a value in double quotes may hold commas.
func fields(rest string) []string {
	var out []string
	var current strings.Builder
	quoted := false
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		switch {
		case c == '"':
			quoted = !quoted
		case c == '\\' && quoted && i+1 < len(rest):
			i++
			current.WriteByte(rest[i])
		case c == ',' && !quoted:
			out = append(out, current.String())
			current.Reset()
		default:
			current.WriteByte(c)
		}
	}
	return append(out, current.String())
}

// driveIndex finds the number MakeMKV gives the drive with that letter in the DRV lines of the drive list.
func driveIndex(output, drive string) (int, error) {
	want := strings.ToUpper(strings.TrimRight(drive, `:\`))
	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		rest, ok := strings.CutPrefix(scanner.Text(), "DRV:")
		if !ok {
			continue
		}
		f := fields(rest)
		// DRV:index,visible,enabled,flags,"drive name","disc name","device"
		if len(f) < 7 {
			continue
		}
		device := strings.ToUpper(strings.TrimRight(f[6], `:\`))
		if device == want {
			return strconv.Atoi(f[0])
		}
	}
	return 0, fmt.Errorf("MakeMKV does not list drive %s", drive)
}

// Item numbers of MakeMKV's robot output (apiconst.h).
const (
	itemType         = 1
	itemName         = 2
	itemLanguageCode = 3
	itemCodecShort   = 6
	itemChapters     = 8
	itemDuration     = 9
	itemSizeBytes    = 11
	itemChannels     = 14
	itemSourceFile   = 16
	itemVideoSize    = 19
	itemFrameRate    = 21
	itemVolumeName   = 32
)

// parseInfo reads the CINFO, TINFO and SINFO lines of `makemkvcon -r info`.
func parseInfo(r io.Reader) (*Disc, error) {
	disc := &Disc{Titles: []Title{}}
	titles := map[int]*Title{}
	var order []int
	title := func(index int) *Title {
		if t, ok := titles[index]; ok {
			return t
		}
		t := &Title{Index: index, Streams: []Stream{}}
		titles[index] = t
		order = append(order, index)
		return t
	}
	streams := map[[2]int]*Stream{}
	var streamOrder [][2]int

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		kind, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		f := fields(rest)
		switch kind {
		case "CINFO":
			// CINFO:item,code,"value"
			if len(f) < 3 {
				continue
			}
			switch atoi(f[0]) {
			case itemType:
				disc.DiscType = f[2]
			case itemName:
				disc.Name = f[2]
			case itemVolumeName:
				if disc.Name == "" {
					disc.Name = f[2]
				}
			}
		case "TINFO":
			// TINFO:title,item,code,"value"
			if len(f) < 4 {
				continue
			}
			t := title(atoi(f[0]))
			value := f[3]
			switch atoi(f[1]) {
			case itemName:
				t.Name = value
			case itemChapters:
				t.Chapters = atoi(value)
			case itemDuration:
				t.DurationSeconds = parseDuration(value)
			case itemSizeBytes:
				t.SizeBytes, _ = strconv.ParseInt(value, 10, 64)
			case itemSourceFile:
				t.SourceFile = value
			}
		case "SINFO":
			// SINFO:title,stream,item,code,"value"
			if len(f) < 5 {
				continue
			}
			key := [2]int{atoi(f[0]), atoi(f[1])}
			s, ok := streams[key]
			if !ok {
				s = &Stream{Type: "other"}
				streams[key] = s
				streamOrder = append(streamOrder, key)
			}
			value := f[4]
			switch atoi(f[2]) {
			case itemType:
				s.Type = streamType(value)
			case itemLanguageCode:
				s.Language = value
			case itemCodecShort:
				s.Codec = value
			case itemChannels:
				s.Channels = atoi(value)
			case itemVideoSize:
				s.Size = value
			case itemFrameRate:
				s.FrameRate = value
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	for _, key := range streamOrder {
		t := title(key[0])
		t.Streams = append(t.Streams, *streams[key])
	}
	if len(order) == 0 {
		return nil, errors.New("MakeMKV found no titles on the disc (is it readable?)")
	}
	for _, index := range order {
		disc.Titles = append(disc.Titles, *titles[index])
	}
	return disc, nil
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// parseDuration reads MakeMKV's "h:mm:ss".
func parseDuration(s string) int {
	total := 0
	for _, part := range strings.Split(s, ":") {
		total = total*60 + atoi(part)
	}
	return total
}

func streamType(s string) string {
	switch strings.ToLower(s) {
	case "video":
		return "video"
	case "audio":
		return "audio"
	case "subtitles":
		return "subtitles"
	}
	return "other"
}
