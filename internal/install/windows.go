//go:build windows

package install

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"

	"github.com/fisaks/disc-rip-agent/internal/instance"
)

func startMenuLink() (string, error) {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return "", fmt.Errorf("APPDATA is not set")
	}
	return filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", instance.ShortcutName()), nil
}

// StartMenuShortcut is the shortcut in the user's Start Menu that starts the agent when it is clicked, so that Windows search finds it.
func StartMenuShortcut(exe string) error {
	link, err := startMenuLink()
	if err != nil {
		return err
	}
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
	root := `Software\Classes\` + instance.Protocol()
	log.Printf(`registering HKCU\%s -> "%s"`, root, exe)
	key, _, err := registry.CreateKey(registry.CURRENT_USER, root, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if err := key.SetStringValue("", "URL:"+instance.Title()); err != nil {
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

// RemoveShortcuts deletes the Start Menu shortcut and the Startup-folder one that the first version of the installer made, and returns the
// ones that were there.
func RemoveShortcuts() ([]string, error) {
	menu, err := startMenuLink()
	if err != nil {
		return nil, err
	}
	var removed []string
	var failed []error
	for _, link := range []string{menu, filepath.Join(filepath.Dir(menu), "Startup", instance.ShortcutName())} {
		switch err := os.Remove(link); {
		case err == nil:
			removed = append(removed, link)
		case !errors.Is(err, fs.ErrNotExist):
			failed = append(failed, err)
		}
	}
	return removed, errors.Join(failed...)
}

// RemoveProtocol deletes the URL protocol that RegisterProtocol made, and reports whether it was there.
func RemoveProtocol() (bool, error) {
	root := `Software\Classes\` + instance.Protocol()
	log.Printf(`deleting HKCU\%s`, root)
	removed := false
	for _, sub := range []string{`\shell\open\command`, `\shell\open`, `\shell`, ``} {
		switch err := registry.DeleteKey(registry.CURRENT_USER, root+sub); {
		case err == nil:
			removed = true
		case !errors.Is(err, registry.ErrNotExist):
			return removed, err
		}
	}
	return removed, nil
}

// RunUninstaller runs the NSIS uninstaller of a tool silently. `_?=` makes it run in place and wait: without it the uninstaller copies itself
// to a temporary folder and returns at once, and the folder would be deleted under it. It must be the last argument and is not quoted.
// RunAsInvoker keeps it from asking for administrator rights, like the installs.
func RunUninstaller(uninstaller, dir string) error {
	cmd := exec.Command(uninstaller)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + uninstaller + `" /S _?=` + dir}
	log.Printf("running: %s", cmd.SysProcAttr.CmdLine)
	cmd.Env = append(os.Environ(), "__COMPAT_LAYER=RunAsInvoker")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}

// RemoveLater deletes files, and then the folder that is last in the list when it is empty, after this process has ended: a program that
// runs cannot delete its own file. A hidden `cmd` waits a few seconds (ping is the way to sleep without a console) and does it.
func RemoveLater(files []string) {
	var line strings.Builder
	line.WriteString(`cmd /c ping -n 4 127.0.0.1 >nul`)
	for i, file := range files {
		if i == len(files)-1 {
			fmt.Fprintf(&line, ` & rmdir "%s"`, file)
		} else {
			fmt.Fprintf(&line, ` & del /f /q "%s"`, file)
		}
	}
	cmd := exec.Command("cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: line.String(), HideWindow: true, CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	log.Printf("running: %s", line.String())
	if err := cmd.Start(); err != nil {
		log.Printf("could not clean up %v, delete it by hand: %v", files, err)
	}
}
