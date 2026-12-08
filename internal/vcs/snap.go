package vcs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var errNothingToSnapshot = errors.New("no changes to tracked files")

const snapUsage = "Usage: drafty snap -m \"your message\" [paths...] [--force]"

func runSnap(args []string) int {
	message, force, paths, err := parseSnapArgsWithPaths(args)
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

	entry, err := createSnapshotPaths(message, force, paths)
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
	message, force, _, err = parseSnapArgsWithPaths(args)
	return message, force, err
}

func parseSnapArgsWithPaths(args []string) (message string, force bool, paths []string, err error) {
	var positional []string
	messageSet := false
	endOptions := false

	for i := 0; i < len(args); i++ {
		arg := args[i]

		if endOptions {
			positional = append(positional, arg)
			continue
		}

		switch {
		case arg == "--":
			endOptions = true
		case arg == "-m" || arg == "--message":
			if i+1 >= len(args) {
				return "", false, nil, errors.New("missing value for -m")
			}
			i++
			message = args[i]
			messageSet = true
		case strings.HasPrefix(arg, "-m="):
			message = strings.TrimPrefix(arg, "-m=")
			messageSet = true
		case strings.HasPrefix(arg, "--message="):
			message = strings.TrimPrefix(arg, "--message=")
			messageSet = true
		case arg == "-f" || arg == "--force" || arg == "-force":
			force = true
		case strings.HasPrefix(arg, "-") && arg != "-":
			return "", false, nil, fmt.Errorf("unknown option: %s", arg)
		default:
			positional = append(positional, arg)
		}
	}

	if !messageSet {
		if len(positional) == 1 {
			message = positional[0]
			positional = positional[1:]
		} else if len(positional) > 1 {
			paths = append(paths, positional...)
			positional = nil
		}
	}
	if len(positional) > 0 {
		paths = append(paths, positional...)
	}
	return message, force, paths, nil
}

func createSnapshot(message string, force bool) (Snapshot, error) {
	return createSnapshotPaths(message, force, nil)
}

func createSnapshotPaths(message string, force bool, paths []string) (Snapshot, error) {
	var entry Snapshot

	cfg, err := loadConfig()
	if err != nil {
		return entry, err
	}

	history, err := loadHistory()
	if err != nil {
		return entry, err
	}

	var entries []FileEntry
	var current map[string]fileHash

	if len(paths) == 0 {
		files, err := scanWorkspace(".")
		if err != nil {
			return entry, err
		}
		entries, current, err = snapshotEntries(files)
		if err != nil {
			return entry, err
		}
	} else {
		patterns, err := loadIgnorePatterns(".")
		if err != nil {
			return entry, err
		}

		base := make(map[string]FileEntry)
		if cfg.LatestID != 0 {
			manifest, err := loadSnapshotManifest(cfg.LatestID)
			if err != nil {
				return entry, err
			}
			for _, file := range manifest.Files {
				file.Path = filepath.ToSlash(file.Path)
				base[pathKey(file.Path)] = file
			}
		}

		targets, err := normalizeSnapTargets(paths)
		if err != nil {
			return entry, err
		}

		for _, target := range targets {
			if err := validateSnapTarget(base, target, patterns); err != nil {
				return entry, err
			}
		}
		for _, target := range targets {
			if err := mergeSnapTarget(base, target, patterns); err != nil {
				return entry, err
			}
		}

		entries = manifestEntries(base)
		current = hashesFromEntries(entries)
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

	nextID, err := nextSnapshotID()
	if err != nil {
		return entry, err
	}

	entry = Snapshot{
		ID:        nextID,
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

func snapshotEntries(files []string) ([]FileEntry, map[string]fileHash, error) {
	entries := make([]FileEntry, 0, len(files))
	current := make(map[string]fileHash, len(files))
	for _, rel := range files {
		rel = filepath.ToSlash(rel)
		file, err := makeFileEntry(rel)
		if err != nil {
			return nil, nil, err
		}
		entries = append(entries, file)
		current[pathKey(file.Path)] = fileHash{path: file.Path, hash: file.Hash}
	}
	return entries, current, nil
}

func makeFileEntry(rel string) (FileEntry, error) {
	rel = filepath.ToSlash(rel)
	info, err := os.Stat(filepath.FromSlash(rel))
	if err != nil {
		return FileEntry{}, err
	}
	hash, err := hashFile(filepath.FromSlash(rel))
	if err != nil {
		return FileEntry{}, err
	}
	return FileEntry{Path: rel, Hash: hash, Mode: int(info.Mode().Perm())}, nil
}

func manifestEntries(files map[string]FileEntry) []FileEntry {
	entries := make([]FileEntry, 0, len(files))
	for _, file := range files {
		entries = append(entries, file)
	}
	sort.Slice(entries, func(i, j int) bool {
		return pathKey(entries[i].Path) < pathKey(entries[j].Path)
	})
	return entries
}

func hashesFromEntries(entries []FileEntry) map[string]fileHash {
	hashes := make(map[string]fileHash, len(entries))
	for _, file := range entries {
		hashes[pathKey(file.Path)] = fileHash{path: file.Path, hash: file.Hash}
	}
	return hashes
}

func normalizeSnapTargets(paths []string) ([]string, error) {
	root, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool, len(paths))
	targets := make([]string, 0, len(paths))
	for _, target := range paths {
		if strings.TrimSpace(target) == "" {
			return nil, errors.New("snapshot path cannot be empty")
		}

		full := target
		if !filepath.IsAbs(full) {
			full = filepath.Join(root, filepath.FromSlash(target))
		}
		full, err = filepath.Abs(full)
		if err != nil {
			return nil, err
		}

		rel, err := filepath.Rel(root, full)
		if err != nil {
			return nil, err
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return nil, fmt.Errorf("path is outside the repository: %s", target)
		}

		rel = filepath.ToSlash(filepath.Clean(rel))
		key := pathKey(rel)
		if seen[key] {
			continue
		}
		seen[key] = true
		targets = append(targets, rel)
	}
	return targets, nil
}

func validateSnapTarget(base map[string]FileEntry, rel string, patterns []string) error {
	info, err := os.Stat(filepath.FromSlash(rel))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}

		key := pathKey(rel)
		if _, ok := base[key]; ok {
			return nil
		}
		prefix := key + "/"
		for existing := range base {
			if strings.HasPrefix(existing, prefix) {
				return nil
			}
		}
		return fmt.Errorf("path does not exist: %s", rel)
	}

	if rel != "." && pathExcluded(rel, info.IsDir(), patterns) {
		return fmt.Errorf("path is ignored by .draftignore: %s", rel)
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return fmt.Errorf("path is not a regular file or directory: %s", rel)
	}
	return nil
}

func mergeSnapTarget(base map[string]FileEntry, rel string, patterns []string) error {
	full := filepath.FromSlash(rel)
	info, err := os.Stat(full)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		removeBasePath(base, pathKey(rel))
		return nil
	}

	key := pathKey(rel)
	if info.IsDir() {
		files, err := collectFilesUnder(rel, patterns)
		if err != nil {
			return err
		}

		kept := make(map[string]bool, len(files))
		for _, fileRel := range files {
			file, err := makeFileEntry(fileRel)
			if err != nil {
				return err
			}
			base[pathKey(file.Path)] = file
			kept[pathKey(file.Path)] = true
		}

		if key == "." {
			for existing := range base {
				if !kept[existing] {
					delete(base, existing)
				}
			}
			return nil
		}

		delete(base, key)
		prefix := key + "/"
		for existing := range base {
			if strings.HasPrefix(existing, prefix) && !kept[existing] {
				delete(base, existing)
			}
		}
		return nil
	}

	file, err := makeFileEntry(rel)
	if err != nil {
		return err
	}
	base[key] = file
	removeDescendants(base, key)
	return nil
}

func collectFilesUnder(rel string, patterns []string) ([]string, error) {
	root := filepath.FromSlash(rel)
	var files []string
	err := filepath.WalkDir(root, func(p string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == root && entry.IsDir() {
			return nil
		}

		relPath, err := filepath.Rel(".", p)
		if err != nil {
			return err
		}
		relPath = filepath.ToSlash(relPath)

		if entry.IsDir() {
			if pathExcluded(relPath, true, patterns) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if pathExcluded(relPath, false, patterns) {
			return nil
		}

		files = append(files, relPath)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

func removeBasePath(base map[string]FileEntry, key string) {
	delete(base, key)
	removeDescendants(base, key)
}

func removeDescendants(base map[string]FileEntry, key string) {
	prefix := key + "/"
	for existing := range base {
		if strings.HasPrefix(existing, prefix) {
			delete(base, existing)
		}
	}
}

func pathExcluded(rel string, isDir bool, patterns []string) bool {
	rel = filepath.ToSlash(rel)
	if neverTracked(rel) {
		return true
	}

	parts := strings.Split(rel, "/")
	for i := 1; i <= len(parts); i++ {
		current := strings.Join(parts[:i], "/")
		currentIsDir := i < len(parts) || isDir
		if matchesIgnore(current, currentIsDir, patterns) {
			return true
		}
	}
	return false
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
