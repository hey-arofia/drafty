package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		name string
		a    string
		b    string
		want int
	}{
		{name: "equal versions", a: "v1.0.0", b: "1.0.0", want: 0},
		{name: "newer patch", a: "v1.0.1", b: "v1.0.0", want: 1},
		{name: "older minor", a: "v1.0.0", b: "v1.1.0", want: -1},
		{name: "numeric segments", a: "v1.10.0", b: "v1.9.0", want: 1},
		{name: "missing patch", a: "v1.1", b: "v1.1.0", want: 0},
		{name: "older prerelease", a: "v1.1.0-beta", b: "v1.1.0", want: -1},
		{name: "newer than prerelease", a: "v1.1.0", b: "v1.1.0-beta", want: 1},
		{name: "prerelease order", a: "v1.1.0-beta.2", b: "v1.1.0-beta.10", want: -1},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := compareVersions(test.a, test.b); got != test.want {
				t.Fatalf("compareVersions(%q, %q) = %d, want %d", test.a, test.b, got, test.want)
			}
			if got := isNewerVersion(test.a, test.b); got != (test.want > 0) {
				t.Fatalf("isNewerVersion(%q, %q) = %v, want %v", test.a, test.b, got, test.want > 0)
			}
		})
	}
}

func TestParseChecksumsAndVerify(t *testing.T) {
	archive := []byte("release archive contents")
	archiveName := "drafty-windows-amd64.zip"
	other := []byte("another archive")
	checksumData := []byte(
		strings.ToUpper(sha256Hex(archive)) + "  " + archiveName + "\r\n" +
			sha256Hex(other) + " *nested/other.zip\n" +
			"not a checksum line\n",
	)

	sums, err := parseChecksums(checksumData)
	if err != nil {
		t.Fatalf("parseChecksums returned an error: %v", err)
	}
	expected, ok := checksumForAsset(sums, archiveName)
	if !ok {
		t.Fatalf("no checksum found for %s", archiveName)
	}
	if expected != sha256Hex(archive) {
		t.Fatalf("parsed checksum = %q, want %q", expected, sha256Hex(archive))
	}
	nested, ok := checksumForAsset(sums, "nested/other.zip")
	if !ok || nested != sha256Hex(other) {
		t.Fatalf("nested checksum = %q (found %v), want %q", nested, ok, sha256Hex(other))
	}
	if err := verifyChecksum(archive, expected); err != nil {
		t.Fatalf("verifyChecksum rejected the matching archive: %v", err)
	}
	if err := verifyChecksum(other, expected); err == nil {
		t.Fatal("verifyChecksum accepted a mismatched archive")
	}
	if _, err := parseChecksums([]byte("no valid entries here")); err == nil {
		t.Fatal("parseChecksums accepted a file without checksums")
	}
}

func TestChecksumDownloadVerificationWithMockServer(t *testing.T) {
	archiveName := "drafty-linux-amd64.tar.gz"
	archive := []byte("downloaded archive bytes")
	checksums := []byte(sha256Hex(archive) + "  " + archiveName + "\n")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "drafty" {
			t.Errorf("request to %s used User-Agent %q", r.URL.Path, r.Header.Get("User-Agent"))
		}
		switch r.URL.Path {
		case "/archive":
			w.Write(archive)
		case "/checksums.txt":
			w.Write(checksums)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	downloaded, err := download(server.Client(), server.URL+"/archive")
	if err != nil {
		t.Fatalf("downloading archive: %v", err)
	}
	checksumData, err := download(server.Client(), server.URL+"/checksums.txt")
	if err != nil {
		t.Fatalf("downloading checksums: %v", err)
	}
	sums, err := parseChecksums(checksumData)
	if err != nil {
		t.Fatalf("parsing checksums: %v", err)
	}
	expected, ok := checksumForAsset(sums, archiveName)
	if !ok {
		t.Fatalf("missing checksum for %s", archiveName)
	}
	if err := verifyChecksum(downloaded, expected); err != nil {
		t.Fatalf("verifying downloaded archive: %v", err)
	}
}

func TestRunUpdateCheckWithMockServer(t *testing.T) {
	tests := []struct {
		name     string
		tag      string
		wantText string
	}{
		{name: "up to date", tag: version, wantText: "up to date"},
		{name: "update available", tag: "v99.0.0", wantText: "Update available: v99.0.0"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("User-Agent") != "drafty" {
					t.Errorf("release request used User-Agent %q", r.Header.Get("User-Agent"))
				}
				if r.URL.Path != "/release" {
					t.Errorf("unexpected request to %s", r.URL.Path)
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"tag_name":%q,"assets":[]}`, test.tag)
			}))
			defer server.Close()

			original := updateAPIURL
			updateAPIURL = server.URL + "/release"
			t.Cleanup(func() {
				updateAPIURL = original
			})

			code, out := captureOutput(t, func() int {
				return runUpdate([]string{"--check"})
			})
			if code != 0 {
				t.Fatalf("runUpdate --check exited with code %d: %s", code, out)
			}
			if !strings.Contains(out, test.wantText) {
				t.Fatalf("runUpdate --check output %q does not contain %q", out, test.wantText)
			}
		})
	}
}

func TestPlatformAssetName(t *testing.T) {
	tests := []struct {
		goos   string
		goarch string
		want   string
	}{
		{goos: "windows", goarch: "amd64", want: "drafty-windows-amd64.zip"},
		{goos: "darwin", goarch: "arm64", want: "drafty-macos-arm64.tar.gz"},
		{goos: "darwin", goarch: "amd64", want: "drafty-macos-amd64.tar.gz"},
		{goos: "linux", goarch: "amd64", want: "drafty-linux-amd64.tar.gz"},
	}

	for _, test := range tests {
		got, err := platformAssetName(test.goos, test.goarch)
		if err != nil {
			t.Fatalf("platformAssetName(%s, %s): %v", test.goos, test.goarch, err)
		}
		if got != test.want {
			t.Fatalf("platformAssetName(%s, %s) = %q, want %q", test.goos, test.goarch, got, test.want)
		}
	}
	if _, err := platformAssetName("plan9", "arm"); err == nil {
		t.Fatal("platformAssetName accepted an unsupported platform")
	}
}

func TestExtractZipBinary(t *testing.T) {
	want := []byte("zip executable")
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)

	text, err := writer.Create("notes.txt")
	if err != nil {
		t.Fatalf("creating text entry: %v", err)
	}
	if _, err := text.Write([]byte("ignore me")); err != nil {
		t.Fatalf("writing text entry: %v", err)
	}
	binary, err := writer.Create("drafty-windows-amd64.exe")
	if err != nil {
		t.Fatalf("creating binary entry: %v", err)
	}
	if _, err := binary.Write(want); err != nil {
		t.Fatalf("writing binary entry: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("closing zip writer: %v", err)
	}

	got, err := extractBinary(archive.Bytes(), "drafty-windows-amd64.zip")
	if err != nil {
		t.Fatalf("extractBinary returned an error: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("extracted binary %q, want %q", got, want)
	}
}

func TestExtractTarGzBinary(t *testing.T) {
	want := []byte("tar executable")
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	writer := tar.NewWriter(gz)

	if err := writer.WriteHeader(&tar.Header{Name: "notes.txt", Mode: 0o644, Size: 4, Typeflag: tar.TypeReg}); err != nil {
		t.Fatalf("writing text header: %v", err)
	}
	if _, err := writer.Write([]byte("skip")); err != nil {
		t.Fatalf("writing text entry: %v", err)
	}
	if err := writer.WriteHeader(&tar.Header{Name: "drafty-macos-arm64", Mode: 0o755, Size: int64(len(want)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatalf("writing binary header: %v", err)
	}
	if _, err := writer.Write(want); err != nil {
		t.Fatalf("writing binary entry: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("closing tar writer: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("closing gzip writer: %v", err)
	}

	got, err := extractBinary(archive.Bytes(), "drafty-macos-arm64.tar.gz")
	if err != nil {
		t.Fatalf("extractBinary returned an error: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("extracted binary %q, want %q", got, want)
	}
}

func TestReplaceExecutableWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows executable replacement")
	}

	dir := t.TempDir()
	exe := filepath.Join(dir, "drafty.exe")
	backup := exe + ".old"
	if err := os.WriteFile(exe, []byte("old binary"), 0o755); err != nil {
		t.Fatalf("writing old executable: %v", err)
	}
	if err := os.WriteFile(backup, []byte("stale backup"), 0o644); err != nil {
		t.Fatalf("writing stale backup: %v", err)
	}

	want := []byte("new binary")
	if err := replaceExecutableWindows(exe, want); err != nil {
		t.Fatalf("replaceExecutableWindows returned an error: %v", err)
	}

	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatalf("reading new executable: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("new executable %q, want %q", got, want)
	}
	saved, err := os.ReadFile(backup)
	if err != nil {
		t.Fatalf("reading executable backup: %v", err)
	}
	if string(saved) != "old binary" {
		t.Fatalf("backup executable %q, want %q", saved, "old binary")
	}
}

func TestReplaceExecutableUnix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix executable replacement")
	}

	dir := t.TempDir()
	exe := filepath.Join(dir, "drafty")
	if err := os.WriteFile(exe, []byte("old binary"), 0o755); err != nil {
		t.Fatalf("writing old executable: %v", err)
	}

	want := []byte("new binary")
	if err := replaceExecutableUnix(exe, want); err != nil {
		t.Fatalf("replaceExecutableUnix returned an error: %v", err)
	}

	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatalf("reading new executable: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("new executable %q, want %q", got, want)
	}
	info, err := os.Stat(exe)
	if err != nil {
		t.Fatalf("reading new executable permissions: %v", err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("new executable permissions %o, want 755", info.Mode().Perm())
	}
}
