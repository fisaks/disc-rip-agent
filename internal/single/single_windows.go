//go:build windows

package single

import (
	"errors"

	"golang.org/x/sys/windows"

	"github.com/fisaks/disc-rip-agent/internal/instance"
)

// Guard holds the named mutex of this user's session.
type Guard struct{ handle windows.Handle }

// Acquire takes the mutex, or returns ErrRunning when another agent of this session holds it.
func Acquire() (*Guard, error) {
	name, err := windows.UTF16PtrFromString(`Local\` + instance.AppName())
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(handle)
		return nil, ErrRunning
	}
	if err != nil {
		return nil, err
	}
	return &Guard{handle}, nil
}

// Release lets the next agent start. It is safe to call twice.
func (g *Guard) Release() {
	if g.handle != 0 {
		windows.CloseHandle(g.handle)
		g.handle = 0
	}
}
