package main

import (
	"fmt"
	"runtime"
	"strings"
)

// logo is "VID" in the figlet "standard" font. Plain ASCII only: a Windows console on an old code page shows box-drawing characters as junk.
const logo = `
__     _____ ____
\ \   / /_ _|  _ \
 \ \ / / | || | | |
  \ V /  | || |_| |
   \_/  |___|____/   disc agent
`

// printBanner shows what runs and where it links to, and on Windows how to remove it again in a box that is hard to miss.
func printBanner(server, exe string) {
	fmt.Print(logo)
	fmt.Printf("   version %s  ->  %s\n\n", version, server)
	if runtime.GOOS != "windows" {
		return
	}
	box([]string{
		"TO UNINSTALL",
		exe + " --uninstall",
		"add --remove-data to also delete the key, FFmpeg,",
		"MakeMKV, Tesseract and the rips",
	})
}

// box prints lines inside a frame of + - and |.
func box(lines []string) {
	width := 0
	for _, line := range lines {
		width = max(width, len(line))
	}
	edge := "+" + strings.Repeat("=", width+2) + "+"
	fmt.Println(edge)
	for _, line := range lines {
		fmt.Printf("| %-*s |\n", width, line)
	}
	fmt.Println(edge)
	fmt.Println()
}
