package main

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const diffUsage = "Usage: drafty diff [file] | drafty diff <id> | drafty diff <id1> <id2>"
const binarySniffBytes = 512
const maxDiffCells = 4000000

const (
	colorRed   = "\033[31m"
	colorGreen = "\033[32m"
	colorReset = "\033[0m"
)

type lineChange struct {
	sign   byte
	number int
	text   string
}

type fileChange struct {
	path string
	kind string
}

type diffEndpoint struct {
	snapshot int
	hashes   map[string]fileHash
	files    map[string]FileEntry
}

func runDiff(args []string) int {
	noColor, positional, err := parseDiffArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Println(diffUsage)
		return 1
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty diff failed: %v\n", err)
		return 1
	}

	color := !noColor && colorAllowed()

	if len(positional) == 2 {
		return runSnapshotPairDiff(positional[0], positional[1], cfg, color)
	}

	beforeID := cfg.LatestID
	selected := ""
	selectedLabel := ""

	if len(positional) == 1 {
		if id, ok := parseSnapshotID(positional[0]); ok {
			beforeID = id
		} else {
			selectedLabel = filepath.ToSlash(filepath.Clean(positional[0]))
			selected = pathKey(selectedLabel)
		}
	}

	if beforeID == 0 {
		fmt.Println("No snapshots yet. Run drafty snap -m \"message\" to create one.")
		return 0
	}

	if !snapshotManifestExists(beforeID) {
		fmt.Fprintf(os.Stderr, "Snapshot #%d does not exist (latest is #%d)\n", beforeID, cfg.LatestID)
		return 1
	}

	before, err := snapshotEndpoint(beforeID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty diff failed: %v\n", err)
		return 1
	}

	after, err := workingEndpoint()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty diff failed: %v\n", err)
		return 1
	}

	return showDiff(before, after, selected, selectedLabel, color)
}

func runSnapshotPairDiff(first, second string, cfg Config, color bool) int {
	firstID, ok := parseSnapshotID(first)
	if !ok {
		fmt.Fprintf(os.Stderr, "invalid snapshot id %q: it must be a whole number\n", first)
		fmt.Println(diffUsage)
		return 1
	}

	secondID, ok := parseSnapshotID(second)
	if !ok {
		fmt.Fprintf(os.Stderr, "invalid snapshot id %q: it must be a whole number\n", second)
		fmt.Println(diffUsage)
		return 1
	}

	for _, id := range []int{firstID, secondID} {
		if !snapshotManifestExists(id) {
			fmt.Fprintf(os.Stderr, "Snapshot #%d does not exist (latest is #%d)\n", id, cfg.LatestID)
			return 1
		}
	}

	before, err := snapshotEndpoint(firstID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty diff failed: %v\n", err)
		return 1
	}

	after, err := snapshotEndpoint(secondID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty diff failed: %v\n", err)
		return 1
	}

	return showDiff(before, after, "", "", color)
}

func parseDiffArgs(args []string) (bool, []string, error) {
	noColor := false
	positional := make([]string, 0, len(args))

	for _, arg := range args {
		switch arg {
		case "--no-color", "--no-colour":
			noColor = true
		case "--color", "--colour":
			noColor = false
		case "--":
			continue
		default:
			if strings.HasPrefix(arg, "-") && arg != "-" {
				return false, nil, fmt.Errorf("unknown option: %s", arg)
			}
			positional = append(positional, arg)
		}
	}

	if len(positional) > 2 {
		return false, nil, fmt.Errorf("unexpected argument: %s", positional[2])
	}

	return noColor, positional, nil
}

func parseSnapshotID(arg string) (int, bool) {
	id, err := strconv.Atoi(arg)
	if err != nil || id < 1 {
		return 0, false
	}
	return id, true
}

func workingEndpoint() (diffEndpoint, error) {
	hashes, err := hashWorkingTree()
	if err != nil {
		return diffEndpoint{}, err
	}

	files := make(map[string]FileEntry, len(hashes))
	for key, entry := range hashes {
		files[key] = FileEntry{Path: entry.path, Hash: entry.hash}
	}

	return diffEndpoint{hashes: hashes, files: files}, nil
}

func snapshotEndpoint(id int) (diffEndpoint, error) {
	manifest, err := loadSnapshotManifest(id)
	if err != nil {
		return diffEndpoint{}, fmt.Errorf("snapshot #%d not found", id)
	}

	files := make(map[string]FileEntry, len(manifest.Files))
	for _, file := range manifest.Files {
		files[pathKey(file.Path)] = file
	}

	return diffEndpoint{
		snapshot: id,
		hashes:   manifestHashes(manifest),
		files:    files,
	}, nil
}

func (endpoint diffEndpoint) describe() string {
	if endpoint.snapshot > 0 {
		return fmt.Sprintf("snapshot #%d", endpoint.snapshot)
	}
	return "working tree"
}

func (endpoint diffEndpoint) read(key string) ([]byte, error) {
	file, ok := endpoint.files[key]
	if !ok {
		return nil, nil
	}

	if endpoint.snapshot > 0 {
		data, err := os.ReadFile(objectPath(file.Hash))
		if err != nil {
			return nil, fmt.Errorf("missing object for %s: %w", file.Path, err)
		}
		return data, nil
	}

	return os.ReadFile(filepath.FromSlash(file.Path))
}

func showDiff(before, after diffEndpoint, selected, selectedLabel string, color bool) int {
	added, modified, deleted := diffTrees(before.hashes, after.hashes)
	changes := collectChanges(added, modified, deleted)

	shown := 0
	for _, change := range changes {
		if selected != "" && pathKey(change.path) != selected {
			continue
		}
		if err := printFileDiff(change, before, after, color); err != nil {
			fmt.Fprintf(os.Stderr, "drafty diff failed: %v\n", err)
			return 1
		}
		shown++
	}

	if shown > 0 {
		return 0
	}

	if selected == "" {
		fmt.Printf("No changes between %s and %s.\n", before.describe(), after.describe())
		return 0
	}

	if !pathTracked(before, after, selected) {
		fmt.Fprintf(os.Stderr, "%s is not tracked in %s or %s\n", selectedLabel, before.describe(), after.describe())
		return 1
	}

	fmt.Printf("No changes to %s between %s and %s.\n", selectedLabel, before.describe(), after.describe())
	return 0
}

func collectChanges(added, modified, deleted []string) []fileChange {
	changes := make([]fileChange, 0, len(added)+len(modified)+len(deleted))
	for _, path := range added {
		changes = append(changes, fileChange{path: path, kind: "added"})
	}
	for _, path := range modified {
		changes = append(changes, fileChange{path: path, kind: "modified"})
	}
	for _, path := range deleted {
		changes = append(changes, fileChange{path: path, kind: "deleted"})
	}

	sort.Slice(changes, func(i, j int) bool {
		return changes[i].path < changes[j].path
	})
	return changes
}

func pathTracked(before, after diffEndpoint, key string) bool {
	if _, ok := before.hashes[key]; ok {
		return true
	}
	_, ok := after.hashes[key]
	return ok
}

func printFileDiff(change fileChange, before, after diffEndpoint, color bool) error {
	key := pathKey(change.path)

	oldData, err := before.read(key)
	if err != nil {
		return err
	}
	newData, err := after.read(key)
	if err != nil {
		return err
	}

	printDiffHeader(change, before, after)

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

	for _, line := range changes {
		printLineChange(line, color)
	}
	return nil
}

func printDiffHeader(change fileChange, before, after diffEndpoint) {
	switch change.kind {
	case "added":
		fmt.Printf("diff --drafty %s (new in %s)\n", change.path, after.describe())
	case "deleted":
		fmt.Printf("diff --drafty %s (removed in %s)\n", change.path, after.describe())
	default:
		fmt.Printf("diff --drafty %s (%s -> %s)\n", change.path, before.describe(), after.describe())
	}
}

func printLineChange(line lineChange, color bool) {
	if !color {
		fmt.Printf("%c %4d  %s\n", line.sign, line.number, line.text)
		return
	}

	tint := colorRed
	if line.sign == '+' {
		tint = colorGreen
	}
	fmt.Printf("%s%c %4d  %s%s\n", tint, line.sign, line.number, line.text, colorReset)
}

func colorAllowed() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}

	info, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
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
