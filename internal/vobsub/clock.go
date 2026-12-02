package vobsub

import (
	"fmt"
	"image"
	"time"
)

// PTSDTSClockFrequency is the clock of the time stamps in an MPEG stream, in ticks per second.
const PTSDTSClockFrequency = 90000

// DecodePacket turns one subtitle packet, as the MKV stores it (size, data, control sequences), into its picture. start and stop are
// relative to the packet's own time stamp.
func DecodePacket(spu []byte, meta IdxMetadata) (img image.Image, start, stop time.Duration, err error) {
	if len(spu) < 4 {
		return nil, 0, 0, fmt.Errorf("subtitle packet of %d bytes is too short", len(spu))
	}
	raw, err := PESPacket{Header: PESHeader{MPH: MPEGHeader{0, 0, 1, 0xBD}}, Payload: spu}.ExtractSubtitle()
	if err != nil {
		return nil, 0, 0, err
	}
	return raw.Decode(meta, false)
}
