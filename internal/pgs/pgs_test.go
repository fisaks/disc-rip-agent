package pgs

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"
	"time"
)

func seg(pts uint32, kind byte, data []byte) []byte {
	out := []byte{'P', 'G'}
	out = binary.BigEndian.AppendUint32(out, pts)
	out = binary.BigEndian.AppendUint32(out, 0)
	out = append(out, kind)
	out = binary.BigEndian.AppendUint16(out, uint16(len(data)))
	return append(out, data...)
}

func pcs(state byte, objects ...[]byte) []byte {
	d := []byte{7, 0x80, 4, 56, 24, 0, 1, state, 0, 0, byte(len(objects))}
	for _, o := range objects {
		d = append(d, o...)
	}
	return d
}

func placed(id uint16, x, y uint16) []byte {
	d := binary.BigEndian.AppendUint16(nil, id)
	d = append(d, 0, 0)
	d = binary.BigEndian.AppendUint16(d, x)
	return binary.BigEndian.AppendUint16(d, y)
}

// A 3x2 object: row 0 is index 1,1,0 and row 1 is index 0,2,2.
func objectSegment(id uint16) []byte {
	// row 0: 1, 1, then one transparent pixel as a short run; row 1: one transparent pixel as a long run (00 40 01), then 2, 2.
	rle := []byte{1, 1, 0x00, 0x01, 0x00, 0x00, 0x00, 0x40, 0x01, 2, 2, 0x00, 0x00}
	d := binary.BigEndian.AppendUint16(nil, id)
	d = append(d, 0, 0xc0)
	d = append(d, 0, 0, byte(len(rle)+4))
	d = binary.BigEndian.AppendUint16(d, 3)
	d = binary.BigEndian.AppendUint16(d, 2)
	return append(d, rle...)
}

func TestParseSynthetic(t *testing.T) {
	palette := []byte{0, 0, 1, 235, 128, 128, 255, 2, 16, 128, 128, 0}
	var s []byte
	s = append(s, seg(90000, segPCS, pcs(stateEpochStart, placed(1, 10, 20)))...)
	s = append(s, seg(90000, segPDS, palette)...)
	s = append(s, seg(90000, segODS, objectSegment(1))...)
	s = append(s, seg(90000, segEND, nil)...)
	s = append(s, seg(270000, segPCS, pcs(0))...)
	s = append(s, seg(270000, segEND, nil)...)

	cues, skipped, err := Parse(bytes.NewReader(s))
	if err != nil || skipped != 0 {
		t.Fatalf("err %v, skipped %d", err, skipped)
	}
	if len(cues) != 1 {
		t.Fatalf("expected 1 cue, got %d", len(cues))
	}
	c := cues[0]
	if c.Start != time.Second || c.End != 3*time.Second {
		t.Fatalf("times %v-%v", c.Start, c.End)
	}
	if b := c.Image.Bounds(); b.Min.X != 10 || b.Min.Y != 20 || b.Dx() != 3 || b.Dy() != 2 {
		t.Fatalf("bounds %v", b)
	}
	if got := c.Image.NRGBAAt(10, 20); got.A != 255 || got.R < 250 {
		t.Fatalf("white pixel is %v", got)
	}
}

func TestParseRejectsOtherData(t *testing.T) {
	if _, _, err := Parse(bytes.NewReader([]byte("this is not a subtitle stream"))); err == nil {
		t.Fatal("expected an error")
	}
}

// A real Blu-ray track (DISC_RIP_TEST_SUP, English from Drive Angry): the count and first times are what the decoder gave once the pictures were
// checked by eye.
func TestParseRealFile(t *testing.T) {
	file := os.Getenv("DISC_RIP_TEST_SUP")
	if file == "" {
		t.Skip("DISC_RIP_TEST_SUP is not set")
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cues, skipped, err := Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d cues, %d skipped, first %v-%v", len(cues), skipped, cues[0].Start, cues[0].End)
	for i, c := range cues {
		if c.End <= c.Start {
			t.Fatalf("cue %d has times %v-%v", i, c.Start, c.End)
		}
	}
}
