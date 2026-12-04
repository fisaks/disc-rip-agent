package subtitle

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// WriteVTT writes the cues as WebVTT. A cue with no text is left out; the text is cleaned as `language` says.
func WriteVTT(w io.Writer, cues []Cue, texts []string, language string) (written int, err error) {
	type entry struct {
		start, end time.Duration
		text       string
	}
	entries := []entry{}
	for i, cue := range cues {
		text := Clean(texts[i], language)
		if text == "" {
			continue
		}
		end := cue.End
		if end <= cue.Start {
			end = cue.Start + time.Second
		}
		entries = append(entries, entry{cue.Start, end, text})
	}
	sort.SliceStable(entries, func(a, b int) bool { return entries[a].start < entries[b].start })

	var out strings.Builder
	out.WriteString("WEBVTT\n\n")
	escape := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	for _, e := range entries {
		fmt.Fprintf(&out, "%s --> %s\n%s\n\n", timestamp(e.start), timestamp(e.end), escape.Replace(e.text))
	}
	_, err = io.WriteString(w, out.String())
	return len(entries), err
}

func timestamp(d time.Duration) string {
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}
