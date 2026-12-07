package vcs

import (
	"reflect"
	"strings"
	"testing"
)

func TestDraftyDefaultsIgnoreBreezeMasterKey(t *testing.T) {
	newSandbox(t)
	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	patterns, err := loadIgnorePatterns(".")
	if err != nil {
		t.Fatalf("loading default ignore patterns: %v", err)
	}
	if !matchesIgnore(".breeze.key", false, patterns) {
		t.Fatal("default ignore patterns do not exclude .breeze.key")
	}
}

func TestLoadIgnorePatternsKeepsNegations(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}
	writeTestFile(t, ".drafty/.draftignore", "*.log\n!important.log\n\n# comment\nnode_modules/\n")

	patterns, err := loadIgnorePatterns(".")
	if err != nil {
		t.Fatalf("loadIgnorePatterns returned an error: %v", err)
	}
	want := []string{"*.log", "!important.log", "node_modules/"}
	if !reflect.DeepEqual(patterns, want) {
		t.Fatalf("patterns = %v, want %v", patterns, want)
	}
}

func TestMatchesIgnoreNegations(t *testing.T) {
	tests := []struct {
		name     string
		rel      string
		isDir    bool
		patterns []string
		want     bool
	}{
		{
			name:     "root wildcard ignore",
			rel:      "debug.log",
			patterns: []string{"*.log"},
			want:     true,
		},
		{
			name:     "root negated file",
			rel:      "important.log",
			patterns: []string{"*.log", "!important.log"},
			want:     false,
		},
		{
			name:     "nested negated file",
			rel:      "docs/important.log",
			patterns: []string{"*.log", "!important.log"},
			want:     false,
		},
		{
			name:     "nested still ignored",
			rel:      "docs/debug.log",
			patterns: []string{"*.log", "!important.log"},
			want:     true,
		},
		{
			name:     "nested path negation",
			rel:      "docs/important.log",
			patterns: []string{"*.log", "!docs/important.log"},
			want:     false,
		},
		{
			name:     "later rule wins",
			rel:      "important.log",
			patterns: []string{"!important.log", "*.log"},
			want:     true,
		},
		{
			name:     "ignored directory",
			rel:      "node_modules",
			isDir:    true,
			patterns: []string{"node_modules/"},
			want:     true,
		},
		{
			name:     "negated directory",
			rel:      "node_modules",
			isDir:    true,
			patterns: []string{"node_modules/", "!node_modules/"},
			want:     false,
		},
		{
			name:     "directory rule does not match files",
			rel:      "node_modules/keep.js",
			patterns: []string{"node_modules/"},
			want:     false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := matchesIgnore(test.rel, test.isDir, test.patterns); got != test.want {
				t.Fatalf("matchesIgnore(%q, %v, %v) = %v, want %v", test.rel, test.isDir, test.patterns, got, test.want)
			}
		})
	}
}

func TestScanWorkspaceHonorsNegations(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}
	writeTestFile(t, ".drafty/.draftignore", "*.log\n!important.log\n!docs/keep.log\nnode_modules/\n!node_modules/keep.js\n")
	writeTestFile(t, "important.log", "keep root\n")
	writeTestFile(t, "debug.log", "ignore root\n")
	writeTestFile(t, "docs/important.log", "keep nested\n")
	writeTestFile(t, "docs/keep.log", "keep nested path\n")
	writeTestFile(t, "docs/other.log", "ignore nested\n")
	writeTestFile(t, "node_modules/keep.js", "skip because parent is ignored\n")
	writeTestFile(t, "node_modules/other.js", "skip because parent is ignored\n")
	writeTestFile(t, "src/app.go", "keep\n")

	files, err := scanWorkspace(".")
	if err != nil {
		t.Fatalf("scanWorkspace returned an error: %v", err)
	}
	want := []string{"docs/important.log", "docs/keep.log", "important.log", "src/app.go"}
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("scanWorkspace files = %v, want %v", files, want)
	}
}

func TestScanWorkspaceAllowsDirectoryNegation(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}
	writeTestFile(t, ".drafty/.draftignore", "node_modules/\n!node_modules/\n")
	writeTestFile(t, "main.go", "package main\n")
	writeTestFile(t, "node_modules/keep.js", "keep\n")
	writeTestFile(t, "node_modules/nested/other.js", "keep nested\n")

	files, err := scanWorkspace(".")
	if err != nil {
		t.Fatalf("scanWorkspace returned an error: %v", err)
	}
	want := []string{"main.go", "node_modules/keep.js", "node_modules/nested/other.js"}
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("scanWorkspace files = %v, want %v", files, want)
	}
}

func TestSelectiveSnapshotAllowsNegatedFiles(t *testing.T) {
	newSandbox(t)

	if code := RunInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}
	writeTestFile(t, ".drafty/.draftignore", "*.log\n!important.log\n")
	writeTestFile(t, "important.log", "keep root\n")
	writeTestFile(t, "debug.log", "ignore root\n")
	writeTestFile(t, "docs/important.log", "keep nested\n")

	if code := runSnap([]string{"important.log", "docs/important.log", "-m", "logs"}); code != 0 {
		t.Fatalf("selective snapshot exited with code %d", code)
	}

	manifest, err := loadSnapshotManifest(1)
	if err != nil {
		t.Fatalf("reading snapshot #1: %v", err)
	}
	paths := make([]string, 0, len(manifest.Files))
	for _, file := range manifest.Files {
		paths = append(paths, file.Path)
	}
	want := []string{"docs/important.log", "important.log"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("selective snapshot paths = %v, want %v", paths, want)
	}
}
