package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSelectiveSnapshotMergesLatestManifest(t *testing.T) {
	newSandbox(t)

	if code := runInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	writeTestFile(t, "main.go", "package main\n\nvar value = 1\n")
	writeTestFile(t, "docs/a.txt", "a1\n")
	writeTestFile(t, "docs/b.txt", "b1\n")
	writeTestFile(t, "docs/skip.log", "ignored\n")
	writeTestFile(t, "other.txt", "other1\n")

	code, out := captureOutput(t, func() int {
		return runRepoCommand("snap", []string{"-m", "base"})
	})
	if code != 0 {
		t.Fatalf("initial snapshot exited with code %d: %s", code, out)
	}

	baseHashes := snapshotFileHashes(t, 1)
	if len(baseHashes) != 4 {
		t.Fatalf("initial snapshot tracked %d files, want 4", len(baseHashes))
	}

	writeTestFile(t, "main.go", "package main\n\nvar value = 2\n")
	writeTestFile(t, "docs/a.txt", "a2\n")
	writeTestFile(t, "docs/new.txt", "new\n")
	writeTestFile(t, "other.txt", "other2\n")
	if err := os.Remove(filepath.FromSlash("docs/b.txt")); err != nil {
		t.Fatalf("removing tracked file: %v", err)
	}

	code, out = captureOutput(t, func() int {
		return runRepoCommand("snap", []string{"main.go", "docs/", "-m", "partial"})
	})
	if code != 0 {
		t.Fatalf("selective snapshot exited with code %d: %s", code, out)
	}

	got := snapshotFileHashes(t, 2)
	want := map[string]string{
		"main.go":      sha256Hex([]byte("package main\n\nvar value = 2\n")),
		"docs/a.txt":   sha256Hex([]byte("a2\n")),
		"docs/new.txt": sha256Hex([]byte("new\n")),
		"other.txt":    baseHashes["other.txt"],
	}
	if len(got) != len(want) {
		t.Fatalf("selective snapshot tracked %d files, want %d: %v", len(got), len(want), got)
	}
	for path, hash := range want {
		if got[path] != hash {
			t.Fatalf("selective snapshot hash for %s = %q, want %q", path, got[path], hash)
		}
	}
	if _, ok := got["docs/b.txt"]; ok {
		t.Fatal("selective snapshot kept the deleted docs/b.txt")
	}
	if _, ok := got["docs/skip.log"]; ok {
		t.Fatal("selective snapshot included an ignored file")
	}
}

func TestSelectiveSnapshotFirstCommitAndDeletion(t *testing.T) {
	newSandbox(t)

	if code := runInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	writeTestFile(t, "a.txt", "a\n")
	writeTestFile(t, "b.txt", "b\n")

	code, out := captureOutput(t, func() int {
		return runRepoCommand("snap", []string{"-m", "first", "a.txt"})
	})
	if code != 0 {
		t.Fatalf("first selective snapshot exited with code %d: %s", code, out)
	}
	if got := snapshotFileHashes(t, 1); len(got) != 1 || got["a.txt"] != sha256Hex([]byte("a\n")) {
		t.Fatalf("first selective snapshot has unexpected files: %v", got)
	}

	code, out = captureOutput(t, func() int {
		return runRepoCommand("snap", []string{"b.txt", "-m", "second"})
	})
	if code != 0 {
		t.Fatalf("second selective snapshot exited with code %d: %s", code, out)
	}
	second := snapshotFileHashes(t, 2)
	if len(second) != 2 {
		t.Fatalf("second selective snapshot tracked %d files, want 2", len(second))
	}
	if second["a.txt"] != sha256Hex([]byte("a\n")) || second["b.txt"] != sha256Hex([]byte("b\n")) {
		t.Fatalf("second selective snapshot has unexpected hashes: %v", second)
	}

	if err := os.Remove(filepath.FromSlash("a.txt")); err != nil {
		t.Fatalf("removing a.txt: %v", err)
	}
	code, out = captureOutput(t, func() int {
		return runRepoCommand("snap", []string{"-m", "third", "a.txt"})
	})
	if code != 0 {
		t.Fatalf("deletion snapshot exited with code %d: %s", code, out)
	}
	third := snapshotFileHashes(t, 3)
	if len(third) != 1 || third["b.txt"] != sha256Hex([]byte("b\n")) {
		t.Fatalf("deletion snapshot has unexpected files: %v", third)
	}
}

func TestSelectiveSnapshotRejectsInvalidPaths(t *testing.T) {
	newSandbox(t)

	if code := runInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}
	writeTestFile(t, "tracked.txt", "tracked\n")
	writeTestFile(t, "skip.log", "ignored\n")
	writeTestFile(t, "node_modules/pkg.js", "ignored\n")

	if code := runSnap([]string{"-m", "base"}); code != 0 {
		t.Fatalf("initial snapshot exited with code %d", code)
	}

	tests := []struct {
		name string
		args []string
	}{
		{name: "outside repository", args: []string{"../outside.txt", "-m", "bad"}},
		{name: "ignored file", args: []string{"skip.log", "-m", "bad"}},
		{name: "ignored directory", args: []string{"node_modules/", "-m", "bad"}},
		{name: "file in ignored directory", args: []string{"node_modules/pkg.js", "-m", "bad"}},
		{name: "missing path", args: []string{"missing.txt", "-m", "bad"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if code := runSnap(test.args); code == 0 {
				t.Fatalf("drafty snap accepted invalid path arguments: %v", test.args)
			}
			cfg, err := loadConfig()
			if err != nil {
				t.Fatalf("reading config: %v", err)
			}
			if cfg.LatestID != 1 {
				t.Fatalf("invalid selective snapshot advanced latest_id to %d", cfg.LatestID)
			}
			if _, err := os.Stat(snapshotPath(2)); !os.IsNotExist(err) {
				t.Fatalf("invalid selective snapshot wrote snapshot #2")
			}
		})
	}
}

func TestSelectiveSnapshotRemovesDeletedDirectory(t *testing.T) {
	newSandbox(t)

	if code := runInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}
	writeTestFile(t, "docs/a.txt", "a\n")
	writeTestFile(t, "docs/sub/b.txt", "b\n")
	writeTestFile(t, "keep.txt", "keep\n")

	if code := runSnap([]string{"-m", "base"}); code != 0 {
		t.Fatalf("initial snapshot exited with code %d", code)
	}
	if err := os.RemoveAll(filepath.FromSlash("docs")); err != nil {
		t.Fatalf("removing docs directory: %v", err)
	}
	if code := runSnap([]string{"docs", "-m", "remove docs"}); code != 0 {
		t.Fatalf("directory deletion snapshot exited with code %d", code)
	}

	got := snapshotFileHashes(t, 2)
	if len(got) != 1 || got["keep.txt"] != sha256Hex([]byte("keep\n")) {
		t.Fatalf("directory deletion snapshot has unexpected files: %v", got)
	}
}

func TestSelectiveSnapshotAcceptsAbsolutePathInsideRepo(t *testing.T) {
	newSandbox(t)

	if code := runInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}
	writeTestFile(t, "a.txt", "a\n")
	writeTestFile(t, "b.txt", "b\n")

	root, err := os.Getwd()
	if err != nil {
		t.Fatalf("reading working directory: %v", err)
	}
	code, out := captureOutput(t, func() int {
		return runRepoCommand("snap", []string{filepath.Join(root, "a.txt"), "-m", "absolute"})
	})
	if code != 0 {
		t.Fatalf("absolute path snapshot exited with code %d: %s", code, out)
	}

	got := snapshotFileHashes(t, 1)
	if len(got) != 1 || got["a.txt"] != sha256Hex([]byte("a\n")) {
		t.Fatalf("absolute path snapshot has unexpected files: %v", got)
	}
}

func TestSelectiveSnapshotRequiresChangesUnlessForced(t *testing.T) {
	newSandbox(t)

	if code := runInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}
	writeTestFile(t, "a.txt", "a\n")

	if code := runSnap([]string{"a.txt", "-m", "first"}); code != 0 {
		t.Fatalf("first snapshot exited with code %d", code)
	}
	if code := runSnap([]string{"a.txt", "-m", "unchanged"}); code != 1 {
		t.Fatalf("unchanged selective snapshot exited with code %d, want 1", code)
	}
	if code := runSnap([]string{"a.txt", "-m", "forced", "--force"}); code != 0 {
		t.Fatalf("forced selective snapshot exited with code %d", code)
	}

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("reading config: %v", err)
	}
	if cfg.LatestID != 2 {
		t.Fatalf("latest_id = %d, want 2", cfg.LatestID)
	}
}

func snapshotFileHashes(t *testing.T, id int) map[string]string {
	t.Helper()

	manifest, err := loadSnapshotManifest(id)
	if err != nil {
		t.Fatalf("reading snapshot #%d: %v", id, err)
	}
	hashes := make(map[string]string, len(manifest.Files))
	for _, file := range manifest.Files {
		hashes[file.Path] = file.Hash
	}
	return hashes
}
