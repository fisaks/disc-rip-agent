// Command setup-vid-disc-agent installs the agent for the current user: the program in %LOCALAPPDATA%\disc-rip-agent. and a Start Menu
// shortcut and the vid-disc-agent:// address. It does not start it, and nothing starts it at login: the user runs it. VID serves it; the agent inside has the address of that VID baked in.
package main

import (
	"bufio"
	_ "embed"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/fisaks/disc-rip-agent/internal/install"
	"github.com/fisaks/disc-rip-agent/internal/instance"
)

// The agent as built by `make windows`, which copies it here before building the installer.
//
//go:embed disc-rip-agent.exe
var program []byte

func main() {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		fail("LOCALAPPDATA is not set")
	}
	exe, err := install.Installer{
		Dir:      filepath.Join(local, instance.AppName()),
		Program:  program,
		Shortcut: install.StartMenuShortcut,
		Protocol: install.RegisterProtocol,
	}.Run()
	if err != nil {
		fail(err.Error())
	}
	log.Printf("Installed %s", exe)
	fmt.Println()
	fmt.Println("The agent does not start by itself. Run it when you have discs to rip:")
	fmt.Println("  Start Menu -> \"" + instance.Title() + "\" (or search for it), or " + exe)
	fmt.Println("The Start button on the Rip page in VID starts it too, in a browser on this computer.")
	fmt.Println("To remove it again: " + exe + " --uninstall (the agent prints this at every start).")
	fmt.Println("The first time it asks VID to link this computer: open the Rip page in VID and accept it there.")
	pause()
}

func fail(message string) {
	log.Print(message)
	pause()
	os.Exit(1)
}

// pause keeps the window open when the installer was started by a double click.
func pause() {
	fmt.Print("Press Enter to close this window.")
	bufio.NewReader(os.Stdin).ReadString('\n')
}
