// Package pgs decodes Blu-ray subtitles (PGS, "hdmv_pgs_subtitle"), the .sup stream ffmpeg copies out of an MKV, to pictures with times.
package pgs

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"io"
	"time"
)

// Cue is one subtitle: the picture and when it is shown. The picture sits at its place on the screen (Bounds().Min is where it is drawn); the
// colours are not premultiplied.
type Cue struct {
	Start, End time.Duration
	Image      *image.NRGBA
}

const (
	segPDS = 0x14 // palette
	segODS = 0x15 // object (bitmap)
	segPCS = 0x16 // presentation composition: what is shown when
	segWDS = 0x17 // window definition
	segEND = 0x80 // end of a display set

	stateEpochStart = 0x80

	flagCropped = 0x80

	// A cue that is never cleared by the stream is shown this long.
	lastCueLength = 3 * time.Second
	ticksPerSec   = 90000
)

type segment struct {
	kind byte
	pts  time.Duration
	data []byte
}

type placement struct {
	object  uint16
	x, y    int
	cropped bool
	crop    image.Rectangle // inside the object, when cropped
}

type object struct {
	width, height int
	rle           []byte
	pixels        []byte // palette indexes, once the whole object is read
}

type palette [256]color.NRGBA

type decoder struct {
	cues    []Cue
	skipped int

	objects  map[uint16]*object
	palettes map[byte]*palette

	// The display set being read.
	at          time.Duration
	paletteID   byte
	paletteOnly bool
	placements  []placement
	broken      bool // something in this display set could not be read
	haveSet     bool
	open        bool // the last cue has no end yet
	reading     *object
	readingID   uint16
}

// Parse decodes a .sup stream. A display set that cannot be decoded is skipped (the count is returned); only an unreadable stream is an error.
func Parse(r io.Reader) (cues []Cue, skipped int, err error) {
	d := &decoder{objects: map[uint16]*object{}, palettes: map[byte]*palette{}}
	in := bufio.NewReaderSize(r, 1<<20)
	for {
		seg, err := readSegment(in)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, 0, err
		}
		d.handle(seg)
	}
	if d.open {
		last := &d.cues[len(d.cues)-1]
		last.End = last.Start + lastCueLength
	}
	return d.cues, d.skipped, nil
}

func readSegment(in *bufio.Reader) (segment, error) {
	var head [13]byte
	if _, err := io.ReadFull(in, head[:]); err != nil {
		if err == io.EOF {
			return segment{}, io.EOF
		}
		return segment{}, fmt.Errorf("the subtitle stream ends inside a segment header: %w", err)
	}
	if head[0] != 'P' || head[1] != 'G' {
		return segment{}, fmt.Errorf("not a PGS stream (segment starts with %q)", head[:2])
	}
	pts := binary.BigEndian.Uint32(head[2:6])
	size := binary.BigEndian.Uint16(head[11:13])
	data := make([]byte, size)
	if _, err := io.ReadFull(in, data); err != nil {
		return segment{}, fmt.Errorf("the subtitle stream ends inside a segment: %w", err)
	}
	return segment{kind: head[10], pts: time.Duration(pts) * time.Second / ticksPerSec, data: data}, nil
}

func (d *decoder) handle(s segment) {
	switch s.kind {
	case segPCS:
		d.startSet(s)
	case segPDS:
		d.addPalette(s.data)
	case segODS:
		d.addObjectPart(s.data)
	case segEND:
		d.endSet()
	}
}

func (d *decoder) startSet(s segment) {
	d.haveSet = true
	d.at = s.pts
	d.broken = false
	d.placements = d.placements[:0]
	d.paletteOnly = false
	if len(s.data) < 11 {
		d.broken = true
		return
	}
	state := s.data[7]
	d.paletteOnly = s.data[8] == 1
	d.paletteID = s.data[9]
	count := int(s.data[10])
	if state == stateEpochStart {
		clear(d.objects)
		clear(d.palettes)
	}
	rest := s.data[11:]
	for range count {
		if len(rest) < 8 {
			d.broken = true
			return
		}
		p := placement{
			object:  binary.BigEndian.Uint16(rest[0:2]),
			cropped: rest[3]&flagCropped != 0,
			x:       int(binary.BigEndian.Uint16(rest[4:6])),
			y:       int(binary.BigEndian.Uint16(rest[6:8])),
		}
		rest = rest[8:]
		if p.cropped {
			if len(rest) < 8 {
				d.broken = true
				return
			}
			x := int(binary.BigEndian.Uint16(rest[0:2]))
			y := int(binary.BigEndian.Uint16(rest[2:4]))
			w := int(binary.BigEndian.Uint16(rest[4:6]))
			h := int(binary.BigEndian.Uint16(rest[6:8]))
			p.crop = image.Rect(x, y, x+w, y+h)
			rest = rest[8:]
		}
		d.placements = append(d.placements, p)
	}
}

func (d *decoder) addPalette(data []byte) {
	if len(data) < 2 || (len(data)-2)%5 != 0 {
		d.broken = true
		return
	}
	id := data[0]
	p := d.palettes[id]
	if p == nil {
		p = new(palette)
		d.palettes[id] = p
	}
	for e := data[2:]; len(e) >= 5; e = e[5:] {
		p[e[0]] = ycrcb(e[1], e[2], e[3], e[4])
	}
}

// ycrcb converts a palette entry (BT.709, limited range, as HD Blu-ray uses) to a colour.
func ycrcb(y, cr, cb, a byte) color.NRGBA {
	yy := 1.164 * (float64(y) - 16)
	r := yy + 1.793*(float64(cr)-128)
	g := yy - 0.213*(float64(cb)-128) - 0.533*(float64(cr)-128)
	b := yy + 2.112*(float64(cb)-128)
	clamp := func(v float64) uint8 { return uint8(min(max(v, 0), 255) + 0.5) }
	return color.NRGBA{R: clamp(r), G: clamp(g), B: clamp(b), A: a}
}

func (d *decoder) addObjectPart(data []byte) {
	if len(data) < 4 {
		d.broken = true
		return
	}
	id := binary.BigEndian.Uint16(data[0:2])
	seq := data[3]
	body := data[4:]
	if seq&0x80 != 0 { // first part
		if len(body) < 7 {
			d.broken = true
			return
		}
		o := &object{
			width:  int(binary.BigEndian.Uint16(body[3:5])),
			height: int(binary.BigEndian.Uint16(body[5:7])),
		}
		o.rle = append(o.rle, body[7:]...)
		d.objects[id] = o
		d.reading, d.readingID = o, id
	} else {
		if d.reading == nil || d.readingID != id {
			d.broken = true
			return
		}
		d.reading.rle = append(d.reading.rle, body...)
	}
	if seq&0x40 != 0 { // last part
		o := d.reading
		d.reading = nil
		pixels, err := decodeRLE(o.rle, o.width, o.height)
		if err != nil {
			delete(d.objects, id)
			d.broken = true
			return
		}
		o.pixels, o.rle = pixels, nil
	}
}

// decodeRLE reads the run-length coded rows of an object to one palette index per pixel.
func decodeRLE(rle []byte, width, height int) ([]byte, error) {
	if width <= 0 || height <= 0 || width*height > 1<<24 {
		return nil, fmt.Errorf("object size %dx%d", width, height)
	}
	pixels := make([]byte, width*height)
	x, y := 0, 0
	for i := 0; i < len(rle) && y < height; {
		b := rle[i]
		i++
		run, index := 1, b
		if b == 0 {
			if i >= len(rle) {
				return nil, fmt.Errorf("the pixel data ends in a run")
			}
			b = rle[i]
			i++
			if b == 0 { // end of line
				x = 0
				y++
				continue
			}
			index = 0
			run = int(b & 0x3f)
			if b&0x40 != 0 {
				if i >= len(rle) {
					return nil, fmt.Errorf("the pixel data ends in a run")
				}
				run = run<<8 | int(rle[i])
				i++
			}
			if b&0x80 != 0 {
				if i >= len(rle) {
					return nil, fmt.Errorf("the pixel data ends in a run")
				}
				index = rle[i]
				i++
			}
		}
		if x+run > width {
			return nil, fmt.Errorf("a row is longer than %d pixels", width)
		}
		if index != 0 {
			for j := range run {
				pixels[y*width+x+j] = index
			}
		}
		x += run
	}
	if y < height-1 {
		return nil, fmt.Errorf("the pixel data has %d of %d rows", y, height)
	}
	return pixels, nil
}

func (d *decoder) endSet() {
	if !d.haveSet {
		return
	}
	d.haveSet = false
	if d.broken {
		d.skipped++
		return
	}
	img := d.compose()
	if d.broken {
		d.skipped++
		return
	}
	if d.paletteOnly {
		// A palette change (a fade) keeps the picture; it only ends the cue when the picture is gone.
		if img == nil {
			d.closeCue(d.at)
		}
		return
	}
	d.closeCue(d.at)
	if img == nil {
		if len(d.placements) > 0 {
			d.skipped++ // something should have been shown
		}
		return
	}
	d.cues = append(d.cues, Cue{Start: d.at, Image: img})
	d.open = true
}

func (d *decoder) closeCue(at time.Duration) {
	if d.open {
		d.cues[len(d.cues)-1].End = max(at, d.cues[len(d.cues)-1].Start)
		d.open = false
	}
}

// compose draws the placed objects into one picture, nil when nothing visible is left.
func (d *decoder) compose() *image.NRGBA {
	pal := d.palettes[d.paletteID]
	if pal == nil || len(d.placements) == 0 {
		return nil
	}
	var box image.Rectangle
	type drawn struct {
		o    *object
		p    placement
		area image.Rectangle // the part of the object shown
	}
	var parts []drawn
	for _, p := range d.placements {
		o := d.objects[p.object]
		if o == nil || o.pixels == nil {
			d.broken = true
			return nil
		}
		area := image.Rect(0, 0, o.width, o.height)
		if p.cropped {
			area = area.Intersect(p.crop)
		}
		if area.Empty() {
			continue
		}
		parts = append(parts, drawn{o, p, area})
		rect := image.Rect(p.x, p.y, p.x+area.Dx(), p.y+area.Dy())
		box = box.Union(rect)
	}
	if box.Empty() {
		return nil
	}
	img := image.NewNRGBA(box)
	visible := false
	for _, part := range parts {
		for y := part.area.Min.Y; y < part.area.Max.Y; y++ {
			for x := part.area.Min.X; x < part.area.Max.X; x++ {
				c := pal[part.o.pixels[y*part.o.width+x]]
				if c.A == 0 {
					continue
				}
				visible = true
				img.SetNRGBA(part.p.x+x-part.area.Min.X, part.p.y+y-part.area.Min.Y, c)
			}
		}
	}
	if !visible {
		return nil
	}
	return img
}
