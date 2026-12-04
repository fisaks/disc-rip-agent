//go:build windows

package install

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// StartMenuShortcut is the shortcut in the user's Start Menu that starts the agent when it is clicked, so that Windows search finds it.
func StartMenuShortcut(exe string) error {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return fmt.Errorf("APPDATA is not set")
	}
	link := filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", "VID disc agent.lnk")
	// The paths go in the environment, so that no quoting of a user name with odd characters can break the script.
	script := `$s = (New-Object -ComObject WScript.Shell).CreateShortcut($env:DISC_RIP_LINK); ` +
		`$s.TargetPath = $env:DISC_RIP_TARGET; $s.WorkingDirectory = $env:DISC_RIP_DIR; $s.Save()`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "DISC_RIP_LINK="+link, "DISC_RIP_TARGET="+exe, "DISC_RIP_DIR="+filepath.Dir(exe))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	log.Printf("running: powershell -NoProfile -NonInteractive -Command <make the shortcut %s>", link)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}
