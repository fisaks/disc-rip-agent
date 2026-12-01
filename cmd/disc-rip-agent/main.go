package main

import (
	"context"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/fisaks/disc-rip-agent/internal/identity"
	"github.com/fisaks/disc-rip-agent/internal/link"
)

// Set at build time: -ldflags "-X main.version=1.0.0 -X main.vidAddress=http://vid.example:3051"
var (
	version    = "dev"
	vidAddress = ""
)

func main() {
	// DISC_RIP_VID points a development build at another VID. A release build has its address baked in.
	address := os.Getenv("DISC_RIP_VID")
	if address == "" {
		address = vidAddress
	}
	server, err := url.Parse(address)
	if err != nil || server.Host == "" {
		log.Fatalf("no VID address: build with -X main.vidAddress=http://host:3051 or set DISC_RIP_VID (got %q)", address)
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	id, err := identity.Load(filepath.Join(configDir, "disc-rip-agent"))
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
	// A rip that was running when the agent stopped is of no use: VID forgets it too.
	if err := os.RemoveAll(tempDir); err != nil {
		log.Printf("could not clear %s: %v", tempDir, err)
	}
	name, err := os.Hostname()
	if err != nil {
		name = "unknown"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	agent := &link.Link{Identity: id, Server: server, Name: name, Version: version, TempDir: tempDir}
	if err := agent.Run(ctx); err != nil {
		log.Fatal(err)
	}
}
