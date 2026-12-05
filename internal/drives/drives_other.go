//go:build !windows

package drives

import "errors"

// List: the agent runs on Windows. Elsewhere it links with VID and reports no drives, which is enough to develop the rest.
func List() []Drive {
	return nil
}

// Eject is Windows only.
func Eject(string) error {
	return errors.New("eject is only supported on Windows")
}

// CloseTray is Windows only.
func CloseTray(string) error {
	return errors.New("closing the tray is only supported on Windows")
}
