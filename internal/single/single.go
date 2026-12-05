// Package single keeps a second agent from starting while one runs for the same user: the VID page's Start button can be clicked twice.
package single

import "errors"

// ErrRunning says that an agent already runs.
var ErrRunning = errors.New("the agent is already running")
