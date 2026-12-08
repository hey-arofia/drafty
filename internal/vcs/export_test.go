package vcs

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type zipEntry struct {
	content string
	mode    os.FileMode
}

func TestExportSnapshotZip(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	writeTestFile(t, "a.txt", "alpha\n")
	writeTestFile(t, "docs/b.txt", "beta\n")
	writeTestFile(t, "skip.log", "ignored\n")
	if code := runSnap([]string{"-m", "first"}); code != 0 {
		t.Fatalf("first snapshot exited with code %d", code)
	}

	writeTestFile(t, "a.txt", "gamma\n")
	if code := runSnap([]string{"-m", "second"}); code != 0 {
		t.Fatalf("second snapshot exited with code %d", code)
	}

	code, out := captureOutput(t, func() int {
		return RunRepoCommand("export", []string{"release.zip"})
	})
	if code != 0 {
		t.Fatalf("export exited with code %d: %s", code, out)
	}
	if !strings.Contains(out, "Exported snapshot #2 to release.zip (2 files).") {
		t.Fatalf("unexpected export output %q", out)
	}

	entries := readZipEntries(t, "release.zip")
	if len(entries) != 2 {
		t.Fatalf("archive has %d entries, want 2: %v", len(entries), entries)
	}
	if entries["a.txt"].content != "gamma\n" {
		t.Fatalf("a.txt content = %q, want gamma", entries["a.txt"].content)
	}
	if entries["docs/b.txt"].content != "beta\n" {
		t.Fatalf("docs/b.txt content = %q, want beta", entries["docs/b.txt"].content)
	}
	for _, name := range []string{".drafty/config.json", "skip.log", "docs/skip.log"} {
		if _, ok := entries[name]; ok {
			t.Fatalf("archive unexpectedly contains %s", name)
		}
	}

	manifest, err := loadSnapshotManifest(2)
	if err != nil {
		t.Fatalf("reading snapshot manifest: %v", err)
	}
	for _, file := range manifest.Files {
		wantMode := os.FileMode(file.Mode).Perm()
		if entries[file.Path].mode.Perm() != wantMode {
			t.Fatalf("archive mode for %s = %v, want %v", file.Path, entries[file.Path].mode.Perm(), wantMode)
		}
	}
	if got := readTestFile(t, "a.txt"); got != "gamma\n" {
		t.Fatalf("export changed the working tree: a.txt = %q", got)
	}
}

func TestExportExplicitSnapshotAndNestedOutput(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	writeTestFile(t, "a.txt", "alpha\n")
	if code := runSnap([]string{"-m", "first"}); code != 0 {
		t.Fatalf("first snapshot exited with code %d", code)
	}
	writeTestFile(t, "a.txt", "gamma\n")
	if code := runSnap([]string{"-m", "second"}); code != 0 {
		t.Fatalf("second snapshot exited with code %d", code)
	}

	output := filepath.Join("exports", "snapshot-1.zip")
	code, out := captureOutput(t, func() int {
		return RunRepoCommand("export", []string{"1", output})
	})
	if code != 0 {
		t.Fatalf("export exited with code %d: %s", code, out)
	}

	entries := readZipEntries(t, output)
	if entries["a.txt"].content != "alpha\n" {
		t.Fatalf("explicit export content = %q, want alpha", entries["a.txt"].content)
	}
}

func TestExportRejectsInvalidRequests(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	if code := RunRepoCommand("export", []string{"release.zip"}); code == 0 {
		t.Fatal("export succeeded without any snapshots")
	}

	writeTestFile(t, "a.txt", "alpha\n")
	if code := runSnap([]string{"-m", "first"}); code != 0 {
		t.Fatalf("snapshot exited with code %d", code)
	}

	tests := [][]string{
		{},
		{"99", "missing.zip"},
		{"0", "missing.zip"},
		{"not-a-number", "missing.zip"},
		{"1", "  "},
	}
	for _, args := range tests {
		if code := RunRepoCommand("export", args); code == 0 {
			t.Fatalf("export accepted invalid arguments: %v", args)
		}
	}
}

func readZipEntries(t *testing.T, path string) map[string]zipEntry {
	t.Helper()

	reader, err := zip.OpenReader(filepath.FromSlash(path))
	if err != nil {
		t.Fatalf("opening archive %s: %v", path, err)
	}
	defer reader.Close()

	entries := make(map[string]zipEntry, len(reader.File))
	for _, file := range reader.File {
		src, err := file.Open()
		if err != nil {
			t.Fatalf("opening archive entry %s: %v", file.Name, err)
		}
		data, err := io.ReadAll(src)
		src.Close()
		if err != nil {
			t.Fatalf("reading archive entry %s: %v", file.Name, err)
		}
		entries[file.Name] = zipEntry{content: string(data), mode: file.Mode()}
	}
	return entries
}
