// Package install puts the agent on a Windows computer: the program file in the user's own folder, a Start Menu shortcut to it and the URL
// protocol that lets the VID page start it. Nothing starts it by itself: the user runs it when there are discs to rip. It needs no
// administrator rights.
package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ProgramName is the file name of the agent in the install folder.
const ProgramName = "disc-rip-agent.exe"

// Protocol is the scheme of the address that starts the agent (`vid-disc-agent://start`). VID's Rip page links to it.
const Protocol = "vid-disc-agent"

// Installer holds what differs between Windows and a test: the shortcut is given by the caller.
type Installer struct {
	// Dir is the install folder, created when missing.
	Dir string
	// Program is the agent's program file.
	Program []byte
	// Shortcut makes the Start Menu shortcut. It is called with the installed program file and may be called again for a reinstall.
	Shortcut func(exe string) error
	// Protocol registers the URL protocol for the installed program file. It may be called again for a reinstall.
	Protocol func(exe string) error
}

// Run installs the agent and returns the path of the program file. A running agent holds its file, so the new file cannot take its place:
// nothing is changed then and the error says so.
func (i Installer) Run() (string, error) {
	if err := os.MkdirAll(i.Dir, 0o755); err != nil {
		return "", err
	}
	exe := filepath.Join(i.Dir, ProgramName)
	fresh := exe + ".new"
	if err := os.WriteFile(fresh, i.Program, 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(fresh, exe); err != nil {
		os.Remove(fresh)
		return "", fmt.Errorf("%w: %v", ErrRunning, err)
	}
	if err := i.Shortcut(exe); err != nil {
		return exe, fmt.Errorf("could not make the Start Menu shortcut: %w", err)
	}
	if err := i.Protocol(exe); err != nil {
		return exe, fmt.Errorf("could not register the %s:// address: %w", Protocol, err)
	}
	return exe, nil
}

// ErrRunning says that the program file could not be replaced because the agent is running from it.
var ErrRunning = errors.New("the agent is running: close its window and run the installer again")
