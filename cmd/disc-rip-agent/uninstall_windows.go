package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/fisaks/disc-rip-agent/internal/install"
	"github.com/fisaks/disc-rip-agent/internal/instance"
)

// uninstall removes the agent from this computer. The program is the one that runs, so it is renamed and deleted after it ends.
func uninstall(agentDir string, removeData bool) error {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return fmt.Errorf("LOCALAPPDATA is not set")
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	self, _ := os.Executable()
	return install.Uninstaller{
		Dir:            filepath.Join(local, instance.AppName()),
		Data:           agentDir,
		Temp:           filepath.Join(cache, instance.AppName()),
		RemoveData:     removeData,
		Self:           self,
		Cleanup:        install.RemoveLater,
		Shortcuts:      install.RemoveShortcuts,
		Protocol:       install.RemoveProtocol,
		RunUninstaller: install.RunUninstaller,
		Say:            func(line string) { fmt.Println(line) },
	}.Run()
}
