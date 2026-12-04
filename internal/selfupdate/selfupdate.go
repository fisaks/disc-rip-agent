// Package selfupdate replaces the running program file with a newer one.
package selfupdate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	newSuffix = ".new"
	oldSuffix = ".old"
)

// Download writes what `from` gives to `exe`.new and checks its size and SHA-256 (hex). A file that does not match is deleted.
func Download(from io.Reader, exe, sha string, size int64) (string, error) {
	path := exe + newSuffix
	file, err := os.Create(path)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(file, hash), from)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil && written != size {
		err = fmt.Errorf("got %d bytes, VID said %d", written, size)
	}
	if err == nil && !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), sha) {
		err = errors.New("the checksum does not match")
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

// Swap makes `fresh` the program at `exe`. A running program file cannot be deleted on Windows but it can be renamed: the old one is renamed
// to `exe`.old, which CleanUp deletes after the restart. When the second rename fails the old file is put back.
func Swap(exe, fresh string) error {
	old := exe + oldSuffix
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := os.Rename(fresh, exe); err != nil {
		os.Rename(old, exe)
		return err
	}
	return nil
}

// CleanUp deletes what an update left: the old program, and a download that was not finished.
func CleanUp(exe string) {
	os.Remove(exe + oldSuffix)
	os.Remove(exe + newSuffix)
}
