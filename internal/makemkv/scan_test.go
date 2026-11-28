package makemkv

import (
	"strings"
	"testing"
)

const driveList = `MSG:1005,0,1,"MakeMKV v1.17.7 win(x64-release) started","%1 started","MakeMKV v1.17.7 win(x64-release)"
DRV:0,2,999,12,"BD-RE HL-DT-ST BD-RE  WH16NS40 1.05","MY_MOVIE","E:"
DRV:1,256,999,0,"","",""
`

const info = `MSG:1005,0,1,"started","%1 started","x"
CINFO:1,6209,"Blu-ray disc"
CINFO:2,0,"My, Movie"
CINFO:32,0,"MY_MOVIE"
TCOUNT:2
TINFO:0,2,0,"My Movie"
TINFO:0,8,0,"28"
TINFO:0,9,0,"1:58:03"
TINFO:0,11,0,"28000000000"
TINFO:0,16,0,"00800.mpls"
SINFO:0,0,1,6201,"Video"
SINFO:0,0,6,0,"MPEG-4 AVC"
SINFO:0,0,19,0,"1920x1080"
SINFO:0,0,21,0,"23.976 (24000/1001)"
SINFO:0,1,1,6202,"Audio"
SINFO:0,1,3,0,"eng"
SINFO:0,1,6,0,"DTS-HD MA"
SINFO:0,1,14,0,"6"
SINFO:0,2,1,6203,"Subtitles"
SINFO:0,2,3,0,"fin"
TINFO:1,8,0,"1"
TINFO:1,9,0,"0:03:10"
TINFO:1,11,0,"90000000"
`

func TestDriveIndex(t *testing.T) {
	for _, drive := range []string{"E:", "e:", `E:\`} {
		if got, err := driveIndex(driveList, drive); err != nil || got != 0 {
			t.Errorf("driveIndex(%q) = %d, %v", drive, got, err)
		}
	}
	if _, err := driveIndex(driveList, "F:"); err == nil {
		t.Error("an unknown drive must be an error")
	}
}

func TestParseInfo(t *testing.T) {
	disc, err := parseInfo(strings.NewReader(info))
	if err != nil {
		t.Fatal(err)
	}
	if disc.DiscType != "Blu-ray disc" || disc.Name != "My, Movie" || len(disc.Titles) != 2 {
		t.Fatalf("disc: %+v", disc)
	}
	main := disc.Titles[0]
	if main.DurationSeconds != 7083 || main.Chapters != 28 || main.SizeBytes != 28000000000 || main.SourceFile != "00800.mpls" {
		t.Errorf("title: %+v", main)
	}
	if len(main.Streams) != 3 || main.Streams[0].Size != "1920x1080" || main.Streams[1].Channels != 6 || main.Streams[1].Language != "eng" || main.Streams[2].Type != "subtitles" {
		t.Errorf("streams: %+v", main.Streams)
	}
	if disc.Titles[1].Streams == nil {
		t.Error("streams must be an empty list, not null")
	}
	if _, err := parseInfo(strings.NewReader("MSG:1,0,0,\"x\"\n")); err == nil {
		t.Error("no titles must be an error")
	}
}

func TestProgressReader(t *testing.T) {
	var r progressReader
	if _, changed := r.line(`MSG:1005,0,1,"started"`); changed {
		t.Error("a message is no progress")
	}
	if p, changed := r.line(`PRGT:5018,0,"Scanning CD-ROM devices"`); !changed || p.Stage != "Scanning CD-ROM devices" {
		t.Errorf("stage: %+v", p)
	}
	if p, changed := r.line("PRGV:1000,16384,65536"); !changed || p.Percent != 25 {
		t.Errorf("percent: %+v", p)
	}
	if _, changed := r.line("PRGV:2000,16384,65536"); changed {
		t.Error("the same total is no change")
	}
}
