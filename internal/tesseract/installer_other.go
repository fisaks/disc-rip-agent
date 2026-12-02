//go:build !windows

package tesseract

import (
	"context"
	"fmt"
)

func runInstaller(context.Context, string, string) error {
	return fmt.Errorf("the Tesseract installer is for Windows: install tesseract with the package manager")
}
