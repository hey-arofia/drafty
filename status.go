package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

type fileHash struct {
	path string
	hash string
}

func runStatus(args []string) int {
	if len(args) > 0 {
		fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", args[0])
		fmt.Println("Usage: drafty status")
		return 1
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty status failed: %v\n", err)
		return 1
	}

	if cfg.LatestID == 0 {
		fmt.Println("No snapshots yet. Run drafty snap -m \"message\" to create one.")
		return 0
	}

	current, err := hashWorkingTree()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty status failed: %v\n", err)
		return 1
	}

	manifest, err := loadSnapshotManifest(cfg.LatestID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty status failed: %v\n", err)
		return 1
	}

	added, modified, deleted := diffTrees(manifestHashes(manifest), current)
	if len(added)+len(modified)+len(deleted) == 0 {
		fmt.Printf("No changes since snapshot #%d.\n", cfg.LatestID)
		return 0
	}

	fmt.Printf("Changes since snapshot #%d:\n", cfg.LatestID)
	printSection("Added", added)
	printSection("Modified", modified)
	printSection("Deleted", deleted)
	return 0
}

func hashWorkingTree() (map[string]fileHash, error) {
	files, err := scanWorkspace(".")
	if err != nil {
		return nil, err
	}
	return hashFiles(files)
}

func hashFiles(files []string) (map[string]fileHash, error) {
	hashes := make(map[string]fileHash, len(files))
	for _, rel := range files {
		hash, err := hashFile(filepath.FromSlash(rel))
		if err != nil {
			return nil, err
		}
		hashes[pathKey(rel)] = fileHash{path: filepath.ToSlash(rel), hash: hash}
	}
	return hashes, nil
}

func hashFile(p string) (string, error) {
	file, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer file.Close()

	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func diffTrees(before, after map[string]fileHash) (added, modified, deleted []string) {
	for key, entry := range after {
		old, ok := before[key]
		if !ok {
			added = append(added, entry.path)
		} else if old.hash != entry.hash {
			modified = append(modified, entry.path)
		}
	}
	for key, entry := range before {
		if _, ok := after[key]; !ok {
			deleted = append(deleted, entry.path)
		}
	}

	sort.Strings(added)
	sort.Strings(modified)
	sort.Strings(deleted)
	return added, modified, deleted
}

func printSection(title string, files []string) {
	if len(files) == 0 {
		return
	}
	fmt.Printf("\n%s:\n", title)
	for _, file := range files {
		fmt.Printf("  %s\n", file)
	}
}
