package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var errNothingToSnapshot = errors.New("no changes to tracked files")

const snapUsage = "Usage: drafty snap -m \"your message\" [--force]"

func runSnap(args []string) int {
	message, force, err := parseSnapArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Println(snapUsage)
		return 1
	}

	if strings.TrimSpace(message) == "" {
		fmt.Println("Snapshot message cannot be blank.")
		fmt.Println(snapUsage)
		return 1
	}

	entry, err := createSnapshot(message, force)
	if err != nil {
		if errors.Is(err, errNothingToSnapshot) {
			fmt.Println("Nothing to snapshot: no changes to tracked files (use --force to save anyway).")
			return 1
		}
		fmt.Fprintf(os.Stderr, "drafty snap failed: %v\n", err)
		return 1
	}

	fmt.Printf("Snapshot %d saved: %s (%d files)\n", entry.ID, entry.Message, len(entry.Files))
	return 0
}

func parseSnapArgs(args []string) (message string, force bool, err error) {
	for i := 0; i < len(args); i++ {
		arg := args[i]

		switch {
		case arg == "-m" || arg == "--message":
			if i+1 >= len(args) {
				return "", false, errors.New("missing value for -m")
			}
			i++
			message = args[i]
		case strings.HasPrefix(arg, "-m="):
			message = strings.TrimPrefix(arg, "-m=")
		case strings.HasPrefix(arg, "--message="):
			message = strings.TrimPrefix(arg, "--message=")
		case arg == "-f" || arg == "--force" || arg == "-force":
			force = true
		case strings.HasPrefix(arg, "-") && arg != "-":
			return "", false, fmt.Errorf("unknown option: %s", arg)
		default:
			if message != "" {
				return "", false, fmt.Errorf("unexpected argument: %s", arg)
			}
			message = arg
		}
	}

	return message, force, nil
}

func createSnapshot(message string, force bool) (Snapshot, error) {
	var entry Snapshot

	cfg, err := loadConfig()
	if err != nil {
		return entry, err
	}

	history, err := loadHistory()
	if err != nil {
		return entry, err
	}

	files, err := scanWorkspace(".")
	if err != nil {
		return entry, err
	}

	entries := make([]FileEntry, 0, len(files))
	current := make(map[string]fileHash, len(files))
	for _, rel := range files {
		info, err := os.Stat(filepath.FromSlash(rel))
		if err != nil {
			return entry, err
		}
		hash, err := hashFile(filepath.FromSlash(rel))
		if err != nil {
			return entry, err
		}
		entries = append(entries, FileEntry{Path: rel, Hash: hash, Mode: int(info.Mode().Perm())})
		current[pathKey(rel)] = fileHash{path: rel, hash: hash}
	}

	if !force {
		changed, err := workspaceChanged(cfg.LatestID, current)
		if err != nil {
			return entry, err
		}
		if !changed {
			return entry, errNothingToSnapshot
		}
	}

	entry = Snapshot{
		ID:        cfg.LatestID + 1,
		Message:   message,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Files:     entries,
	}

	for _, file := range entry.Files {
		if err := storeObject(file.Hash, file.Path); err != nil {
			return entry, err
		}
	}

	if err := saveSnapshotManifest(entry); err != nil {
		return entry, err
	}

	previousCfg := cfg
	cfg.LatestID = entry.ID
	if err := saveConfig(cfg); err != nil {
		os.Remove(snapshotPath(entry.ID))
		return entry, err
	}

	history = append(history, entry)
	if err := saveHistory(history); err != nil {
		os.Remove(snapshotPath(entry.ID))
		saveConfig(previousCfg)
		return entry, err
	}

	return entry, nil
}

func workspaceChanged(latestID int, current map[string]fileHash) (bool, error) {
	if latestID == 0 {
		return len(current) > 0, nil
	}

	manifest, err := loadSnapshotManifest(latestID)
	if err != nil {
		return false, err
	}

	added, modified, deleted := diffTrees(manifestHashes(manifest), current)
	return len(added)+len(modified)+len(deleted) > 0, nil
}
