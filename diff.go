package main

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const diffUsage = "Usage: drafty diff [file]"
const binarySniffBytes = 512
const maxDiffCells = 4000000

type lineChange struct {
	sign   byte
	number int
	text   string
}

type fileChange struct {
	path string
	kind string
	old  FileEntry
}

func runDiff(args []string) int {
	if len(args) > 1 {
		fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", args[1])
		fmt.Println(diffUsage)
		return 1
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty diff failed: %v\n", err)
		return 1
	}

	if cfg.LatestID == 0 {
		fmt.Println("No snapshots yet. Run drafty snap -m \"message\" to create one.")
		return 0
	}

	manifest, err := loadSnapshotManifest(cfg.LatestID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty diff failed: %v\n", err)
		return 1
	}

	current, err := hashWorkingTree()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty diff failed: %v\n", err)
		return 1
	}

	added, modified, deleted := diffTrees(manifestHashes(manifest), current)
	changes := collectChanges(manifest, added, modified, deleted)

	selected := ""
	if len(args) == 1 {
		selected = pathKey(filepath.ToSlash(filepath.Clean(args[0])))
	}

	shown := 0
	for _, change := range changes {
		if selected != "" && pathKey(change.path) != selected {
			continue
		}
		if err := printFileDiff(change, cfg.LatestID); err != nil {
			fmt.Fprintf(os.Stderr, "drafty diff failed: %v\n", err)
			return 1
		}
		shown++
	}

	if shown > 0 {
		return 0
	}

	if selected == "" {
		fmt.Printf("No changes since snapshot #%d.\n", cfg.LatestID)
		return 0
	}

	if !pathTracked(manifest, current, selected) {
		fmt.Fprintf(os.Stderr, "%s is not tracked (not in the working tree or snapshot #%d)\n", args[0], cfg.LatestID)
		return 1
	}

	fmt.Printf("No changes to %s since snapshot #%d.\n", filepath.ToSlash(filepath.Clean(args[0])), cfg.LatestID)
	return 0
}

func collectChanges(manifest Snapshot, added, modified, deleted []string) []fileChange {
	oldByKey := make(map[string]FileEntry, len(manifest.Files))
	for _, file := range manifest.Files {
		oldByKey[pathKey(file.Path)] = file
	}

	changes := make([]fileChange, 0, len(added)+len(modified)+len(deleted))
	for _, path := range added {
		changes = append(changes, fileChange{path: path, kind: "added"})
	}
	for _, path := range modified {
		changes = append(changes, fileChange{path: path, kind: "modified", old: oldByKey[pathKey(path)]})
	}
	for _, path := range deleted {
		changes = append(changes, fileChange{path: path, kind: "deleted", old: oldByKey[pathKey(path)]})
	}

	sort.Slice(changes, func(i, j int) bool {
		return changes[i].path < changes[j].path
	})
	return changes
}

func pathTracked(manifest Snapshot, current map[string]fileHash, key string) bool {
	if _, ok := current[key]; ok {
		return true
	}
	for _, file := range manifest.Files {
		if pathKey(file.Path) == key {
			return true
		}
	}
	return false
}

func printFileDiff(change fileChange, snapshotID int) error {
	oldData, err := oldFileData(change)
	if err != nil {
		return err
	}
	newData, err := newFileData(change)
	if err != nil {
		return err
	}

	printDiffHeader(change, snapshotID)

	if isBinary(oldData) || isBinary(newData) {
		fmt.Printf("Binary file %s %s\n", change.path, change.kind)
		return nil
	}

	changes, ok := computeLineChanges(string(oldData), string(newData))
	if !ok {
		fmt.Println("  (file too large to diff line by line)")
		return nil
	}
	if len(changes) == 0 {
		fmt.Println("  (no line changes: differs only in line endings or a trailing newline)")
		return nil
	}

	for _, change := range changes {
		fmt.Printf("%c %4d  %s\n", change.sign, change.number, change.text)
	}
	return nil
}

func printDiffHeader(change fileChange, snapshotID int) {
	switch change.kind {
	case "added":
		fmt.Printf("diff --drafty %s (new file)\n", change.path)
	case "deleted":
		fmt.Printf("diff --drafty %s (deleted)\n", change.path)
	default:
		fmt.Printf("diff --drafty %s (snapshot #%d -> working tree)\n", change.path, snapshotID)
	}
}

func oldFileData(change fileChange) ([]byte, error) {
	if change.kind == "added" {
		return nil, nil
	}
	data, err := os.ReadFile(objectPath(change.old.Hash))
	if err != nil {
		return nil, fmt.Errorf("missing object for %s: %w", change.path, err)
	}
	return data, nil
}

func newFileData(change fileChange) ([]byte, error) {
	if change.kind == "deleted" {
		return nil, nil
	}
	return os.ReadFile(filepath.FromSlash(change.path))
}

func isBinary(data []byte) bool {
	if len(data) == 0 {
		return false
	}

	sample := data
	if len(sample) > binarySniffBytes {
		sample = sample[:binarySniffBytes]
	}

	if bytes.IndexByte(sample, 0) >= 0 {
		return true
	}

	kind := http.DetectContentType(sample)
	return !strings.HasPrefix(kind, "text/") && !strings.Contains(kind, "json") && !strings.Contains(kind, "xml")
}

func computeLineChanges(oldText, newText string) ([]lineChange, bool) {
	return diffLineSlices(splitLines(oldText), splitLines(newText))
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}

	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	return lines
}

func diffLineSlices(oldLines, newLines []string) ([]lineChange, bool) {
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}

	suffix := 0
	for suffix < len(oldLines)-prefix && suffix < len(newLines)-prefix &&
		oldLines[len(oldLines)-1-suffix] == newLines[len(newLines)-1-suffix] {
		suffix++
	}

	oldMid := oldLines[prefix : len(oldLines)-suffix]
	newMid := newLines[prefix : len(newLines)-suffix]

	rows, cols := len(oldMid), len(newMid)
	if (rows+1)*(cols+1) > maxDiffCells {
		return nil, false
	}

	width := cols + 1
	table := make([]int32, (rows+1)*width)
	for i := rows - 1; i >= 0; i-- {
		for j := cols - 1; j >= 0; j-- {
			if oldMid[i] == newMid[j] {
				table[i*width+j] = table[(i+1)*width+j+1] + 1
			} else if table[(i+1)*width+j] >= table[i*width+j+1] {
				table[i*width+j] = table[(i+1)*width+j]
			} else {
				table[i*width+j] = table[i*width+j+1]
			}
		}
	}

	changes := make([]lineChange, 0, rows+cols)
	i, j := 0, 0
	for i < rows && j < cols {
		if oldMid[i] == newMid[j] {
			i++
			j++
			continue
		}
		if table[(i+1)*width+j] >= table[i*width+j+1] {
			changes = append(changes, lineChange{sign: '-', number: prefix + i + 1, text: oldMid[i]})
			i++
		} else {
			changes = append(changes, lineChange{sign: '+', number: prefix + j + 1, text: newMid[j]})
			j++
		}
	}
	for ; i < rows; i++ {
		changes = append(changes, lineChange{sign: '-', number: prefix + i + 1, text: oldMid[i]})
	}
	for ; j < cols; j++ {
		changes = append(changes, lineChange{sign: '+', number: prefix + j + 1, text: newMid[j]})
	}

	return changes, true
}
