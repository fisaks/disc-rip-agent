package ffmpeg

import (
	"context"
	"encoding/hex"
	"fmt"
	"log"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// SubtitlePacket is one packet of a subtitle stream: when it shows and how many bytes it is.
type SubtitlePacket struct {
	PTS  time.Duration
	Size int
}

// SubtitlePackets lists the packets of the subtitle stream `stream` (counted among the subtitle streams only, 0 is the first) of a file.
func SubtitlePackets(ctx context.Context, file string, stream int) ([]SubtitlePacket, error) {
	out, err := run(ctx, "ffprobe", "-v", "error", "-select_streams", "s:"+strconv.Itoa(stream),
		"-show_entries", "packet=pts_time,size", "-of", "csv=p=0", file)
	if err != nil {
		return nil, fmt.Errorf("ffprobe could not list the subtitle packets: %w", err)
	}
	var packets []SubtitlePacket
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(line, ",")
		if len(fields) != 2 {
			return nil, fmt.Errorf("unexpected packet line %q", line)
		}
		seconds, err := strconv.ParseFloat(fields[0], 64)
		if err != nil {
			return nil, fmt.Errorf("unexpected packet time in %q", line)
		}
		size, err := strconv.Atoi(fields[1])
		if err != nil {
			return nil, fmt.Errorf("unexpected packet size in %q", line)
		}
		packets = append(packets, SubtitlePacket{PTS: time.Duration(seconds * float64(time.Second)), Size: size})
	}
	return packets, nil
}

// SubtitleData is the raw data of a subtitle stream: the packets one after the other, as the file stores them.
func SubtitleData(ctx context.Context, file string, stream int) ([]byte, error) {
	out, err := run(ctx, "ffmpeg", "-v", "error", "-nostdin", "-i", file, "-map", "0:s:"+strconv.Itoa(stream), "-c", "copy", "-f", "data", "pipe:1")
	if err != nil {
		return nil, fmt.Errorf("ffmpeg could not read the subtitle stream: %w", err)
	}
	return out, nil
}

// SubtitleSup is a PGS (Blu-ray) subtitle stream as a .sup stream, the form internal/pgs reads.
func SubtitleSup(ctx context.Context, file string, stream int) ([]byte, error) {
	out, err := run(ctx, "ffmpeg", "-v", "error", "-nostdin", "-i", file, "-map", "0:s:"+strconv.Itoa(stream), "-c:s", "copy", "-f", "sup", "pipe:1")
	if err != nil {
		return nil, fmt.Errorf("ffmpeg could not read the subtitle stream: %w", err)
	}
	return out, nil
}

// SubtitleHeader is the extra data of a subtitle stream. For DVD subtitles it is the text of the .idx file: size, palette, time offset.
func SubtitleHeader(ctx context.Context, file string, stream int) ([]byte, error) {
	out, err := run(ctx, "ffprobe", "-v", "error", "-select_streams", "s:"+strconv.Itoa(stream), "-show_entries", "stream=extradata", "-show_data", "-of", "default=nw=1", file)
	if err != nil {
		return nil, fmt.Errorf("ffprobe could not read the subtitle header: %w", err)
	}
	return parseHexDump(string(out))
}

// parseHexDump reads the dump ffprobe prints for -show_data: lines of `00000000: 2320 566f ...  ascii`, the hex in columns 10 to 48.
func parseHexDump(text string) ([]byte, error) {
	var data []byte
	for _, line := range strings.Split(text, "\n") {
		if len(line) < 11 || line[8] != ':' {
			continue
		}
		end := min(len(line), 49)
		chunk, err := hex.DecodeString(strings.ReplaceAll(line[10:end], " ", ""))
		if err != nil {
			return nil, fmt.Errorf("unexpected hex dump line %q", line)
		}
		data = append(data, chunk...)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("the stream has no header data")
	}
	return data, nil
}

// run starts one of the FFmpeg tools without a shell and returns what it printed. A subtitle stream is a few MB, so the output is kept in memory.
func run(ctx context.Context, tool string, args ...string) ([]byte, error) {
	exe, err := Locate(tool)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	log.Printf("running: %s", cmd.String())
	started := time.Now()
	out, err := cmd.Output()
	log.Printf("%s ended after %s: %v", tool, time.Since(started).Round(time.Millisecond), err)
	return out, err
}
