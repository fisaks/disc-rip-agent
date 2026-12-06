package subtitle

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fisaks/disc-rip-agent/internal/tesseract"
)

func TestCleanEnglish(t *testing.T) {
	cases := map[string]string{
		"lf you go,\nlt's late.": "If you go,\nIt's late.",
		"l think l'm right":      "I think I'm right",
		"He’s in the dome. \n\n": "He's in the dome.",
		"This ts the Alfiance":   "This is the Alliance",
		"Lt. lvanova":            "Lt. Ivanova",
	}
	for in, want := range cases {
		if got := Clean(in, "eng"); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Clean("lf du vill", "swe"); got != "lf du vill" {
		t.Errorf("other languages are left alone, got %q", got)
	}
}

func TestWriteVTT(t *testing.T) {
	cues := []Cue{{Start: 2*time.Second + 500*time.Millisecond, End: 4 * time.Second}, {Start: time.Second, End: time.Second}, {Start: 5 * time.Second, End: 6 * time.Second}}
	var out bytes.Buffer
	n, err := WriteVTT(&out, cues, []string{"A & B", "first <i>", ""}, "eng")
	if err != nil || n != 2 {
		t.Fatalf("written %d, %v", n, err)
	}
	want := "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nfirst &lt;i&gt;\n\n00:00:02.500 --> 00:00:04.000\nA &amp; B\n\n"
	if out.String() != want {
		t.Fatalf("got %q", out.String())
	}
}

func TestPrepare(t *testing.T) {
	if Prepare(image.NewNRGBA(image.Rect(0, 0, 50, 50))) != nil {
		t.Fatal("an empty picture has nothing to read")
	}
	src := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for x := 40; x < 50; x++ {
		for y := 60; y < 70; y++ {
			src.Set(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	got := Prepare(src)
	if got.Bounds().Dx() != 10*scale+2*margin || got.Bounds().Dy() != 10*scale+2*margin {
		t.Fatalf("size %v", got.Bounds())
	}
	if got.GrayAt(0, 0).Y != 255 || got.GrayAt(margin+scale*5, margin+scale*5).Y != 0 {
		t.Fatal("the text must be dark on white")
	}
}

// A real ripped DVD episode (DISC_RIP_TEST_MKV, track 0 = English) read with the tesseract on the path: the first cues of the episode.
func TestRecognizeRealFile(t *testing.T) {
	file := os.Getenv("DISC_RIP_TEST_MKV")
	if file == "" {
		t.Skip("DISC_RIP_TEST_MKV is not set")
	}
	exe, err := tesseract.Locate()
	if err != nil {
		t.Skip(err)
	}
	cues, _, err := ReadDVD(context.Background(), file, 0)
	if err != nil {
		t.Fatal(err)
	}
	cues = cues[:12]
	texts, err := Recognizer{Exe: exe}.Recognize(context.Background(), cues, "eng", func(int) {})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if _, err := WriteVTT(&out, cues, texts, "eng"); err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + out.String())
	if !strings.Contains(out.String(), "Picking up disturbance") {
		t.Fatal("the second cue was not read")
	}
}

// A whole track of the real episode (DISC_RIP_TEST_MKV, DISC_RIP_TEST_STREAM, DISC_RIP_TEST_LANGUAGE): the file is kept at DISC_RIP_TEST_OUT.
func TestConvertDVDRealFile(t *testing.T) {
	file, out := os.Getenv("DISC_RIP_TEST_MKV"), os.Getenv("DISC_RIP_TEST_OUT")
	if file == "" || out == "" {
		t.Skip("DISC_RIP_TEST_MKV and DISC_RIP_TEST_OUT are not set")
	}
	exe, err := tesseract.Locate()
	if err != nil {
		t.Skip(err)
	}
	stream, _ := strconv.Atoi(os.Getenv("DISC_RIP_TEST_STREAM"))
	if err := (Recognizer{Exe: exe}).ConvertDVD(context.Background(), file, stream, os.Getenv("DISC_RIP_TEST_LANGUAGE"), out, func(float64) {}); err != nil {
		t.Fatal(err)
	}
}

// A whole PGS track of a real Blu-ray rip (DISC_RIP_TEST_MKV, DISC_RIP_TEST_STREAM, DISC_RIP_TEST_LANGUAGE): the file is kept at DISC_RIP_TEST_OUT.
func TestConvertPGSRealFile(t *testing.T) {
	file, out := os.Getenv("DISC_RIP_TEST_MKV"), os.Getenv("DISC_RIP_TEST_OUT")
	if file == "" || out == "" {
		t.Skip("DISC_RIP_TEST_MKV and DISC_RIP_TEST_OUT are not set")
	}
	exe, err := tesseract.Locate()
	if err != nil {
		t.Skip(err)
	}
	stream, _ := strconv.Atoi(os.Getenv("DISC_RIP_TEST_STREAM"))
	if err := (Recognizer{Exe: exe}).ConvertPGS(context.Background(), file, stream, os.Getenv("DISC_RIP_TEST_LANGUAGE"), out, func(float64) {}); err != nil {
		t.Fatal(err)
	}
}

func TestCleanBarAsI(t *testing.T) {
	for in, want := range map[string]string{
		"| think we lost him.": "I think we lost him.",
		"-| swear she said":    "-I swear she said",
		"And | told him...":    "And I told him...",
		"| don't know.":        "I don't know.",
	} {
		if got := Clean(in, "eng"); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Clean("a | b", "swe"); got != "a | b" {
		t.Errorf("other languages stay as they are: %q", got)
	}
}
