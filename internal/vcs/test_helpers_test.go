package vcs

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func newSandbox(t *testing.T) {
	t.Helper()

	dir, err := os.MkdirTemp("", "drafty-sandbox-")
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
