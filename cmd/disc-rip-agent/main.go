package main

import (
	"context"
	"flag"
	"log"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"

	"github.com/fisaks/disc-rip-agent/internal/ffmpeg"
	"github.com/fisaks/disc-rip-agent/internal/identity"
	"github.com/fisaks/disc-rip-agent/internal/link"
	"github.com/fisaks/disc-rip-agent/internal/makemkv"
	"github.com/fisaks/disc-rip-agent/internal/selfupdate"
	"github.com/fisaks/disc-rip-agent/internal/single"
	"github.com/fisaks/disc-rip-agent/internal/tesseract"
	"github.com/fisaks/disc-rip-agent/internal/work"
)

// Set at build time: -ldflags "-X main.version=1.0.0 -X main.vidAddress=http://vid.example:3051"
var (
	version    = "dev"
	vidAddress = ""
)

func main() {
	reset := flag.Bool("reset", false, "delete this computer's key and exit: the next start links it as a new agent")
	uninstallFlag := flag.Bool("uninstall", false, "remove the agent from this computer: the program, the Start Menu shortcut and the vid-disc-agent:// address, keeping the data")
	removeData := flag.Bool("remove-data", false, "with --uninstall: also delete the data folder (the key that links this computer to VID, FFmpeg, MakeMKV, Tesseract) and the rips")
	flag.Parse()
	if *removeData && !*uninstallFlag {
		log.Fatal("--remove-data goes with --uninstall")
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	agentDir := filepath.Join(configDir, "disc-rip-agent")
	if *reset {
		removed, err := identity.Remove(agentDir)
		if err != nil {
			log.Fatal(err)
		}
		if removed {
			log.Print("The key is deleted. Start the agent again to link this computer as a new agent, and revoke the old one in VID.")
		} else {
			log.Print("There is no key: this computer is not linked.")
		}
		return
	}
	if *uninstallFlag {
		// An agent that runs holds the guard, so this finds it taken and nothing is removed under a working agent.
		guard, err := single.Acquire()
		if err != nil {
			log.Fatal(err)
		}
		defer guard.Release()
		if err := uninstall(agentDir, *removeData); err != nil {
			log.Fatal(err)
		}
		return
	}
	// The agent can be started from the VID page (the vid-disc-agent:// address, which gives the program an argument that is ignored): a
	// second click must not start a second agent.
	guard, err := single.Acquire()
	if err != nil {
		log.Fatal(err)
	}
	defer guard.Release()
	// DISC_RIP_VID points a development build at another VID. A release build has its address baked in.
	address := os.Getenv("DISC_RIP_VID")
	if address == "" {
		address = vidAddress
	}
	server, err := url.Parse(address)
	if err != nil || server.Host == "" {
		log.Fatalf("no VID address: build with -X main.vidAddress=http://host:3051 or set DISC_RIP_VID (got %q)", address)
	}
	exePath, _ := os.Executable()
	printBanner(server.String(), exePath)
	id, err := identity.Load(agentDir)
	if err != nil {
		log.Fatal(err)
	}
	// DISC_RIP_TEMP points the rips at another disk: a disc is 5 to 50 GB.
	tempDir := os.Getenv("DISC_RIP_TEMP")
	if tempDir == "" {
		cacheDir, err := os.UserCacheDir()
		if err != nil {
			log.Fatal(err)
		}
		tempDir = filepath.Join(cacheDir, "disc-rip-agent", "rips")
	}
	// What was saved stays: titles that are complete are converted without the disc. A title that was half written is dropped.
	store, err := work.Open(tempDir)
	if err != nil {
		log.Fatalf("cannot use %s: %v", tempDir, err)
	}
	name, err := os.Hostname()
	if err != nil {
		name = "unknown"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	prepareFFmpeg(ctx, filepath.Join(agentDir, "ffmpeg"))
	prepareMakeMKV(ctx, filepath.Join(agentDir, "makemkv"))
	prepareTesseract(ctx, filepath.Join(agentDir, "tesseract"), filepath.Join(agentDir, "tessdata"))
	agent := &link.Link{Identity: id, Server: server, Name: name, Version: version, Work: store, Quit: stop}
	// Only the installed program replaces itself: a build that is run from a development folder (DISC_RIP_NO_UPDATE) or on another system does not.
	if runtime.GOOS == "windows" && os.Getenv("DISC_RIP_NO_UPDATE") == "" {
		if exe, err := os.Executable(); err == nil {
			selfupdate.CleanUp(exe)
			agent.Executable = exe
			agent.Restart = func(exe string) {
				// The new program takes over this console; this one ends so that the two never work at the same time. It would find
				// this one's guard taken, so that is let go first.
				guard.Release()
				next := exec.Command(exe, os.Args[1:]...)
				next.Stdout, next.Stderr, next.Stdin = os.Stdout, os.Stderr, os.Stdin
				if err := next.Start(); err != nil {
					log.Printf("could not start the new version, start the agent again by hand: %v", err)
				}
				stop()
			}
		}
	}
	if runtime.GOOS == "windows" {
		go makemkv.KeepCurrent(ctx, func() bool { return !agent.Busy() })
	}
	if err := agent.Run(ctx); err != nil {
		log.Fatal(err)
	}
}

// prepareFFmpeg makes sure there is an FFmpeg to use: on Windows one that is not found is downloaded (the pinned version) into the agent's
// folder. Elsewhere it has to be installed. What it finds is logged, to see what the computer can do.
func prepareFFmpeg(ctx context.Context, dir string) {
	ffmpeg.Home = dir
	if _, err := ffmpeg.Locate("ffmpeg"); err != nil && runtime.GOOS == "windows" {
		if err := ffmpeg.Pinned.Install(ctx, dir); err != nil {
			log.Printf("could not download FFmpeg: %v", err)
		}
	}
	log.Printf("%d cores, %s", runtime.NumCPU(), ffmpeg.Describe(ctx))
}

// prepareMakeMKV installs MakeMKV into the agent's folder on Windows when the computer has none. The key is entered by hand in MakeMKV.
func prepareMakeMKV(ctx context.Context, dir string) {
	makemkv.Home = dir
	if runtime.GOOS != "windows" {
		return
	}
	if err := makemkv.Provision(ctx); err != nil {
		log.Printf("could not install MakeMKV: %v", err)
	}
}

// prepareTesseract does for the OCR program what prepareFFmpeg does for FFmpeg: on Windows one that is not found is installed (the pinned
// version) into the agent's folder, together with the language data of the subtitle languages the agent reads.
func prepareTesseract(ctx context.Context, dir, dataDir string) {
	tesseract.Home = dir
	tesseract.Data = dataDir
	if runtime.GOOS != "windows" {
		return
	}
	if _, err := tesseract.Locate(); err != nil {
		if err := tesseract.Pinned.Install(ctx, dir); err != nil {
			log.Printf("could not install Tesseract: %v", err)
			return
		}
	}
	languages := make([]string, 0, len(tesseract.Languages))
	for language := range tesseract.Languages {
		languages = append(languages, language)
	}
	if err := tesseract.InstallData(ctx, dataDir, languages); err != nil {
		log.Printf("could not download the language data for Tesseract: %v", err)
	}
}
