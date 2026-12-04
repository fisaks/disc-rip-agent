//go:build !windows

package makemkv

import (
	"context"
	"errors"
)

func runInstaller(context.Context, string, string) error {
	return errors.New("the MakeMKV installer is for Windows: install MakeMKV by hand")
}
