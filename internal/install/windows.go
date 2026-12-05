//go:build windows

package install

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows/registry"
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

// RegisterProtocol makes `vid-disc-agent://...` start the installed program, for this user only (HKCU, no administrator). The address is given
// to the program as its argument, which it ignores: any web page can open such an address, so the only thing it may do is start the agent.
func RegisterProtocol(exe string) error {
	root := `Software\Classes\` + Protocol
	log.Printf(`registering HKCU\%s -> "%s"`, root, exe)
	key, _, err := registry.CreateKey(registry.CURRENT_USER, root, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if err := key.SetStringValue("", "URL:VID disc agent"); err != nil {
		return err
	}
	if err := key.SetStringValue("URL Protocol", ""); err != nil {
		return err
	}
	command, _, err := registry.CreateKey(registry.CURRENT_USER, root+`\shell\open\command`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer command.Close()
	return command.SetStringValue("", `"`+exe+`" "%1"`)
}
