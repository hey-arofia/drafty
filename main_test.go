package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitCreatesRepoAndWarnsOnSecondRun(t *testing.T) {
	newSandbox(t)

	if code := runInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	for _, path := range []string{".drafty/snapshots", ".drafty/config.json", ".drafty/history.json", ".drafty/.draftignore"} {
		if _, err := os.Stat(filepath.FromSlash(path)); err != nil {
			t.Fatalf("expected %s to exist: %v", path, err)
		}
	}

	code, out := captureOutput(t, runInit)
	if code != 0 {
		t.Fatalf("second drafty init exited with code %d", code)
	}
	if !strings.Contains(out, "already exists") {
		t.Fatalf("second drafty init did not warn about the existing repo, output was %q", out)
	}
}

func TestEndToEndSnapshotStatusRestore(t *testing.T) {
	newSandbox(t)

	if code := runInit(); code != 0 {
		t.Fatalf("drafty init exited with code %d", code)
	}

	original := map[string]string{
		"main.go":              "package main\n\nfunc main() {}\n",
		"pkg/sub/util.go":      "package sub\n\nfunc Util() {}\n",
		"pkg/sub/data.txt":     "important data\n",
		"pkg/other/notes.md":   "# notes\n",
		"skip.log":             "ignored by .draftignore\n",
		"docs/guide/intro.txt": "read me\n",
	}
	for rel, content := range original {
		writeTestFile(t, rel, content)
	}

	code, out := captureOutput(t, func() int {
		return runRepoCommand("snap", []string{"-m", "v1"})
	})
	if code != 0 {
		t.Fatalf("drafty snap v1 exited with code %d", code)
	}
	if !strings.Contains(out, "Snapshot 1 saved") {
		t.Fatalf("unexpected snap output %q", out)
	}

	expectedTracked := withoutIgnored(original)
	manifest, err := loadSnapshotManifest(1)
	if err != nil {
		t.Fatalf("reading snapshot #1 manifest: %v", err)
	}
	if len(manifest.Files) != len(expectedTracked) {
		t.Fatalf("snapshot #1 tracked %d files, want %d", len(manifest.Files), len(expectedTracked))
	}
	for _, file := range manifest.Files {
		if _, ok := expectedTracked[file.Path]; !ok {
			t.Fatalf("snapshot #1 tracked unexpected file %s", file.Path)
		}
		if file.Mode == 0 {
			t.Fatalf("snapshot #1 did not save a mode for %s", file.Path)
		}
		data, err := os.ReadFile(objectPath(file.Hash))
		if err != nil {
			t.Fatalf("missing object for %s: %v", file.Path, err)
		}
		if string(data) != expectedTracked[file.Path] {
			t.Fatalf("object %s has wrong content for %s", file.Hash, file.Path)
		}
	}

	writeTestFile(t, "main.go", "package main\n\nfunc main() { println(\"v2\") }\n")
	writeTestFile(t, "new.txt", "brand new\n")
	writeTestFile(t, "old/v2only.txt", "only in v2\n")
	writeTestFile(t, "another.log", "ignored again\n")
	if err := os.Remove(filepath.FromSlash("pkg/sub/data.txt")); err != nil {
		t.Fatalf("removing tracked file: %v", err)
	}

	code, out = captureOutput(t, func() int {
		return runRepoCommand("status", nil)
	})
	if code != 0 {
		t.Fatalf("drafty status exited with code %d", code)
	}
	for _, want := range []string{
		"Changes since snapshot #1:",
		"Added:\n  new.txt\n  old/v2only.txt",
		"Modified:\n  main.go",
		"Deleted:\n  pkg/sub/data.txt",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("status output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "another.log") || strings.Contains(out, "skip.log") {
		t.Fatalf("status reported ignored files:\n%s", out)
	}

	code, out = captureOutput(t, func() int {
		return runRepoCommand("go", []string{"1"})
	})
	if code != 0 {
		t.Fatalf("drafty go 1 exited with code %d: %s", code, out)
	}
	if !strings.Contains(out, "Restored snapshot #1.") {
		t.Fatalf("unexpected go output %q", out)
	}

	restored := readTestTree(t, ".")
	restored = withoutIgnored(withoutDrafty(restored))
	assertSameTree(t, "workspace after go 1", expectedTracked, restored)

	if _, err := os.Stat(filepath.FromSlash("old")); !os.IsNotExist(err) {
		t.Fatalf("empty directory old/ was left behind after restore")
	}
	if _, err := os.Stat(filepath.FromSlash(".drafty/snapshots/2.json")); err != nil {
		t.Fatalf("safety snapshot #2 was not written: %v", err)
	}

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("reading config: %v", err)
	}
	if cfg.LatestID != 2 {
		t.Fatalf("expected latest_id 2 after the safety snapshot, got %d", cfg.LatestID)
	}

	history, err := loadHistory()
	if err != nil {
		t.Fatalf("reading history: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("expected 2 history entries, got %d", len(history))
	}
	if history[0].Message != "v1" || history[1].Message != "auto: before drafty go #1" {
		t.Fatalf("unexpected history messages: %+v", history)
	}
	for _, entry := range history {
		for _, file := range entry.Files {
			if strings.Contains(file.Path, "\\") {
				t.Fatalf("history path %q is not slash separated", file.Path)
			}
			if file.Hash == "" {
				t.Fatalf("history entry for %s has no hash", file.Path)
			}
		}
	}
}

func newSandbox(t *testing.T) {
	t.Helper()

	dir, err := os.MkdirTemp(".", "drafty-sandbox-")
	if err != nil {
		t.Fatalf("creating sandbox: %v", err)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatalf("resolving sandbox path: %v", err)
	}
	t.Cleanup(func() {
		os.RemoveAll(abs)
	})
	t.Chdir(abs)
}

func writeTestFile(t *testing.T, rel, content string) {
	t.Helper()

	path := filepath.FromSlash(rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("creating folder for %s: %v", rel, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", rel, err)
	}
}

func readTestTree(t *testing.T, root string) map[string]string {
	t.Helper()

	tree := map[string]string{}
	err := filepath.WalkDir(root, func(p string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}

		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == ".drafty" || strings.HasPrefix(rel, ".drafty/") {
			return nil
		}

		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		tree[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", root, err)
	}
	return tree
}

func withoutIgnored(tree map[string]string) map[string]string {
	filtered := map[string]string{}
	for rel, content := range tree {
		if strings.HasSuffix(rel, ".log") {
			continue
		}
		filtered[rel] = content
	}
	return filtered
}

func withoutDrafty(tree map[string]string) map[string]string {
	filtered := map[string]string{}
	for rel, content := range tree {
		if rel == ".drafty" || strings.HasPrefix(rel, ".drafty/") {
			continue
		}
		filtered[rel] = content
	}
	return filtered
}

func assertSameTree(t *testing.T, label string, want, got map[string]string) {
	t.Helper()

	for rel, wantContent := range want {
		gotContent, ok := got[rel]
		if !ok {
			t.Fatalf("%s is missing %s", label, rel)
		}
		if gotContent != wantContent {
			t.Fatalf("%s has wrong content for %s: got %q want %q", label, rel, gotContent, wantContent)
		}
	}
	for rel := range got {
		if _, ok := want[rel]; !ok {
			t.Fatalf("%s contains ghost file %s", label, rel)
		}
	}
}

func captureOutput(t *testing.T, fn func() int) (int, string) {
	t.Helper()

	original := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("creating pipe: %v", err)
	}
	os.Stdout = writer

	code := fn()

	writer.Close()
	os.Stdout = original

	data, err := io.ReadAll(reader)
	reader.Close()
	if err != nil {
		t.Fatalf("reading captured output: %v", err)
	}
	return code, string(data)
}
