package subtitle

import (
	"bytes"
	"context"

	"github.com/fisaks/disc-rip-agent/internal/ffmpeg"
	"github.com/fisaks/disc-rip-agent/internal/pgs"
)

// ReadPGS decodes the PGS (Blu-ray) subtitle stream `stream` (counted among the subtitle streams, 0 is the first) of an MKV to pictures. A
// display set that cannot be decoded is skipped; the returned count says how many.
func ReadPGS(ctx context.Context, file string, stream int) (cues []Cue, skipped int, err error) {
	data, err := ffmpeg.SubtitleSup(ctx, file, stream)
	if err != nil {
		return nil, 0, err
	}
	decoded, skipped, err := pgs.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, 0, err
	}
	for _, cue := range decoded {
		cues = append(cues, Cue{Start: cue.Start, End: cue.End, Image: cue.Image})
	}
	return cues, skipped, nil
}
