package makemkv

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// installTimeout: the silent install takes seconds.
const installTimeout = 5 * time.Minute

// runInstaller runs the NSIS installer silently into dir. RunAsInvoker keeps it from asking for administrator rights (tested with
// MakeMKV 2.0.0: it installs and runs without them). /D= must be the last argument and is not quoted.
func runInstaller(ctx context.Context, installer, dir string) error {
	ctx, cancel := context.WithTimeout(ctx, installTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, installer)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + installer + `" /S /D=` + dir}
	log.Printf("running: %s", cmd.SysProcAttr.CmdLine)
	cmd.Env = append(os.Environ(), "__COMPAT_LAYER=RunAsInvoker")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("the MakeMKV installer failed: %w: %s", err, out)
	}
	return nil
}
