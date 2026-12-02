package subtitle

import (
	"context"
	"os"
	"testing"
	"time"
)

// A real ripped DVD episode (DISC_RIP_TEST_MKV, track 0 = English): the cue count and first times are what mkvextract + go-vobsub gave.
func TestReadDVDRealFile(t *testing.T) {
	file := os.Getenv("DISC_RIP_TEST_MKV")
	if file == "" {
		t.Skip("DISC_RIP_TEST_MKV is not set")
	}
	cues, skipped, err := ReadDVD(context.Background(), file, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(cues) != 543 || skipped != 0 {
		t.Fatalf("expected 543 cues and none skipped, got %d and %d", len(cues), skipped)
	}
	if got := cues[0].Start.Round(100 * time.Millisecond); got != 12200*time.Millisecond {
		t.Fatalf("first cue at %v", got)
	}
	if b := cues[0].Image.Bounds(); b.Dx() == 0 || b.Dy() == 0 {
		t.Fatal("first cue has no picture")
	}
}
