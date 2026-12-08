package vcs

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	Version           = "v1.3.0"
	updateRepo        = "hey-arofia/drafty"
	updateUserAgent   = "drafty"
	checksumAssetName = "checksums.txt"
	maxDownloadSize   = 256 << 20
)

var updateAPIURL = "https://api.github.com/repos/" + updateRepo + "/releases/latest"

type releaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type releaseInfo struct {
	TagName string         `json:"tag_name"`
	Assets  []releaseAsset `json:"assets"`
}

func RunUpdate(args []string) int {
	checkOnly := false
	for _, arg := range args {
		switch arg {
		case "--check":
			checkOnly = true
		case "-h", "--help":
			fmt.Println("Usage: drafty update [--check]")
			return 0
		default:
			fmt.Fprintf(os.Stderr, "Unknown update option: %s\n", arg)
			return 2
		}
	}

	client := &http.Client{Timeout: 120 * time.Second}
	release, err := fetchRelease(client, updateAPIURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if strings.TrimSpace(release.TagName) == "" {
		fmt.Fprintln(os.Stderr, "Release information is missing a version tag.")
		return 1
	}

	if !isNewerVersion(release.TagName, Version) {
		fmt.Printf("drafty %s is up to date.\n", Version)
		return 0
	}

	if checkOnly {
		fmt.Printf("Update available: %s (current %s).\n", release.TagName, Version)
		return 0
	}

	archiveName, err := platformAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	archiveAsset, err := findAsset(release, archiveName)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	checksumAsset, err := findAsset(release, checksumAssetName)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	fmt.Printf("Downloading drafty %s...\n", release.TagName)
	archive, err := download(client, archiveAsset.BrowserDownloadURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Downloading %s: %v\n", archiveName, err)
		return 1
	}
	checksumData, err := download(client, checksumAsset.BrowserDownloadURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Downloading %s: %v\n", checksumAssetName, err)
		return 1
	}

	checksums, err := parseChecksums(checksumData)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	expected, ok := checksumForAsset(checksums, archiveName)
	if !ok {
		fmt.Fprintf(os.Stderr, "No checksum found for %s.\n", archiveName)
		return 1
	}
	if err := verifyChecksum(archive, expected); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	binary, err := extractBinary(archive, archiveName)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := installBinary(binary); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	fmt.Printf("Updated drafty to %s.\n", release.TagName)
	return 0
}

func fetchRelease(client *http.Client, url string) (releaseInfo, error) {
	var release releaseInfo
	resp, err := doGet(client, url)
	if err != nil {
		return release, fmt.Errorf("checking for updates: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return release, fmt.Errorf("checking for updates: GitHub returned %s", resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		return release, fmt.Errorf("reading release information: %w", err)
	}
	return release, nil
}

func doGet(client *http.Client, url string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", updateUserAgent)
	req.Header.Set("Accept", "application/vnd.github+json")
	if client == nil {
		client = http.DefaultClient
	}
	return client.Do(req)
}

func download(client *http.Client, url string) ([]byte, error) {
	resp, err := doGet(client, url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("server returned %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownloadSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDownloadSize {
		return nil, fmt.Errorf("download exceeds %d bytes", maxDownloadSize)
	}
	return data, nil
}

func platformAssetName(goos, goarch string) (string, error) {
	switch goos + "/" + goarch {
	case "windows/amd64":
		return "drafty-windows-amd64.zip", nil
	case "darwin/arm64":
		return "drafty-macos-arm64.tar.gz", nil
	case "darwin/amd64":
		return "drafty-macos-amd64.tar.gz", nil
	case "linux/amd64":
		return "drafty-linux-amd64.tar.gz", nil
	default:
		return "", fmt.Errorf("unsupported platform: %s/%s", goos, goarch)
	}
}

func findAsset(release releaseInfo, name string) (releaseAsset, error) {
	for _, asset := range release.Assets {
		if asset.Name == name {
			if asset.BrowserDownloadURL == "" {
				return releaseAsset{}, fmt.Errorf("release asset %s has no download URL.", name)
			}
			return asset, nil
		}
	}
	return releaseAsset{}, fmt.Errorf("release %s is missing %s.", release.TagName, name)
}

func parseChecksums(data []byte) (map[string]string, error) {
	sums := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(fields[0])
		if len(sum) != sha256.Size*2 {
			continue
		}
		if _, err := hex.DecodeString(sum); err != nil {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		name = filepath.ToSlash(name)
		if name == "" {
			continue
		}
		sums[name] = sum
		sums[filepath.Base(name)] = sum
	}
	if len(sums) == 0 {
		return nil, errors.New("checksums file does not contain any valid SHA-256 entries.")
	}
	return sums, nil
}

func checksumForAsset(sums map[string]string, name string) (string, bool) {
	name = filepath.ToSlash(name)
	if sum, ok := sums[name]; ok {
		return sum, true
	}
	sum, ok := sums[filepath.Base(name)]
	return sum, ok
}

func verifyChecksum(data []byte, expected string) error {
	actual := sha256Hex(data)
	if !strings.EqualFold(actual, strings.TrimSpace(expected)) {
		return fmt.Errorf("checksum mismatch: expected %s, got %s.", expected, actual)
	}
	return nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func extractBinary(archive []byte, archiveName string) ([]byte, error) {
	name := strings.ToLower(archiveName)
	switch {
	case strings.HasSuffix(name, ".zip"):
		return extractZipBinary(archive)
	case strings.HasSuffix(name, ".tar.gz"), strings.HasSuffix(name, ".tgz"):
		return extractTarGzBinary(archive)
	default:
		return nil, fmt.Errorf("unsupported archive format: %s", archiveName)
	}
}

func isDraftyBinary(name string) bool {
	base := strings.ToLower(filepath.Base(filepath.ToSlash(name)))
	if !strings.HasPrefix(base, "drafty") {
		return false
	}
	if strings.HasSuffix(base, ".txt") || strings.HasSuffix(base, ".old") || strings.HasSuffix(base, ".tmp") {
		return false
	}
	return true
}

func readLimited(reader io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, maxDownloadSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDownloadSize {
		return nil, fmt.Errorf("executable exceeds %d bytes", maxDownloadSize)
	}
	return data, nil
}

func extractZipBinary(data []byte) ([]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("opening zip archive: %w", err)
	}
	for _, file := range reader.File {
		if file.FileInfo().IsDir() || !isDraftyBinary(file.Name) {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			return nil, fmt.Errorf("reading %s from zip archive: %w", file.Name, err)
		}
		binary, readErr := readLimited(rc)
		closeErr := rc.Close()
		if readErr != nil {
			return nil, readErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		return binary, nil
	}
	return nil, errors.New("zip archive does not contain a drafty executable.")
}

func extractTarGzBinary(data []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("opening tar.gz archive: %w", err)
	}
	defer gz.Close()

	reader := tar.NewReader(gz)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("reading tar archive: %w", err)
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			continue
		}
		if !isDraftyBinary(header.Name) {
			continue
		}
		return readLimited(reader)
	}
	return nil, errors.New("tar.gz archive does not contain a drafty executable.")
}

func installBinary(data []byte) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locating drafty executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return replaceExecutable(exe, data, runtime.GOOS)
}

func replaceExecutable(exe string, data []byte, goos string) error {
	if goos == "windows" {
		return replaceExecutableWindows(exe, data)
	}
	return replaceExecutableUnix(exe, data)
}

func replaceExecutableWindows(exe string, data []byte) error {
	backup := exe + ".old"
	if err := os.Remove(backup); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("removing previous update backup: %w", err)
	}
	if err := os.Rename(exe, backup); err != nil {
		return fmt.Errorf("moving current executable aside: %w", err)
	}
	if err := os.WriteFile(exe, data, 0o755); err != nil {
		if restoreErr := os.Rename(backup, exe); restoreErr != nil {
			return fmt.Errorf("writing new executable: %w (restoring previous executable: %v)", err, restoreErr)
		}
		return fmt.Errorf("writing new executable: %w", err)
	}
	return nil
}

func replaceExecutableUnix(exe string, data []byte) error {
	dir := filepath.Dir(exe)
	tmp, err := os.CreateTemp(dir, ".drafty-update-*")
	if err != nil {
		return fmt.Errorf("creating temporary executable: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			tmp.Close()
			os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("writing temporary executable: %w", err)
	}
	if err := tmp.Chmod(0o755); err != nil {
		return fmt.Errorf("setting executable permissions: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("flushing temporary executable: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing temporary executable: %w", err)
	}
	if err := os.Rename(tmpName, exe); err != nil {
		return fmt.Errorf("replacing executable: %w", err)
	}
	cleanup = false
	return nil
}

func CleanupOldBinary() {
	if runtime.GOOS != "windows" {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	dir := filepath.Dir(exe)
	base := filepath.Base(exe)
	entries, err := os.ReadDir(dir)
	if err != nil {
		os.Remove(exe + ".old")
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, base) && strings.HasSuffix(name, ".old") {
			os.Remove(filepath.Join(dir, name))
		}
	}
}

func normalizeVersion(value string) string {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "v")
	value = strings.TrimPrefix(value, "V")
	return value
}

func compareVersions(a, b string) int {
	a = normalizeVersion(a)
	b = normalizeVersion(b)
	if a == b {
		return 0
	}

	aCore, aPre := splitVersion(a)
	bCore, bPre := splitVersion(b)
	parts := len(aCore)
	if len(bCore) > parts {
		parts = len(bCore)
	}
	for i := 0; i < parts; i++ {
		var aPart, bPart string
		if i < len(aCore) {
			aPart = aCore[i]
		}
		if i < len(bCore) {
			bPart = bCore[i]
		}
		if cmp := compareVersionPart(aPart, bPart); cmp != 0 {
			return cmp
		}
	}
	return comparePrerelease(aPre, bPre)
}

func isNewerVersion(remote, local string) bool {
	return compareVersions(remote, local) > 0
}

func splitVersion(value string) ([]string, string) {
	if i := strings.IndexByte(value, '+'); i >= 0 {
		value = value[:i]
	}
	prerelease := ""
	if i := strings.IndexByte(value, '-'); i >= 0 {
		prerelease = value[i+1:]
		value = value[:i]
	}
	return strings.Split(value, "."), prerelease
}

func compareVersionPart(a, b string) int {
	if a == "" {
		a = "0"
	}
	if b == "" {
		b = "0"
	}
	aNumber, aErr := strconv.Atoi(a)
	bNumber, bErr := strconv.Atoi(b)
	if aErr == nil && bErr == nil {
		switch {
		case aNumber < bNumber:
			return -1
		case aNumber > bNumber:
			return 1
		default:
			return 0
		}
	}
	return strings.Compare(a, b)
}

func comparePrerelease(a, b string) int {
	if a == b {
		return 0
	}
	if a == "" {
		return 1
	}
	if b == "" {
		return -1
	}

	aParts := strings.Split(a, ".")
	bParts := strings.Split(b, ".")
	parts := len(aParts)
	if len(bParts) > parts {
		parts = len(bParts)
	}
	for i := 0; i < parts; i++ {
		if i >= len(aParts) {
			return -1
		}
		if i >= len(bParts) {
			return 1
		}
		aPart := aParts[i]
		bPart := bParts[i]
		aNumber, aErr := strconv.Atoi(aPart)
		bNumber, bErr := strconv.Atoi(bPart)
		switch {
		case aErr == nil && bErr == nil:
			if aNumber < bNumber {
				return -1
			}
			if aNumber > bNumber {
				return 1
			}
		case aErr == nil:
			return -1
		case bErr == nil:
			return 1
		default:
			if cmp := strings.Compare(aPart, bPart); cmp != 0 {
				return cmp
			}
		}
	}
	return 0
}
