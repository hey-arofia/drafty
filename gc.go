package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const gcUsage = "Usage: drafty gc"

func runGC(args []string) int {
	if len(args) > 0 {
		fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", args[0])
		fmt.Println(gcUsage)
		return 1
	}

	referenced, err := referencedHashes()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty gc failed: %v\n", err)
		return 1
	}

	entries, err := os.ReadDir(objectsPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Println("No objects to collect.")
			return 0
		}
		fmt.Fprintf(os.Stderr, "drafty gc failed: %v\n", err)
		return 1
	}

	removed := 0
	kept := 0
	var freed int64
	for _, entry := range entries {
		if entry.IsDir() || !isObjectName(entry.Name()) {
			continue
		}
		if referenced[entry.Name()] {
			kept++
			continue
		}

		info, err := entry.Info()
		if err == nil {
			freed += info.Size()
		}
		if err := os.Remove(filepath.Join(objectsPath(), entry.Name())); err != nil {
			fmt.Fprintf(os.Stderr, "drafty gc failed: %v\n", err)
			return 1
		}
		removed++
	}

	fmt.Printf("Removed %d unused object(s), freed %s.\n", removed, humanBytes(freed))
	fmt.Printf("Kept %d referenced object(s).\n", kept)
	return 0
}

func referencedHashes() (map[string]bool, error) {
	referenced := map[string]bool{}

	entries, err := os.ReadDir(filepath.Join(draftyDir, snapshotsIn))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return referenced, nil
		}
		return nil, err
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}

		id, err := strconv.Atoi(strings.TrimSuffix(entry.Name(), ".json"))
		if err != nil {
			continue
		}

		manifest, err := loadSnapshotManifest(id)
		if err != nil {
			return nil, err
		}
		for _, file := range manifest.Files {
			referenced[file.Hash] = true
		}
	}

	return referenced, nil
}

func isObjectName(name string) bool {
	if len(name) != 64 {
		return false
	}
	for _, char := range name {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

func humanBytes(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}

	value := float64(size) / unit
	labels := []string{"KB", "MB", "GB", "TB"}
	index := 0
	for value >= unit && index < len(labels)-1 {
		value /= unit
		index++
	}
	return fmt.Sprintf("%.1f %s", value, labels[index])
}
