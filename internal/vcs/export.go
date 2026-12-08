package vcs

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const exportUsage = "Usage: drafty export [<id>] <output.zip>"

func runExport(args []string) int {
	id, output, err := parseExportArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Println(exportUsage)
		return 1
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty export failed: %v\n", err)
		return 1
	}

	if id == 0 {
		id = cfg.LatestID
	}
	if id < 1 {
		fmt.Fprintln(os.Stderr, "No snapshots yet. Run drafty snap -m \"message\" to create one.")
		return 1
	}
	if !snapshotManifestExists(id) {
		fmt.Fprintf(os.Stderr, "Snapshot #%d does not exist (latest is #%d)\n", id, cfg.LatestID)
		return 1
	}

	manifest, err := loadSnapshotManifest(id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "drafty export failed: %v\n", err)
		return 1
	}

	if err := writeSnapshotArchive(manifest, output); err != nil {
		fmt.Fprintf(os.Stderr, "drafty export failed: %v\n", err)
		return 1
	}

	fmt.Printf("Exported snapshot #%d to %s (%d files).\n", id, output, len(manifest.Files))
	return 0
}

func parseExportArgs(args []string) (int, string, error) {
	switch len(args) {
	case 1:
		if strings.TrimSpace(args[0]) == "" {
			return 0, "", errors.New("output path cannot be blank")
		}
		return 0, args[0], nil
	case 2:
		id, err := strconv.Atoi(args[0])
		if err != nil {
			return 0, "", fmt.Errorf("invalid snapshot id %q: it must be a whole number", args[0])
		}
		if id < 1 {
			return 0, "", fmt.Errorf("invalid snapshot id %d: it must be 1 or greater", id)
		}
		if strings.TrimSpace(args[1]) == "" {
			return 0, "", errors.New("output path cannot be blank")
		}
		return id, args[1], nil
	default:
		return 0, "", errors.New("expected a snapshot id and output path")
	}
}

func writeSnapshotArchive(manifest Snapshot, output string) error {
	if dir := filepath.Dir(output); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	out, err := os.Create(output)
	if err != nil {
		return err
	}
	success := false
	defer func() {
		if !success {
			out.Close()
			os.Remove(output)
		}
	}()

	writer := zip.NewWriter(out)
	for _, file := range manifest.Files {
		if err := writeSnapshotZipEntry(writer, file); err != nil {
			writer.Close()
			return err
		}
	}
	if err := writer.Close(); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	success = true
	return nil
}

func writeSnapshotZipEntry(writer *zip.Writer, file FileEntry) error {
	src, err := os.Open(objectPath(file.Hash))
	if err != nil {
		return fmt.Errorf("missing object for %s: %w", file.Path, err)
	}
	defer src.Close()

	mode := os.FileMode(file.Mode).Perm()
	if mode == 0 {
		mode = 0o644
	}

	header := &zip.FileHeader{
		Name:   filepath.ToSlash(file.Path),
		Method: zip.Deflate,
	}
	header.SetMode(mode)

	dest, err := writer.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = io.Copy(dest, src)
	return err
}
