package subtitle

import (
	"context"
	"fmt"
	"log"
	"os"
)

// ConvertDVD makes a WebVTT file of the DVD subtitle stream `stream` (counted among the subtitle streams of the MKV) in `language`. The file
// appears under its name only when it is complete. onProgress gets 0 to 100 while the pictures are read.
func (r Recognizer) ConvertDVD(ctx context.Context, mkv string, stream int, language, to string, onProgress func(percent float64)) error {
	cues, skipped, err := ReadDVD(ctx, mkv, stream)
	return r.convert(ctx, cues, skipped, err, stream, language, to, onProgress)
}

// ConvertPGS is ConvertDVD for a PGS (Blu-ray) subtitle stream.
func (r Recognizer) ConvertPGS(ctx context.Context, mkv string, stream int, language, to string, onProgress func(percent float64)) error {
	cues, skipped, err := ReadPGS(ctx, mkv, stream)
	return r.convert(ctx, cues, skipped, err, stream, language, to, onProgress)
}

func (r Recognizer) convert(ctx context.Context, cues []Cue, skipped int, err error, stream int, language, to string, onProgress func(percent float64)) error {
	if err != nil {
		return err
	}
	if skipped > 0 {
		log.Printf("%d of the %d subtitles of stream %d could not be decoded", skipped, len(cues)+skipped, stream)
	}
	texts, err := r.Recognize(ctx, cues, language, func(done int) { onProgress(100 * float64(done) / float64(len(cues))) })
	if err != nil {
		return err
	}
	file, err := os.Create(to + ".tmp")
	if err != nil {
		return err
	}
	written, err := WriteVTT(file, cues, texts, language)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil && written == 0 {
		err = fmt.Errorf("no text was read from subtitle stream %d", stream)
	}
	if err == nil {
		err = os.Rename(to+".tmp", to)
	}
	if err != nil {
		os.Remove(to + ".tmp")
	}
	return err
}
