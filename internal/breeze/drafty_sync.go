package breeze

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"drafty/internal/vcs"
)

type workspaceContext struct {
	root          string
	configPaths   []string
	schemaPath    string
	workspaceName string
	gitRoot       string
	drafty        bool
}

type workspaceSelection struct {
	name     string
	explicit bool
}

func resolveWorkspace() (workspaceContext, error) {
	return resolveWorkspaceWith(workspaceSelection{})
}

func resolveWorkspaceWith(selection workspaceSelection) (workspaceContext, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return workspaceContext{}, fmt.Errorf("getting current directory: %w", err)
	}

	workspace := workspaceContext{root: cwd}
	draftyRoot, err := vcs.FindRepoRoot()
	if err == nil {
		workspace.root = draftyRoot
		workspace.drafty = true
	} else if !errors.Is(err, vcs.ErrNoRepo) {
		return workspaceContext{}, fmt.Errorf("detecting Drafty repository: %w", err)
	}

	gitRoot, hasGit, err := findGitRoot(cwd)
	if err != nil {
		return workspaceContext{}, err
	}
	if hasGit {
		if !workspace.drafty {
			workspace.root = gitRoot
			workspace.gitRoot = gitRoot
		} else if samePath(workspace.root, gitRoot) {
			workspace.gitRoot = gitRoot
		}
	} else if !workspace.drafty {
		workspace.root = findBreezeRoot(cwd)
	}

	if selection.explicit {
		workspace.workspaceName, err = validateWorkspaceName(selection.name)
		if err != nil {
			return workspaceContext{}, err
		}
	} else if name, exists := os.LookupEnv("BREEZE_WORKSPACE"); exists {
		workspace.workspaceName, err = validateWorkspaceName(name)
		if err != nil {
			return workspaceContext{}, err
		}
	} else if workspace.drafty {
		timeline, timelineErr := vcs.CurrentTimelineAt(workspace.root)
		if timelineErr != nil {
			return workspaceContext{}, fmt.Errorf("detecting active Drafty timeline: %w", timelineErr)
		}
		workspace.workspaceName = timeline
	} else if hasGit {
		gitBranch, branchErr := findGitBranch(gitRoot)
		if branchErr != nil {
			return workspaceContext{}, branchErr
		}
		workspace.workspaceName = normalizeBranchName(gitBranch)
	}

	workspace.schemaPath = filepath.Join(workspace.root, ".breeze.schema")
	workspace.configPaths = []string{filepath.Join(workspace.root, ".breeze")}
	if workspace.workspaceName != "" {
		workspace.configPaths = append(workspace.configPaths, filepath.Join(workspace.root, ".breeze."+workspace.workspaceName))
	}
	return workspace, nil
}

func findGitRoot(start string) (string, bool, error) {
	output, stderr, err := runGit(start, "rev-parse", "--show-toplevel")
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", false, nil
		}
		if isGitExitError(err) && strings.Contains(strings.ToLower(stderr), "not a git repository") {
			return "", false, nil
		}
		return "", false, fmt.Errorf("detecting Git repository: %w: %s", err, strings.TrimSpace(stderr))
	}
	root := strings.TrimSpace(string(output))
	if root == "" {
		return "", false, fmt.Errorf("Git returned an empty repository root")
	}
	return filepath.Clean(root), true, nil
}

func findGitBranch(root string) (string, error) {
	output, stderr, err := runGit(root, "branch", "--show-current")
	if err != nil {
		return "", fmt.Errorf("detecting Git branch: %w: %s", err, strings.TrimSpace(stderr))
	}
	return strings.TrimSpace(string(output)), nil
}

func runGit(root string, args ...string) ([]byte, string, error) {
	commandArgs := append([]string{"-C", root}, args...)
	command := exec.Command("git", commandArgs...)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	return output, stderr.String(), err
}

func isGitExitError(err error) bool {
	var exitError *exec.ExitError
	return errors.As(err, &exitError)
}

func samePath(left, right string) bool {
	leftAbs, leftErr := filepath.Abs(left)
	rightAbs, rightErr := filepath.Abs(right)
	if leftErr != nil || rightErr != nil {
		return filepath.Clean(left) == filepath.Clean(right)
	}
	if os.PathSeparator == '\\' {
		return strings.EqualFold(filepath.Clean(leftAbs), filepath.Clean(rightAbs))
	}
	return filepath.Clean(leftAbs) == filepath.Clean(rightAbs)
}

func findBreezeRoot(start string) string {
	for dir := filepath.Clean(start); ; dir = filepath.Dir(dir) {
		for _, name := range []string{".breeze", ".breeze.schema"} {
			if info, err := os.Stat(filepath.Join(dir, name)); err == nil && info.Mode().IsRegular() {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return start
		}
	}
}

func validateWorkspaceName(name string) (string, error) {
	if name == "" || name == "." || name == ".." {
		return "", fmt.Errorf("BREEZE_WORKSPACE must be a non-empty workspace name")
	}
	for _, char := range name {
		if !((char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '_' || char == '-' || char == '.') {
			return "", fmt.Errorf("BREEZE_WORKSPACE may contain only letters, numbers, dots, underscores, and hyphens")
		}
	}
	return name, nil
}

func normalizeBranchName(branch string) string {
	var result strings.Builder
	lastHyphen := false
	for _, char := range branch {
		if char == '/' || char == '\\' {
			if !lastHyphen {
				result.WriteByte('-')
			}
			lastHyphen = true
			continue
		}
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '_' || char == '-' || char == '.' {
			result.WriteRune(char)
			lastHyphen = char == '-'
			continue
		}
		if !lastHyphen {
			result.WriteByte('-')
		}
		lastHyphen = true
	}
	name := strings.Trim(result.String(), ".-")
	if name == "" || name == ".." {
		return ""
	}
	return name
}

func loadWorkspaceValues(workspace workspaceContext) (map[string]string, error) {
	values := make(map[string]string)
	for index, path := range workspace.configPaths {
		data, err := os.ReadFile(path)
		if err != nil {
			if index > 0 && errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("reading %s: %w", path, err)
		}
		parsed, err := Parse(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", path, err)
		}
		for key, value := range parsed {
			values[key] = value
		}
	}
	return values, nil
}

func loadWorkspaceConfig(workspace workspaceContext) (map[string]string, map[string]declaration, error) {
	values, err := loadWorkspaceValues(workspace)
	if err != nil {
		return nil, nil, err
	}
	schemaData, err := os.ReadFile(workspace.schemaPath)
	if err != nil {
		return nil, nil, fmt.Errorf("reading %s: %w", workspace.schemaPath, err)
	}
	declarations, err := parseSchema(bytes.NewReader(schemaData))
	if err != nil {
		return nil, nil, fmt.Errorf("parsing %s: %w", workspace.schemaPath, err)
	}
	return values, declarations, nil
}

func transformWorkspaceSecrets(workspace workspaceContext, encrypt bool) (int, error) {
	values, declarations, err := loadWorkspaceConfig(workspace)
	if err != nil {
		return 0, err
	}
	if err := validateValues(values, declarations); err != nil {
		return 0, fmt.Errorf("validating workspace configuration: %w", err)
	}
	configPaths, err := findConfigFiles(workspace.root)
	if err != nil {
		return 0, err
	}
	return transformSecretFiles(configPaths, workspace.root, declarations, encrypt)
}

func scanWorkspace(workspace workspaceContext) (int, error) {
	if workspace.gitRoot != "" {
		return scanGitIndex(workspace)
	}
	configPaths, err := findConfigFiles(workspace.root)
	if err != nil {
		return 0, err
	}
	if len(configPaths) == 0 {
		return 0, fmt.Errorf("no .breeze configuration files found in %s", workspace.root)
	}
	schemaData, err := os.ReadFile(workspace.schemaPath)
	if err != nil {
		return 0, fmt.Errorf("reading %s: %w", workspace.schemaPath, err)
	}
	declarations, err := parseSchema(bytes.NewReader(schemaData))
	if err != nil {
		return 0, fmt.Errorf("parsing %s: %w", workspace.schemaPath, err)
	}
	if workspace.drafty {
		keyPath := filepath.Join(workspace.root, masterKeyFile)
		if _, err := os.Stat(keyPath); err == nil {
			ignored, err := vcs.IsIgnoredPath(workspace.root, masterKeyFile)
			if err != nil {
				return 0, err
			}
			if !ignored {
				return 0, fmt.Errorf("%s is not excluded by .drafty/.draftignore", masterKeyFile)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return 0, fmt.Errorf("checking %s: %w", keyPath, err)
		}
	}
	for _, path := range configPaths {
		data, err := os.ReadFile(path)
		if err != nil {
			return 0, fmt.Errorf("reading %s: %w", path, err)
		}
		if err := scanConfigContent(filepath.Base(path), data, declarations); err != nil {
			return 0, err
		}
	}
	return len(configPaths), nil
}

func findConfigFiles(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("reading workspace directory %s: %w", root, err)
	}
	var paths []string
	for _, entry := range entries {
		if entry.IsDir() || !isBreezeConfigName(entry.Name()) {
			continue
		}
		paths = append(paths, filepath.Join(root, entry.Name()))
	}
	sort.Strings(paths)
	return paths, nil
}

func isBreezeConfigName(name string) bool {
	return name == ".breeze" || (strings.HasPrefix(name, ".breeze.") && name != ".breeze.schema" && name != masterKeyFile)
}

func scanGitIndex(workspace workspaceContext) (int, error) {
	keyFiles, stderr, err := runGit(workspace.gitRoot, "ls-files", "--cached", "-z", "--", masterKeyFile)
	if err != nil {
		return 0, fmt.Errorf("checking the Git index for %s: %w: %s", masterKeyFile, err, strings.TrimSpace(stderr))
	}
	if len(splitGitPaths(keyFiles)) > 0 {
		return 0, fmt.Errorf("%s is tracked in the Git index; remove the master key from Git", masterKeyFile)
	}

	output, stderr, err := runGit(workspace.gitRoot, "diff", "--cached", "--name-only", "-z")
	if err != nil {
		return 0, fmt.Errorf("reading staged files: %w: %s", err, strings.TrimSpace(stderr))
	}
	staged := splitGitPaths(output)
	configPaths := make([]string, 0)
	for _, path := range staged {
		if filepath.Dir(filepath.FromSlash(path)) == "." && isBreezeConfigName(filepath.Base(filepath.FromSlash(path))) {
			configPaths = append(configPaths, filepath.ToSlash(path))
		}
	}
	if len(configPaths) == 0 {
		return 0, nil
	}

	deletedOutput, stderr, err := runGit(workspace.gitRoot, "diff", "--cached", "--diff-filter=D", "--name-only", "-z")
	if err != nil {
		return 0, fmt.Errorf("checking staged deletions: %w: %s", err, strings.TrimSpace(stderr))
	}
	deleted := make(map[string]bool)
	for _, path := range splitGitPaths(deletedOutput) {
		deleted[filepath.ToSlash(path)] = true
	}
	activePaths := configPaths[:0]
	for _, path := range configPaths {
		if !deleted[path] {
			activePaths = append(activePaths, path)
		}
	}
	if len(activePaths) == 0 {
		return 0, nil
	}

	schemaPath := ".breeze.schema"
	if deleted[schemaPath] {
		return 0, fmt.Errorf("%s is staged for deletion; staged secret values cannot be classified", schemaPath)
	}
	schemaData, _, err := runGit(workspace.gitRoot, "show", ":"+schemaPath)
	if err != nil {
		schemaData, err = os.ReadFile(filepath.Join(workspace.root, schemaPath))
		if err != nil {
			return 0, fmt.Errorf("reading %s from the Git index or workspace: %w", schemaPath, err)
		}
	}
	declarations, err := parseSchema(bytes.NewReader(schemaData))
	if err != nil {
		return 0, fmt.Errorf("parsing staged %s: %w", schemaPath, err)
	}
	sort.Strings(activePaths)
	for _, path := range activePaths {
		data, stderr, err := runGit(workspace.gitRoot, "show", ":"+path)
		if err != nil {
			return 0, fmt.Errorf("reading staged %s: %w: %s", path, err, strings.TrimSpace(stderr))
		}
		if err := scanConfigContent(path, data, declarations); err != nil {
			return 0, err
		}
	}
	return len(activePaths), nil
}

func splitGitPaths(output []byte) []string {
	var paths []string
	for _, path := range strings.Split(string(output), "\x00") {
		if path != "" {
			paths = append(paths, path)
		}
	}
	return paths
}

func scanConfigContent(path string, data []byte, declarations map[string]declaration) error {
	values, err := Parse(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("parsing %s: %w", path, err)
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := values[key]
		if declarations[key].value.name != "secret" || value == "" || strings.HasPrefix(value, encryptedValueV1) {
			continue
		}
		return fmt.Errorf("%s: %s is an unencrypted secret; run breeze encrypt before committing", path, key)
	}
	return nil
}
