package vcs

import (
	"fmt"
	"os"
	"path/filepath"
)

const draftyIgnoreDefaults = `.drafty/
.breeze.key
.git/
*.exe
Thumbs.db
Desktop.ini
~$*
.DS_Store
.AppleDouble
.LSOverride
._*
.Spotlight-V100/
.Trashes/
*~
*.swp
*.swo
*.bak
*.tmp
*.log
node_modules/
`

func RunInit() int {
	if root, err := FindRepoRoot(); err == nil {
		fmt.Printf("drafty repository already exists at %s, nothing to do.\n", root)
		return 0
	}

	if err := createRepo(); err != nil {
		fmt.Fprintf(os.Stderr, "drafty init failed: %v\n", err)
		return 1
	}

	fmt.Println("Initialized empty drafty repository in .drafty/")
	return 0
}

func createRepo() error {
	if err := os.MkdirAll(filepath.Join(draftyDir, "snapshots"), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(draftyDir, timelinesIn), 0o755); err != nil {
		return err
	}

	files := []struct {
		name    string
		content string
	}{
		{"config.json", "{\n  \"latest_id\": 0,\n  \"current_timeline\": \"main\"\n}\n"},
		{filepath.Join(timelinesIn, "main.json"), "[]\n"},
		{".draftignore", draftyIgnoreDefaults},
	}

	for _, file := range files {
		path := filepath.Join(draftyDir, file.name)
		if err := os.WriteFile(path, []byte(file.content), 0o644); err != nil {
			os.RemoveAll(draftyDir)
			return err
		}
	}

	return nil
}
