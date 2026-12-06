package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

const goUsage = "Usage: drafty go <id>"
const undoUsage = "Usage: drafty undo [file] [-y|--yes]"

func runGo(args []string) int {
	if len(args) == 0 {
		fmt.Println(goUsage)
		return 1
	}
	if len(args) > 1 {
		fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", args[1])
		fmt.Println(goUsage)
		return 1
	}

	id, err := strconv.Atoi(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid snapshot id %q: it must be a whole number\n", args[0])
		fmt.Println(goUsage)
		return 1
	}
	if id < 1 {
		fmt.Fprintf(os.Stderr, "invalid snapshot id %d: it must be 1 or greater\n", id)
		fmt.Println(goUsage)
		return 1
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty go failed: %v\n", err)
		return 1
	}

	if cfg.LatestID == 0 {
		fmt.Fprintln(os.Stderr, "No snapshots yet. Run drafty snap -m \"message\" to create one.")
		return 1
	}

	if id > cfg.LatestID || !snapshotManifestExists(id) {
		fmt.Fprintf(os.Stderr, "Snapshot #%d does not exist (latest is #%d)\n", id, cfg.LatestID)
		return 1
	}

	changed, err := hasChanges(cfg.LatestID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty go failed: %v\n", err)
		return 1
	}

	if changed {
		entry, err := createSnapshot(fmt.Sprintf("auto: before drafty go #%d", id), true)
		if err != nil {
			fmt.Fprintf(os.Stderr, "drafty go failed: %v\n", err)
			return 1
		}
		fmt.Printf("Safety snapshot #%d saved.\n", entry.ID)
	}

	if err := restoreSnapshot(id); err != nil {
		fmt.Fprintf(os.Stderr, "drafty go failed: %v\n", err)
		return 1
	}

	fmt.Printf("Restored snapshot #%d.\n", id)
	return 0
}

func runUndo(args []string) int {
	yes := false
	target := ""

	for _, arg := range args {
		switch {
		case arg == "-y" || arg == "-yes" || arg == "--yes":
			yes = true
		case strings.HasPrefix(arg, "-") && arg != "-":
			fmt.Fprintf(os.Stderr, "unknown option: %s\n", arg)
			fmt.Println(undoUsage)
			return 1
		default:
			if target != "" {
				fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", arg)
				fmt.Println(undoUsage)
				return 1
			}
			target = arg
		}
	}

	if target != "" {
		return undoFile(target, yes)
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty undo failed: %v\n", err)
		return 1
	}

	if cfg.LatestID == 0 {
		fmt.Println("No snapshots yet, nothing to undo.")
		return 0
	}

	changed, err := hasChanges(cfg.LatestID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty undo failed: %v\n", err)
		return 1
	}

	if !changed {
		fmt.Printf("Already at snapshot #%d, nothing to undo.\n", cfg.LatestID)
		return 0
	}

	if !yes && !confirmDiscard() {
		fmt.Println("Aborted, no files were changed.")
		return 1
	}

	if err := restoreSnapshot(cfg.LatestID); err != nil {
		fmt.Fprintf(os.Stderr, "drafty undo failed: %v\n", err)
		return 1
	}

	fmt.Printf("Restored snapshot #%d, unsaved changes discarded.\n", cfg.LatestID)
	return 0
}

func undoFile(target string, yes bool) int {
	cleaned := filepath.Clean(target)
	if filepath.IsAbs(cleaned) {
		fmt.Fprintf(os.Stderr, "%s must be a path relative to the repository root\n", target)
		return 1
	}

	rel := filepath.ToSlash(cleaned)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		fmt.Fprintf(os.Stderr, "%s must point to a file inside the repository\n", target)
		return 1
	}
	if neverTracked(rel) {
		fmt.Fprintf(os.Stderr, "%s is not tracked by drafty\n", rel)
		return 1
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty undo failed: %v\n", err)
		return 1
	}

	if cfg.LatestID == 0 {
		fmt.Println("No snapshots yet, nothing to undo.")
		return 0
	}

	manifest, err := loadSnapshotManifest(cfg.LatestID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty undo failed: %v\n", err)
		return 1
	}

	key := pathKey(rel)
	var entry FileEntry
	tracked := false
	for _, file := range manifest.Files {
		if pathKey(file.Path) == key {
			entry = file
			tracked = true
			break
		}
	}

	path := filepath.FromSlash(rel)
	info, statErr := os.Lstat(path)
	exists := statErr == nil
	if exists && info.IsDir() {
		fmt.Fprintf(os.Stderr, "%s is a directory, not a file\n", rel)
		return 1
	}

	if !tracked {
		if !exists {
			fmt.Fprintf(os.Stderr, "%s is not tracked in snapshot #%d and does not exist\n", rel, cfg.LatestID)
			return 1
		}
		if !yes && !askYesNo(fmt.Sprintf("Remove %s? It is not in snapshot #%d. (y/N) ", rel, cfg.LatestID)) {
			fmt.Println("Aborted, no files were changed.")
			return 1
		}
		if err := os.Remove(path); err != nil {
			fmt.Fprintf(os.Stderr, "drafty undo failed: %v\n", err)
			return 1
		}
		pruneEmptyDirs(".")
		fmt.Printf("Removed %s, it was not in snapshot #%d.\n", rel, cfg.LatestID)
		return 0
	}

	if exists {
		hash, err := hashFile(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "drafty undo failed: %v\n", err)
			return 1
		}
		if hash == entry.Hash {
			fmt.Printf("No changes to undo for %s.\n", rel)
			return 0
		}
		if !yes && !askYesNo(fmt.Sprintf("Discard unsaved changes to %s? (y/N) ", rel)) {
			fmt.Println("Aborted, no files were changed.")
			return 1
		}
	}

	if err := restoreFile(entry); err != nil {
		fmt.Fprintf(os.Stderr, "drafty undo failed: %v\n", err)
		return 1
	}

	fmt.Printf("Restored %s from snapshot #%d.\n", rel, cfg.LatestID)
	return 0
}

func confirmDiscard() bool {
	return askYesNo("Discard all unsaved changes? (y/N) ")
}

func askYesNo(prompt string) bool {
	fmt.Print(prompt)
	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && answer == "" {
		return false
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

func snapshotManifestExists(id int) bool {
	info, err := os.Stat(snapshotPath(id))
	return err == nil && !info.IsDir()
}

func hasChanges(latestID int) (bool, error) {
	current, err := hashWorkingTree()
	if err != nil {
		return false, err
	}

	manifest, err := loadSnapshotManifest(latestID)
	if err != nil {
		return false, err
	}

	added, modified, deleted := diffTrees(manifestHashes(manifest), current)
	return len(added)+len(modified)+len(deleted) > 0, nil
}

func restoreSnapshot(id int) error {
	manifest, err := loadSnapshotManifest(id)
	if err != nil {
		return fmt.Errorf("snapshot #%d not found", id)
	}

	tracked, err := scanWorkspace(".")
	if err != nil {
		return err
	}

	for _, rel := range tracked {
		if err := os.Remove(filepath.FromSlash(rel)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}

	for _, file := range manifest.Files {
		if err := restoreFile(file); err != nil {
			return err
		}
	}

	pruneEmptyDirs(".")
	return nil
}

func restoreFile(file FileEntry) error {
	src, err := os.Open(objectPath(file.Hash))
	if err != nil {
		return fmt.Errorf("missing object for %s: %w", file.Path, err)
	}
	defer src.Close()

	target := filepath.FromSlash(file.Path)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}

	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, src); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}

	if runtime.GOOS != "windows" && file.Mode != 0 {
		if err := os.Chmod(target, os.FileMode(file.Mode).Perm()); err != nil {
			return err
		}
	}

	return nil
}

func pruneEmptyDirs(root string) {
	var dirs []string
	filepath.WalkDir(root, func(p string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil || !entry.IsDir() {
			return nil
		}

		rel, err := filepath.Rel(root, p)
		if err != nil || rel == "." {
			return nil
		}

		rel = filepath.ToSlash(rel)
		if neverTracked(rel) {
			return filepath.SkipDir
		}
		dirs = append(dirs, p)
		return nil
	})

	sort.Slice(dirs, func(i, j int) bool {
		return len(dirs[i]) > len(dirs[j])
	})
	for _, dir := range dirs {
		os.Remove(dir)
	}
}
