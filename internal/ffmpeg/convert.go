package ffmpeg

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Placeholders in the arguments VID sends: the only parts of them the agent fills in.
const (
	inputPlaceholder  = "{input}"
	outputPlaceholder = "{output}"
)

// Convert runs ffmpeg with the arguments VID made, `{input}` and `{output}` replaced, and reports how far it is (0 to 100) from -progress.
// durationSeconds is the length of the input. ffmpeg is started without a shell, and the output is overwritten.
func Convert(ctx context.Context, args []string, input, output string, durationSeconds float64, onProgress func(percent float64)) error {
	exe, err := Locate("ffmpeg")
	if err != nil {
		return err
	}
	filled := make([]string, 0, len(args)+8)
	filled = append(filled, "-y", "-nostdin", "-v", "error", "-nostats", "-progress", "pipe:1")
	for _, arg := range args {
		switch arg {
		case inputPlaceholder:
			arg = input
		case outputPlaceholder:
			arg = output
		}
		filled = append(filled, arg)
	}
	cmd := exec.CommandContext(ctx, exe, filled...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var problems strings.Builder
	cmd.Stderr = &limited{w: &problems, left: 4096}
	log.Printf("running: %s", cmd.String())
	started := time.Now()
	if err := cmd.Start(); err != nil {
		return err
	}
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		if percent, ok := progressPercent(scanner.Text(), durationSeconds); ok {
			onProgress(percent)
		}
	}
	err = cmd.Wait()
	log.Printf("ffmpeg ended after %s: %v", time.Since(started).Round(time.Second), err)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("ffmpeg failed: %s", strings.TrimSpace(problems.String()))
	}
	return nil
}

// progressPercent reads a line of -progress (`out_time_us=1234567`) as how much of the input is done.
func progressPercent(line string, durationSeconds float64) (float64, bool) {
	value, found := strings.CutPrefix(line, "out_time_us=")
	if !found || durationSeconds <= 0 {
		return 0, false
	}
	micro, err := strconv.ParseFloat(value, 64)
	if err != nil || micro < 0 {
		return 0, false
	}
	return min(100, micro/1e6/durationSeconds*100), true
}

// limited keeps the first bytes of what is written to it: the start of ffmpeg's error is the reason, the rest is noise.
type limited struct {
	w    *strings.Builder
	left int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.left > 0 {
		n := min(len(p), l.left)
		l.w.Write(p[:n])
		l.left -= n
	}
	return len(p), nil
}

// encoders are the H.264 encoders worth knowing about: the software one VID asks for, and the hardware ones it may use later.
var encoders = []string{"libx264", "h264_nvenc", "h264_qsv", "h264_amf"}

// Describe says which FFmpeg is used and which of the H.264 encoders it has.
func Describe(ctx context.Context) string {
	exe, err := Locate("ffmpeg")
	if err != nil {
		return err.Error()
	}
	out, err := exec.CommandContext(ctx, exe, "-hide_banner", "-encoders").Output()
	if err != nil {
		return fmt.Sprintf("%s (cannot list its encoders: %v)", exe, err)
	}
	var have []string
	for _, name := range encoders {
		if strings.Contains(string(out), " "+name+" ") {
			have = append(have, name)
		}
	}
	return fmt.Sprintf("FFmpeg %s, H.264 encoders: %s", exe, strings.Join(have, ", "))
}
