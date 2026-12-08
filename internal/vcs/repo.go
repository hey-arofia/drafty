package vcs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

type Config struct {
	LatestID        int    `json:"latest_id"`
	CurrentTimeline string `json:"current_timeline"`
}

type FileEntry struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
	Mode int    `json:"mode"`
}

type Snapshot struct {
	ID        int         `json:"id"`
	Message   string      `json:"message"`
	Timestamp string      `json:"timestamp"`
	Files     []FileEntry `json:"files"`
}

const (
	draftyDir   = ".drafty"
	gitDir      = ".git"
	snapshotsIn = "snapshots"
	objectsIn   = "objects"
	timelinesIn = "timelines"
)

var ErrNoRepo = errors.New("no drafty repository found in this or any parent folder, run drafty init first")

func FindRepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for {
		info, err := os.Stat(filepath.Join(dir, draftyDir))
		if err == nil && info.IsDir() {
			return dir, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ErrNoRepo
		}
		dir = parent
	}
}

func EnterRepo() error {
	root, err := FindRepoRoot()
	if err != nil {
		return err
	}
	return os.Chdir(root)
}

func configPath() string {
	return filepath.Join(draftyDir, "config.json")
}

func snapshotPath(id int) string {
	return filepath.Join(draftyDir, snapshotsIn, fmt.Sprintf("%d.json", id))
}

func objectsPath() string {
	return filepath.Join(draftyDir, objectsIn)
}

func objectPath(hash string) string {
	return filepath.Join(objectsPath(), hash)
}

func loadSnapshotManifest(id int) (Snapshot, error) {
	var entry Snapshot
	data, err := os.ReadFile(snapshotPath(id))
	if err != nil {
		return entry, err
	}
	if err := json.Unmarshal(data, &entry); err != nil {
		return entry, fmt.Errorf("reading snapshot %d: %w", id, err)
	}
	return entry, nil
}

func saveSnapshotManifest(entry Snapshot) error {
	data, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(snapshotPath(entry.ID), append(data, '\n'))
}

func manifestHashes(entry Snapshot) map[string]fileHash {
	hashes := make(map[string]fileHash, len(entry.Files))
	for _, file := range entry.Files {
		hashes[pathKey(file.Path)] = fileHash{path: file.Path, hash: file.Hash}
	}
	return hashes
}

func storeObject(hash, rel string) error {
	dest := objectPath(hash)
	if info, err := os.Stat(dest); err == nil && info.Mode().IsRegular() {
		return nil
	}

	if err := os.MkdirAll(objectsPath(), 0o755); err != nil {
		return err
	}

	src, err := os.Open(filepath.FromSlash(rel))
	if err != nil {
		return err
	}
	defer src.Close()

	tmp, err := os.CreateTemp(objectsPath(), "object-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()

	if _, err := io.Copy(tmp, src); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

func loadConfig() (Config, error) {
	var cfg Config
	data, err := os.ReadFile(configPath())
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("reading config.json: %w", err)
	}
	if cfg.CurrentTimeline == "" {
		cfg.CurrentTimeline = "main"
	}
	return cfg, nil
}

func saveConfig(cfg Config) error {
	if cfg.CurrentTimeline == "" {
		cfg.CurrentTimeline = "main"
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(configPath(), append(data, '\n'))
}

func loadHistory() ([]Snapshot, error) {
	if err := ensureTimelineStorage(); err != nil {
		return nil, err
	}
	cfg, err := loadConfig()
	if err != nil {
		return nil, err
	}
	return loadTimelineHistory(currentTimelineName(cfg))
}

func saveHistory(history []Snapshot) error {
	if err := ensureTimelineStorage(); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	return saveTimelineHistory(currentTimelineName(cfg), history)
}

func writeFileAtomic(p string, data []byte) error {
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func loadIgnorePatterns(rootDir string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(rootDir, draftyDir, ".draftignore"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	var patterns []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, line)
	}
	return patterns, nil
}

func IsIgnoredPath(rootDir, relPath string) (bool, error) {
	if filepath.IsAbs(relPath) {
		return false, fmt.Errorf("path must be relative to repository root")
	}
	cleanPath := filepath.Clean(relPath)
	if cleanPath == ".." || strings.HasPrefix(cleanPath, ".."+string(filepath.Separator)) {
		return false, fmt.Errorf("path must be inside repository root")
	}
	patterns, err := loadIgnorePatterns(rootDir)
	if err != nil {
		return false, fmt.Errorf("loading drafty ignore rules: %w", err)
	}
	return matchesIgnore(cleanPath, false, patterns), nil
}

func pathKey(rel string) string {
	key := filepath.ToSlash(rel)
	if runtime.GOOS == "windows" {
		return strings.ToLower(key)
	}
	return key
}

func neverTracked(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == draftyDir || part == gitDir {
			return true
		}
		if runtime.GOOS == "windows" && (strings.EqualFold(part, draftyDir) || strings.EqualFold(part, gitDir)) {
			return true
		}
	}
	return false
}

func matchesIgnore(rel string, isDir bool, patterns []string) bool {
	rel = filepath.ToSlash(rel)
	base := path.Base(rel)
	ignored := false

	for _, rule := range patterns {
		negated := strings.HasPrefix(rule, "!")
		if negated {
			rule = strings.TrimPrefix(rule, "!")
		}

		dirOnly := strings.HasSuffix(rule, "/")
		rule = strings.TrimSuffix(rule, "/")
		if rule == "" || (dirOnly && !isDir) {
			continue
		}

		target := base
		if strings.Contains(rule, "/") {
			target = rel
		}
		if ok, err := path.Match(rule, target); err == nil && ok {
			ignored = !negated
		}
	}
	return ignored
}

func scanWorkspace(rootDir string) ([]string, error) {
	patterns, err := loadIgnorePatterns(rootDir)
	if err != nil {
		return nil, err
	}

	var files []string
	err = filepath.WalkDir(rootDir, func(p string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		rel, err := filepath.Rel(rootDir, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		rel = filepath.ToSlash(rel)

		if entry.IsDir() {
			if neverTracked(rel) || matchesIgnore(rel, true, patterns) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if neverTracked(rel) || matchesIgnore(rel, false, patterns) {
			return nil
		}

		files = append(files, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Strings(files)
	return files, nil
}
