//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) >= 3 && os.Args[1] == "--selftest" {
		res, err := analyzeFile(os.Args[2])
		if err != nil {
			fmt.Println("ERROR:", err)
			os.Exit(1)
		}
		fmt.Printf("TC=%s  %s  hasTC=%v  dur=%.2fs\n", res.Timecode, res.Detail, res.AlreadyHasTC, res.Duration)
		return
	}
	fmt.Println("Use --selftest <file> on non-Windows platforms.")
}
