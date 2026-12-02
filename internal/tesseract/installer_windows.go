package tesseract

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// installTimeout: the silent install of the unpacking takes seconds.
const installTimeout = 5 * time.Minute

// runInstaller runs the NSIS installer silently into dir. RunAsInvoker keeps it from asking for administrator rights: it only writes to
// the folder it is given. /D= must be the last argument and is not quoted, whatever the folder has in its name.
func runInstaller(ctx context.Context, installer, dir string) error {
	ctx, cancel := context.WithTimeout(ctx, installTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, installer)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + installer + `" /S /D=` + dir}
	log.Printf("running: %s", cmd.SysProcAttr.CmdLine)
	cmd.Env = append(os.Environ(), "__COMPAT_LAYER=RunAsInvoker")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("the Tesseract installer failed: %w: %s", err, out)
	}
	return nil
}
