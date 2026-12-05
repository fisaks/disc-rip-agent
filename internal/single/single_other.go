//go:build !windows

package single

// Guard does nothing here: only the Windows build is started from a web page.
type Guard struct{}

// Acquire always succeeds.
func Acquire() (*Guard, error) { return &Guard{}, nil }

// Release does nothing.
func (g *Guard) Release() {}
