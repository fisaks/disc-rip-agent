//go:build !windows

package main

import "errors"

func uninstall(string, bool) error {
	return errors.New("--uninstall is for the Windows install: nothing was installed by the agent here")
}
