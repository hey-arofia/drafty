package vcs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const timelineSuffix = ".json"

func timelinesPath() string {
	return filepath.Join(draftyDir, timelinesIn)
}

func timelinePath(name string) string {
	return filepath.Join(timelinesPath(), name+timelineSuffix)
}

func legacyHistoryPath() string {
	return filepath.Join(draftyDir, "history.json")
}

func currentTimelineName(cfg Config) string {
	if strings.TrimSpace(cfg.CurrentTimeline) == "" {
		return "main"
	}
	return cfg.CurrentTimeline
}

func CurrentTimeline() (string, error) {
	root, err := FindRepoRoot()
	if err != nil {
		return "", err
	}
	return CurrentTimelineAt(root)
}

func CurrentTimelineAt(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, draftyDir, "config.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "main", nil
		}
		return "", fmt.Errorf("reading config.json: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return "", fmt.Errorf("reading config.json: %w", err)
	}
	return currentTimelineName(cfg), nil
}

func validTimelineName(name string) error {
	if name == "" || strings.TrimSpace(name) == "" {
		return errors.New("timeline name cannot be blank")
	}
	if strings.TrimSpace(name) != name {
		return fmt.Errorf("timeline name cannot start or end with whitespace: %q", name)
	}
	if name == "." || name == ".." {
		return fmt.Errorf("invalid timeline name: %q", name)
	}
	if strings.ContainsAny(name, `/\:<>"|?*`) {
		return fmt.Errorf("timeline name contains an invalid character: %q", name)
	}
	for _, char := range name {
		if char < 0x20 || char == 0x7f {
			return fmt.Errorf("timeline name contains an invalid character: %q", name)
		}
	}
	return nil
}

func timelineExists(name string) bool {
	info, err := os.Stat(timelinePath(name))
	return err == nil && !info.IsDir()
}

func listTimelines() ([]string, error) {
	entries, err := os.ReadDir(timelinesPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), timelineSuffix) {
			continue
		}
		names = append(names, strings.TrimSuffix(entry.Name(), timelineSuffix))
	}
	sort.Strings(names)
	return names, nil
}

func loadTimelineHistory(name string) ([]Snapshot, error) {
	var history []Snapshot
	data, err := os.ReadFile(timelinePath(name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("timeline %q does not exist", name)
		}
		return nil, err
	}
	if err := json.Unmarshal(data, &history); err != nil {
		return nil, fmt.Errorf("reading timeline %q: %w", name, err)
	}
	if history == nil {
		history = []Snapshot{}
	}
	return history, nil
}

func saveTimelineHistory(name string, history []Snapshot) error {
	if err := validTimelineName(name); err != nil {
		return err
	}
	if history == nil {
		history = []Snapshot{}
	}
	if err := os.MkdirAll(timelinesPath(), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(history, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(timelinePath(name), append(data, '\n'))
}

func latestSnapshotID(history []Snapshot) int {
	latest := 0
	for _, entry := range history {
		if entry.ID > latest {
			latest = entry.ID
		}
	}
	return latest
}

func ensureTimelineStorage() error {
	if err := os.MkdirAll(timelinesPath(), 0o755); err != nil {
		return err
	}

	legacy := legacyHistoryPath()
	data, err := os.ReadFile(legacy)
	switch {
	case err == nil:
		var history []Snapshot
		if err := json.Unmarshal(data, &history); err != nil {
			return fmt.Errorf("reading history.json: %w", err)
		}
		if !timelineExists("main") {
			if err := saveTimelineHistory("main", history); err != nil {
				return err
			}
		}
		if err := os.Remove(legacy); err != nil {
			return err
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return err
	}

	if !timelineExists("main") {
		if err := saveTimelineHistory("main", nil); err != nil {
			return err
		}
	}

	return ensureCurrentTimelineConfig()
}

func ensureCurrentTimelineConfig() error {
	data, err := os.ReadFile(configPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("reading config.json: %w", err)
	}
	if value, ok := raw["current_timeline"]; ok {
		var name string
		if err := json.Unmarshal(value, &name); err != nil {
			return fmt.Errorf("reading config.json: %w", err)
		}
		if strings.TrimSpace(name) != "" {
			return nil
		}
	}

	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	cfg.CurrentTimeline = currentTimelineName(cfg)
	return saveConfig(cfg)
}

func nextSnapshotID() (int, error) {
	next := 0

	names, err := listTimelines()
	if err != nil {
		return 0, err
	}
	for _, name := range names {
		history, err := loadTimelineHistory(name)
		if err != nil {
			return 0, err
		}
		if latest := latestSnapshotID(history); latest > next {
			next = latest
		}
	}

	entries, err := os.ReadDir(filepath.Join(draftyDir, snapshotsIn))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), timelineSuffix) {
			continue
		}
		id, err := strconv.Atoi(strings.TrimSuffix(entry.Name(), timelineSuffix))
		if err == nil && id > next {
			next = id
		}
	}

	return next + 1, nil
}

func snapshotReferencedByOtherTimeline(id int, current string) (bool, error) {
	names, err := listTimelines()
	if err != nil {
		return false, err
	}
	for _, name := range names {
		if name == current {
			continue
		}
		history, err := loadTimelineHistory(name)
		if err != nil {
			return false, err
		}
		for _, entry := range history {
			if entry.ID == id {
				return true, nil
			}
		}
	}
	return false, nil
}

func timelineHasChanges(cfg Config) (bool, error) {
	if cfg.LatestID == 0 {
		files, err := scanWorkspace(".")
		if err != nil {
			return false, err
		}
		return len(files) > 0, nil
	}
	return hasChanges(cfg.LatestID)
}

func runSplit(args []string) int {
	if len(args) != 1 {
		if len(args) > 0 {
			fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", args[0])
		}
		fmt.Println("Usage: drafty split <name>")
		return 1
	}

	name := args[0]
	if err := validTimelineName(name); err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Println("Usage: drafty split <name>")
		return 1
	}

	if err := ensureTimelineStorage(); err != nil {
		fmt.Fprintf(os.Stderr, "drafty split failed: %v\n", err)
		return 1
	}
	if timelineExists(name) {
		fmt.Fprintf(os.Stderr, "timeline %q already exists\n", name)
		return 1
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty split failed: %v\n", err)
		return 1
	}
	if cfg.LatestID == 0 {
		fmt.Fprintln(os.Stderr, "No snapshots yet. Run drafty snap -m \"message\" before splitting.")
		return 1
	}

	current := currentTimelineName(cfg)
	history, err := loadTimelineHistory(current)
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty split failed: %v\n", err)
		return 1
	}
	if latestSnapshotID(history) == 0 {
		fmt.Fprintln(os.Stderr, "No snapshots yet. Run drafty snap -m \"message\" before splitting.")
		return 1
	}
	if err := saveTimelineHistory(name, history); err != nil {
		fmt.Fprintf(os.Stderr, "drafty split failed: %v\n", err)
		return 1
	}

	previous := cfg
	cfg.CurrentTimeline = name
	cfg.LatestID = latestSnapshotID(history)
	if err := saveConfig(cfg); err != nil {
		os.Remove(timelinePath(name))
		saveConfig(previous)
		fmt.Fprintf(os.Stderr, "drafty split failed: %v\n", err)
		return 1
	}

	fmt.Printf("Split timeline %q from %q at snapshot #%d.\n", name, current, cfg.LatestID)
	return 0
}

func runSwitch(args []string) int {
	if len(args) != 1 {
		if len(args) > 0 {
			fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", args[0])
		}
		fmt.Println("Usage: drafty switch <name>")
		return 1
	}

	name := args[0]
	if err := validTimelineName(name); err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Println("Usage: drafty switch <name>")
		return 1
	}

	if err := ensureTimelineStorage(); err != nil {
		fmt.Fprintf(os.Stderr, "drafty switch failed: %v\n", err)
		return 1
	}
	if !timelineExists(name) {
		fmt.Fprintf(os.Stderr, "timeline %q does not exist\n", name)
		return 1
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty switch failed: %v\n", err)
		return 1
	}

	current := currentTimelineName(cfg)
	if name == current {
		fmt.Printf("Already on timeline %q.\n", current)
		return 0
	}

	changed, err := timelineHasChanges(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty switch failed: %v\n", err)
		return 1
	}
	if changed {
		entry, err := createSnapshot(fmt.Sprintf("auto: before drafty switch to %s", name), true)
		if err != nil {
			fmt.Fprintf(os.Stderr, "drafty switch failed: %v\n", err)
			return 1
		}
		fmt.Printf("Safety snapshot #%d saved.\n", entry.ID)
		cfg, err = loadConfig()
		if err != nil {
			fmt.Fprintf(os.Stderr, "drafty switch failed: %v\n", err)
			return 1
		}
	}

	targetHistory, err := loadTimelineHistory(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty switch failed: %v\n", err)
		return 1
	}
	targetLatest := latestSnapshotID(targetHistory)

	if targetLatest > 0 {
		if err := restoreSnapshot(targetLatest); err != nil {
			fmt.Fprintf(os.Stderr, "drafty switch failed: %v\n", err)
			return 1
		}
	}

	cfg.CurrentTimeline = name
	cfg.LatestID = targetLatest
	if err := saveConfig(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "drafty switch failed: %v\n", err)
		return 1
	}

	if targetLatest > 0 {
		fmt.Printf("Switched to timeline %q (snapshot #%d).\n", name, targetLatest)
	} else {
		fmt.Printf("Switched to timeline %q (no snapshots).\n", name)
	}
	return 0
}

func runTimelines(args []string) int {
	if len(args) > 0 {
		fmt.Fprintf(os.Stderr, "unexpected argument: %s\n", args[0])
		fmt.Println("Usage: drafty timelines")
		return 1
	}

	if err := ensureTimelineStorage(); err != nil {
		fmt.Fprintf(os.Stderr, "drafty timelines failed: %v\n", err)
		return 1
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty timelines failed: %v\n", err)
		return 1
	}

	names, err := listTimelines()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty timelines failed: %v\n", err)
		return 1
	}
	if len(names) == 0 {
		fmt.Println("No timelines yet.")
		return 0
	}

	active := currentTimelineName(cfg)
	fmt.Println("Timelines:")
	for _, name := range names {
		marker := " "
		if name == active {
			marker = "*"
		}
		fmt.Printf("%s %s\n", marker, name)
	}
	return 0
}
