//go:build !windows

package main

import "log"

func main() {
	log.Fatal("the installer is for Windows only: build it with `make windows`")
}
