// Package subtitle turns the picture subtitles of a ripped file into text.
package subtitle

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"time"

	"github.com/fisaks/disc-rip-agent/internal/ffmpeg"
	"github.com/fisaks/disc-rip-agent/internal/vobsub"
)

// Cue is one subtitle: the picture and when it is shown.
type Cue struct {
	Start, End time.Duration
	Image      image.Image
}

// ReadDVD decodes the DVD subtitle stream `stream` (counted among the subtitle streams, 0 is the first) of an MKV to pictures. A packet that
// cannot be decoded is skipped; the returned count says how many.
func ReadDVD(ctx context.Context, file string, stream int) (cues []Cue, skipped int, err error) {
	header, err := ffmpeg.SubtitleHeader(ctx, file, stream)
	if err != nil {
		return nil, 0, err
	}
	meta, err := vobsub.ParseIdx(bytes.NewReader(header))
	if err != nil {
		return nil, 0, fmt.Errorf("the subtitle header is not a VobSub index: %w", err)
	}
	packets, err := ffmpeg.SubtitlePackets(ctx, file, stream)
	if err != nil {
		return nil, 0, err
	}
	data, err := ffmpeg.SubtitleData(ctx, file, stream)
	if err != nil {
		return nil, 0, err
	}
	pos := 0
	for _, packet := range packets {
		if packet.Size < 0 || pos+packet.Size > len(data) {
			return nil, 0, fmt.Errorf("the subtitle packets are longer than the stream data")
		}
		spu := data[pos : pos+packet.Size]
		pos += packet.Size
		img, start, stop, err := vobsub.DecodePacket(spu, meta)
		if err != nil {
			skipped++
			continue
		}
		cues = append(cues, Cue{Start: packet.PTS + start, End: packet.PTS + stop, Image: img})
	}
	if pos != len(data) {
		return nil, 0, fmt.Errorf("the subtitle packets (%d bytes) do not add up to the stream data (%d bytes)", pos, len(data))
	}
	return cues, skipped, nil
}
