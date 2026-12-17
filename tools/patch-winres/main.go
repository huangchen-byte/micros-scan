package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/vivaui/viva/tools/winpkg"
	"github.com/vivaui/viva/tools/winres"
)

// patch-winres embeds the application icon and version metadata into a compiled
// Windows executable using Viva's winpkg/winres packages, matching `viva build`.
func main() {
	exePath := flag.String("exe", "", "path to target Windows .exe")
	iconPath := flag.String("icon", "", "path to .png or .ico icon")
	name := flag.String("name", "Micros Scan", "application display name")
	version := flag.String("version", "0.0.0", "application version")
	publisher := flag.String("publisher", "Micros Scan", "publisher name")
	fileName := flag.String("file", "micros-scan.exe", "original executable filename")
	flag.Parse()

	if *exePath == "" {
		fmt.Fprintln(os.Stderr, "error: -exe is required")
		os.Exit(2)
	}

	var ico []byte
	if *iconPath != "" {
		var err error
		if ico, _, err = winpkg.LoadIcon(*iconPath); err != nil {
			fmt.Fprintf(os.Stderr, "load icon %s: %v\n", *iconPath, err)
			os.Exit(1)
		}
	}

	raw, err := os.ReadFile(*exePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read %s: %v\n", *exePath, err)
		os.Exit(1)
	}

	patched, err := winres.Patch(raw, ico, winres.Info{
		Name:        *name,
		Description: *name,
		Version:     *version,
		Publisher:   *publisher,
		File:        *fileName,
	})
	if errors.Is(err, winres.ErrHasResources) {
		fmt.Printf("winres: %s already has resources, skipping\n", *exePath)
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "patch winres %s: %v\n", *exePath, err)
		os.Exit(1)
	}

	info, err := os.Stat(*exePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "stat %s: %v\n", *exePath, err)
		os.Exit(1)
	}
	if err := os.WriteFile(*exePath, patched, info.Mode().Perm()); err != nil {
		fmt.Fprintf(os.Stderr, "write %s: %v\n", *exePath, err)
		os.Exit(1)
	}
	fmt.Printf("winres: patched icon & version info into %s\n", *exePath)
}
